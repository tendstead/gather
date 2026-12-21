package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"github.com/tendstead/gather/internal/domain"
	"github.com/tendstead/gather/internal/jobs"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

type API struct {
	estimateMu sync.Mutex
	estimates  map[string]cachedEstimate
	Service    *jobs.Service
	static     fs.FS
	images     chan struct{}
	csp        string
}

func New(s *jobs.Service, static fs.FS) *API {
	csp := "default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; script-src 'self'"
	if static != nil {
		if b, e := fs.ReadFile(static, "index.html"); e == nil {
			re := regexp.MustCompile(`(?s)<script[^>]*>(.*?)</script>`)
			for _, m := range re.FindAllSubmatch(b, -1) {
				if len(m[1]) > 0 {
					hash := sha256.Sum256(m[1])
					csp += " 'sha256-" + base64.StdEncoding.EncodeToString(hash[:]) + "'"
				}
			}
		}
	}
	csp += "; connect-src 'self'; object-src 'none'; base-uri 'self'; frame-ancestors 'none'"
	return &API{Service: s, static: static, images: make(chan struct{}, 2), csp: csp}
}
func JSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func fail(w http.ResponseWriter, status int, e error) {
	JSON(w, status, map[string]string{"error": e.Error()})
}
func decode(w http.ResponseWriter, r *http.Request, v any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 2<<20)
	d := json.NewDecoder(r.Body)
	if e := d.Decode(v); e != nil {
		return errors.New("invalid JSON request")
	}
	var extra any
	if d.Decode(&extra) != io.EOF {
		return errors.New("request must contain one JSON value")
	}
	return nil
}
func (a *API) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "same-origin")
	w.Header().Set("Content-Security-Policy", a.csp)
	if r.Method != "GET" && r.Method != "HEAD" {
		ct, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if r.Header.Get("X-Gather-Request") != "1" || ct != "application/json" {
			fail(w, 403, errors.New("JSON mutations require X-Gather-Request: 1"))
			return
		}
		if r.Header.Get("Sec-Fetch-Site") == "cross-site" {
			fail(w, 403, errors.New("cross-origin writes are blocked"))
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" {
			u, e := url.Parse(origin)
			if e != nil || u.Host != r.Host || (u.Scheme != "http" && u.Scheme != "https") {
				fail(w, 403, errors.New("cross-origin writes are blocked"))
				return
			}
		}
	}
	if r.URL.Path == "/api/health" {
		JSON(w, 200, map[string]string{"status": "ok"})
		return
	}
	if a.Service == nil {
		fail(w, 503, errors.New("service unavailable"))
		return
	}
	if r.URL.Path == "/api/ready" {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if e := a.Service.Store.Ping(ctx); e != nil {
			fail(w, 503, errors.New("database unavailable"))
		} else {
			JSON(w, 200, map[string]string{"status": "ready"})
		}
		return
	}
	if r.URL.Path == "/share" {
		values := url.Values{}
		for _, k := range []string{"url", "text", "title"} {
			if v := r.URL.Query().Get(k); v != "" {
				values.Set(k, v)
			}
		}
		http.Redirect(w, r, "/?"+values.Encode(), http.StatusSeeOther)
		return
	}
	if !strings.HasPrefix(r.URL.Path, "/api/") {
		a.serveStatic(w, r)
		return
	}
	if r.URL.Path == "/api/thumbnails" && r.Method == "GET" {
		a.thumbnail(w, r)
		return
	}
	if r.URL.Path == "/api/users" && r.Method == "POST" {
		a.createUser(w, r)
		return
	}
	st, e := a.Service.Store.Read(r.Context())
	if e != nil {
		fail(w, 503, errors.New("database unavailable"))
		return
	}
	user := r.Header.Get("X-Gather-User")
	if user == "" && (strings.HasSuffix(r.URL.Path, "/download") || strings.HasSuffix(r.URL.Path, "/file")) {
		user = r.URL.Query().Get("user")
	}
	selected := false
	for _, u := range st.Users {
		if u.ID == user {
			selected = true
		}
	}
	if r.URL.Path == "/api/state" && r.Method == "GET" {
		a.snapshot(w, st, user, selected)
		return
	}
	if !selected {
		fail(w, 400, errors.New("select a valid user profile"))
		return
	}
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	if len(parts) < 2 {
		http.NotFound(w, r)
		return
	}
	switch parts[1] {
	case "users":
		a.users(w, r, parts, user)
	case "recipes":
		a.recipes(w, r, parts, user, st)
	case "preview":
		a.preview(w, r, user)
	case "discoveries":
		if len(parts) == 3 && r.Method == "GET" {
			for _, d := range st.Discoveries {
				if d.ID == parts[2] && d.UserID == user {
					JSON(w, 200, d)
					return
				}
			}
		}
		http.NotFound(w, r)
	case "jobs":
		a.jobRoutes(w, r, parts, user, st)
	case "subscriptions":
		a.subscriptions(w, r, parts, user, st)
	case "inbox":
		a.inbox(w, r, parts, user)
	case "library":
		if len(parts) == 3 && parts[2] == "scan" && r.Method == "POST" {
			a.queueScan(w, r)
			return
		}
		http.NotFound(w, r)
	case "files":
		a.files(w, r, parts, user, st)
	case "notifications":
		a.notifications(w, r, parts, user)
	case "tools":
		a.toolRoutes(w, r, parts)
	case "events":
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = io.WriteString(w, "event: change\ndata: {}\n\n")
	default:
		http.NotFound(w, r)
	}
}
func (a *API) snapshot(w http.ResponseWriter, st domain.State, user string, selected bool) {
	recipes := []domain.Recipe{}
	subs := []domain.Subscription{}
	inbox := []domain.InboxItem{}
	js := []domain.Job{}
	ns := []domain.Notification{}
	levels := []string{"info", "warn", "error"}
	files := []domain.File{}
	if selected {
		for _, u := range st.Users {
			if u.ID == user && u.Levels != nil {
				levels = u.Levels
			}
		}
		for _, v := range st.Recipes {
			if v.UserID == user && !st.ArchivedRecipes[v.ID] {
				recipes = append(recipes, v)
			}
		}
		for _, v := range st.Subscriptions {
			if v.UserID == user {
				subs = append(subs, v)
			}
		}
		for _, v := range st.Inbox {
			if v.UserID == user {
				inbox = append(inbox, v)
			}
		}
		for _, v := range st.Jobs {
			if v.UserID == user {
				js = append(js, v)
			}
		}
		for _, v := range st.Notifications {
			if v.UserID == user {
				ns = append(ns, v)
			}
		}
	}
	for _, f := range st.Files {
		if !f.Temporary {
			files = append(files, f)
			continue
		}
		for _, j := range js {
			if j.FileID == f.ID {
				files = append(files, f)
				break
			}
		}
	}
	status := st.Tools
	if a.Service.Tools != nil {
		status = a.Service.Tools.Status()
	}
	roots := a.Service.Library.RootsStatus()
	sort.Slice(roots, func(i, j int) bool { return roots[i].ID < roots[j].ID })
	JSON(w, 200, map[string]any{"users": st.Users, "recipes": recipes, "subscriptions": subs, "inbox": inbox, "jobs": js, "files": files, "notifications": ns, "roots": roots, "tools": status, "notification_levels": levels})
}
func (a *API) serveStatic(w http.ResponseWriter, r *http.Request) {
	if r.Method != "GET" && r.Method != "HEAD" {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if a.static == nil {
		http.NotFound(w, r)
		return
	}
	name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
	if name == "" {
		name = "index.html"
	}
	b, e := fs.ReadFile(a.static, name)
	if e != nil {
		if strings.HasPrefix(name, "_app/") || path.Ext(name) != "" {
			http.NotFound(w, r)
			return
		}
		b, e = fs.ReadFile(a.static, "index.html")
		name = "index.html"
	}
	if e != nil {
		http.NotFound(w, r)
		return
	}
	if typ := mime.TypeByExtension(path.Ext(name)); typ != "" {
		w.Header().Set("Content-Type", typ)
	}
	if strings.HasPrefix(name, "_app/immutable/") {
		w.Header().Set("Cache-Control", "public,max-age=31536000,immutable")
	}
	if r.Method != "HEAD" {
		_, _ = w.Write(b)
	}
}
