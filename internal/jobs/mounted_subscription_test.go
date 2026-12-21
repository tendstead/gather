package jobs

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/tendstead/gather/internal/domain"
	"github.com/tendstead/gather/internal/downloader"
	"github.com/tendstead/gather/internal/library"
)

// Exercises scan -> persisted subscription -> poll -> real worker finalization ->
// repeat poll. Only the external site is synthetic; PostgreSQL, files and probes
// are real. The extractor fixture records every request for media bytes.
func TestMountedSeriesDownloadsOnlyNewEpisodes(t *testing.T) {
	for _, tc := range []struct {
		name            string
		existing, added int
	}{{"one-sidecar-plus-two", 1, 2}, {"two-embedded-plus-three", 2, 3}} {
		t.Run(tc.name, func(t *testing.T) {
			svc, user, recipe := testService(t)
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			root := svc.Library.Roots["media"]
			fixtureDir := t.TempDir()
			clip := filepath.Join(fixtureDir, "clip.mkv")
			cmd := exec.CommandContext(ctx, "ffmpeg", "-v", "error", "-f", "lavfi", "-i", "color=c=purple:s=32x32:d=0.2", "-c:v", "ffv1", clip)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("fixture: %v %s", err, out)
			}
			var entries []map[string]any
			for n := 1; n <= tc.existing+tc.added; n++ {
				id := fmt.Sprintf("episode-%d", n)
				item := map[string]any{"id": id, "title": fmt.Sprintf("Series episode %d", n), "uploader": "Fixture author", "extractor_key": "Youtube", "webpage_url": "https://8.8.8.8/" + id, "duration": 0.2}
				entries = append(entries, item)
				b, err := json.Marshal(item)
				if err != nil {
					t.Fatal(err)
				}
				if err = os.WriteFile(filepath.Join(fixtureDir, id+".json"), b, 0600); err != nil {
					t.Fatal(err)
				}
				if n > tc.existing {
					continue
				}
				path := filepath.Join(root, fmt.Sprintf("existing name %d.mkv", n))
				if tc.existing == 1 {
					if err = library.CopyExclusive(clip, path); err != nil {
						t.Fatal(err)
					}
					if err = os.WriteFile(strings.TrimSuffix(path, ".mkv")+".info.json", b, 0600); err != nil {
						t.Fatal(err)
					}
				} else {
					// Existing media from another downloader, recognized by its embedded URL.
					cmd = exec.CommandContext(ctx, "ffmpeg", "-v", "error", "-i", clip, "-map", "0", "-c", "copy", "-metadata", "comment=https://www.youtube.com/watch?v="+id, path)
					if out, err := cmd.CombinedOutput(); err != nil {
						t.Fatalf("embedded fixture: %v %s", err, out)
					}
				}
			}
			listing, err := json.Marshal(map[string]any{"_type": "playlist", "entries": entries})
			if err != nil {
				t.Fatal(err)
			}
			if err = os.WriteFile(filepath.Join(fixtureDir, "listing.json"), listing, 0600); err != nil {
				t.Fatal(err)
			}
			script := filepath.Join(fixtureDir, "yt-dlp")
			body := `#!/bin/sh
set -eu
base=$(dirname "$0")
metadata=0
flat=0
outdir=''
for arg do last=$arg; done
identity=${last##*/}
while [ "$#" -gt 0 ]; do
 case "$1" in
  --version) printf 'fixture-1\n'; exit 0 ;;
  --dump-single-json) metadata=1 ;;
  --flat-playlist) flat=1 ;;
  --paths) shift; outdir=$1 ;;
 esac
 shift
done
if [ "$metadata" = 1 ]; then
 if [ "$flat" = 1 ]; then cat "$base/listing.json"; else cat "$base/$identity.json"; fi
 exit 0
fi
printf '%s\n' "$identity" >> "$base/downloads.log"
cp "$base/clip.mkv" "$outdir/media.mkv"
printf '%s\n' "$outdir/media.mkv"
`
			if err = os.WriteFile(script, []byte(body), 0700); err != nil {
				t.Fatal(err)
			}
			svc.Downloader = &downloader.Downloader{Binary: func() string { return script }}
			if err = svc.Scan(ctx); err != nil {
				t.Fatal(err)
			}
			read := func() domain.State {
				t.Helper()
				st, e := svc.Store.Read(ctx)
				if e != nil {
					t.Fatal(e)
				}
				return st
			}
			imported := read()
			if len(imported.Files) != tc.existing {
				t.Fatalf("imported %d files, want %d", len(imported.Files), tc.existing)
			}
			original := map[string]string{}
			for _, file := range imported.Files {
				if file.SourceID == "" || file.RecipeID != "" || file.Status != "present" {
					t.Fatalf("fixture is not an identified external import: %+v", file)
				}
				original[file.Path] = file.Hash
			}
			sub := domain.Subscription{ID: domain.ID(), UserID: user, RecipeID: recipe.ID, URL: "https://www.youtube.com/@fixture-series", Content: "videos", Mode: "automatic", Initial: "all", Interval: "daily", CreatedAt: time.Now(), Revision: 1}
			if err = svc.Store.Update(ctx, func(st *domain.State) error { st.Subscriptions = append(st.Subscriptions, sub); return nil }); err != nil {
				t.Fatal(err)
			}
			svc.poll(ctx, sub)
			first := read()
			if len(first.Jobs) != tc.added {
				t.Fatalf("queued %d jobs, want only %d new episodes; imported episodes must be skipped", len(first.Jobs), tc.added)
			}
			skipped := 0
			for _, item := range first.Inbox {
				if item.Status == "skipped" {
					skipped++
				}
			}
			if skipped != tc.existing {
				t.Fatalf("skipped %d imported episodes, want %d", skipped, tc.existing)
			}
			for _, job := range first.Jobs {
				svc.run(ctx, job)
			}
			complete := read()
			for _, job := range complete.Jobs {
				if job.State != "completed" {
					t.Fatalf("download did not complete: %+v", job)
				}
			}
			if len(complete.Files) != tc.existing+tc.added {
				t.Fatalf("wrong final library count: %d", len(complete.Files))
			}
			snapshot := func() map[string]string {
				t.Helper()
				files := map[string]string{}
				err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
					if err != nil {
						return err
					}
					if d.IsDir() {
						return nil
					}
					hash, err := library.Hash(path)
					if err == nil {
						files[path] = hash
					}
					return err
				})
				if err != nil {
					t.Fatal(err)
				}
				return files
			}
			before := snapshot()
			for path, hash := range original {
				if before[path] != hash {
					t.Fatalf("existing media changed: %s", path)
				}
			}
			downloaded, err := os.ReadFile(filepath.Join(fixtureDir, "downloads.log"))
			if err != nil {
				t.Fatal(err)
			}
			got := strings.Fields(string(downloaded))
			if len(got) != tc.added {
				t.Fatalf("downloaded %d episodes instead of %d", len(got), tc.added)
			}
			for _, id := range got {
				for n := 1; n <= tc.existing; n++ {
					if id == fmt.Sprintf("episode-%d", n) {
						t.Fatalf("redownloaded imported episode %s", id)
					}
				}
			}
			// Fresh service uses only durable state. Repeated checks must create no work.
			svc = New(svc.Store, svc.Library, svc.Downloader, nil)
			svc.poll(ctx, complete.Subscriptions[0])
			if err = svc.Scan(ctx); err != nil {
				t.Fatal(err)
			}
			after := read()
			if len(after.Jobs) != len(complete.Jobs) || len(after.Inbox) != len(complete.Inbox) || len(after.Notifications) != len(complete.Notifications) || len(after.Files) != len(complete.Files) {
				t.Fatal("recheck duplicated jobs, inbox, notifications or library records")
			}
			if !reflect.DeepEqual(before, snapshot()) {
				t.Fatal("recheck changed physical library files")
			}
			again, err := os.ReadFile(filepath.Join(fixtureDir, "downloads.log"))
			if err != nil {
				t.Fatal(err)
			}
			if string(again) != string(downloaded) {
				t.Fatal("recheck downloaded additional media")
			}
		})
	}
}
