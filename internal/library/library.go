package library

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"github.com/tendstead/gather/internal/domain"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

type Manager struct {
	Roots   map[string]string
	Tmp     string
	FFprobe string
}

func New(roots map[string]string, tmp string) *Manager { return &Manager{Roots: roots, Tmp: tmp} }
func (m *Manager) Available(id string) bool {
	r, ok := m.Roots[id]
	if !ok {
		return false
	}
	i, e := os.Lstat(filepath.Join(r, ".gather-root"))
	return e == nil && i.Mode().IsRegular()
}
func (m *Manager) RootsStatus() []domain.Root {
	out := []domain.Root{}
	for id, p := range m.Roots {
		a := m.Available(id)
		w := false
		if a {
			f, e := os.CreateTemp(p, ".gather-writecheck-")
			if e == nil {
				_ = f.Close()
				_ = os.Remove(f.Name())
				w = true
			}
		}
		out = append(out, domain.Root{ID: id, Name: id, Path: p, Available: a, Writable: w})
	}
	return out
}
func (m *Manager) Target(destination, name string) (string, error) {
	id, sub, _ := strings.Cut(destination, "/")
	if !m.Available(id) {
		return "", errors.New("destination mount is unavailable; check .gather-root marker")
	}
	if sub != "" {
		name = sub + "/" + name
	}
	return domain.Confined(m.Roots[id], name)
}
func (m *Manager) CheckVacant(destination, name string) error {
	p, e := m.Target(destination, name)
	if e != nil {
		return e
	}
	if _, e = os.Lstat(p); e == nil {
		return errors.New("destination already exists; choose another filename or destination")
	}
	if !os.IsNotExist(e) {
		return e
	}
	return nil
}
func (m *Manager) Path(f domain.File) (string, error) {
	if f.Temporary {
		rel, e := filepath.Rel(m.Tmp, f.Path)
		if e != nil {
			return "", e
		}
		return domain.Confined(m.Tmp, rel)
	}
	r, ok := m.Roots[f.RootID]
	if !ok || !m.Available(f.RootID) {
		return "", errors.New("library root is unavailable")
	}
	rel, e := filepath.Rel(r, f.Path)
	if e != nil {
		return "", e
	}
	return domain.Confined(r, rel)
}
func Hash(path string) (string, error) {
	f, e := os.Open(path)
	if e != nil {
		return "", e
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, e = io.Copy(h, f); e != nil {
		return "", e
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
func (m *Manager) Scan(st *domain.State) error {
	known := map[string]bool{}
	missing := map[string][]int{}
	for i := range st.Files {
		f := &st.Files[i]
		known[f.Path] = true
		if f.Temporary {
			continue
		}
		if !m.Available(f.RootID) {
			f.Status = "unavailable"
			continue
		}
		p, e := m.Path(*f)
		if e != nil {
			f.Status = "unavailable"
			continue
		}
		info, e := os.Stat(p)
		if e == nil && info.Mode().IsRegular() {
			f.Status = "present"
			changed := f.Size != info.Size() || !f.ModifiedAt.Equal(info.ModTime())
			f.Size = info.Size()
			if f.Hash == "" || changed {
				f.Hash, _ = Hash(p)
			}
			f.ModifiedAt = info.ModTime()
			if f.SourceID == "" {
				m.importMetadata(p, f)
			}
		} else if os.IsNotExist(e) {
			f.Status = "missing"
			if f.Hash != "" {
				missing[f.Hash] = append(missing[f.Hash], i)
			}
		} else {
			f.Status = "unavailable"
		}
	}
	for id, root := range m.Roots {
		if !m.Available(id) {
			continue
		}
		e := filepath.WalkDir(root, func(path string, d os.DirEntry, e error) error {
			if e != nil {
				return nil
			}
			if strings.HasPrefix(d.Name(), ".") && path != root {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if d.IsDir() || d.Type()&os.ModeSymlink != 0 || known[path] {
				return nil
			}
			ext := strings.ToLower(filepath.Ext(path))
			if !strings.Contains("|.mp3|.m4a|.flac|.ogg|.opus|.wav|.mp4|.mkv|.webm|.mov|", "|"+ext+"|") {
				return nil
			}
			info, e := d.Info()
			if e != nil || !info.Mode().IsRegular() {
				return nil
			}
			h, e := Hash(path)
			if e != nil {
				return nil
			}
			candidates := missing[h]
			if len(candidates) == 1 {
				f := &st.Files[candidates[0]]
				f.PathHistory = append(f.PathHistory, f.Path)
				f.Path = path
				f.Filename = d.Name()
				f.RootID = id
				f.Status = "present"
				f.Size = info.Size()
				delete(missing, h)
			} else {
				f := domain.File{ID: domain.ID(), Title: strings.TrimSuffix(d.Name(), ext), Filename: d.Name(), Path: path, RootID: id, Size: info.Size(), Status: "present", Hash: h, CompletedAt: time.Now().UTC(), ModifiedAt: info.ModTime()}
				m.importMetadata(path, &f)
				st.Files = append(st.Files, f)
			}
			known[path] = true
			return nil
		})
		if e != nil {
			return e
		}
	}
	return nil
}
func SyncDir(path string) error {
	d, e := os.Open(path)
	if e != nil {
		return e
	}
	defer func() { _ = d.Close() }()
	return d.Sync()
}
func CopyExclusive(src, dst string) error {
	in, e := os.Open(src)
	if e != nil {
		return e
	}
	defer func() { _ = in.Close() }()
	out, e := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0640)
	if e != nil {
		return e
	}
	ok := false
	defer func() {
		_ = out.Close()
		if !ok {
			_ = os.Remove(dst)
		}
	}()
	_, e = io.Copy(out, in)
	if e == nil {
		e = out.Sync()
	}
	if e == nil {
		e = out.Close()
	}
	if e != nil {
		return e
	}
	if i, e := in.Stat(); e == nil {
		_ = os.Chtimes(dst, i.ModTime(), i.ModTime())
	}
	ok = true
	return SyncDir(filepath.Dir(dst))
}
func Mutable(path string, st domain.State, ownID string) error {
	i, e := os.Stat(path)
	if e != nil {
		return e
	}
	if s, ok := i.Sys().(*syscall.Stat_t); ok && s.Nlink > 1 {
		return errors.New("file has hard links; resolve aliases before editing")
	}
	for _, f := range st.Files {
		if f.ID == ownID || f.Status != "present" {
			continue
		}
		j, e := os.Stat(f.Path)
		if e == nil && os.SameFile(i, j) {
			return fmt.Errorf("file is shared by another library output")
		}
	}
	return nil
}

// CheckSpace is an advisory check of current unprivileged free space. Estimates
// may be unknown and other writers can consume space after the check; writes
// and durable finalization still report their actual errors.
func CheckSpace(path string, requiredBytes int64) error {
	if requiredBytes < 0 {
		return errors.New("invalid storage size estimate")
	}
	if requiredBytes == 0 {
		return nil
	}
	var fs syscall.Statfs_t
	for {
		err := syscall.Statfs(path, &fs)
		if err == nil {
			break
		}
		if !os.IsNotExist(err) {
			return errors.New("storage capacity could not be checked")
		}
		parent := filepath.Dir(path)
		if parent == path {
			return errors.New("storage capacity could not be checked")
		}
		path = parent
	}
	if fs.Bsize <= 0 {
		return errors.New("storage capacity could not be checked")
	}
	blockSize := uint64(fs.Bsize)
	blocks := uint64(requiredBytes) / blockSize
	if uint64(requiredBytes)%blockSize != 0 {
		blocks++
	}
	if blocks > fs.Bavail {
		return errors.New("insufficient available storage space; free space before retrying")
	}
	return nil
}
