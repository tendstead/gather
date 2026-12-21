package downloader

import (
	"context"
	"github.com/tendstead/gather/internal/domain"
	"os"
	"path/filepath"
	"testing"
)

func TestEstimateSumsSelectedStreamsRatherThanContainerSize(t *testing.T) {
	p := filepath.Join(t.TempDir(), "yt-dlp")
	if err := os.WriteFile(p, []byte("#!/bin/sh\nprintf '%s' '{\"duration\":60,\"filesize_approx\":99999,\"requested_formats\":[{\"filesize\":10000},{\"filesize_approx\":2000}]}'\n"), 0700); err != nil {
		t.Fatal(err)
	}
	d := Downloader{Binary: func() string { return p }}
	got, err := d.Estimate(context.Background(), "https://93.184.216.34/video", domain.Recipe{Mode: "video"})
	if err != nil || got.NetworkBytes != 12000 || got.OutputBytes != 12000 || !got.Approximate {
		t.Fatalf("wrong selected-stream estimate: %+v %v", got, err)
	}
	got, err = d.Estimate(context.Background(), "https://93.184.216.34/video", domain.Recipe{Mode: "audio", AudioQuality: 0})
	if err != nil || got.OutputBytes != 1837500 || !got.Approximate {
		t.Fatalf("MP3 conversion estimate: %+v %v", got, err)
	}
}
func TestEstimateDoesNotPretendPartialFormatSizeIsComplete(t *testing.T) {
	p := filepath.Join(t.TempDir(), "yt-dlp")
	if err := os.WriteFile(p, []byte("#!/bin/sh\nprintf '%s' '{\"requested_formats\":[{\"filesize\":10000},{}]}'\n"), 0700); err != nil {
		t.Fatal(err)
	}
	d := Downloader{Binary: func() string { return p }}
	got, err := d.Estimate(context.Background(), "https://93.184.216.34/video", domain.Recipe{Mode: "video"})
	if err != nil || got.NetworkBytes != 0 {
		t.Fatalf("unknown stream reported as known total: %+v %v", got, err)
	}
}
