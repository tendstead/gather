package tools

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestFailedUpdateKeepsWorkingTool(t *testing.T) {
	dir := t.TempDir()
	seed := filepath.Join(t.TempDir(), "yt-dlp")
	if err := os.WriteFile(seed, []byte("#!/bin/sh\ncase \"$*\" in *--version*) echo 2026.01.01; exit 0;; *) exit 1;; esac\n"), 0700); err != nil {
		t.Fatal(err)
	}
	m, e := New(dir, seed, "")
	if e != nil {
		t.Fatal(e)
	}
	before := m.Binary()
	if e = m.Update(context.Background(), "nightly", ""); e == nil {
		t.Fatal("failed update accepted")
	}
	if m.Binary() != before {
		t.Fatal("working tool changed")
	}
	if _, e = os.Stat(before); e != nil {
		t.Fatal(e)
	}
}

func TestNoopUpdatePreservesUsefulRollback(t *testing.T) {
	seed := filepath.Join(t.TempDir(), "yt-dlp")
	script := "#!/bin/sh\nversion=one\ncase \"$*\" in *--version*) echo $version;; *) sed 's/version=one/version=two/' \"$0\" > \"$0.new\" && chmod 750 \"$0.new\" && mv \"$0.new\" \"$0\";; esac\n"
	if err := os.WriteFile(seed, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	m, err := New(t.TempDir(), seed, "")
	if err != nil {
		t.Fatal(err)
	}
	original := m.Binary()
	if err = m.Update(context.Background(), "nightly", ""); err != nil {
		t.Fatal(err)
	}
	upgraded := m.Binary()
	if err = m.Update(context.Background(), "nightly", ""); err != nil {
		t.Fatal(err)
	}
	if m.Binary() != upgraded {
		t.Fatal("no-op update replaced current executable")
	}
	if err = m.Rollback(); err != nil {
		t.Fatal(err)
	}
	if m.Binary() != original || m.Status().Version != "one" {
		t.Fatal("no-op update destroyed rollback to original version")
	}
}

func TestFailedRollbackPersistenceKeepsWorkingSelection(t *testing.T) {
	previous := filepath.Join(t.TempDir(), "previous")
	if err := os.WriteFile(previous, []byte("#!/bin/sh\necho previous-version\n"), 0700); err != nil {
		t.Fatal(err)
	}
	invalidDir := filepath.Join(t.TempDir(), "not-a-directory")
	if err := os.WriteFile(invalidDir, []byte("occupied"), 0600); err != nil {
		t.Fatal(err)
	}
	m := &Manager{dir: invalidDir, state: persisted{Current: "current-binary", Previous: previous}}
	m.state.Status.Version = "current-version"
	before := m.state
	if err := m.Rollback(); err == nil {
		t.Fatal("rollback succeeded without durable selection")
	}
	if m.state != before {
		t.Fatalf("failed rollback changed the working in-memory selection: %+v", m.state)
	}
}
