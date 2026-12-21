package httpapi

import (
	"bytes"
	"encoding/json"
	"github.com/tendstead/gather/internal/domain"
	"github.com/tendstead/gather/internal/jobs"
	"github.com/tendstead/gather/internal/library"
	"github.com/tendstead/gather/internal/testutil"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func TestWritesRequireSameOriginAndRequestHeader(t *testing.T) {
	h := New(nil, nil)
	for _, headers := range []map[string]string{{}, {"X-Gather-Request": "1", "Content-Type": "application/json", "Origin": "https://evil.example"}} {
		r := httptest.NewRequest("POST", "http://gather.test/api/users", bytes.NewBufferString(`{"name":"a"}`))
		for k, v := range headers {
			r.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 403 {
			t.Fatalf("cross-origin mutation accepted: %d %s", w.Code, w.Body.String())
		}
	}
}
func TestProfileCreationAndOwnership(t *testing.T) {
	st := testutil.OpenStore(t)
	svc := jobs.New(st, library.New(map[string]string{"media": t.TempDir()}, t.TempDir()), nil, nil)
	h := New(svc, nil)
	request := func(method, path, user, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, bytes.NewBufferString(body))
		r.Header.Set("X-Gather-Request", "1")
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Gather-User", user)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	w := request("POST", "/api/users", "", `{"name":"New User"}`)
	if w.Code != 201 {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	var u domain.User
	if err := json.Unmarshal(w.Body.Bytes(), &u); err != nil {
		t.Fatal(err)
	}
	if u.DefaultRecipeID == "" {
		t.Fatal("no default recipe")
	}
	w = request("GET", "/api/state", u.ID, "")
	var data struct {
		Recipes []domain.Recipe `json:"recipes"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &data); err != nil {
		t.Fatal(err)
	}
	if len(data.Recipes) != 2 {
		t.Fatalf("starter recipes: %s", w.Body.String())
	}
	w = request("PUT", "/api/users/"+u.ID, "another-profile", `{"name":"Changed"}`)
	if w.Code == http.StatusOK {
		t.Fatal("other profile edited user")
	}
	w = request("GET", "/api/state", "", "")
	if err := json.Unmarshal(w.Body.Bytes(), &data); err != nil {
		t.Fatal(err)
	}
	if len(data.Recipes) != 0 {
		t.Fatal("unselected profile leaks recipes")
	}
}

func TestStaticAssetsRetainUnderscoresAndMissingAssetsAreNotHTML(t *testing.T) {
	h := New(&jobs.Service{}, fstest.MapFS{"index.html": {Data: []byte("<html>Gather</html>")}, "_app/immutable/assets/_page.css": {Data: []byte("body{color:purple}")}})
	for _, tc := range []struct {
		path     string
		status   int
		contains string
	}{{"/_app/immutable/assets/_page.css", 200, "color:purple"}, {"/_app/immutable/missing.js", 404, "404"}, {"/library", 200, "<html>Gather"}} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", tc.path, nil))
		if w.Code != tc.status || !strings.Contains(w.Body.String(), tc.contains) {
			t.Fatalf("%s: %d %s", tc.path, w.Code, w.Body.String())
		}
	}
}

func TestSubscriptionCategoryExpansionRequiresReview(t *testing.T) {
	old := domain.Subscription{ID: "sub", URL: "https://www.youtube.com/@channel", Content: "videos", Mode: "automatic", Initial: "future", Baseline: true, Seen: map[string]bool{"known": true}, Revision: 7}
	edit := old
	edit.Content = "both"
	got := reviseSubscription(old, edit)
	if got.Baseline || !got.ReviewExisting || got.NextCheck != nil || got.Revision != 8 || !got.Seen["known"] {
		t.Fatalf("category change could backfill automatically or lose history: %+v", got)
	}
	edit = old
	edit.URL = "https://www.youtube.com/@other"
	got = reviseSubscription(old, edit)
	if got.Baseline || got.ReviewExisting || len(got.Seen) != 0 {
		t.Fatalf("new source inherited stale baseline: %+v", got)
	}
}
