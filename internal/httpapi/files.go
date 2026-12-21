package httpapi

import (
	"context"
	"errors"
	"github.com/tendstead/gather/internal/domain"
	"github.com/tendstead/gather/internal/jobs"
	"github.com/tendstead/gather/internal/library"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func (a *API) queueScan(w http.ResponseWriter, r *http.Request) {
	a.Service.RequestScan()
	JSON(w, 202, map[string]string{"state": "queued"})
}
func (a *API) files(w http.ResponseWriter, r *http.Request, p []string, user string, st domain.State) {
	if len(p) < 4 {
		http.NotFound(w, r)
		return
	}
	var f domain.File
	found := false
	for _, v := range st.Files {
		if v.ID == p[2] {
			f = v
			found = true
			break
		}
	}
	if !found {
		http.NotFound(w, r)
		return
	}
	if f.Temporary {
		owned := false
		for _, j := range st.Jobs {
			if j.FileID == f.ID && j.UserID == user {
				owned = true
			}
		}
		if !owned {
			http.NotFound(w, r)
			return
		}
	}
	if p[3] == "download" && (r.Method == "GET" || r.Method == "HEAD") {
		a.attachment(w, r, f)
		return
	}
	if r.Method != "POST" {
		http.NotFound(w, r)
		return
	}
	switch p[3] {
	case "search":
		a.queueScan(w, r)
	case "redownload":
		if f.SourceURL == "" {
			fail(w, 400, errors.New("this imported file has no identified source; submit a source URL explicitly"))
			return
		}
		var q struct {
			RecipeID string `json:"recipe_id"`
		}
		if e := decode(w, r, &q); e != nil {
			fail(w, 400, e)
			return
		}
		if q.RecipeID == "" {
			q.RecipeID = f.RecipeID
		}
		res, e := a.Service.Submit(r.Context(), user, jobs.SubmitRequest{URLs: []string{f.SourceURL}, RecipeID: q.RecipeID, Mode: "archive", Redownload: true, ReplaceID: f.ID}, r.Header.Get("Idempotency-Key"))
		if e != nil {
			if errors.Is(e, jobs.ErrConflict) {
				JSON(w, 409, map[string]any{"error": e.Error(), "jobs": res.Jobs, "conflicts": res.Conflicts})
			} else {
				fail(w, 400, e)
			}
		} else {
			JSON(w, 202, res)
		}
	case "metadata":
		a.metadata(w, r, p, user, f)
	case "rename":
		a.rename(w, r, f)
	default:
		http.NotFound(w, r)
	}
}
func (a *API) attachment(w http.ResponseWriter, r *http.Request, f domain.File) {
	file, release, e := a.Service.OpenTransfer(f)
	if e != nil {
		fail(w, 410, e)
		return
	}
	defer release()
	defer func() { _ = file.Close() }()
	info, e := file.Stat()
	if e != nil {
		fail(w, 410, errors.New("media file is unavailable"))
		return
	}
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": f.Filename}))
	w.Header().Set("Cache-Control", "private, no-store")
	if typ := mime.TypeByExtension(filepath.Ext(f.Filename)); typ != "" {
		w.Header().Set("Content-Type", typ)
	} else {
		w.Header().Set("Content-Type", "application/octet-stream")
	}
	http.ServeContent(&transferWriter{ResponseWriter: w}, r, f.Filename, info.ModTime(), file)
}

type transferWriter struct{ http.ResponseWriter }

func (w *transferWriter) Write(b []byte) (int, error) {
	_ = http.NewResponseController(w.ResponseWriter).SetWriteDeadline(time.Now().Add(time.Minute))
	return w.ResponseWriter.Write(b)
}
func (w *transferWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }
func (a *API) metadata(w http.ResponseWriter, r *http.Request, p []string, user string, f domain.File) {
	if f.Temporary {
		fail(w, 400, errors.New("metadata editing requires permanent library media"))
		return
	}
	var q struct {
		Artist *string `json:"artist"`
		Title  *string `json:"title"`
	}
	if e := decode(w, r, &q); e != nil {
		fail(w, 400, e)
		return
	}
	artist, title := f.Artist, f.Title
	if q.Artist != nil {
		artist = *q.Artist
	}
	if q.Title != nil {
		title = *q.Title
	}
	if len(artist) > 500 || len(title) > 1000 || strings.ContainsRune(artist, 0) || strings.ContainsRune(title, 0) {
		fail(w, 400, errors.New("metadata fields are too long or contain invalid characters"))
		return
	}
	before := map[string]string{"artist": f.Artist, "title": f.Title}
	after := map[string]string{"artist": artist, "title": title}
	if len(p) == 5 && p[4] == "preview" {
		JSON(w, 200, map[string]any{"before": before, "after": after})
		return
	}
	if len(p) != 4 {
		http.NotFound(w, r)
		return
	}
	a.Service.Mutations.Lock()
	defer a.Service.Mutations.Unlock()
	st, e := a.Service.Store.Read(r.Context())
	if e != nil {
		fail(w, 503, e)
		return
	}
	f, e = currentFile(st, f.ID)
	if e != nil {
		fail(w, 404, e)
		return
	}
	if q.Artist == nil {
		artist = f.Artist
	}
	if q.Title == nil {
		title = f.Title
	}
	before = map[string]string{"artist": f.Artist, "title": f.Title}
	after = map[string]string{"artist": artist, "title": title}
	path, e := a.Service.Library.Path(f)
	if e == nil {
		e = library.Mutable(path, st, f.ID)
	}
	if e != nil {
		fail(w, 409, e)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Minute)
	defer cancel()
	if e = a.Service.Downloader.Tag(ctx, path, artist, title); e != nil {
		fail(w, 400, e)
		return
	}
	hash, e := library.Hash(path)
	if e != nil {
		fail(w, 500, e)
		return
	}
	info, _ := os.Stat(path)
	e = a.Service.Store.Update(r.Context(), func(st *domain.State) error {
		for i := range st.Files {
			if st.Files[i].ID == f.ID {
				st.Files[i].Artist = artist
				st.Files[i].Title = title
				st.Files[i].Hash = hash
				if info != nil {
					st.Files[i].Size = info.Size()
				}
			}
		}
		return nil
	})
	if e != nil {
		fail(w, 500, errors.New("tags changed but database update failed; scan library to reconcile"))
	} else {
		JSON(w, 200, map[string]any{"before": before, "after": after})
	}
}
func (a *API) rename(w http.ResponseWriter, r *http.Request, f domain.File) {
	var q struct {
		Filename string `json:"filename"`
	}
	if e := decode(w, r, &q); e != nil {
		fail(w, 400, e)
		return
	}
	if q.Filename == "" || q.Filename != filepath.Base(q.Filename) || q.Filename != domain.SafeComponent(q.Filename) || filepath.Ext(q.Filename) != filepath.Ext(f.Filename) {
		fail(w, 400, errors.New("use a plain filename with the current file extension"))
		return
	}
	if f.Temporary {
		fail(w, 400, errors.New("temporary media cannot be renamed"))
		return
	}
	a.Service.Mutations.Lock()
	defer a.Service.Mutations.Unlock()
	st, e := a.Service.Store.Read(r.Context())
	if e != nil {
		fail(w, 503, e)
		return
	}
	f, e = currentFile(st, f.ID)
	if e != nil {
		fail(w, 404, e)
		return
	}
	if filepath.Ext(q.Filename) != filepath.Ext(f.Filename) {
		fail(w, 409, errors.New("file type changed; reload before renaming"))
		return
	}
	old, e := a.Service.Library.Path(f)
	if e == nil {
		e = library.Mutable(old, st, f.ID)
	}
	if e != nil {
		fail(w, 409, e)
		return
	}
	root := a.Service.Library.Roots[f.RootID]
	rel, _ := filepath.Rel(root, filepath.Join(filepath.Dir(old), q.Filename))
	dest, e := domain.Confined(root, rel)
	if e != nil {
		fail(w, 400, e)
		return
	}
	if old == dest {
		JSON(w, 200, f)
		return
	}
	if e = os.Link(old, dest); e != nil {
		fail(w, 409, errors.New("new filename exists or destination is not writable"))
		return
	}
	if e = os.Remove(old); e != nil {
		_ = os.Remove(dest)
		fail(w, 500, errors.New("old filename could not be removed"))
		return
	}
	_ = library.SyncDir(filepath.Dir(old))
	f.PathHistory = append(f.PathHistory, old)
	f.Path = dest
	f.Filename = q.Filename
	e = a.Service.Store.Update(r.Context(), func(st *domain.State) error {
		for i := range st.Files {
			if st.Files[i].ID == f.ID {
				st.Files[i] = f
			}
		}
		return nil
	})
	if e != nil {
		fail(w, 500, errors.New("rename completed but database update failed; scan library to locate moved media"))
	} else {
		JSON(w, 200, f)
	}
}

func currentFile(st domain.State, id string) (domain.File, error) {
	for _, f := range st.Files {
		if f.ID == id {
			return f, nil
		}
	}
	return domain.File{}, errors.New("file no longer exists in the library")
}
