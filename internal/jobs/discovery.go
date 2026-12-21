package jobs

import (
	"context"
	"errors"
	"github.com/tendstead/gather/internal/domain"
	"github.com/tendstead/gather/internal/downloader"
	"time"
)

func (s *Service) Discover(ctx context.Context, user, url string) (domain.Discovery, error) {
	if _, e := downloader.ValidateURL(ctx, url); e != nil {
		return domain.Discovery{}, e
	}
	d := domain.Discovery{ID: domain.ID(), UserID: user, URL: url, State: "queued", Items: []domain.MediaItem{}}
	e := s.Store.Update(ctx, func(st *domain.State) error {
		for _, x := range st.Discoveries {
			if x.UserID == user && (x.State == "queued" || x.State == "running") {
				return errors.New("a discovery is already active for this profile")
			}
		}
		st.Discoveries = append(st.Discoveries, d)
		return nil
	})
	return d, e
}
func (s *Service) discoveryLoop(ctx context.Context) {
	tick := time.NewTicker(500 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		var chosen *domain.Discovery
		var sub *domain.Subscription
		_ = s.Store.Update(ctx, func(st *domain.State) error {
			for i := range st.Discoveries {
				if st.Discoveries[i].State == "queued" {
					st.Discoveries[i].State = "running"
					v := st.Discoveries[i]
					chosen = &v
					return nil
				}
			}
			now := time.Now()
			for i := range st.Subscriptions {
				v := &st.Subscriptions[i]
				if !v.Paused && !v.Checking && (v.NextCheck == nil || !v.NextCheck.After(now)) {
					v.Checking = true
					copy := *v
					sub = &copy
					return nil
				}
			}
			return nil
		})
		if chosen != nil {
			s.discoverOne(ctx, *chosen)
		} else if sub != nil {
			s.poll(ctx, *sub)
		}
	}
}
func (s *Service) discoverOne(parent context.Context, d domain.Discovery) {
	ctx, cancel := context.WithTimeout(parent, 5*time.Minute)
	defer cancel()
	items, list, e := s.Downloader.Discover(ctx, d.URL)
	_ = s.Store.Update(context.Background(), func(st *domain.State) error {
		for i := range st.Discoveries {
			v := &st.Discoveries[i]
			if v.ID == d.ID {
				if e != nil {
					v.State = "failed"
					v.Error = e.Error()
				} else {
					v.State = "completed"
					v.Items = items
					v.Playlist = list
					for n := range v.Items {
						for _, f := range st.Files {
							if f.SourceID == v.Items[n].ID || f.SourceURL == v.Items[n].URL {
								v.Items[n].Existing = true
							}
						}
					}
				}
				break
			}
		}
		return nil
	})
}
func (s *Service) poll(parent context.Context, sub domain.Subscription) {
	ctx, cancel := context.WithTimeout(parent, 5*time.Minute)
	defer cancel()
	targets, err := downloader.SubscriptionTargets(sub.URL, sub.Content)
	items := []domain.MediaItem{}
	seen := map[string]bool{}
	for _, target := range targets {
		var discovered []domain.MediaItem
		discovered, _, err = s.Downloader.Discover(ctx, target.URL)
		if err != nil {
			break
		}
		for _, item := range discovered {
			if seen[item.ID] {
				continue
			}
			seen[item.ID] = true
			if item.Kind != "live" {
				item.Kind = target.Kind
			}
			items = append(items, item)
		}
	}
	auto := []string{}
	now := time.Now().UTC()
	_ = s.Store.Update(context.Background(), func(st *domain.State) error {
		for i := range st.Subscriptions {
			v := &st.Subscriptions[i]
			if v.ID != sub.ID {
				continue
			}
			// An edit may have replaced the source or paused it while extraction ran.
			// Only the generation we actually checked may advance its baseline.
			if v.Revision != sub.Revision || v.URL != sub.URL || v.Content != sub.Content || v.RecipeID != sub.RecipeID || v.Mode != sub.Mode || v.Paused {
				if v.Revision == sub.Revision {
					v.Checking = false
				}
				return nil
			}
			v.Checking = false
			v.LastCheck = &now
			next := domain.NextCheck(v.CreatedAt, now, v.Interval)
			v.NextCheck = &next
			if err != nil {
				v.Error = err.Error()
				st.Notify(v.UserID, "error", "Subscription discovery failed: "+err.Error(), "subscription:"+v.ID+":"+now.Format("2006-01-02"), "", v.ID)
				return nil
			}
			v.Error = ""
			if v.Seen == nil {
				v.Seen = map[string]bool{}
			}
			for _, item := range items {
				if item.ID == "" || v.Seen[item.ID] {
					continue
				}
				v.Seen[item.ID] = true
				if item.Kind == "live" {
					continue
				}
				if v.Content != "both" && item.Kind != v.Content {
					if item.Kind != "unknown" {
						continue
					}
				}
				if !v.Baseline && v.Initial == "future" && !v.ReviewExisting {
					continue
				}
				if !v.Baseline && v.Initial == "since" && item.UploadDate != "" {
					date, e := time.Parse("20060102", item.UploadDate)
					since, e2 := time.Parse("2006-01-02", v.Since)
					if e == nil && e2 == nil && date.Before(since) {
						continue
					}
				}
				status := "pending"
				for _, f := range st.Files {
					// Imported shared media has no recipe owner. Its stable source
					// identity still satisfies the subscription without another job.
					if !f.Temporary && (f.RecipeID == "" || f.RecipeID == v.RecipeID) && (f.SourceID == item.ID || f.SourceURL == item.URL) {
						status = "skipped"
						st.Notify(v.UserID, "warn", "Subscription output already recorded; explicit replacement is required", "inbox:"+v.ID+":"+item.ID, "", v.ID)
					}
				}
				sourceID := item.ID
				item.ID = domain.ID()
				st.Inbox = append(st.Inbox, domain.InboxItem{MediaItem: item, SourceID: sourceID, SubscriptionID: v.ID, UserID: v.UserID, Status: status})
				if v.Mode == "automatic" && status == "pending" && item.Kind != "unknown" && (!v.ReviewExisting || v.Baseline) && (v.Initial != "select" || v.Baseline) && (v.Initial != "since" || item.UploadDate != "") {
					auto = append(auto, item.ID)
				}
			}
			v.Baseline = true
			v.ReviewExisting = false
			return nil
		}
		return nil
	})
	for _, id := range auto {
		_ = s.inboxDownload(parent, sub.UserID, id, &sub)
	}
}
func (s *Service) InboxDownload(ctx context.Context, user, id string) error {
	return s.inboxDownload(ctx, user, id, nil)
}
func (s *Service) inboxDownload(ctx context.Context, user, id string, automatic *domain.Subscription) error {
	st, e := s.Store.Read(ctx)
	if e != nil {
		return e
	}
	for _, item := range st.Inbox {
		if item.ID != id || item.UserID != user {
			continue
		}
		if item.Status == "queued" {
			return nil
		}
		var recipe string
		for _, v := range st.Subscriptions {
			if v.ID == item.SubscriptionID {
				recipe = v.RecipeID
			}
		}
		q := SubmitRequest{URLs: []string{item.URL}, RecipeID: recipe, Mode: "archive"}
		if automatic != nil {
			q.AutoSubscriptionID = automatic.ID
			q.AutoSubscriptionRevision = automatic.Revision
		}
		res, e := s.Submit(ctx, user, q, "inbox:"+item.SubscriptionID+":"+item.ID)
		_ = res
		_ = s.Store.Update(ctx, func(st *domain.State) error {
			for i := range st.Inbox {
				v := &st.Inbox[i]
				if v.ID == id && v.UserID == user && v.SubscriptionID == item.SubscriptionID {
					if errors.Is(e, ErrConflict) {
						v.Status = "skipped"
						st.Notify(user, "warn", "Subscription download conflicts with an existing output", "inbox-conflict:"+v.SubscriptionID+":"+v.ID, "", v.SubscriptionID)
					} else if e == nil {
						v.Status = "queued"
					}
				}
			}
			return nil
		})
		return e
	}
	return errors.New("inbox item not found")
}
func (s *Service) RequestScan() {
	_ = s.Store.Update(context.Background(), func(st *domain.State) error { st.ScanRequested = true; return nil })
}
func (s *Service) schedule(ctx context.Context) {
	st, e := s.Store.Read(ctx)
	if e != nil {
		return
	}
	if st.ScanRequested {
		if s.Scan(ctx) == nil {
			_ = s.Store.Update(ctx, func(st *domain.State) error { st.ScanRequested = false; return nil })
		}
	}
	for _, j := range st.Journals {
		if j.Phase == "complete" {
			_ = s.cleanupJournal(ctx, j)
		}
	}
}
