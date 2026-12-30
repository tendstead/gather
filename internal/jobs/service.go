package jobs

import (
	"context"
	"errors"
	"github.com/tendstead/gather/internal/domain"
	"github.com/tendstead/gather/internal/downloader"
	"github.com/tendstead/gather/internal/library"
	"github.com/tendstead/gather/internal/store"
	"github.com/tendstead/gather/internal/tools"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type Service struct {
	Store      *store.Store
	Library    *library.Manager
	Downloader *downloader.Downloader
	Tools      *tools.Manager
	mu         sync.Mutex
	Mutations  sync.Mutex
	running    map[string]bool
	cancels    map[string]context.CancelFunc
	transfers  map[string]int
	ctx        context.Context
	scan       sync.Mutex
	conversion chan struct{}
	wg         sync.WaitGroup
	next       atomic.Uint64
}

func New(s *store.Store, l *library.Manager, d *downloader.Downloader, t *tools.Manager) *Service {
	return &Service{Store: s, Library: l, Downloader: d, Tools: t, cancels: map[string]context.CancelFunc{}, running: map[string]bool{}, transfers: map[string]int{}, conversion: make(chan struct{}, 1)}
}

type SubmitRequest struct {
	URLs                     []string `json:"urls"`
	RecipeID                 string   `json:"recipe_id"`
	Mode                     string   `json:"mode"`
	Keep                     bool     `json:"keep"`
	Filename                 string   `json:"filename"`
	Destination              string   `json:"destination"`
	Redownload               bool     `json:"redownload"`
	ReplaceID                string   `json:"-"`
	AutoSubscriptionID       string   `json:"-"`
	AutoSubscriptionRevision uint64   `json:"-"`
}
type Conflict struct {
	URL    string `json:"url"`
	Path   string `json:"path"`
	Reason string `json:"reason"`
}
type SubmitResult struct {
	Jobs      []domain.Job `json:"jobs"`
	Conflicts []Conflict   `json:"conflicts,omitempty"`
}

var ErrConflict = errors.New("existing output or pending job; choose another destination or explicitly redownload")

func (s *Service) Submit(ctx context.Context, user string, q SubmitRequest, key string) (SubmitResult, error) {
	out := SubmitResult{Jobs: []domain.Job{}}
	if len(q.URLs) == 0 || len(q.URLs) > 500 {
		return out, errors.New("submit between 1 and 500 URLs")
	}
	if len(key) > 200 {
		return out, errors.New("idempotency key is too long")
	}
	if q.Mode != "archive" && q.Mode != "browser" {
		return out, errors.New("mode must be archive or browser")
	}
	for _, u := range q.URLs {
		if _, e := downloader.ValidateURL(ctx, u); e != nil {
			return out, e
		}
	}
	e := s.Store.Update(ctx, func(st *domain.State) error {
		if q.AutoSubscriptionID != "" {
			valid := false
			for _, sub := range st.Subscriptions {
				if sub.ID == q.AutoSubscriptionID && sub.UserID == user && !sub.Paused && sub.Revision == q.AutoSubscriptionRevision {
					valid = true
				}
			}
			if !valid {
				return errors.New("subscription changed or paused before automatic admission")
			}
		}
		if key != "" {
			if ids, ok := st.Idempotency[user+":"+key]; ok {
				for _, id := range ids {
					for _, j := range st.Jobs {
						if j.ID == id {
							out.Jobs = append(out.Jobs, j)
						}
					}
				}
				return nil
			}
		}
		r, ok := st.RecipeFor(q.RecipeID, user)
		if !ok {
			return errors.New("select an owned active recipe")
		}
		allowDuplicate := q.Destination != "" && q.Destination != r.Destination
		if q.Destination != "" {
			r.Destination = q.Destination
		}
		if q.Filename != "" {
			if len(q.URLs) != 1 {
				return errors.New("filename override requires one source")
			}
			if _, e := s.Library.Target(r.Destination, q.Filename); e != nil {
				return e
			}
		} else {
			if _, e := s.Library.Target(r.Destination, ".gather-validation"); e != nil && (q.Mode != "browser" || q.Keep) {
				return e
			}
		}
		permanent := q.Mode == "archive" || q.Keep
		seen := map[string]bool{}
		for _, u := range q.URLs {
			if seen[u] {
				continue
			}
			seen[u] = true
			replace := q.ReplaceID
			if replace != "" {
				valid := false
				for _, f := range st.Files {
					if f.ID == replace && f.RecipeID == r.ID {
						valid = true
					}
				}
				if !valid {
					return errors.New("replacement must use the existing output's owned recipe")
				}
			}
			if permanent {
				if q.ReplaceID == "" {
					candidates := []domain.File{}
					for _, f := range st.Files {
						if !f.Temporary && f.SourceURL == u && f.RecipeID == r.ID {
							candidates = append(candidates, f)
						}
					}
					if q.Redownload {
						if len(candidates) > 1 {
							out.Conflicts = append(out.Conflicts, Conflict{u, "", "multiple source outputs exist; select the specific output to replace"})
						}
						if len(candidates) == 1 {
							replace = candidates[0].ID
						}
					} else if !allowDuplicate {
						for _, f := range candidates {
							out.Conflicts = append(out.Conflicts, Conflict{u, f.Path, "source output is already recorded (including missing outputs); explicit redownload is required"})
						}
					}
				}
				for _, j := range st.Jobs {
					if j.URL == u && j.RecipeID == r.ID && active(j.State) {
						out.Conflicts = append(out.Conflicts, Conflict{u, j.Filename, "source already has an active job"})
					}
				}
				if q.Filename != "" {
					p, _ := s.Library.Target(r.Destination, q.Filename)
					if _, e := os.Lstat(p); e == nil {
						authorized := false
						for _, f := range st.Files {
							if f.ID == replace && f.Path == p {
								authorized = true
							}
						}
						if !authorized {
							out.Conflicts = append(out.Conflicts, Conflict{u, p, "destination already exists"})
						}
					}
				}
			}
			now := time.Now().UTC()
			out.Jobs = append(out.Jobs, domain.Job{ID: domain.ID(), UserID: user, URL: u, RecipeID: r.ID, State: "queued", CreatedAt: now, UpdatedAt: now, Mode: q.Mode, Keep: q.Keep, Filename: q.Filename, Recipe: r, ReplaceID: replace, AllowDuplicate: allowDuplicate})
		}
		if len(out.Conflicts) > 0 {
			out.Jobs = []domain.Job{}
			return ErrConflict
		}
		ids := []string{}
		for _, j := range out.Jobs {
			st.Jobs = append(st.Jobs, j)
			ids = append(ids, j.ID)
		}
		if key != "" {
			st.Idempotency[user+":"+key] = ids
		}
		return nil
	})
	return out, e
}
func active(state string) bool {
	return state == "queued" || state == "running" || state == "postprocessing" || state == "finalizing"
}
func finish(st *domain.State, id, state, message string) {
	for i := range st.Jobs {
		j := &st.Jobs[i]
		if j.ID != id {
			continue
		}
		j.State = state
		j.Error = message
		j.UpdatedAt = time.Now().UTC()
		level := "info"
		text := "Download completed"
		switch state {
		case "completed":
			j.Progress = 100
		case "failed":
			level = "error"
			text = "Download failed: " + message
		case "skipped":
			level = "warn"
			text = "Download skipped: " + message
		case "cancelled":
			text = "Download cancelled"
		}
		st.Notify(j.UserID, level, text, "job:"+j.ID+":"+state, j.ID, "")
		return
	}
}
func (s *Service) Cancel(ctx context.Context, user, id string) error {
	e := s.Store.Update(ctx, func(st *domain.State) error {
		for _, j := range st.Jobs {
			if j.ID == id && j.UserID == user {
				if j.State == "finalizing" {
					return errors.New("validated output is finalizing; cancellation is no longer safe")
				}
				if active(j.State) {
					finish(st, id, "cancelled", "")
				}
				return nil
			}
		}
		return errors.New("job not found")
	})
	if e == nil {
		s.mu.Lock()
		if c := s.cancels[id]; c != nil {
			c()
		}
		s.mu.Unlock()
	}
	return e
}
func (s *Service) Retry(ctx context.Context, user, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running[id] || s.cancels[id] != nil {
		return errors.New("previous attempt is still stopping; retry after it exits")
	}
	s.Mutations.Lock()
	defer s.Mutations.Unlock()
	snapshot, err := s.Store.Read(ctx)
	if err != nil {
		return err
	}
	found := false
	for _, j := range snapshot.Jobs {
		if j.ID == id && j.UserID == user {
			found = true
			if j.State != "failed" && j.State != "cancelled" && j.State != "skipped" {
				return errors.New("only failed, skipped or cancelled jobs may be retried")
			}
		}
	}
	if !found {
		return errors.New("job not found")
	}
	if journal, ok := snapshot.Journals[id]; ok {
		if journal.Phase == "complete" {
			return errors.New("output already completed; pending cleanup must be resolved before retry")
		}
		if err = s.resumeJournal(ctx, journal); err != nil {
			return err
		}
		return nil
	}
	return s.Store.Update(ctx, func(st *domain.State) error {
		for i := range st.Jobs {
			j := &st.Jobs[i]
			if j.ID == id && j.UserID == user {
				if j.State != "failed" && j.State != "cancelled" && j.State != "skipped" {
					return errors.New("job state changed before retry")
				}
				if _, e := s.Library.Target(j.Recipe.Destination, ".gather-validation"); e != nil && (j.Mode != "browser" || j.Keep) {
					return e
				}
				j.State = "queued"
				j.Error = ""
				j.ErrorCode, j.FailureStage, j.ToolVersion = "", "", ""
				j.Progress = 0
				j.UpdatedAt = time.Now().UTC()
				return nil
			}
		}
		return errors.New("job not found")
	})
}
func (s *Service) Start(ctx context.Context) error {
	s.ctx = ctx
	if e := s.Recover(ctx); e != nil {
		return e
	}
	s.wg.Go(func() {
		tick := time.NewTicker(time.Hour)
		defer tick.Stop()
		s.Cleanup(ctx)
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				s.Cleanup(ctx)
			}
		}
	})
	for range 2 {
		s.wg.Go(func() { s.mediaLoop(ctx) })
		s.wg.Go(func() { s.discoveryLoop(ctx) })
	}
	s.wg.Go(func() {
		tick := time.NewTicker(time.Minute)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				s.schedule(ctx)
			}
		}
	})
	s.wg.Go(func() {
		tick := time.NewTicker(time.Hour)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				status := s.Tools.Status()
				if status.LastUpdate == nil || time.Since(*status.LastUpdate) >= 24*time.Hour {
					s.UpdateTools(ctx, status.Channel)
				}
			}
		}
	})
	return nil
}
func (s *Service) Wait() { s.wg.Wait() }
func (s *Service) mediaLoop(ctx context.Context) {
	tick := time.NewTicker(400 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		var claimed *domain.Job
		s.mu.Lock()
		_ = s.Store.Update(ctx, func(st *domain.State) error {
			if len(st.Users) == 0 {
				return nil
			}
			start := int(s.next.Add(1) % uint64(len(st.Users)))
			for n := range st.Users {
				u := st.Users[(start+n)%len(st.Users)].ID
				for i := range st.Jobs {
					j := &st.Jobs[i]
					if j.State == "queued" && j.UserID == u {
						j.State = "running"
						j.Attempts++
						j.UpdatedAt = time.Now().UTC()
						copy := *j
						claimed = &copy
						s.running[j.ID] = true
						return nil
					}
				}
			}
			return nil
		})
		s.mu.Unlock()
		if claimed != nil {
			s.run(ctx, *claimed)
		}
	}
}
func (s *Service) setState(ctx context.Context, id, state string, progress float64) error {
	return s.Store.Update(ctx, func(st *domain.State) error {
		for i := range st.Jobs {
			j := &st.Jobs[i]
			if j.ID == id {
				if j.State == "cancelled" {
					return context.Canceled
				}
				j.State = state
				j.Progress = progress
				j.UpdatedAt = time.Now().UTC()
				return nil
			}
		}
		return errors.New("job disappeared")
	})
}

var releaseVersion = regexp.MustCompile(`^[0-9]{4}\.[0-9]{2}\.[0-9]{2}([.-][0-9]{1,8})?$`)

func logFailure(logger *slog.Logger, id, phase, version string, err error) string {
	if !releaseVersion.MatchString(version) {
		version = "unknown"
	}
	code, exit := "job", -1
	var tool *downloader.ToolError
	if errors.As(err, &tool) {
		code, exit = tool.Code, tool.ExitCode
	} else if errors.Is(err, context.DeadlineExceeded) {
		code = "timeout"
	}
	logger.Error("download failed", "job_id", id, "stage", phase, "yt_dlp_version", version, "reason", code, "exit_code", exit)
	return code
}

func (s *Service) run(parent context.Context, j domain.Job) {
	ctx, cancel := context.WithTimeout(parent, 6*time.Hour)
	s.mu.Lock()
	s.cancels[j.ID] = cancel
	s.mu.Unlock()
	defer func() { cancel(); s.mu.Lock(); delete(s.cancels, j.ID); delete(s.running, j.ID); s.mu.Unlock() }()
	phase, version := "startup", ""
	failure := func(e error) {
		state := "failed"
		if parent.Err() != nil {
			_ = s.Store.Update(context.Background(), func(st *domain.State) error {
				for i := range st.Jobs {
					if st.Jobs[i].ID == j.ID && st.Jobs[i].State != "cancelled" {
						st.Jobs[i].State = "queued"
					}
				}
				return nil
			})
			return
		}
		if errors.Is(e, context.Canceled) {
			state = "cancelled"
		}
		if errors.Is(e, ErrConflict) {
			state = "skipped"
		}
		_ = s.Store.Update(context.Background(), func(st *domain.State) error {
			for i := range st.Jobs {
				job := &st.Jobs[i]
				if job.ID != j.ID {
					continue
				}
				if job.State == "cancelled" {
					return nil
				}
				if state == "failed" {
					job.ErrorCode = logFailure(slog.Default(), j.ID, phase, version, e)
					job.FailureStage = phase
				}
				break
			}
			message := e.Error()
			var pathErr *os.PathError
			var linkErr *os.LinkError
			if errors.As(e, &pathErr) || errors.As(e, &linkErr) {
				message = "File operation failed. Check storage availability and permissions."
			}
			finish(st, j.ID, state, message)
			return nil
		})
	}
	if e := s.setState(ctx, j.ID, "running", 0); e != nil {
		failure(e)
		return
	}
	if s.Downloader == nil || s.Downloader.Binary == nil {
		failure(errors.New("yt-dlp is unavailable; configure a trusted managed bootstrap"))
		return
	}
	dl := *s.Downloader
	binary := dl.Binary()
	if binary == "" {
		failure(errors.New("yt-dlp is unavailable; configure a trusted managed bootstrap"))
		return
	}
	dl.Binary = func() string { return binary }
	versionBytes, err := downloader.Run(ctx, binary, []string{"--ignore-config", "--version"}, nil)
	if err != nil {
		failure(err)
		return
	}
	version = strings.TrimSpace(string(versionBytes))
	if version == "" || len(version) > 100 || strings.ContainsAny(version, "\r\n") {
		failure(errors.New("media tool returned an invalid version"))
		return
	}
	if err = s.Store.Update(ctx, func(st *domain.State) error {
		for i := range st.Jobs {
			if st.Jobs[i].ID == j.ID {
				if st.Jobs[i].State == "cancelled" {
					return context.Canceled
				}
				st.Jobs[i].ToolVersion = version
				return nil
			}
		}
		return errors.New("job disappeared")
	}); err != nil {
		failure(err)
		return
	}

	phase = "staging"
	stage := filepath.Join(s.Library.Tmp, "jobs", j.ID)
	if e := os.RemoveAll(stage); e != nil {
		failure(errors.New("abandoned staging could not be cleared"))
		return
	}
	if e := os.MkdirAll(stage, 0750); e != nil {
		failure(errors.New("temporary storage is not writable"))
		return
	}
	phase = "metadata"
	item, e := dl.Metadata(ctx, j.URL)
	if e != nil {
		failure(e)
		return
	}
	if item.ID == "" || item.Kind == "live" {
		failure(errors.New("source is live, upcoming or has no stable identity"))
		return
	}
	phase = "preflight"
	if e = s.Preflight(ctx, j, item); e != nil {
		failure(e)
		return
	}
	if e = library.CheckSpace(stage, item.Filesize); e != nil {
		failure(e)
		return
	}
	if j.Mode != "browser" || j.Keep {
		target, err := s.Library.Target(j.Recipe.Destination, ".gather-spacecheck")
		if err != nil {
			failure(err)
			return
		}
		if err = library.CheckSpace(target, item.Filesize); err != nil {
			failure(err)
			return
		}
	}
	if j.Recipe.Mode == "audio" {
		select {
		case s.conversion <- struct{}{}:
			defer func() { <-s.conversion }()
		case <-ctx.Done():
			failure(ctx.Err())
			return
		}
	}
	if e = s.setState(ctx, j.ID, "running", 5); e != nil {
		failure(e)
		return
	}
	phase = "download"
	p, e := dl.Download(ctx, j.URL, stage, j.Recipe)
	if e != nil {
		failure(e)
		return
	}
	if e = s.setState(ctx, j.ID, "postprocessing", 75); e != nil {
		failure(e)
		return
	}
	phase = "render"
	ext := strings.TrimPrefix(filepath.Ext(p), ".")
	preview, e := domain.Render(j.Recipe, item, ext)
	if e != nil {
		failure(e)
		return
	}
	if j.Filename != "" {
		preview.Filename = j.Filename
	}
	if j.Recipe.Mode == "audio" && j.Recipe.EmbedMetadata {
		phase = "tagging"
		if e = dl.Tag(ctx, p, preview.Artist, preview.Title); e != nil {
			failure(e)
			return
		}
	}
	phase = "validation"
	probe, e := dl.Probe(ctx, p, j.Recipe.Mode)
	if e != nil {
		failure(e)
		return
	}
	if item.Duration > 0 && probe.Duration < item.Duration*.8 {
		failure(errors.New("output duration is substantially shorter than source metadata"))
		return
	}
	phase = "storage"
	info, e := os.Stat(p)
	if e != nil {
		failure(e)
		return
	}
	hash, e := library.Hash(p)
	if e != nil {
		failure(e)
		return
	}
	now := time.Now().UTC()
	f := domain.File{ID: domain.ID(), SourceID: item.ID, SourceURL: j.URL, RecipeID: j.RecipeID, Title: preview.Title, Artist: preview.Artist, Filename: filepath.Base(preview.Filename), Size: info.Size(), Status: "present", Duration: probe.Duration, Hash: hash, CompletedAt: now}
	temporary := j.Mode == "browser" && !j.Keep
	var target string
	if temporary {
		expires := now.Add(72 * time.Hour)
		f.Temporary = true
		f.ExpiresAt = &expires
		target = filepath.Join(s.Library.Tmp, "completed", f.ID, filepath.Base(preview.Filename))
		if _, e = domain.Confined(s.Library.Tmp, filepath.Join("completed", f.ID, preview.Filename)); e != nil {
			failure(e)
			return
		}
	} else {
		target, e = s.Library.Target(j.Recipe.Destination, preview.Filename)
		if e != nil {
			failure(e)
			return
		}
		f.RootID, _, _ = strings.Cut(j.Recipe.Destination, "/")
	}
	f.Path = target
	phase = "finalization"
	if e = s.finalize(ctx, j, p, f); e != nil {
		failure(e)
		return
	}
	_ = os.RemoveAll(stage)
}
func (s *Service) UpdateTools(ctx context.Context, channel string) {
	parent := s.ctx
	if parent == nil {
		parent = context.Background()
	}
	s.wg.Go(func() {
		c, cancel := context.WithTimeout(parent, 5*time.Minute)
		defer cancel()
		_ = s.Tools.Update(c, channel, s.Downloader.ProxyURL)
	})
}
func (s *Service) Scan(ctx context.Context) error {
	if !s.scan.TryLock() {
		return errors.New("a library scan is already running")
	}
	defer s.scan.Unlock()
	snapshot, e := s.Store.Read(ctx)
	if e != nil {
		return e
	}
	before := map[string]domain.File{}
	for _, f := range snapshot.Files {
		before[f.ID] = f
	}
	if e = s.Library.Scan(&snapshot); e != nil {
		return e
	}
	return s.Store.Update(ctx, func(st *domain.State) error {
		current := map[string]int{}
		paths := map[string]bool{}
		for i, f := range st.Files {
			current[f.ID] = i
			paths[f.Path] = true
		}
		for _, f := range snapshot.Files {
			if i, ok := current[f.ID]; ok {
				old := before[f.ID]
				if reflect.DeepEqual(st.Files[i], old) {
					st.Files[i] = f
				}
			} else if !paths[f.Path] {
				st.Files = append(st.Files, f)
			}
		}
		return nil
	})
}
func (s *Service) OpenTransfer(f domain.File) (*os.File, func(), error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if f.Status != "present" || f.Temporary && (f.ExpiresAt == nil || !time.Now().Before(*f.ExpiresAt)) {
		return nil, nil, errors.New("file is missing or expired; explicitly redownload it")
	}
	p, e := s.Library.Path(f)
	if e != nil {
		return nil, nil, e
	}
	file, e := os.Open(p)
	if e != nil {
		return nil, nil, errors.New("media file is unavailable")
	}
	s.transfers[f.ID]++
	var once sync.Once
	return file, func() { once.Do(func() { s.mu.Lock(); s.transfers[f.ID]--; s.mu.Unlock() }) }, nil
}
func (s *Service) Cleanup(ctx context.Context) {
	snapshot, e := s.Store.Read(ctx)
	if e != nil {
		return
	}
	now := time.Now()
	for _, f := range snapshot.Files {
		if !f.Temporary || f.ExpiresAt == nil || now.Before(*f.ExpiresAt) {
			continue
		}
		s.mu.Lock()
		if s.transfers[f.ID] > 0 {
			s.mu.Unlock()
			continue
		}
		p, e := s.Library.Path(f)
		if e != nil {
			s.mu.Unlock()
			continue
		}
		e = os.Remove(p)
		s.mu.Unlock()
		if e != nil && !os.IsNotExist(e) {
			continue
		}
		_ = s.Store.Update(ctx, func(st *domain.State) error {
			for i := range st.Files {
				if st.Files[i].ID == f.ID {
					st.Files[i].Status = "missing"
				}
			}
			return nil
		})
	}
	base := filepath.Join(s.Library.Tmp, "jobs")
	dirs, _ := os.ReadDir(base)
	for _, d := range dirs {
		if !d.IsDir() || d.Type()&os.ModeSymlink != 0 {
			continue
		}
		info, e := d.Info()
		if e != nil || now.Sub(info.ModTime()) < 72*time.Hour {
			continue
		}
		live := false
		for _, j := range snapshot.Jobs {
			if j.ID == d.Name() && active(j.State) {
				live = true
			}
		}
		if !live {
			p, e := domain.Confined(s.Library.Tmp, filepath.Join("jobs", d.Name()))
			if e == nil {
				_ = os.RemoveAll(p)
			}
		}
	}
	_ = s.Store.Update(ctx, func(st *domain.State) error {
		keep := st.Notifications[:0]
		for _, n := range st.Notifications {
			age := now.Sub(n.CreatedAt)
			if n.Level == "debug" && age > 7*24*time.Hour || n.Read && age > 90*24*time.Hour {
				continue
			}
			keep = append(keep, n)
		}
		st.Notifications = keep
		return nil
	})
}
