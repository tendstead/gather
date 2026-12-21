package jobs

import (
	"context"
	"errors"
	"github.com/tendstead/gather/internal/domain"
	"github.com/tendstead/gather/internal/library"
	"os"
	"path/filepath"
	"time"
)

func (s *Service) finalize(ctx context.Context, j domain.Job, source string, f domain.File) error {
	s.Mutations.Lock()
	defer s.Mutations.Unlock()
	if p, err := s.Library.Path(f); err != nil || p != f.Path {
		return errors.New("destination unavailable before finalization")
	}
	if j.ReplaceID != "" {
		st, e := s.Store.Read(ctx)
		if e != nil {
			return e
		}
		found := false
		for _, old := range st.Files {
			if old.ID == j.ReplaceID {
				if old.RecipeID != j.RecipeID {
					return errors.New("replacement recipe mismatch")
				}
				f.ID = old.ID
				f.PathHistory = append(append([]string{}, old.PathHistory...), old.Path)
				found = true
			}
		}
		if !found {
			return errors.New("replacement output was not found")
		}
	}
	dir := filepath.Dir(f.Path)
	if e := os.MkdirAll(dir, 0750); e != nil {
		return e
	}
	if e := library.CheckSpace(dir, f.Size); e != nil {
		return e
	}
	hidden := filepath.Join(dir, ".gather-"+j.ID+filepath.Ext(f.Path))
	journal := domain.Journal{JobID: j.ID, Staged: hidden, Target: f.Path, File: f, OldID: j.ReplaceID, Phase: "prepared"}
	if e := s.Store.Update(ctx, func(st *domain.State) error {
		if _, ok := st.Journals[j.ID]; ok {
			return errors.New("retained finalization must be recovered before a fresh attempt")
		}
		for _, v := range st.Jobs {
			if v.ID == j.ID && v.State == "cancelled" {
				return context.Canceled
			}
		}
		for id, v := range st.Journals {
			sameSource := f.SourceID != "" && v.File.SourceID == f.SourceID || f.SourceURL != "" && v.File.SourceURL == f.SourceURL
			sameRecipe := v.File.RecipeID == f.RecipeID || v.File.RecipeID == ""
			if id != j.ID && (v.Target == f.Path || j.ReplaceID != "" && v.OldID == j.ReplaceID || !f.Temporary && !v.File.Temporary && !j.AllowDuplicate && sameSource && sameRecipe) {
				return ErrConflict
			}
		}
		for _, v := range st.Files {
			if v.ID == j.ReplaceID {
				old := v
				if p, err := s.Library.Path(old); err != nil {
					return err
				} else if _, err = os.Lstat(p); err == nil {
					hash, err := library.Hash(p)
					if err != nil {
						return err
					}
					if old.Hash != "" && old.Hash != hash {
						return errors.New("original file changed; rescan before replacing")
					}
					old.Hash = hash
					if info, err := os.Stat(p); err == nil {
						old.Size = info.Size()
					}
				} else if !os.IsNotExist(err) {
					return err
				}
				journal.OldFile = &old
			}
		}
		for _, v := range st.Files {
			if v.Temporary {
				continue
			}
			if v.ID != j.ReplaceID && (v.Path == f.Path || (!j.AllowDuplicate && (v.SourceID == f.SourceID || v.SourceURL == f.SourceURL) && (v.RecipeID == f.RecipeID || v.RecipeID == ""))) && !f.Temporary {
				return ErrConflict
			}
		}
		if _, e := os.Lstat(f.Path); e == nil {
			authorized := false
			for _, v := range st.Files {
				if v.ID == j.ReplaceID && v.Path == f.Path && v.Status == "present" {
					if e = library.Mutable(f.Path, *st, v.ID); e != nil {
						return e
					}
					authorized = true
				}
			}
			if !authorized {
				return ErrConflict
			}
			journal.Backup = filepath.Join(dir, ".gather-backup-"+j.ID+filepath.Ext(f.Path))
		} else if !os.IsNotExist(e) {
			return e
		}
		st.Journals[j.ID] = journal
		for i := range st.Jobs {
			if st.Jobs[i].ID == j.ID {
				st.Jobs[i].State = "finalizing"
				st.Jobs[i].Progress = 90
			}
		}
		return nil
	}); e != nil {
		return e
	}
	if p, err := s.Library.Path(f); err != nil || p != f.Path {
		return errors.New("destination unavailable during finalization preparation")
	}
	if e := library.CopyExclusive(source, hidden); e != nil {
		return e
	}
	if _, e := s.Downloader.Probe(ctx, hidden, j.Recipe.Mode); e != nil {
		return e
	}
	journal.Phase = "ready"
	if e := s.Store.Update(ctx, func(st *domain.State) error { st.Journals[j.ID] = journal; return nil }); e != nil {
		return e
	}
	return s.activateLocked(ctx, journal)
}
func (s *Service) activate(ctx context.Context, j domain.Journal) error {
	s.Mutations.Lock()
	defer s.Mutations.Unlock()
	return s.activateLocked(ctx, j)
}
func (s *Service) activateLocked(ctx context.Context, j domain.Journal) error {
	if !j.File.Temporary {
		p, e := s.Library.Path(j.File)
		if e != nil || p != j.Target {
			return errors.New("destination unavailable during finalization")
		}
	}
	targetHash, _ := library.Hash(j.Target)
	if targetHash != j.File.Hash {
		if _, e := os.Stat(j.Staged); e != nil {
			return errors.New("finalization staging file is unavailable; original was preserved")
		}
		h, e := library.Hash(j.Staged)
		if e != nil || h != j.File.Hash {
			return errors.New("staging validation failed; original was preserved")
		}
		if j.Backup != "" {
			if j.OldFile == nil {
				return errors.New("replacement journal has no original fingerprint; inspect storage before recovery")
			}
			if e = unchangedFile(j.Target, *j.OldFile); e != nil {
				return e
			}
			if _, e := os.Lstat(j.Backup); os.IsNotExist(e) {
				if e = library.CheckSpace(filepath.Dir(j.Backup), j.OldFile.Size); e != nil {
					return e
				}
				if e = library.CopyExclusive(j.Target, j.Backup); e != nil {
					return e
				}
			}
			if e = os.Rename(j.Staged, j.Target); e != nil {
				return e
			}
		} else {
			if e = os.Link(j.Staged, j.Target); e != nil {
				return ErrConflict
			}
			if e = os.Remove(j.Staged); e != nil {
				return e
			}
		}
		if e = library.SyncDir(filepath.Dir(j.Target)); e != nil {
			return e
		}
	}
	if e := s.Store.Update(ctx, func(st *domain.State) error {
		found := false
		for i, f := range st.Files {
			if f.ID == j.File.ID {
				st.Files[i] = j.File
				found = true
			}
		}
		if !found {
			st.Files = append(st.Files, j.File)
		}
		for i := range st.Jobs {
			if st.Jobs[i].ID == j.JobID {
				st.Jobs[i].FileID = j.File.ID
				st.Jobs[i].Filename = j.File.Filename
				st.Jobs[i].Bytes = j.File.Size
				st.Jobs[i].Title = j.File.Title
			}
		}
		finish(st, j.JobID, "completed", "")
		j.Phase = "complete"
		st.Journals[j.JobID] = j
		return nil
	}); e != nil {
		return e
	}
	if e := s.cleanupJournalLocked(ctx, j); e != nil {
		_ = s.Store.Update(ctx, func(st *domain.State) error {
			for _, job := range st.Jobs {
				if job.ID == j.JobID {
					st.Notify(job.UserID, "warn", "Download completed; old-file cleanup is pending: "+e.Error(), "cleanup:"+j.JobID, j.JobID, "")
				}
			}
			return nil
		})
	}
	return nil
}
func (s *Service) cleanupJournal(ctx context.Context, j domain.Journal) error {
	s.Mutations.Lock()
	defer s.Mutations.Unlock()
	return s.cleanupJournalLocked(ctx, j)
}
func unchangedFile(path string, original domain.File) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || original.Hash == "" {
		return errors.New("original fingerprint is unavailable; retained file requires inspection")
	}
	hash, err := library.Hash(path)
	if err != nil {
		return err
	}
	if hash != original.Hash {
		return errors.New("original pathname now contains changed contents; retained file requires inspection")
	}
	return nil
}
func (s *Service) cleanupJournalLocked(ctx context.Context, j domain.Journal) error {
	if p, err := s.Library.Path(j.File); err != nil || p != j.Target {
		return errors.New("destination unavailable during retained cleanup")
	}
	st, e := s.Store.Read(ctx)
	if e != nil {
		return e
	}
	if j.OldFile != nil && j.OldFile.Path != j.Target {
		f := *j.OldFile
		p, e := s.Library.Path(f)
		if e != nil {
			return e
		}
		if e = unchangedFile(p, f); e != nil && !os.IsNotExist(e) {
			return e
		}
		if e = library.Mutable(p, st, f.ID); e != nil && !os.IsNotExist(e) {
			return e
		}
		if e = os.Remove(p); e != nil && !os.IsNotExist(e) {
			return errors.New("replacement succeeded but old-file cleanup is pending")
		}
	}
	if j.Backup != "" {
		if j.OldFile == nil {
			return errors.New("backup fingerprint unavailable; inspect retained backup")
		}
		if e = unchangedFile(j.Backup, *j.OldFile); e != nil && !os.IsNotExist(e) {
			return e
		}
		if e = os.Remove(j.Backup); e != nil && !os.IsNotExist(e) {
			return e
		}
	}
	if j.Staged != "" {
		if e = unchangedFile(j.Staged, j.File); e != nil && !os.IsNotExist(e) {
			return e
		}
		if e = os.Remove(j.Staged); e != nil && !os.IsNotExist(e) {
			return e
		}
	}
	return s.Store.Update(ctx, func(st *domain.State) error {
		delete(st.Journals, j.JobID)
		return nil
	})
}
func (s *Service) Recover(ctx context.Context) error {
	st, e := s.Store.Read(ctx)
	if e != nil {
		return e
	}
	for _, j := range st.Journals {
		s.Mutations.Lock()
		if j.Phase == "complete" {
			_ = s.cleanupJournalLocked(ctx, j)
		} else {
			_ = s.resumeJournal(ctx, j)
		}
		s.Mutations.Unlock()
	}
	return s.Store.Update(ctx, func(st *domain.State) error {
		for i := range st.Jobs {
			j := &st.Jobs[i]
			if active(j.State) {
				if _, ok := st.Journals[j.ID]; ok {
					finish(st, j.ID, "failed", "Interrupted finalization retained recoverable files; inspect storage and retry cleanup")
					continue
				}
				if j.State != "queued" {
					j.State = "queued"
					j.UpdatedAt = time.Now().UTC()
				}
			}
		}
		for i := range st.Discoveries {
			if st.Discoveries[i].State == "running" {
				st.Discoveries[i].State = "queued"
			}
		}
		for i := range st.Subscriptions {
			st.Subscriptions[i].Checking = false
		}
		return nil
	})
}

// resumeJournal is called while Mutations is held. Retained bytes never trigger a
// fresh download, and unknown staging contents are never removed automatically.
func (s *Service) resumeJournal(ctx context.Context, journal domain.Journal) error {
	if journal.Phase != "prepared" && journal.Phase != "ready" {
		return errors.New("unknown finalization phase; inspect retained journal")
	}
	if journal.Phase == "prepared" {
		if err := unchangedFile(journal.Staged, journal.File); err != nil {
			return errors.New("retained staging needs inspection before retry: " + err.Error())
		}
		snapshot, err := s.Store.Read(ctx)
		if err != nil {
			return err
		}
		mode := ""
		for _, job := range snapshot.Jobs {
			if job.ID == journal.JobID {
				mode = job.Recipe.Mode
			}
		}
		if mode == "" || s.Downloader == nil {
			return errors.New("retained staging cannot be validated; inspect configuration before retry")
		}
		if _, err = s.Downloader.Probe(ctx, journal.Staged, mode); err != nil {
			return err
		}
		journal.Phase = "ready"
		if err = s.Store.Update(ctx, func(st *domain.State) error { st.Journals[journal.JobID] = journal; return nil }); err != nil {
			return err
		}
	}
	return s.activateLocked(ctx, journal)
}
