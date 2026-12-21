package httpapi

import (
	"errors"
	"github.com/tendstead/gather/internal/domain"
	"net/http"
)

func (a *API) notifications(w http.ResponseWriter, r *http.Request, p []string, user string) {
	if len(p) != 3 {
		http.NotFound(w, r)
		return
	}
	if p[2] == "read" && r.Method == "POST" {
		var q struct {
			IDs []string `json:"ids"`
			All bool     `json:"all"`
		}
		if e := decode(w, r, &q); e != nil {
			fail(w, 400, e)
			return
		}
		ids := map[string]bool{}
		for _, id := range q.IDs {
			ids[id] = true
		}
		e := a.Service.Store.Update(r.Context(), func(st *domain.State) error {
			for i := range st.Notifications {
				n := &st.Notifications[i]
				if n.UserID == user && (q.All || ids[n.ID]) {
					n.Read = true
				}
			}
			return nil
		})
		if e != nil {
			fail(w, 500, e)
		} else {
			JSON(w, 200, map[string]bool{"ok": true})
		}
		return
	}
	if p[2] == "preferences" && r.Method == "PUT" {
		var q struct {
			Levels []string `json:"levels"`
		}
		if e := decode(w, r, &q); e != nil {
			fail(w, 400, e)
			return
		}
		levels := []string{}
		seen := map[string]bool{}
		for _, v := range q.Levels {
			if v != "debug" && v != "info" && v != "warn" && v != "error" {
				fail(w, 400, errors.New("unknown notification level"))
				return
			}
			if !seen[v] {
				levels = append(levels, v)
				seen[v] = true
			}
		}
		e := a.Service.Store.Update(r.Context(), func(st *domain.State) error {
			for i := range st.Users {
				if st.Users[i].ID == user {
					st.Users[i].Levels = levels
				}
			}
			return nil
		})
		if e != nil {
			fail(w, 500, e)
		} else {
			JSON(w, 200, map[string]any{"levels": levels})
		}
		return
	}
	http.NotFound(w, r)
}
func (a *API) toolRoutes(w http.ResponseWriter, r *http.Request, p []string) {
	if len(p) != 3 || r.Method != "POST" {
		http.NotFound(w, r)
		return
	}
	if a.Service.Tools == nil {
		fail(w, 503, errors.New("managed tools are unavailable"))
		return
	}
	if p[2] == "update" {
		var q struct {
			Channel string `json:"channel"`
		}
		if e := decode(w, r, &q); e != nil {
			fail(w, 400, e)
			return
		}
		if q.Channel == "" {
			q.Channel = a.Service.Tools.Status().Channel
		}
		if q.Channel != "nightly" && q.Channel != "stable" {
			fail(w, 400, errors.New("channel must be nightly or stable"))
			return
		}
		a.Service.UpdateTools(r.Context(), q.Channel)
		JSON(w, 202, map[string]string{"state": "queued"})
		return
	}
	if p[2] == "rollback" {
		if e := a.Service.Tools.Rollback(); e != nil {
			fail(w, 400, e)
		} else {
			JSON(w, 200, a.Service.Tools.Status())
		}
		return
	}
	http.NotFound(w, r)
}
