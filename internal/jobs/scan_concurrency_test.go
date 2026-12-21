package jobs

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/tendstead/gather/internal/domain"
	"github.com/tendstead/gather/internal/library"
)

func TestScanPreservesConcurrentMetadataUpdate(t *testing.T) {
	svc, _, _ := testService(t)
	ctx := context.Background()
	path := filepath.Join(svc.Library.Roots["media"], "track.mp3")
	if err := os.WriteFile(path, []byte("original media"), 0600); err != nil {
		t.Fatal(err)
	}
	originalHash, err := library.Hash(path)
	if err != nil {
		t.Fatal(err)
	}
	f := domain.File{ID: domain.ID(), RootID: "media", Path: path, Filename: "track.mp3", Title: "Original title", Artist: "Original artist", Hash: originalHash, Status: "present", CompletedAt: time.Now().UTC()}
	if err = svc.Store.Update(ctx, func(st *domain.State) error {
		st.Files = append(st.Files, f)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	gate := t.TempDir()
	probe := filepath.Join(gate, "probe")
	script := "#!/bin/sh\nbase=$(dirname \"$0\")\n: > \"$base/started\"\nwhile [ ! -e \"$base/release\" ]; do sleep 0.01; done\nprintf '{}\\n'\n"
	if err = os.WriteFile(probe, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	svc.Library.FFprobe = probe
	done := make(chan error, 1)
	go func() { done <- svc.Scan(ctx) }()
	finished := false
	t.Cleanup(func() {
		_ = os.WriteFile(filepath.Join(gate, "release"), nil, 0600)
		if !finished {
			select {
			case err := <-done:
				if err != nil {
					t.Errorf("scan cleanup: %v", err)
				}
			case <-time.After(10 * time.Second):
				t.Error("scan did not stop after releasing probe")
			}
		}
	})
	deadline := time.Now().Add(3 * time.Second)
	for {
		if _, err = os.Stat(filepath.Join(gate, "started")); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("scan did not reach metadata probe")
		}
		time.Sleep(10 * time.Millisecond)
	}
	// The scan already read the file's original hash and metadata. Model the
	// metadata endpoint's successful file/record update under the mutation lock
	// while its slow scan probe is still in flight.
	svc.Mutations.Lock()
	err = os.WriteFile(path, []byte("media with updated tags"), 0600)
	var updatedHash string
	if err == nil {
		updatedHash, err = library.Hash(path)
	}
	if err == nil {
		err = svc.Store.Update(ctx, func(st *domain.State) error {
			for i := range st.Files {
				if st.Files[i].ID == f.ID {
					st.Files[i].Title = "Updated title"
					st.Files[i].Artist = "Updated artist"
					st.Files[i].Hash = updatedHash
					st.Files[i].Size = int64(len("media with updated tags"))
				}
			}
			return nil
		})
	}
	svc.Mutations.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(gate, "release"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err = <-done; err != nil {
		t.Fatal(err)
	}
	finished = true
	st, err := svc.Store.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, got := range st.Files {
		if got.ID == f.ID {
			if got.Title != "Updated title" || got.Artist != "Updated artist" || got.Hash != updatedHash || got.Size != int64(len("media with updated tags")) {
				t.Fatalf("scan overwrote concurrent metadata update: %+v", got)
			}
			return
		}
	}
	t.Fatal("file disappeared during scan")
}
