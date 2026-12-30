package downloader

import (
	"context"
	"github.com/tendstead/gather/internal/domain"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestProcessCancellationTerminatesGroup(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, e := Run(ctx, "/bin/sh", []string{"-c", "sleep 30 & wait"}, nil)
	if e == nil || time.Since(start) > 5*time.Second {
		t.Fatalf("did not terminate child group: %v", e)
	}
}
func TestDiscoveryParsesPlaylistBeforeImages(t *testing.T) {
	p := filepath.Join(t.TempDir(), "yt-dlp")
	if err := os.WriteFile(p, []byte("#!/bin/sh\nprintf '%s' '{\"_type\":\"playlist\",\"entries\":[{\"id\":\"abc\",\"url\":\"https://www.youtube.com/watch?v=abc\",\"title\":\"Title\",\"thumbnail\":\"https://example.org/slow.jpg\",\"extractor_key\":\"Youtube\"}]}'\n"), 0700); err != nil {
		t.Fatal(err)
	}
	d := &Downloader{Binary: func() string { return p }, ProxyURL: "http://127.0.0.1:1"}
	if _, err := d.Metadata(context.Background(), "https://example.org/list"); err == nil || !strings.Contains(err.Error(), "Preview items") {
		t.Fatalf("single download accepted playlist or lacked guidance: %v", err)
	}
	items, list, e := d.Discover(context.Background(), "https://example.org/list")
	if e != nil || !list || len(items) != 1 || items[0].Title != "Title" {
		t.Fatalf("%+v %t %v", items, list, e)
	}
}
func TestOutputPathCannotEscapeStaging(t *testing.T) {
	d := t.TempDir()
	if _, e := OutputPath(d, "/etc/passwd\n"); e == nil {
		t.Fatal("accepted escaped output")
	}
	if err := os.WriteFile(filepath.Join(d, "media.mp3"), []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	if got, e := OutputPath(d, filepath.Join(d, "media.mp3")+"\n"); e != nil || !strings.HasSuffix(got, "media.mp3") {
		t.Fatalf("%s %v", got, e)
	}
}
func TestSilentVideoPassesValidation(t *testing.T) {
	p := filepath.Join(t.TempDir(), "silent.mp4")
	c := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "color=c=black:s=32x32:d=0.2", "-c:v", "libx264", "-an", p)
	if b, e := c.CombinedOutput(); e != nil {
		t.Fatalf("fixture %v %s", e, b)
	}
	d := &Downloader{}
	probe, e := d.Probe(context.Background(), p, "video")
	if e != nil || !probe.Video || probe.Audio {
		t.Fatalf("valid silent video rejected: %+v %v", probe, e)
	}
	if _, e = d.Probe(context.Background(), p, "audio"); e == nil {
		t.Fatal("silent video accepted as audio")
	}
}
func TestPaginatedPlaylistPreservesAllItems(t *testing.T) {
	p := filepath.Join(t.TempDir(), "yt-dlp")
	if err := os.WriteFile(p, []byte("#!/bin/sh\nstart=1\nwhile [ $# -gt 0 ]; do if [ \"$1\" = --playlist-start ]; then shift; start=$1; fi; shift; done\nif [ \"$start\" -gt 1 ]; then printf '%s' '{\"_type\":\"playlist\",\"entries\":[]}'; else printf '%s' '{\"_type\":\"playlist\",\"entries\":[{\"id\":\"abc\",\"url\":\"https://example.org/a\",\"title\":\"A\"}]}'; fi\n"), 0700); err != nil {
		t.Fatal(err)
	}
	d := &Downloader{Binary: func() string { return p }}
	items, list, e := d.Discover(context.Background(), "https://example.org/list")
	if e != nil || !list || len(items) != 1 {
		t.Fatalf("%v %t %v", items, list, e)
	}
}

func TestDefaultFFmpegLocationKeepsPathLookup(t *testing.T) {
	dir := t.TempDir()
	tool := filepath.Join(dir, "yt-dlp")
	args := filepath.Join(dir, "args")
	output := filepath.Join(dir, "media.mp3")
	if err := os.WriteFile(tool, []byte("#!/bin/sh\nprintf '%s\\n' \"$@\" > \"$TEST_ARGS\"\nprintf '%s\\n' \"$TEST_OUTPUT\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(output, []byte("media"), 0600); err != nil {
		t.Fatal(err)
	}
	ffmpeg := filepath.Join(dir, "ffmpeg")
	if err := os.WriteFile(ffmpeg, []byte("#!/bin/sh\nexit 0\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("TEST_ARGS", args)
	t.Setenv("TEST_OUTPUT", output)
	d := &Downloader{Binary: func() string { return tool }, FFmpeg: "ffmpeg"}
	if _, err := d.Download(context.Background(), "https://8.8.8.8/media", dir, domain.Recipe{Mode: "audio"}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(args)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "--ffmpeg-location\n"+ffmpeg+"\n") {
		t.Fatalf("configured PATH executable was not resolved: %s", b)
	}
}

func TestVideoDownloadIncludesRequestedThumbnail(t *testing.T) {
	dir := t.TempDir()
	tool := filepath.Join(dir, "yt-dlp")
	args := filepath.Join(dir, "args")
	output := filepath.Join(dir, "media.mp4")
	if err := os.WriteFile(tool, []byte("#!/bin/sh\nprintf '%s\\n' \"$@\" > \"$TEST_ARGS\"\nprintf '%s\\n' \"$TEST_OUTPUT\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(output, []byte("media"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TEST_ARGS", args)
	t.Setenv("TEST_OUTPUT", output)
	d := &Downloader{Binary: func() string { return tool }}
	if _, err := d.Download(context.Background(), "https://8.8.8.8/media", dir, domain.Recipe{Mode: "video", EmbedThumbnail: true}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(args)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "--embed-thumbnail\n") || !strings.Contains(string(b), "--convert-thumbnails\njpg\n") {
		t.Fatalf("video thumbnail setting ignored: %s", b)
	}
	if strings.Contains(string(b), "--extract-audio") {
		t.Fatal("video thumbnail enabled audio extraction")
	}
}
