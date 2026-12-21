package downloader

import (
	"encoding/json"
	"testing"
)

func TestFlatYoutubeEntryMatchesFullMetadataIdentity(t *testing.T) {
	var flat, full rawMedia
	if err := json.Unmarshal([]byte(`{"id":"AbCdEfGhI12","ie_key":"Youtube","url":"https://www.youtube.com/watch?v=AbCdEfGhI12","title":"Original title"}`), &flat); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(`{"id":"AbCdEfGhI12","extractor_key":"Youtube","webpage_url":"https://www.youtube.com/watch?v=AbCdEfGhI12","title":"Renamed title"}`), &full); err != nil {
		t.Fatal(err)
	}
	got := flat.item("")
	known := full.item("")
	if got.ID != "youtube:AbCdEfGhI12" || got.ID != known.ID {
		t.Fatalf("listing and downloaded-file identity disagree: %q versus %q", got.ID, known.ID)
	}
}
func TestFlatYoutubeEntryCanReconstructURLFromExtractorHint(t *testing.T) {
	var flat rawMedia
	if err := json.Unmarshal([]byte(`{"id":"AbCdEfGhI12","ie_key":"Youtube","url":"AbCdEfGhI12","title":"Title"}`), &flat); err != nil {
		t.Fatal(err)
	}
	got := flat.item("")
	if got.URL != "https://www.youtube.com/watch?v=AbCdEfGhI12" || got.Kind != "videos" {
		t.Fatalf("lost playable URL from flat metadata: %+v", got)
	}
}
