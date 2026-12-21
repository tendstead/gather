package domain

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode"
)

func Confined(root, relative string) (string, error) {
	if relative == "" || filepath.IsAbs(relative) || strings.Contains(relative, "\\") {
		return "", errors.New("a relative path is required")
	}
	clean := filepath.Clean(relative)
	if clean == ".." || strings.HasPrefix(clean, ".."+string(os.PathSeparator)) {
		return "", errors.New("path escapes root")
	}
	base, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", fmt.Errorf("root unavailable: %w", err)
	}
	p := base
	for _, part := range strings.Split(clean, string(os.PathSeparator)) {
		p = filepath.Join(p, part)
		info, e := os.Lstat(p)
		if e != nil {
			if os.IsNotExist(e) {
				continue
			}
			return "", e
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return "", errors.New("symlinks are not allowed")
		}
	}
	return p, nil
}
func NextCheck(anchor, after time.Time, interval string) time.Time {
	switch interval {
	case "weekly":
		return after.AddDate(0, 0, 7)
	case "monthly":
		y, m, _ := after.Date()
		m++
		last := time.Date(y, m+1, 0, anchor.Hour(), anchor.Minute(), anchor.Second(), 0, anchor.Location())
		d := min(anchor.Day(), last.Day())
		return time.Date(y, m, d, anchor.Hour(), anchor.Minute(), anchor.Second(), 0, anchor.Location())
	default:
		return after.AddDate(0, 0, 1)
	}
}
func Expired(completed, now time.Time) bool { return !now.Before(completed.Add(72 * time.Hour)) }

var promo = regexp.MustCompile(`(?i)\s*(\[|\()\s*(official( music)? video|official audio)\s*(\]|\))\s*$`)

func Clean(artist, title string, rules []string) (string, string) {
	for _, rule := range rules {
		switch rule {
		case "promotional_suffix":
			for {
				v := promo.ReplaceAllString(title, "")
				if v == title {
					break
				}
				title = v
			}
		case "matching_artist_prefix":
			for _, sep := range []string{" - ", " – ", " — "} {
				p := artist + sep
				if strings.HasPrefix(strings.ToLower(title), strings.ToLower(p)) && artist != "" {
					title = title[len(p):]
					break
				}
			}
		case "whitespace":
			artist = strings.Join(strings.Fields(artist), " ")
			title = strings.Join(strings.Fields(title), " ")
		}
	}
	return artist, title
}

type Suggestion struct {
	Rule   string `json:"rule"`
	Before string `json:"before"`
	After  string `json:"after"`
	Reason string `json:"reason"`
}
type Preview struct {
	Filename    string       `json:"filename"`
	Artist      string       `json:"artist"`
	Title       string       `json:"title"`
	Suggestions []Suggestion `json:"suggestions"`
}

var token = regexp.MustCompile(`%\(([a-z_]+)\)s`)

func SafeComponent(v string) string {
	v = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || strings.ContainsRune(`/\\:*?"<>|`, r) {
			return '_'
		}
		return r
	}, v)
	v = strings.Trim(v, " .")
	if v == "" || v == ".." {
		return "Unknown"
	}
	if len(v) > 180 {
		runes := []rune(v)
		for len(string(runes)) > 180 {
			runes = runes[:len(runes)-1]
		}
		v = string(runes)
	}
	return v
}
func template(t string, fields map[string]string) (string, error) {
	var unknown bool
	v := token.ReplaceAllStringFunc(t, func(m string) string {
		k := token.FindStringSubmatch(m)[1]
		x, ok := fields[k]
		if !ok {
			unknown = true
		}
		return SafeComponent(x)
	})
	if unknown || strings.Contains(v, "%") || strings.Contains(v, "\\") || filepath.IsAbs(v) {
		return "", errors.New("unsupported template; use %(title)s, %(artist)s, %(uploader)s, %(id)s, %(upload_date)s or %(ext)s")
	}
	for _, p := range strings.Split(v, "/") {
		if p == "." || p == ".." || p == "" {
			return "", errors.New("invalid template path")
		}
	}
	return v, nil
}
func Render(r Recipe, item MediaItem, ext string) (Preview, error) {
	a := item.Artist
	if a == "" {
		a = item.Uploader
	}
	if a == "" {
		a = "Unknown"
	}
	title := item.Track
	if title == "" {
		title = item.Title
	}
	fields := map[string]string{"title": title, "artist": a, "uploader": item.Uploader, "id": item.ID, "upload_date": item.UploadDate, "ext": ext}
	var err error
	if r.ArtistTemplate != "" {
		a, err = template(r.ArtistTemplate, fields)
		if err != nil {
			return Preview{}, err
		}
	}
	if r.TitleTemplate != "" {
		title, err = template(r.TitleTemplate, fields)
		if err != nil {
			return Preview{}, err
		}
	}
	suggestions := []Suggestion{}
	for _, rule := range []string{"promotional_suffix", "matching_artist_prefix", "whitespace"} {
		_, next := Clean(a, title, []string{rule})
		if next != title {
			suggestions = append(suggestions, Suggestion{rule, title, next, "Optional bounded title cleanup"})
		}
	}
	a, title = Clean(a, title, r.CleanupRules)
	fields["artist"], fields["title"] = a, title
	name := r.FilenameTemplate
	if name == "" {
		name = "%(title)s [%(id)s].%(ext)s"
	}
	out, err := template(name, fields)
	if err != nil {
		return Preview{}, err
	}
	return Preview{out, a, title, suggestions}, nil
}
func ValidateRecipe(r Recipe) error {
	if strings.TrimSpace(r.Name) == "" {
		return errors.New("recipe name is required")
	}
	if r.Mode != "audio" && r.Mode != "video" {
		return errors.New("mode must be audio or video")
	}
	if r.AudioQuality < 0 || r.AudioQuality > 9 {
		return errors.New("MP3 quality must be 0–9")
	}
	if r.AudioFormat != "mp3" {
		return errors.New("audio_format must be mp3")
	}
	for _, x := range r.CleanupRules {
		if x != "promotional_suffix" && x != "matching_artist_prefix" && x != "whitespace" {
			return errors.New("unknown cleanup rule")
		}
	}
	_, err := Render(r, MediaItem{ID: "id", Title: "Title", Uploader: "Artist"}, "mp3")
	return err
}
