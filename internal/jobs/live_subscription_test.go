package jobs

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/tendstead/gather/internal/domain"
	"github.com/tendstead/gather/internal/downloader"
)

// Opt-in only: actual source metadata through the production proxy/poll path.
// Media workers are deliberately never started, even when testing automatic mode.
func TestLiveYoutubeSubscriptionMetadataOnly(t *testing.T) {
	liveSubscription(t, "GATHER_LIVE_CHANNEL_URL", "GATHER_LIVE_RECENT_ID", false)
}
func TestLiveARDSubscriptionMetadataOnly(t *testing.T) {
	liveSubscription(t, "GATHER_LIVE_ARD_URL", "GATHER_LIVE_ARD_RECENT_URL", true)
}
func liveSubscription(t *testing.T, sourceEnv, recentEnv string, ard bool) {
	if os.Getenv("GATHER_LIVE_SUBSCRIPTIONS") != "1" {
		t.Skip("explicit metadata-only network opt-in required")
	}
	source, recent := os.Getenv(sourceEnv), os.Getenv(recentEnv)
	if source == "" || recent == "" {
		t.Skipf("%s and %s required for this source", sourceEnv, recentEnv)
	}
	if os.Getenv("TEST_DATABASE_URL") == "" {
		t.Fatal("TEST_DATABASE_URL is required for an opted-in live run")
	}
	tool, err := exec.LookPath("yt-dlp")
	if err != nil {
		t.Fatal(err)
	}
	proxy, err := downloader.StartProxy()
	if err != nil {
		t.Fatal(err)
	}
	defer proxy.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	dl := &downloader.Downloader{Binary: func() string { return tool }, ProxyURL: proxy.URL}
	version, err := downloader.Run(ctx, tool, []string{"--version"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	report := map[string]any{"tool_version": strings.TrimSpace(string(version)), "media_workers_started": false}
	cases := []struct{ name, content, initial, mode string }{
		{"all-review", "videos", "all", "review"},
		{"future-review", "videos", "future", "review"},
		{"future-automatic", "videos", "future", "automatic"},
		{"known-missing", "videos", "future", "automatic"},
		{"videos-and-shorts", "both", "all", "review"},
		{"since-unknown-dates", "videos", "since", "automatic"},
		{"select-existing", "videos", "select", "automatic"},
	}
	for _, tc := range cases {
		if ard && tc.content == "both" {
			continue
		}
		t.Run(tc.name, func(t *testing.T) {
			svc, user, recipe := testService(t)
			svc.Downloader = dl
			sub := domain.Subscription{ID: domain.ID(), UserID: user, RecipeID: recipe.ID, URL: source, Content: tc.content, Initial: tc.initial, Mode: tc.mode, Interval: "daily", Since: "2099-01-01", CreatedAt: time.Now().UTC(), Revision: 1}
			if err := svc.Store.Update(ctx, func(st *domain.State) error { st.Subscriptions = append(st.Subscriptions, sub); return nil }); err != nil {
				t.Fatal(err)
			}
			state := func() domain.State {
				t.Helper()
				st, e := svc.Store.Read(ctx)
				if e != nil {
					t.Fatal(e)
				}
				return st
			}
			current := func() domain.Subscription {
				t.Helper()
				for _, s := range state().Subscriptions {
					if s.ID == sub.ID {
						return s
					}
				}
				t.Fatal("subscription disappeared")
				return sub
			}
			poll := func() {
				t.Helper()
				svc.poll(ctx, current())
				s := current()
				if s.Error != "" || !s.Baseline {
					t.Fatalf("real poll failed: %+v", s)
				}
			}
			poll()
			first := state()
			initialInbox := len(first.Inbox)
			initialJobs := len(first.Jobs)
			if len(current().Seen) == 0 {
				t.Fatal("channel inventory is empty")
			}
			canonical := "youtube:" + recent
			if ard {
				canonical = downloader.SourceIdentity(recent)
				full, e := dl.Metadata(ctx, recent)
				if e != nil || canonical == "" || full.ID != canonical {
					t.Fatalf("episode identity: %+v %v (want %s)", full, e, canonical)
				}
			}
			if !current().Seen[canonical] {
				t.Fatalf("recent item %q missing or incorrectly normalized", canonical)
			}
			if tc.initial == "future" {
				if initialInbox != 0 || initialJobs != 0 {
					t.Fatal("future-only initial inventory caused backfill")
				}
				if err := svc.Store.Update(ctx, func(st *domain.State) error {
					for i := range st.Subscriptions {
						if st.Subscriptions[i].ID == sub.ID {
							delete(st.Subscriptions[i].Seen, canonical)
						}
					}
					if tc.name == "known-missing" {
						st.Files = append(st.Files, domain.File{ID: domain.ID(), RecipeID: recipe.ID, SourceID: canonical, SourceURL: func() string {
							if ard {
								return recent
							}
							return "https://www.youtube.com/watch?v=" + recent
						}(), Filename: "kept-name.mp4", Path: "/not-mounted/kept-name.mp4", Status: "missing"})
					}
					return nil
				}); err != nil {
					t.Fatal(err)
				}
				// Simulate an older baseline lacking one now-available ID; next extraction
				// is still LIVE. A fresh service instance must use only persisted state.
				svc = New(svc.Store, svc.Library, dl, nil)
				poll()
				after := state()
				if len(after.Inbox) != 1 || after.Inbox[0].SourceID != canonical {
					t.Fatalf("new item handling: %+v", after.Inbox)
				}
				switch tc.name {
				case "future-automatic":
					if len(after.Jobs) != 1 || after.Jobs[0].State != "queued" {
						t.Fatalf("new upload not queued: %+v", after.Jobs)
					}
				case "known-missing":
					if len(after.Jobs) != 0 || after.Inbox[0].Status != "skipped" || after.Files[0].Filename != "kept-name.mp4" {
						t.Fatal("missing history was silently redownloaded or renamed")
					}
				default:
					if len(after.Jobs) != 0 || after.Inbox[0].Status != "pending" {
						t.Fatal("review mode queued automatically")
					}
				}
			} else if initialJobs != 0 {
				t.Fatal("review/select/undated items bypassed review")
			}
			before := state()
			poll()
			after := state()
			if len(after.Inbox) != len(before.Inbox) || len(after.Jobs) != len(before.Jobs) || len(after.Notifications) != len(before.Notifications) {
				t.Fatal("unchanged recheck duplicated inbox/jobs/notifications")
			}
			kinds := map[string]int{}
			for _, item := range after.Inbox {
				kinds[item.Kind]++
			}
			if tc.content == "both" && (kinds["videos"] == 0 || kinds["shorts"] == 0) {
				t.Fatalf("both content filters not represented: %+v", kinds)
			}
			if tc.name != "known-missing" && len(after.Files) != 0 {
				t.Fatal("metadata-only test created a media file record")
			}
			summary := map[string]any{"seen": len(current().Seen), "initial_inbox": initialInbox, "inbox": len(after.Inbox), "queued_jobs": len(after.Jobs), "kinds": kinds}
			report[tc.name] = summary
			t.Logf("%s: %+v", tc.name, summary)
		})
	}
	if path := os.Getenv("GATHER_LIVE_REPORT"); path != "" {
		b, e := json.MarshalIndent(report, "", "  ")
		if e != nil {
			t.Fatal(e)
		}
		if e = os.WriteFile(path, b, 0600); e != nil {
			t.Fatal(e)
		}
	}
}
