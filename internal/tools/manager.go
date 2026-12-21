// Package tools keeps immutable executable versions. Updating a staged trusted
// official yt-dlp uses its upstream updater/signature verification; activation
// only changes a pointer for future subprocesses, preserving running versions.
package tools

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/tendstead/gather/internal/domain"
	"github.com/tendstead/gather/internal/downloader"
	"github.com/tendstead/gather/internal/library"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type persisted struct {
	Current  string            `json:"current"`
	Previous string            `json:"previous"`
	Status   domain.ToolStatus `json:"status"`
}
type Manager struct {
	mu       sync.Mutex
	update   sync.Mutex
	dir      string
	override string
	state    persisted
}

func New(dir, seed, override string) (*Manager, error) {
	if e := os.MkdirAll(dir, 0750); e != nil {
		return nil, e
	}
	m := &Manager{dir: dir, override: override, state: persisted{Status: domain.ToolStatus{Version: "unavailable", Channel: "nightly"}}}
	if b, e := os.ReadFile(filepath.Join(dir, "state.json")); e == nil {
		_ = json.Unmarshal(b, &m.state)
		m.state.Status.Updating = false
	}
	if override != "" {
		m.state.Status.Version = "test override"
		return m, nil
	}
	if m.state.Current == "" && seed != "" {
		p := filepath.Join(dir, "yt-dlp-"+domain.ID())
		if e := library.CopyExclusive(seed, p); e != nil {
			return nil, e
		}
		if e := os.Chmod(p, 0750); e != nil {
			return nil, e
		}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		b, e := downloader.Run(ctx, p, []string{"--version"}, nil)
		if e != nil {
			return nil, errors.New("trusted yt-dlp bootstrap failed version check")
		}
		m.state.Current = p
		m.state.Status.Version = strings.TrimSpace(string(b))
		if e = m.save(); e != nil {
			return nil, e
		}
	}
	return m, nil
}
func (m *Manager) save() error {
	b, e := json.Marshal(m.state)
	if e != nil {
		return e
	}
	p := filepath.Join(m.dir, "state.json.new")
	f, e := os.OpenFile(p, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0640)
	if e != nil {
		return e
	}
	_, e = f.Write(b)
	if e == nil {
		e = f.Sync()
	}
	_ = f.Close()
	if e != nil {
		return e
	}
	if e = os.Rename(p, filepath.Join(m.dir, "state.json")); e != nil {
		return e
	}
	return library.SyncDir(m.dir)
}
func (m *Manager) Binary() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.override != "" {
		return m.override
	}
	return m.state.Current
}
func (m *Manager) Status() domain.ToolStatus { m.mu.Lock(); defer m.mu.Unlock(); return m.state.Status }
func (m *Manager) Update(ctx context.Context, channel, proxy string) (err error) {
	if !m.update.TryLock() {
		return errors.New("tool update is already in progress")
	}
	defer m.update.Unlock()
	if channel != "nightly" && channel != "stable" {
		return errors.New("channel must be nightly or stable")
	}
	m.mu.Lock()
	if m.override != "" || m.state.Current == "" {
		m.mu.Unlock()
		return errors.New("managed updater needs an official bootstrap executable")
	}
	current := m.state.Current
	m.state.Status.Updating = true
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		m.state.Status.Updating = false
		if err != nil {
			m.state.Status.Error = "Update failed; the working version was retained"
		}
		_ = m.save()
	}()
	staged := filepath.Join(m.dir, "yt-dlp-"+domain.ID())
	if err = library.CopyExclusive(current, staged); err != nil {
		return err
	}
	if err = os.Chmod(staged, 0750); err != nil {
		return err
	}
	activated := false
	defer func() {
		if !activated {
			_ = os.Remove(staged)
		}
	}()
	args := []string{"--ignore-config", "--no-cache-dir", "--proxy", proxy, "--update-to", channel}
	if _, err = downloader.Run(ctx, staged, args, nil); err != nil {
		return err
	}
	var b []byte
	b, err = downloader.Run(ctx, staged, []string{"--version"}, nil)
	if err != nil {
		return err
	}
	version := strings.TrimSpace(string(b))
	if version == "" || len(version) > 100 || strings.ContainsAny(version, "\r\n") {
		return errors.New("invalid updated tool version")
	}
	m.mu.Lock()
	before := m.state
	changed := version != m.state.Status.Version
	if changed {
		m.state.Previous = current
		m.state.Current = staged
		m.state.Status.Version = version
	}
	m.state.Status.Channel = channel
	now := time.Now().UTC()
	m.state.Status.LastUpdate = &now
	m.state.Status.Error = ""
	err = m.save()
	if err != nil {
		m.state = before
	} else {
		activated = changed
	}
	m.mu.Unlock()
	return err
}
func (m *Manager) Rollback() error {
	if !m.update.TryLock() {
		return errors.New("tool update is in progress")
	}
	defer m.update.Unlock()
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.override != "" || m.state.Previous == "" {
		return errors.New("no rollback version is available")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	b, e := downloader.Run(ctx, m.state.Previous, []string{"--version"}, nil)
	if e != nil {
		return e
	}
	before := m.state
	m.state.Current, m.state.Previous = m.state.Previous, m.state.Current
	m.state.Status.Version = strings.TrimSpace(string(b))
	m.state.Status.Error = ""
	if e = m.save(); e != nil {
		m.state = before
		return e
	}
	return nil
}
