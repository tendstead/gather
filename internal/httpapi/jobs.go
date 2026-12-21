package httpapi

import (
	"errors"
	"github.com/tendstead/gather/internal/domain"
	"github.com/tendstead/gather/internal/jobs"
	"net/http"
	"time"
)

func (a *API) jobRoutes(w http.ResponseWriter, r *http.Request, p []string, user string, st domain.State) {
	if len(p) == 2 && r.Method == "POST" {
		var q jobs.SubmitRequest
		if e := decode(w, r, &q); e != nil {
			fail(w, 400, e)
			return
		}
		out, e := a.Service.Submit(r.Context(), user, q, r.Header.Get("Idempotency-Key"))
		if e != nil {
			if errors.Is(e, jobs.ErrConflict) {
				JSON(w, 409, map[string]any{"error": e.Error(), "jobs": out.Jobs, "conflicts": out.Conflicts})
			} else {
				fail(w, 400, e)
			}
		} else {
			JSON(w, 202, out)
		}
		return
	}
	if len(p) != 4 {
		http.NotFound(w, r)
		return
	}
	if r.Method == "POST" {
		var e error
		switch p[3] {
		case "cancel":
			e = a.Service.Cancel(r.Context(), user, p[2])
		case "retry":
			e = a.Service.Retry(r.Context(), user, p[2])
		default:
			http.NotFound(w, r)
			return
		}
		if e != nil {
			fail(w, 400, e)
		} else {
			JSON(w, 200, map[string]bool{"ok": true})
		}
		return
	}
	if p[3] == "file" && (r.Method == "GET" || r.Method == "HEAD") {
		deadline := time.NewTimer(25 * time.Second)
		defer deadline.Stop()
		tick := time.NewTicker(500 * time.Millisecond)
		defer tick.Stop()
		for {
			found := false
			for _, j := range st.Jobs {
				if j.ID != p[2] || j.UserID != user {
					continue
				}
				found = true
				if j.State == "completed" {
					for _, f := range st.Files {
						if f.ID == j.FileID {
							a.attachment(w, r, f)
							return
						}
					}
					fail(w, 410, errors.New("prepared file no longer exists; explicitly retry the job"))
					return
				}
				if j.State == "failed" || j.State == "cancelled" || j.State == "skipped" {
					fail(w, 409, errors.New("download is "+j.State+"; inspect the job and explicitly retry"))
					return
				}
			}
			if !found {
				http.NotFound(w, r)
				return
			}
			select {
			case <-r.Context().Done():
				return
			case <-deadline.C:
				fail(w, 425, errors.New("download is still preparing; return to Jobs and use Download when ready"))
				return
			case <-tick.C:
				var e error
				st, e = a.Service.Store.Read(r.Context())
				if e != nil {
					fail(w, 503, errors.New("database unavailable"))
					return
				}
			}
		}
	}
	http.NotFound(w, r)
}
