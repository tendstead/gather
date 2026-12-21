package downloader

import (
	"errors"
	"net/url"
	"strconv"
	"strings"
)

// SubscriptionTarget describes a collection for yt-dlp, never a site scraper.
type SubscriptionTarget struct{ URL, Kind string }

// SubscriptionTargets restricts scheduled discovery to supported collection shapes.
// Network safety is enforced separately by ValidateURL and the downloader proxy.
func SubscriptionTargets(raw, content string) ([]SubscriptionTarget, error) {
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.Port() != "" || (u.Scheme != "https" && u.Scheme != "http") {
		return nil, errors.New("invalid subscription URL")
	}
	if content != "videos" && content != "shorts" && content != "both" {
		return nil, errors.New("invalid subscription content")
	}
	switch strings.ToLower(u.Hostname()) {
	case "youtube.com", "www.youtube.com", "m.youtube.com":
		base := strings.TrimRight(u.Path, "/")
		for _, suffix := range []string{"/videos", "/shorts", "/streams"} {
			base = strings.TrimSuffix(base, suffix)
		}
		parts := strings.Split(strings.Trim(base, "/"), "/")
		isChannel := len(parts) == 1 && strings.HasPrefix(parts[0], "@") && len(parts[0]) > 1 || len(parts) == 2 && (parts[0] == "channel" || parts[0] == "c" || parts[0] == "user") && parts[1] != ""
		if !isChannel {
			return nil, errors.New("select a YouTube channel URL")
		}
		kinds := []string{content}
		if content == "both" {
			kinds = []string{"videos", "shorts"}
		}
		var targets []SubscriptionTarget
		for _, kind := range kinds {
			v := *u
			v.Path = base + "/" + kind
			v.RawPath = ""
			v.RawQuery = ""
			v.Fragment = ""
			targets = append(targets, SubscriptionTarget{v.String(), kind})
		}
		return targets, nil
	case "ardmediathek.de", "www.ardmediathek.de":
		parts := strings.Split(strings.Trim(u.Path, "/"), "/")
		season := 0
		if len(parts) == 5 {
			season, _ = strconv.Atoi(parts[4])
		}
		if len(parts) != 5 || parts[0] != "serie" || parts[1] == "" || !strings.HasPrefix(parts[2], "staffel-") || parts[3] == "" || season < 1 {
			return nil, errors.New("select an ARD season URL")
		}
		if content != "videos" {
			return nil, errors.New("ARD seasons support videos only")
		}
		u.RawQuery = ""
		u.Fragment = ""
		u.Path = strings.TrimRight(u.Path, "/")
		u.RawPath = ""
		return []SubscriptionTarget{{u.String(), "videos"}}, nil
	}
	return nil, errors.New("subscriptions support YouTube channels and ARD Mediathek seasons")
}

// SourceIdentity recognizes the stable ARD episode CRID shared by flat entries,
// full extraction and embedded/sidecar source URLs, despite differing numeric IDs.
func SourceIdentity(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	if h := strings.ToLower(u.Hostname()); h != "ardmediathek.de" && h != "www.ardmediathek.de" {
		return ""
	}
	if !strings.HasPrefix(u.Path, "/video/") {
		return ""
	}
	parts := strings.Split(strings.TrimRight(u.Path, "/"), "/")
	id := parts[len(parts)-1]
	if !strings.HasPrefix(id, "Y3JpZDov") || len(id) > 1024 {
		return ""
	}
	for _, c := range id {
		valid := c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-' || c == '='
		if !valid {
			return ""
		}
	}
	return "ardmediathek:" + id
}
