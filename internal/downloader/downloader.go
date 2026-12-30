package downloader

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/tendstead/gather/internal/domain"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

type limitedBuffer struct {
	b     bytes.Buffer
	limit int
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	n := len(p)
	if b.b.Len()+n > b.limit {
		return 0, errors.New("tool output exceeded limit")
	}
	_, e := b.b.Write(p)
	return n, e
}
func Run(ctx context.Context, binary string, args, env []string) ([]byte, error) {
	c := exec.CommandContext(ctx, binary, args...)
	c.Env = append(os.Environ(), env...)
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	out := &limitedBuffer{limit: 16 << 20}
	c.Stdout = out
	var stderr stderrTail
	c.Stderr = &stderr
	c.WaitDelay = 4 * time.Second
	c.Cancel = func() error {
		if c.Process == nil {
			return nil
		}
		e := syscall.Kill(-c.Process.Pid, syscall.SIGTERM)
		go func(pid int) { time.Sleep(2 * time.Second); _ = syscall.Kill(-pid, syscall.SIGKILL) }(c.Process.Pid)
		if errors.Is(e, syscall.ESRCH) {
			return os.ErrProcessDone
		}
		return e
	}
	if e := c.Run(); e != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, classifyFailure(stderr, e)
	}
	return out.b.Bytes(), nil
}

type Downloader struct {
	Binary   func() string
	ProxyURL string
	FFmpeg   string
	FFprobe  string
}

func (d *Downloader) args() []string {
	return []string{"--ignore-config", "--no-warnings", "--no-progress", "--no-cache-dir", "--no-call-home", "--proxy", d.ProxyURL, "--socket-timeout", "25", "--retries", "2", "--fragment-retries", "2", "--extractor-retries", "2"}
}
func (d *Downloader) env() []string {
	return []string{"HTTP_PROXY=" + d.ProxyURL, "HTTPS_PROXY=" + d.ProxyURL, "ALL_PROXY=" + d.ProxyURL, "http_proxy=" + d.ProxyURL, "https_proxy=" + d.ProxyURL, "all_proxy=" + d.ProxyURL, "NO_PROXY=", "no_proxy="}
}

type rawMedia struct {
	Type           string     `json:"_type"`
	ID             string     `json:"id"`
	URL            string     `json:"url"`
	WebpageURL     string     `json:"webpage_url"`
	OriginalURL    string     `json:"original_url"`
	Title          string     `json:"title"`
	Uploader       string     `json:"uploader"`
	Artist         string     `json:"artist"`
	Track          string     `json:"track"`
	Duration       float64    `json:"duration"`
	Thumbnail      string     `json:"thumbnail"`
	Extractor      string     `json:"extractor_key"`
	ExtractorHint  string     `json:"ie_key"`
	ExtractorName  string     `json:"extractor"`
	Filesize       int64      `json:"filesize"`
	FilesizeApprox int64      `json:"filesize_approx"`
	UploadDate     string     `json:"upload_date"`
	LiveStatus     string     `json:"live_status"`
	Entries        []rawMedia `json:"entries"`
}

func (r rawMedia) item(fallback string) domain.MediaItem {
	ex := r.Extractor
	if ex == "" {
		ex = r.ExtractorHint
	}
	if ex == "" {
		ex = r.ExtractorName
	}
	u := r.WebpageURL
	if u == "" {
		u = r.URL
	}
	if !strings.HasPrefix(u, "http") {
		u = fallback
	}
	if u == "" && strings.EqualFold(ex, "Youtube") {
		u = "https://www.youtube.com/watch?v=" + r.ID
	}
	kind := "unknown"
	if strings.Contains(u, "/shorts/") {
		kind = "shorts"
	} else if strings.Contains(u, "youtube.com/watch") || strings.EqualFold(ex, "Youtube") {
		kind = "videos"
	}
	if r.LiveStatus == "is_live" || r.LiveStatus == "is_upcoming" {
		kind = "live"
	}
	id := r.ID
	if ex != "" {
		id = strings.ToLower(ex) + ":" + id
	}
	if identity := SourceIdentity(u); identity != "" {
		id = identity
		if kind != "live" {
			kind = "videos"
		}
	}
	return domain.MediaItem{ID: id, URL: u, Title: r.Title, Uploader: r.Uploader, Artist: r.Artist, Track: r.Track, Duration: r.Duration, Thumbnail: r.Thumbnail, Kind: kind, Filesize: max(r.Filesize, r.FilesizeApprox), UploadDate: r.UploadDate}
}
func (d *Downloader) Discover(ctx context.Context, u string) ([]domain.MediaItem, bool, error) {
	items := []domain.MediaItem{}
	seen := map[string]bool{}
	const page = 200
	const maxItems = 20000
	for start := 1; start <= maxItems; start += page {
		args := append(d.args(), "--dump-single-json", "--flat-playlist", "--skip-download", "--playlist-start", strconv.Itoa(start), "--playlist-end", strconv.Itoa(start+page-1), "--", u)
		b, e := Run(ctx, d.Binary(), args, d.env())
		if e != nil {
			return nil, false, e
		}
		var r rawMedia
		if e = json.Unmarshal(b, &r); e != nil {
			return nil, false, errors.New("media tool returned incompatible metadata")
		}
		if r.Type != "playlist" && r.Entries == nil {
			return []domain.MediaItem{r.item(u)}, false, nil
		}
		added := 0
		for _, v := range r.Entries {
			if v.ID == "" {
				continue
			}
			item := v.item("")
			if !seen[item.ID] {
				items = append(items, item)
				seen[item.ID] = true
				added++
			}
		}
		if len(r.Entries) < page {
			return items, true, nil
		}
		if added == 0 {
			return nil, true, errors.New("source pagination did not advance; baseline was not activated")
		}
	}
	return nil, true, errors.New("source exceeds bounded 20000-item discovery; narrow the source; baseline was not activated")
}
func (d *Downloader) Metadata(ctx context.Context, u string) (domain.MediaItem, error) {
	b, e := Run(ctx, d.Binary(), append(d.args(), "--dump-single-json", "--skip-download", "--no-playlist", "--", u), d.env())
	if e != nil {
		return domain.MediaItem{}, e
	}
	var r rawMedia
	if e = json.Unmarshal(b, &r); e != nil {
		return domain.MediaItem{}, errors.New("invalid media metadata")
	}
	if r.Type == "playlist" || r.Type == "multi_video" || r.Entries != nil {
		return domain.MediaItem{}, errors.New("use Preview items to select individual playlist entries")
	}
	return r.item(u), nil
}
func OutputPath(dir, output string) (string, error) {
	v := strings.TrimSpace(output)
	if strings.ContainsAny(v, "\r\n") {
		return "", errors.New("ambiguous downloader output path")
	}
	rel, e := filepath.Rel(dir, v)
	if e != nil {
		return "", e
	}
	p, e := domain.Confined(dir, rel)
	if e != nil {
		return "", e
	}
	i, e := os.Lstat(p)
	if e != nil || !i.Mode().IsRegular() || i.Size() == 0 {
		return "", errors.New("download did not produce a nonempty regular file")
	}
	return p, nil
}
func (d *Downloader) Download(ctx context.Context, u, dir string, r domain.Recipe) (string, error) {
	args := append(d.args(), "--no-playlist", "--no-part", "--no-overwrites", "--paths", dir, "--output", "media.%(ext)s", "--print", "after_move:filepath", "--format", "bv*+ba/b")
	if r.Mode == "audio" {
		args = append(args, "--format", "bestaudio/best", "--extract-audio", "--audio-format", "mp3", "--audio-quality", strconv.Itoa(r.AudioQuality))
	}
	if r.EmbedThumbnail {
		args = append(args, "--embed-thumbnail", "--convert-thumbnails", "jpg")
	}
	if r.EmbedMetadata {
		args = append(args, "--embed-metadata")
	}
	if d.FFmpeg != "" {
		binary, err := exec.LookPath(d.FFmpeg)
		if err != nil {
			return "", errors.New("configured ffmpeg executable is unavailable")
		}
		binary, err = filepath.Abs(binary)
		if err != nil {
			return "", err
		}
		args = append(args, "--ffmpeg-location", binary)
	}
	args = append(args, "--", u)
	out, e := Run(ctx, d.Binary(), args, d.env())
	if e != nil {
		return "", e
	}
	return OutputPath(dir, string(out))
}

type Probe struct {
	Duration float64
	Audio    bool
	Video    bool
}

func (d *Downloader) Probe(ctx context.Context, path, mode string) (Probe, error) {
	bin := d.FFprobe
	if bin == "" {
		bin = "ffprobe"
	}
	b, e := Run(ctx, bin, []string{"-v", "error", "-protocol_whitelist", "file,pipe,crypto,data", "-show_format", "-show_streams", "-of", "json", "--", path}, nil)
	if e != nil {
		return Probe{}, fmt.Errorf("output validation failed: %w", e)
	}
	var v struct {
		Format struct {
			Duration string `json:"duration"`
		}
		Streams []struct {
			CodecType   string `json:"codec_type"`
			Disposition struct {
				AttachedPic int `json:"attached_pic"`
			} `json:"disposition"`
		}
	}
	if e = json.Unmarshal(b, &v); e != nil {
		return Probe{}, e
	}
	p := Probe{}
	p.Duration, _ = strconv.ParseFloat(v.Format.Duration, 64)
	for _, s := range v.Streams {
		if s.CodecType == "audio" {
			p.Audio = true
		}
		if s.CodecType == "video" && s.Disposition.AttachedPic == 0 {
			p.Video = true
		}
	}
	if (mode == "audio" && !p.Audio) || (mode == "video" && !p.Video) || p.Duration <= 0 {
		return p, errors.New("output has missing media streams or invalid duration")
	}
	return p, nil
}
func (d *Downloader) Tag(ctx context.Context, path, artist, title string) error {
	if strings.ToLower(filepath.Ext(path)) != ".mp3" {
		return errors.New("metadata editing is available for MP3 files")
	}
	bin := d.FFmpeg
	if bin == "" {
		bin = "ffmpeg"
	}
	out := filepath.Join(filepath.Dir(path), ".gather-tags-"+domain.ID()+".mp3")
	defer func() { _ = os.Remove(out) }()
	_, e := Run(ctx, bin, []string{"-v", "error", "-nostdin", "-protocol_whitelist", "file,pipe,crypto,data", "-i", path, "-map", "0", "-map_metadata", "0", "-c", "copy", "-id3v2_version", "3", "-metadata", "artist=" + artist, "-metadata", "title=" + title, out}, nil)
	if e != nil {
		return fmt.Errorf("MP3 tag update failed: %w", e)
	}
	if _, e = d.Probe(ctx, out, "audio"); e != nil {
		return e
	}
	f, e := os.OpenFile(out, os.O_RDWR, 0)
	if e != nil {
		return e
	}
	e = f.Sync()
	_ = f.Close()
	if e != nil {
		return e
	}
	return os.Rename(out, path)
}
