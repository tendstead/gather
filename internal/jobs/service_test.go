package jobs

import (
	"context"
	"github.com/tendstead/gather/internal/domain"
	"github.com/tendstead/gather/internal/downloader"
	"github.com/tendstead/gather/internal/library"
	"github.com/tendstead/gather/internal/testutil"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func testService(t *testing.T) (*Service, string, domain.Recipe) {
	t.Helper()
	st := testutil.OpenStore(t)
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, ".gather-root"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	uid := domain.ID()
	r := domain.Recipe{ID: domain.ID(), UserID: uid, Name: "Video", Mode: "video", AudioFormat: "mp3", Destination: "media", FilenameTemplate: "%(title)s [%(id)s].%(ext)s"}
	e := st.Update(context.Background(), func(s *domain.State) error {
		s.Users = append(s.Users, domain.User{ID: uid, Name: "Test"})
		s.Recipes = append(s.Recipes, r)
		return nil
	})
	if e != nil {
		t.Fatal(e)
	}
	return New(st, library.New(map[string]string{"media": root}, t.TempDir()), nil, nil), uid, r
}
func TestMissingOutputRequiresExplicitRedownload(t *testing.T) {
	svc, u, r := testService(t)
	url := "https://8.8.8.8/" + domain.ID()
	e := svc.Store.Update(context.Background(), func(s *domain.State) error {
		s.Files = append(s.Files, domain.File{ID: domain.ID(), SourceURL: url, RecipeID: r.ID, Status: "missing"})
		return nil
	})
	if e != nil {
		t.Fatal(e)
	}
	result, e := svc.Submit(context.Background(), u, SubmitRequest{URLs: []string{url}, RecipeID: r.ID, Mode: "archive"}, "")
	if e == nil || len(result.Conflicts) != 1 || len(result.Jobs) != 0 {
		t.Fatalf("ordinary missing output queued: %+v %v", result, e)
	}
	result, e = svc.Submit(context.Background(), u, SubmitRequest{URLs: []string{url}, RecipeID: r.ID, Mode: "archive", Redownload: true}, "")
	if e != nil || len(result.Jobs) != 1 {
		t.Fatalf("explicit redownload rejected: %+v %v", result, e)
	}
}
func TestConcurrentIdempotencyAndRecipeSnapshot(t *testing.T) {
	svc, u, r := testService(t)
	key := domain.ID()
	url := "https://8.8.8.8/" + domain.ID()
	var wg sync.WaitGroup
	ids := make(chan string, 10)
	for range 10 {
		wg.Go(func() {
			res, e := svc.Submit(context.Background(), u, SubmitRequest{URLs: []string{url}, RecipeID: r.ID, Mode: "archive"}, key)
			if e != nil {
				t.Error(e)
				return
			}
			ids <- res.Jobs[0].ID
		})
	}
	wg.Wait()
	close(ids)
	first := ""
	for id := range ids {
		if first != "" && id != first {
			t.Fatal("idempotency created multiple jobs")
		}
		first = id
	}
	if err := svc.Store.Update(context.Background(), func(s *domain.State) error {
		for i := range s.Recipes {
			if s.Recipes[i].ID == r.ID {
				s.Recipes[i].Name = "Changed"
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	s, _ := svc.Store.Read(context.Background())
	for _, j := range s.Jobs {
		if j.ID == first && j.Recipe.Name != "Video" {
			t.Fatal("queued snapshot was mutated")
		}
	}
}
func TestNotificationOutcomeIsExactlyOnce(t *testing.T) {
	s := domain.NewState()
	now := time.Now()
	j := domain.Job{ID: "job", UserID: "a", State: "running", CreatedAt: now}
	s.Jobs = append(s.Jobs, domain.Job{ID: "other", UserID: "b"}, j)
	finish(&s, j.ID, "failed", "Source unavailable")
	finish(&s, j.ID, "failed", "Source unavailable")
	if len(s.Notifications) != 1 || s.Notifications[0].UserID != "a" {
		t.Fatalf("%+v", s.Notifications)
	}
}

func TestFinishUpdatesLaterJobWithoutChangingEarlierJob(t *testing.T) {
	s := domain.NewState()
	s.Jobs = []domain.Job{
		{ID: "earlier", UserID: "alice", State: "running", Progress: 20},
		{ID: "later", UserID: "bob", State: "finalizing", Progress: 90},
	}
	finish(&s, "later", "completed", "")
	if s.Jobs[0].State != "running" || s.Jobs[0].Progress != 20 {
		t.Fatal("finishing a later job changed the earlier job")
	}
	if s.Jobs[1].State != "completed" || s.Jobs[1].Progress != 100 {
		t.Fatalf("later job never completed: %+v", s.Jobs[1])
	}
	if len(s.Notifications) != 1 || s.Notifications[0].UserID != "bob" || s.Notifications[0].JobID != "later" {
		t.Fatalf("completion did not notify the job owner: %+v", s.Notifications)
	}
}
func TestPreflightBlocksPotentialDuplicateBeforeDownload(t *testing.T) {
	svc, u, r := testService(t)
	if err := svc.Store.Update(context.Background(), func(s *domain.State) error {
		s.Files = append(s.Files, domain.File{ID: domain.ID(), SourceID: "youtube:abc", SourceURL: "https://8.8.8.8/old", RecipeID: r.ID, Title: "Song", Artist: "Artist", Status: "missing"})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	j := domain.Job{ID: domain.ID(), UserID: u, URL: "https://8.8.8.8/new", RecipeID: r.ID, Recipe: r}
	if e := svc.Preflight(context.Background(), j, domain.MediaItem{ID: "youtube:abc", Title: "Song", Artist: "Artist"}); e != ErrConflict {
		t.Fatalf("missing duplicate admitted: %v", e)
	}
	j.AllowDuplicate = true
	if e := svc.Preflight(context.Background(), j, domain.MediaItem{ID: "youtube:abc", Title: "Song", Artist: "Artist"}); e != nil {
		t.Fatalf("different destination intent blocked: %v", e)
	}
}
func TestReplacementKeepsOneLogicalFileAcrossScan(t *testing.T) {
	svc, u, r := testService(t)
	r.Mode = "audio"
	dir := svc.Library.Roots["media"]
	target := filepath.Join(dir, "song.mp3")
	source := filepath.Join(t.TempDir(), "new.mp3")
	cmd := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "sine=frequency=440:duration=0.3", "-q:a", "0", source)
	if out, e := cmd.CombinedOutput(); e != nil {
		t.Fatalf("fixture: %s %v", out, e)
	}
	data, _ := os.ReadFile(source)
	if err := os.WriteFile(target, data, 0600); err != nil {
		t.Fatal(err)
	}
	old := domain.File{ID: domain.ID(), SourceID: "youtube:replace", SourceURL: "https://8.8.8.8/replace", RecipeID: r.ID, Path: target, RootID: "media", Filename: "song.mp3", Title: "Song", Status: "present", Size: int64(len(data))}
	svc.Downloader = &downloader.Downloader{}
	j := domain.Job{ID: domain.ID(), UserID: u, RecipeID: r.ID, Recipe: r, ReplaceID: old.ID, State: "running", Mode: "archive"}
	if err := svc.Store.Update(context.Background(), func(st *domain.State) error {
		st.Files = append(st.Files, old)
		st.Jobs = append(st.Jobs, j)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	fresh := old
	fresh.ID = domain.ID()
	fresh.Hash, _ = library.Hash(source)
	fresh.CompletedAt = time.Now()
	if e := svc.finalize(context.Background(), j, source, fresh); e != nil {
		t.Fatal(e)
	}
	if e := svc.Scan(context.Background()); e != nil {
		t.Fatal(e)
	}
	state, _ := svc.Store.Read(context.Background())
	count := 0
	for _, f := range state.Files {
		if f.Path == target && f.Status == "present" {
			count++
			if f.ID != old.ID || len(f.PathHistory) == 0 {
				t.Fatal("replacement lost logical identity or path history")
			}
		}
	}
	if count != 1 {
		t.Fatalf("replacement created %d active aliases", count)
	}
}
func TestExpiredTransfersCannotStartAndReleaseIsIdempotent(t *testing.T) {
	svc, _, _ := testService(t)
	p := filepath.Join(svc.Library.Tmp, "ready.mp3")
	if err := os.WriteFile(p, []byte("data"), 0600); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(time.Hour)
	f := domain.File{ID: "temp", Path: p, Temporary: true, Status: "present", ExpiresAt: &future}
	file, release, e := svc.OpenTransfer(f)
	if e != nil {
		t.Fatal(e)
	}
	_ = file.Close()
	release()
	release()
	if svc.transfers[f.ID] != 0 {
		t.Fatal("release decremented twice")
	}
	past := time.Now().Add(-time.Second)
	f.ExpiresAt = &past
	if file, release, e = svc.OpenTransfer(f); e == nil {
		_ = file.Close()
		release()
		t.Fatal("expired transfer admitted")
	}
}

func TestCompletedReplacementKeepsPendingCleanupSeparate(t *testing.T) {
	svc, u, r := testService(t)
	target := filepath.Join(svc.Library.Roots["media"], "new.mp3")
	if e := os.WriteFile(target, []byte("validated"), 0600); e != nil {
		t.Fatal(e)
	}
	hash, e := library.Hash(target)
	if e != nil {
		t.Fatal(e)
	}
	oldPath := filepath.Join(svc.Library.Roots["media"], "old.mp3")
	if e = os.Mkdir(oldPath, 0700); e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(filepath.Join(oldPath, "do-not-delete"), []byte("existing"), 0600); e != nil {
		t.Fatal(e)
	}
	old := domain.File{ID: domain.ID(), Path: oldPath, RootID: "media", Status: "present", RecipeID: r.ID}
	j := domain.Job{ID: domain.ID(), UserID: u, RecipeID: r.ID, State: "finalizing"}
	f := domain.File{ID: old.ID, Path: target, Filename: "new.mp3", RootID: "media", Status: "present", RecipeID: r.ID, Hash: hash}
	journal := domain.Journal{JobID: j.ID, Target: target, OldID: old.ID, OldFile: &old, File: f, Phase: "ready"}
	if e = svc.Store.Update(context.Background(), func(s *domain.State) error {
		s.Jobs = append(s.Jobs, j)
		s.Files = append(s.Files, old)
		s.Journals[j.ID] = journal
		return nil
	}); e != nil {
		t.Fatal(e)
	}
	if e = svc.activate(context.Background(), journal); e != nil {
		t.Fatalf("valid replacement treated as failed because cleanup failed: %v", e)
	}
	st, e := svc.Store.Read(context.Background())
	if e != nil {
		t.Fatal(e)
	}
	for _, job := range st.Jobs {
		if job.ID == j.ID && job.State != "completed" {
			t.Fatalf("replacement not completed: %+v", job)
		}
	}
	if st.Journals[j.ID].Phase != "complete" {
		t.Fatal("pending cleanup journal lost")
	}
	if _, e = os.Stat(filepath.Join(oldPath, "do-not-delete")); e != nil {
		t.Fatal("unrelated old contents removed")
	}
}

func writeTestFile(t *testing.T, path, content string) string {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	h, err := library.Hash(path)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func TestRetainedCleanupPreservesReusedOldPath(t *testing.T) {
	svc, _, r := testService(t)
	oldPath := filepath.Join(svc.Library.Roots["media"], "old.mp3")
	oldHash := writeTestFile(t, oldPath, "original")
	old := domain.File{ID: domain.ID(), RootID: "media", Path: oldPath, Hash: oldHash, RecipeID: r.ID}
	writeTestFile(t, oldPath, "unrelated replacement")
	target := filepath.Join(svc.Library.Roots["media"], "new.mp3")
	j := domain.Journal{JobID: domain.ID(), Target: target, File: domain.File{RootID: "media", Path: target}, OldFile: &old, Phase: "complete"}
	if err := svc.cleanupJournal(context.Background(), j); err == nil {
		t.Fatal("cleanup accepted a reused pathname")
	}
	if b, err := os.ReadFile(oldPath); err != nil || string(b) != "unrelated replacement" {
		t.Fatal("cleanup removed unrelated contents")
	}
}

func TestReadyRecoveryPreservesChangedTarget(t *testing.T) {
	svc, _, r := testService(t)
	dir := svc.Library.Roots["media"]
	old := domain.File{ID: domain.ID(), RootID: "media", Path: filepath.Join(dir, "target.mp3"), RecipeID: r.ID}
	old.Hash = writeTestFile(t, old.Path, "original")
	staged := filepath.Join(dir, ".gather-test.mp3")
	f := old
	f.Hash = writeTestFile(t, staged, "new output")
	writeTestFile(t, old.Path, "unrelated target")
	j := domain.Journal{JobID: domain.ID(), Target: old.Path, Staged: staged, Backup: filepath.Join(dir, ".backup"), OldFile: &old, File: f, Phase: "ready"}
	if err := svc.activate(context.Background(), j); err == nil {
		t.Fatal("recovery accepted a changed replacement target")
	}
	if b, err := os.ReadFile(old.Path); err != nil || string(b) != "unrelated target" {
		t.Fatal("recovery overwrote unrelated contents")
	}
}

func TestExplicitReplacementKeepsSelectedCopy(t *testing.T) {
	svc, u, r := testService(t)
	url := "https://8.8.8.8/" + domain.ID()
	first, second := domain.ID(), domain.ID()
	if err := svc.Store.Update(context.Background(), func(st *domain.State) error {
		st.Files = append(st.Files, domain.File{ID: first, SourceURL: url, RecipeID: r.ID}, domain.File{ID: second, SourceURL: url, RecipeID: r.ID})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	res, err := svc.Submit(context.Background(), u, SubmitRequest{URLs: []string{url}, RecipeID: r.ID, Mode: "archive", Redownload: true, ReplaceID: first}, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Jobs) != 1 || res.Jobs[0].ReplaceID != first {
		t.Fatalf("explicit copy changed: %+v", res)
	}
}

func TestCanonicalSourceReservationBlocksAliasOutput(t *testing.T) {
	svc, u, r := testService(t)
	dir := svc.Library.Roots["media"]
	j := domain.Job{ID: domain.ID(), UserID: u, RecipeID: r.ID, Recipe: r, State: "running", Mode: "archive"}
	f := domain.File{ID: domain.ID(), SourceID: "youtube:canonical", SourceURL: "https://8.8.8.8/alias", RecipeID: r.ID, RootID: "media", Path: filepath.Join(dir, "second.mp3")}
	if err := svc.Store.Update(context.Background(), func(st *domain.State) error {
		st.Jobs = append(st.Jobs, j)
		st.Journals[domain.ID()] = domain.Journal{Target: filepath.Join(dir, "first.mp3"), File: domain.File{SourceID: f.SourceID, RecipeID: r.ID}, Phase: "prepared"}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := svc.finalize(context.Background(), j, "unused", f); err != ErrConflict {
		t.Fatalf("canonical alias was not reserved: %v", err)
	}
}

func TestRetryWaitsForCancelledWorkerExit(t *testing.T) {
	svc, u, r := testService(t)
	id := domain.ID()
	if err := svc.Store.Update(context.Background(), func(st *domain.State) error {
		st.Jobs = append(st.Jobs, domain.Job{ID: id, UserID: u, Recipe: r, State: "cancelled"})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	svc.cancels[id] = func() {}
	if err := svc.Retry(context.Background(), u, id); err == nil {
		t.Fatal("retry admitted while cancelled attempt still owns staging")
	}
}

func TestRetryPreservesInvalidRetainedStaging(t *testing.T) {
	svc, u, r := testService(t)
	id := domain.ID()
	staged := filepath.Join(svc.Library.Roots["media"], ".gather-retained.mp3")
	writeTestFile(t, staged, "unrelated staged contents")
	if err := svc.Store.Update(context.Background(), func(st *domain.State) error {
		st.Jobs = append(st.Jobs, domain.Job{ID: id, UserID: u, Recipe: r, State: "failed"})
		st.Journals[id] = domain.Journal{JobID: id, Staged: staged, File: domain.File{Hash: "expected"}, Phase: "prepared"}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := svc.Retry(context.Background(), u, id); err == nil {
		t.Fatal("retry requeued job over retained finalization journal")
	}
	if b, err := os.ReadFile(staged); err != nil || string(b) != "unrelated staged contents" {
		t.Fatal("retry destroyed retained staging")
	}
}

func TestRecoveryDoesNotQueueRetainedFinalization(t *testing.T) {
	svc, u, r := testService(t)
	id := domain.ID()
	staged := filepath.Join(svc.Library.Roots["media"], ".gather-interrupted.mp3")
	writeTestFile(t, staged, "unrelated staging")
	if err := svc.Store.Update(context.Background(), func(st *domain.State) error {
		st.Jobs = append(st.Jobs, domain.Job{ID: id, UserID: u, Recipe: r, State: "queued"})
		st.Journals[id] = domain.Journal{JobID: id, Staged: staged, File: domain.File{Hash: "expected"}, Phase: "prepared"}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := svc.Recover(context.Background()); err != nil {
		t.Fatal(err)
	}
	st, err := svc.Store.Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, j := range st.Jobs {
		if j.ID == id && j.State != "failed" {
			t.Fatalf("retained finalization requeued for download: %+v", j)
		}
	}
}

func TestRetryResumesReadyOutputWithoutRedownloading(t *testing.T) {
	svc, u, r := testService(t)
	id := domain.ID()
	dir := svc.Library.Roots["media"]
	staged := filepath.Join(dir, ".gather-ready.mp3")
	f := domain.File{ID: domain.ID(), RootID: "media", Path: filepath.Join(dir, "ready.mp3"), Filename: "ready.mp3", RecipeID: r.ID, Status: "present", Hash: writeTestFile(t, staged, "validated output")}
	if err := svc.Store.Update(context.Background(), func(st *domain.State) error {
		st.Jobs = append(st.Jobs, domain.Job{ID: id, UserID: u, Recipe: r, State: "failed"})
		st.Journals[id] = domain.Journal{JobID: id, Staged: staged, Target: f.Path, File: f, Phase: "ready"}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := svc.Retry(context.Background(), u, id); err != nil {
		t.Fatal(err)
	}
	st, err := svc.Store.Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, j := range st.Jobs {
		if j.ID == id && j.State != "completed" {
			t.Fatalf("ready retry not resumed: %+v", j)
		}
	}
	if _, ok := st.Journals[id]; ok {
		t.Fatal("completed retry journal not cleaned")
	}
	if b, err := os.ReadFile(f.Path); err != nil || string(b) != "validated output" {
		t.Fatal("validated output not activated")
	}
}

func TestFinalizeUnavailableRootDoesNotCreateDirectories(t *testing.T) {
	svc, u, r := testService(t)
	dir := svc.Library.Roots["media"]
	if err := os.Remove(filepath.Join(dir, ".gather-root")); err != nil {
		t.Fatal(err)
	}
	j := domain.Job{ID: domain.ID(), UserID: u, Recipe: r, RecipeID: r.ID, State: "running"}
	f := domain.File{ID: domain.ID(), RootID: "media", Path: filepath.Join(dir, "disconnected", "media.mp3"), RecipeID: r.ID}
	if err := svc.finalize(context.Background(), j, "unused", f); err == nil {
		t.Fatal("disconnected root accepted")
	}
	if _, err := os.Stat(filepath.Join(dir, "disconnected")); !os.IsNotExist(err) {
		t.Fatal("finalization created directories on disconnected root")
	}
}

func TestCompletedCleanupHonorsUnavailableRoot(t *testing.T) {
	svc, _, r := testService(t)
	dir := svc.Library.Roots["media"]
	target := filepath.Join(dir, "output.mp3")
	backup := filepath.Join(dir, ".gather-backup.mp3")
	old := domain.File{ID: domain.ID(), RootID: "media", Path: target, RecipeID: r.ID, Hash: writeTestFile(t, backup, "original")}
	fresh := old
	fresh.Hash = writeTestFile(t, target, "new media")
	if err := os.Remove(filepath.Join(dir, ".gather-root")); err != nil {
		t.Fatal(err)
	}
	j := domain.Journal{JobID: domain.ID(), Target: target, Backup: backup, OldFile: &old, File: fresh, Phase: "complete"}
	if err := svc.cleanupJournal(context.Background(), j); err == nil {
		t.Fatal("cleanup accepted disconnected root")
	}
	if _, err := os.Stat(backup); err != nil {
		t.Fatal("cleanup removed backup from unavailable root")
	}
}

func TestJobRetainsToolVersionAcrossManagedUpdate(t *testing.T) {
	svc, u, r := testService(t)
	dir := t.TempDir()
	tool := filepath.Join(dir, "original")
	other := filepath.Join(dir, "updated")
	probe := filepath.Join(dir, "probe")
	entered, release := filepath.Join(dir, "entered"), filepath.Join(dir, "release")
	script := "#!/bin/sh\ncase \"$*\" in *--version*) echo original-version; exit 0;; *--dump-single-json*) : > \"$TOOL_ENTERED\"; while [ ! -f \"$TOOL_RELEASE\" ]; do sleep 0.01; done; printf '%s' '{\"id\":\"tool-version\",\"extractor_key\":\"Generic\",\"title\":\"Tool version\",\"duration\":1}'; exit 0;; esac\nwhile [ $# -gt 0 ]; do if [ \"$1\" = --paths ]; then shift; dir=$1; fi; shift; done\nprintf 'media' > \"$dir/media.mp4\"\nprintf '%s\\n' \"$dir/media.mp4\"\n"
	for path, content := range map[string]string{tool: script, other: "#!/bin/sh\nexit 1\n", probe: "#!/bin/sh\nprintf '%s' '{\"format\":{\"duration\":\"1\"},\"streams\":[{\"codec_type\":\"video\"}]}'\n"} {
		if err := os.WriteFile(path, []byte(content), 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("TOOL_ENTERED", entered)
	t.Setenv("TOOL_RELEASE", release)
	var current atomic.Value
	current.Store(tool)
	svc.Downloader = &downloader.Downloader{Binary: func() string { return current.Load().(string) }, FFprobe: probe}
	j := domain.Job{ID: domain.ID(), UserID: u, RecipeID: r.ID, Recipe: r, State: "running", Mode: "archive", URL: "https://8.8.8.8/media"}
	if err := svc.Store.Update(context.Background(), func(st *domain.State) error { st.Jobs = append(st.Jobs, j); return nil }); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() { svc.run(ctx, j); close(done) }()
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := os.Stat(entered); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("metadata tool did not start")
		}
		time.Sleep(5 * time.Millisecond)
	}
	current.Store(other)
	if err := os.WriteFile(release, nil, 0600); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("job did not finish")
	}
	st, err := svc.Store.Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, job := range st.Jobs {
		if job.ID == j.ID && (job.State != "completed" || job.ToolVersion != "original-version") {
			t.Fatalf("in-flight job changed tool version: %+v", job)
		}
	}
}
