package library

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/tendstead/gather/internal/domain"
	"github.com/tendstead/gather/internal/downloader"
)

// Import only descriptive fields. Sidecar paths, tool arguments and executable
// configuration are deliberately absent from this representation.
type importedMetadata struct {
	ID           string  `json:"id"`
	Extractor    string  `json:"extractor_key"`
	ExtractorAlt string  `json:"extractor"`
	URL          string  `json:"webpage_url"`
	OriginalURL  string  `json:"original_url"`
	Title        string  `json:"title"`
	Artist       string  `json:"artist"`
	Uploader     string  `json:"uploader"`
	Duration     float64 `json:"duration"`
}

func descriptive(v string) string {
	v = strings.TrimSpace(v)
	if len(v) > 4096 || strings.ContainsFunc(v, func(r rune) bool { return unicode.IsControl(r) && r != '\t' }) {
		return ""
	}
	return v
}

func sourceURL(raw string) string {
	if len(raw) > 4096 {
		return ""
	}
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" || u.User != nil {
		return ""
	}
	host := strings.ToLower(u.Hostname())
	if host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local") {
		return ""
	}
	if ip := net.ParseIP(host); ip != nil && !downloader.PublicIP(ip) {
		return ""
	}
	return u.String()
}

func sourceIdentity(raw string) string {
	if id := downloader.SourceIdentity(raw); id != "" {
		return id
	}
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	host := strings.ToLower(u.Hostname())
	id := ""
	switch host {
	case "youtube.com", "www.youtube.com", "m.youtube.com", "music.youtube.com":
		if u.Path == "/watch" {
			id = u.Query().Get("v")
		} else if strings.HasPrefix(u.Path, "/shorts/") || strings.HasPrefix(u.Path, "/embed/") {
			id = filepath.Base(u.Path)
		}
	case "youtu.be", "www.youtu.be":
		id = strings.Trim(u.Path, "/")
	}
	if id != "" && len(id) <= 200 && !strings.ContainsAny(id, "/?&# \t\r\n") {
		return "youtube:" + id
	}
	return ""
}

func (m *Manager) importMetadata(path string, f *domain.File) {
	bin := m.FFprobe
	if bin == "" {
		bin = "ffprobe"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	// No input can instruct ffprobe to open remote resources. The output and
	// process lifetime are bounded even for malformed local media.
	if b, err := downloader.Run(ctx, bin, []string{"-v", "error", "-protocol_whitelist", "file,pipe,crypto,data", "-show_entries", "format=duration:format_tags=title,artist,comment,purl,description,source_id,source_url,webpage_url,url", "-of", "json", "--", path}, nil); err == nil {
		var probe struct {
			Format struct {
				Duration string            `json:"duration"`
				Tags     map[string]string `json:"tags"`
			} `json:"format"`
		}
		if json.Unmarshal(b, &probe) == nil {
			for key, value := range probe.Format.Tags {
				switch strings.ToLower(key) {
				case "title":
					if value = descriptive(value); value != "" {
						f.Title = value
					}
				case "artist":
					f.Artist = descriptive(value)
				case "source_id":
					f.SourceID = descriptive(value)
				case "source_url", "webpage_url", "purl", "url", "comment", "description":
					if value = sourceURL(value); value != "" && (f.SourceURL == "" || sourceIdentity(value) != "") {
						f.SourceURL = value
					}
				}
			}
			if duration, err := strconv.ParseFloat(probe.Format.Duration, 64); err == nil && duration > 0 && duration < 365*24*60*60 {
				f.Duration = duration
			}
		}
	}
	for _, sidecar := range []string{strings.TrimSuffix(path, filepath.Ext(path)) + ".info.json", path + ".info.json"} {
		info, err := os.Lstat(sidecar)
		if err != nil || !info.Mode().IsRegular() || info.Size() > 1<<20 {
			continue
		}
		file, err := os.Open(sidecar)
		if err != nil {
			continue
		}
		// Check identity after opening to avoid following a swapped symlink.
		opened, err := file.Stat()
		if err != nil || !os.SameFile(info, opened) {
			_ = file.Close()
			continue
		}
		b, err := io.ReadAll(io.LimitReader(file, (1<<20)+1))
		_ = file.Close()
		if err != nil || len(b) > 1<<20 {
			continue
		}
		var meta importedMetadata
		if json.Unmarshal(b, &meta) != nil {
			continue
		}
		if value := descriptive(meta.Title); value != "" {
			f.Title = value
		}
		artist := meta.Artist
		if artist == "" {
			artist = meta.Uploader
		}
		if value := descriptive(artist); value != "" {
			f.Artist = value
		}
		if meta.Duration > 0 && meta.Duration < 365*24*60*60 {
			f.Duration = meta.Duration
		}
		if value := sourceURL(meta.URL); value != "" {
			f.SourceURL = value
		} else if value := sourceURL(meta.OriginalURL); value != "" {
			f.SourceURL = value
		}
		extractor := descriptive(meta.Extractor)
		if extractor == "" {
			extractor = descriptive(meta.ExtractorAlt)
		}
		id := descriptive(meta.ID)
		if extractor != "" && id != "" && len(extractor) <= 100 && len(id) <= 200 {
			f.SourceID = strings.ToLower(extractor) + ":" + id
		}
		break
	}
	if identity := sourceIdentity(f.SourceURL); identity != "" {
		f.SourceID = identity
	}
}
