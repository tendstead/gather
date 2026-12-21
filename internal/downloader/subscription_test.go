package downloader

import "testing"

func TestSubscriptionSources(t *testing.T) {
	for _, tc := range []struct {
		url, content string
		count        int
		first        string
	}{
		{"https://www.ardmediathek.de/serie/example/staffel-11/collection/11", "videos", 1, "https://www.ardmediathek.de/serie/example/staffel-11/collection/11"},
		{"https://www.youtube.com/@example/videos", "both", 2, "https://www.youtube.com/@example/videos"},
		{"https://www.ardmediathek.de/serie/example/staffel-11/collection/11", "shorts", 0, ""},
		{"https://www.ardmediathek.de/video/episode", "videos", 0, ""},
		{"https://www.ardmediathek.de/serie/example/collection", "videos", 0, ""},
		{"https://example.org/collection", "videos", 0, ""},
	} {
		got, err := SubscriptionTargets(tc.url, tc.content)
		if tc.count == 0 {
			if err == nil {
				t.Errorf("accepted unsupported source %s (%s)", tc.url, tc.content)
			}
			continue
		}
		if err != nil || len(got) != tc.count || got[0].URL != tc.first {
			t.Errorf("%s: %+v %v", tc.url, got, err)
		}
	}
}
func TestARDListingAndEpisodeIdentity(t *testing.T) {
	const crid = "Y3JpZDovL2V4YW1wbGUvZXBpc29kZQ"
	flat := rawMedia{ID: crid, ExtractorHint: "ARDBetaMediathek", URL: "https://www.ardmediathek.de/video/" + crid}
	full := rawMedia{ID: "12345", Extractor: "ARDBetaMediathek", WebpageURL: "https://www.ardmediathek.de/video/changed-title/wdr/" + crid}
	if a, b := flat.item(""), full.item(""); a.ID != b.ID || a.ID != "ardmediathek:"+crid || b.Kind != "videos" {
		t.Fatalf("inconsistent episode identity: %+v %+v", a, b)
	}
	if got := SourceIdentity(full.WebpageURL); got != flat.item("").ID {
		t.Fatalf("imported URL identity differs: %s", got)
	}
}
