package jobs

import (
	"context"
	"github.com/tendstead/gather/internal/domain"
	"github.com/tendstead/gather/internal/downloader"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestPollDiscardsResultsAfterSubscriptionChanges(t *testing.T) {
	for _, change := range []string{"paused", "source", "content"} {
		t.Run(change, func(t *testing.T) {
			svc, u, r := testService(t)
			dir := t.TempDir()
			gate := filepath.Join(dir, "release")
			started := filepath.Join(dir, "started")
			if e := syscall.Mkfifo(gate, 0600); e != nil {
				t.Fatal(e)
			}
			script := filepath.Join(dir, "yt-dlp")
			body := "#!/bin/sh\nprintf started > '" + started + "'\nread -r signal < '" + gate + "'\nprintf '%s' '{\"_type\":\"playlist\",\"entries\":[{\"id\":\"old\",\"url\":\"https://93.184.216.34/old\",\"title\":\"Old channel video\"}]}'\n"
			if e := os.WriteFile(script, []byte(body), 0700); e != nil {
				t.Fatal(e)
			}
			svc.Downloader = &downloader.Downloader{Binary: func() string { return script }}
			sub := domain.Subscription{ID: domain.ID(), UserID: u, RecipeID: r.ID, URL: "https://www.youtube.com/@old", Content: "videos", Initial: "future", Mode: "automatic", Baseline: true, Checking: true, Interval: "daily", CreatedAt: time.Now()}
			if e := svc.Store.Update(context.Background(), func(s *domain.State) error { s.Subscriptions = append(s.Subscriptions, sub); return nil }); e != nil {
				t.Fatal(e)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			done := make(chan struct{})
			go func() { defer close(done); svc.poll(ctx, sub) }()
			for {
				if _, e := os.Stat(started); e == nil {
					break
				}
				select {
				case <-ctx.Done():
					t.Fatal("poll never started")
				case <-time.After(time.Millisecond):
				}
			}
			if e := svc.Store.Update(ctx, func(s *domain.State) error {
				for i := range s.Subscriptions {
					v := &s.Subscriptions[i]
					if v.ID == sub.ID {
						switch change {
						case "paused":
							v.Paused = true
						case "source":
							v.URL = "https://www.youtube.com/@new"
							v.Baseline = false
						case "content":
							v.Content = "both"
						}
					}
				}
				return nil
			}); e != nil {
				t.Fatal(e)
			}
			f, e := os.OpenFile(gate, os.O_WRONLY, 0)
			if e != nil {
				t.Fatal(e)
			}
			if _, e = f.WriteString("continue\n"); e != nil {
				t.Fatal(e)
			}
			if e = f.Close(); e != nil {
				t.Fatal(e)
			}
			select {
			case <-done:
			case <-ctx.Done():
				t.Fatal("poll did not finish")
			}
			state, e := svc.Store.Read(context.Background())
			if e != nil {
				t.Fatal(e)
			}
			for _, item := range state.Inbox {
				if item.SubscriptionID == sub.ID {
					t.Fatalf("stale %s results reached inbox: %+v", change, item)
				}
			}
			for _, job := range state.Jobs {
				if job.UserID == u {
					t.Fatalf("stale %s poll queued a download", change)
				}
			}
		})
	}
}

func TestNewlyEnabledCategoryIsReviewedBeforeAutomaticDownloads(t *testing.T) {
	svc, u, r := testService(t)
	p := filepath.Join(t.TempDir(), "yt-dlp")
	if e := os.WriteFile(p, []byte("#!/bin/sh\nprintf '%s' '{\"_type\":\"playlist\",\"entries\":[{\"id\":\"short1\",\"url\":\"https://93.184.216.34/short1\",\"title\":\"Historical Short\"}]}'\n"), 0700); e != nil {
		t.Fatal(e)
	}
	svc.Downloader = &downloader.Downloader{Binary: func() string { return p }}
	sub := domain.Subscription{ID: domain.ID(), UserID: u, RecipeID: r.ID, URL: "https://www.youtube.com/@channel", Content: "shorts", Initial: "future", Mode: "automatic", ReviewExisting: true, Interval: "daily", CreatedAt: time.Now()}
	if e := svc.Store.Update(context.Background(), func(s *domain.State) error { s.Subscriptions = append(s.Subscriptions, sub); return nil }); e != nil {
		t.Fatal(e)
	}
	svc.poll(context.Background(), sub)
	st, e := svc.Store.Read(context.Background())
	if e != nil {
		t.Fatal(e)
	}
	found := false
	for _, item := range st.Inbox {
		if item.SubscriptionID == sub.ID {
			found = true
			if item.Status != "pending" {
				t.Fatalf("old category item automatically downloaded: %+v", item)
			}
		}
	}
	if !found {
		t.Fatal("new category was silently omitted rather than offered for review")
	}
	for _, j := range st.Jobs {
		if j.UserID == u {
			t.Fatal("category expansion queued historical downloads")
		}
	}
}

func TestARDSeasonPollPreservesBaselineAndMissingHistory(t *testing.T) {
	svc, user, recipe := testService(t)
	ctx := context.Background()
	const source = "https://www.ardmediathek.de/serie/example/staffel-11/collection/11"
	const oldID = "Y3JpZDovL2V4YW1wbGUvb2xk"
	const newID = "Y3JpZDovL2V4YW1wbGUvbmV3"
	const missingID = "Y3JpZDovL2V4YW1wbGUvbWlzc2luZw"
	script := filepath.Join(t.TempDir(), "yt-dlp")
	writeListing := func(entries string) {
		t.Helper()
		// Fail discovery if Gather mutates the season URL into a channel tab.
		body := "#!/bin/sh\nfor arg do last=$arg; done\n[ \"$last\" = '" + source + "' ] || exit 2\nprintf '%s' '{\"_type\":\"playlist\",\"entries\":[" + entries + "]}'\n"
		if err := os.WriteFile(script, []byte(body), 0700); err != nil {
			t.Fatal(err)
		}
	}
	entry := func(id string) string {
		return `{"id":"` + id + `","ie_key":"ARDBetaMediathek","url":"https://www.ardmediathek.de/video/` + id + `","title":"Episode"}`
	}
	dl := &downloader.Downloader{Binary: func() string { return script }}
	svc.Downloader = dl
	sub := domain.Subscription{ID: domain.ID(), UserID: user, RecipeID: recipe.ID, URL: source, Content: "videos", Initial: "future", Mode: "review", Interval: "daily", CreatedAt: time.Now()}
	if err := svc.Store.Update(ctx, func(st *domain.State) error {
		st.Subscriptions = append(st.Subscriptions, sub)
		st.Files = append(st.Files, domain.File{ID: domain.ID(), RecipeID: recipe.ID, SourceID: "ardmediathek:" + missingID, Filename: "keep-this-name.mkv", Status: "missing"})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	poll := func() domain.State {
		t.Helper()
		svc = New(svc.Store, svc.Library, dl, nil) // A fresh service uses persisted baseline.
		st, err := svc.Store.Read(ctx)
		if err != nil {
			t.Fatal(err)
		}
		svc.poll(ctx, st.Subscriptions[0])
		st, err = svc.Store.Read(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if st.Subscriptions[0].Error != "" {
			t.Fatal(st.Subscriptions[0].Error)
		}
		return st
	}
	writeListing(entry(oldID))
	st := poll()
	if !st.Subscriptions[0].Baseline || len(st.Inbox) != 0 || len(st.Subscriptions[0].Seen) != 1 {
		t.Fatal("future baseline backfilled or omitted inventory")
	}
	writeListing(entry(oldID) + "," + entry(newID) + "," + entry(missingID))
	st = poll()
	if len(st.Inbox) != 2 || len(st.Jobs) != 0 {
		t.Fatalf("wrong new episode handling: %+v", st.Inbox)
	}
	for _, item := range st.Inbox {
		want := "pending"
		if item.SourceID == "ardmediathek:"+missingID {
			want = "skipped"
		}
		if item.Status != want || item.Kind != "videos" {
			t.Fatalf("wrong episode status: %+v", item)
		}
	}
	before := len(st.Notifications)
	st = poll()
	if len(st.Inbox) != 2 || len(st.Jobs) != 0 || len(st.Notifications) != before || st.Files[0].Filename != "keep-this-name.mkv" {
		t.Fatal("recheck duplicated work or changed missing history")
	}
}
