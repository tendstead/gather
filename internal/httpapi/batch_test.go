package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/tendstead/gather/internal/domain"
	"github.com/tendstead/gather/internal/downloader"
	"github.com/tendstead/gather/internal/jobs"
	"github.com/tendstead/gather/internal/library"
	"github.com/tendstead/gather/internal/store"
	"github.com/tendstead/gather/internal/testutil"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func batchFixture(t *testing.T) (*API, *store.Store, string, domain.Recipe, domain.File) {
	t.Helper()
	st := testutil.OpenStore(t)
	var e error
	root := t.TempDir()
	if e = os.WriteFile(filepath.Join(root, ".gather-root"), nil, 0600); e != nil {
		t.Fatal(e)
	}
	u := domain.ID()
	r := domain.Recipe{ID: domain.ID(), UserID: u, Name: "Music", Mode: "audio", AudioFormat: "mp3", Destination: "media", FilenameTemplate: "%(title)s.%(ext)s"}
	f := domain.File{ID: domain.ID(), RecipeID: r.ID, SourceURL: "https://93.184.216.34/source", Path: filepath.Join(root, "old.mp3"), RootID: "media", Filename: "old.mp3", Status: "missing", Size: 1000}
	if e = st.Update(context.Background(), func(s *domain.State) error {
		s.Users = append(s.Users, domain.User{ID: u, Name: "Batch test"})
		s.Recipes = append(s.Recipes, r)
		s.Files = append(s.Files, f)
		return nil
	}); e != nil {
		t.Fatal(e)
	}
	return New(jobs.New(st, library.New(map[string]string{"media": root}, t.TempDir()), nil, nil), nil), st, u, r, f
}
func batchPost(t *testing.T, h *API, user, path, key string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest("POST", path, bytes.NewBufferString(`{"confirmed":true}`))
	req.Header.Set("X-Gather-Request", "1")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Gather-User", user)
	req.Header.Set("Idempotency-Key", key)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code < 200 || w.Code >= 300 {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	return w
}
func TestSeparateBulkRedownloadRequestsDoNotReplayOldJobs(t *testing.T) {
	h, st, u, r, _ := batchFixture(t)
	path := "/api/recipes/" + r.ID + "/redownload"
	submit := func(key string) string {
		w := batchPost(t, h, u, path, key)
		var response jobs.SubmitResult
		if e := json.Unmarshal(w.Body.Bytes(), &response); e != nil {
			t.Fatal(e)
		}
		if len(response.Jobs) != 1 {
			t.Fatalf("missing batch job: %s", w.Body.String())
		}
		return response.Jobs[0].ID
	}
	complete := func() {
		if e := st.Update(context.Background(), func(s *domain.State) error {
			for i := range s.Jobs {
				if s.Jobs[i].UserID == u {
					s.Jobs[i].State = "completed"
				}
			}
			return nil
		}); e != nil {
			t.Fatal(e)
		}
	}
	first := submit("")
	complete()
	second := submit("")
	if first == second {
		t.Fatal("new explicit action replayed an old batch")
	}
	complete()
	fixed := submit("retry-key")
	if got := submit("retry-key"); got != fixed {
		t.Fatal("same supplied idempotency key created another batch")
	}
}
func TestBulkEstimateUsesSourceMetadataAndCachesTheResult(t *testing.T) {
	h, _, u, r, _ := batchFixture(t)
	p := filepath.Join(t.TempDir(), "yt-dlp")
	if e := os.WriteFile(p, []byte("#!/bin/sh\nprintf '%s' '{\"filesize\":12000,\"duration\":60}'\n"), 0700); e != nil {
		t.Fatal(e)
	}
	h.Service.Downloader = &downloader.Downloader{Binary: func() string { return p }}
	path := "/api/recipes/" + r.ID + "/redownload/estimate"
	read := func() batchEstimate {
		w := batchPost(t, h, u, path, "")
		var result batchEstimate
		if e := json.Unmarshal(w.Body.Bytes(), &result); e != nil {
			t.Fatal(e)
		}
		return result
	}
	result := read()
	if result.Count != 1 || result.CurrentBytes != 1000 || result.EstimatedBytes != 12000 || result.OutputBytes != 1837500 || result.UnknownCount != 0 {
		t.Fatalf("estimate was a placeholder: %+v", result)
	}
	if e := os.Remove(p); e != nil {
		t.Fatal(e)
	}
	cached := read()
	if cached.EstimatedBytes != result.EstimatedBytes {
		t.Fatalf("cached metadata was not reused: %+v", cached)
	}
}

func TestRecipeWithLibraryHistoryCannotBeArchived(t *testing.T) {
	h, st, user, recipe, _ := batchFixture(t)
	req := httptest.NewRequest("DELETE", "/api/recipes/"+recipe.ID, bytes.NewBufferString(`{}`))
	req.Header.Set("X-Gather-Request", "1")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Gather-User", user)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code < 400 {
		t.Fatalf("deleting recipe orphaned its output history: %d %s", w.Code, w.Body.String())
	}
	state, err := st.Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := state.RecipeFor(recipe.ID, user); !ok {
		t.Fatal("recipe needed by redownload is no longer available")
	}
	result, err := h.Service.Submit(context.Background(), user, jobs.SubmitRequest{URLs: []string{state.Files[0].SourceURL}, RecipeID: recipe.ID, Mode: "archive", Redownload: true}, "")
	if err != nil || len(result.Jobs) != 1 {
		t.Fatalf("historical output cannot be redownloaded: %+v %v", result, err)
	}
}
