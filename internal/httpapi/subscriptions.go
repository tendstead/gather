package httpapi

import (
	"errors"
	"github.com/tendstead/gather/internal/domain"
	"github.com/tendstead/gather/internal/downloader"
	"net/http"
	"strings"
	"time"
)

func (a *API) subscriptions(w http.ResponseWriter, r *http.Request, p []string, user string, st domain.State) {
	if len(p) == 4 && p[3] == "check" && r.Method == "POST" {
		e := a.Service.Store.Update(r.Context(), func(st *domain.State) error {
			for i := range st.Subscriptions {
				v := &st.Subscriptions[i]
				if v.ID == p[2] && v.UserID == user {
					if v.Paused {
						return errors.New("resume the subscription before checking")
					}
					now := time.Now().UTC()
					v.NextCheck = &now
					return nil
				}
			}
			return errors.New("subscription not found")
		})
		if e != nil {
			fail(w, 400, e)
		} else {
			JSON(w, 202, map[string]string{"state": "queued"})
		}
		return
	}
	if len(p) == 3 && r.Method == "DELETE" {
		e := a.Service.Store.Update(r.Context(), func(st *domain.State) error {
			for i, v := range st.Subscriptions {
				if v.ID == p[2] && v.UserID == user {
					st.Subscriptions = append(st.Subscriptions[:i], st.Subscriptions[i+1:]...)
					return nil
				}
			}
			return errors.New("subscription not found")
		})
		if e != nil {
			fail(w, 400, e)
		} else {
			JSON(w, 200, map[string]bool{"ok": true})
		}
		return
	}
	if (len(p) != 2 || r.Method != "POST") && (len(p) != 3 || r.Method != "PUT") {
		http.NotFound(w, r)
		return
	}
	var q domain.Subscription
	if e := decode(w, r, &q); e != nil {
		fail(w, 400, e)
		return
	}
	if strings.TrimSpace(q.Name) == "" || len(q.Name) > 200 {
		fail(w, 400, errors.New("subscription name is required (maximum 200 characters)"))
		return
	}
	_, e := downloader.ValidateURL(r.Context(), q.URL)
	if e != nil {
		fail(w, 400, e)
		return
	}
	if _, e := downloader.SubscriptionTargets(q.URL, q.Content); e != nil {
		fail(w, 400, e)
		return
	}
	if q.Content != "videos" && q.Content != "shorts" && q.Content != "both" || q.Interval != "daily" && q.Interval != "weekly" && q.Interval != "monthly" || q.Mode != "review" && q.Mode != "automatic" {
		fail(w, 400, errors.New("invalid content, interval or mode"))
		return
	}
	if q.Initial == "" {
		q.Initial = "future"
	}
	if q.Initial != "future" && q.Initial != "all" && q.Initial != "since" && q.Initial != "select" {
		fail(w, 400, errors.New("invalid initial mode"))
		return
	}
	if q.Initial == "since" {
		if _, e := time.Parse("2006-01-02", q.Since); e != nil {
			fail(w, 400, errors.New("since date must be YYYY-MM-DD"))
			return
		}
	}
	for _, suffix := range []string{"/videos", "/shorts", "/streams"} {
		q.URL = strings.TrimSuffix(strings.TrimRight(q.URL, "/"), suffix)
	}
	q.UserID = user
	q.ID = domain.ID()
	q.CreatedAt = time.Now().UTC()
	q.Seen = map[string]bool{}
	q.Revision = 1
	if r.Method == "PUT" {
		q.ID = p[2]
	}
	e = a.Service.Store.Update(r.Context(), func(st *domain.State) error {
		if _, ok := st.RecipeFor(q.RecipeID, user); !ok {
			return errors.New("select an owned recipe")
		}
		if r.Method == "POST" {
			var n int
			for _, v := range st.Subscriptions {
				if v.UserID == user {
					n++
				}
			}
			if n >= 100 {
				return errors.New("subscription limit reached")
			}
			st.Subscriptions = append(st.Subscriptions, q)
			return nil
		}
		for i, old := range st.Subscriptions {
			if old.ID == q.ID && old.UserID == user {
				q = reviseSubscription(old, q)
				st.Subscriptions[i] = q
				return nil
			}
		}
		return errors.New("subscription not found")
	})
	if e != nil {
		fail(w, 400, e)
	} else {
		code := 200
		if r.Method == "POST" {
			code = 201
		}
		JSON(w, code, q)
	}
}
func (a *API) inbox(w http.ResponseWriter, r *http.Request, p []string, user string) {
	if len(p) != 4 || r.Method != "POST" {
		http.NotFound(w, r)
		return
	}
	var e error
	switch p[3] {
	case "download":
		e = a.Service.InboxDownload(r.Context(), user, p[2])
	case "dismiss":
		e = a.Service.Store.Update(r.Context(), func(st *domain.State) error {
			for i := range st.Inbox {
				if st.Inbox[i].ID == p[2] && st.Inbox[i].UserID == user {
					st.Inbox[i].Status = "dismissed"
					return nil
				}
			}
			return errors.New("inbox item not found")
		})
	default:
		http.NotFound(w, r)
		return
	}
	if e != nil {
		fail(w, 400, e)
	} else {
		JSON(w, 200, map[string]bool{"ok": true})
	}
}

func reviseSubscription(old, q domain.Subscription) domain.Subscription {
	q.Revision = old.Revision + 1
	q.CreatedAt = old.CreatedAt
	q.Baseline = old.Baseline
	q.Seen = old.Seen
	q.LastCheck = old.LastCheck
	q.NextCheck = old.NextCheck
	q.Checking = false
	q.ReviewExisting = old.ReviewExisting
	if old.URL != q.URL {
		q.Baseline = false
		q.Seen = map[string]bool{}
		q.NextCheck = nil
		q.ReviewExisting = false
	}
	if old.Content != q.Content && old.URL == q.URL {
		// Newly enabled categories are reviewed even on an automatic subscription.
		q.Baseline = false
		q.ReviewExisting = true
		q.NextCheck = nil
	}
	if old.Paused && !q.Paused {
		q.NextCheck = nil
	}
	return q
}
