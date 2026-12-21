package library

import (
	"github.com/tendstead/gather/internal/domain"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestDisconnectedRootPreservesPresence(t *testing.T) {
	dir := t.TempDir()
	m := New(map[string]string{"media": dir}, t.TempDir())
	st := domain.NewState()
	st.Files = append(st.Files, domain.File{ID: "one", RootID: "media", Path: filepath.Join(dir, "song.mp3"), Status: "present"})
	if err := m.Scan(&st); err != nil {
		t.Fatal(err)
	}
	if st.Files[0].Status != "unavailable" {
		t.Fatal("disconnected mount should be unavailable")
	}
	if err := os.WriteFile(filepath.Join(dir, ".gather-root"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := m.Scan(&st); err != nil {
		t.Fatal(err)
	}
	if st.Files[0].Status != "missing" {
		t.Fatal("confirmed connected absent file should be missing")
	}
}
func TestCollisionNeverOverwrites(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".gather-root"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "song.mp3"), []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	m := New(map[string]string{"media": dir}, t.TempDir())
	if _, err := m.Target("media", "song.mp3"); err != nil {
		t.Fatal(err)
	}
	if err := m.CheckVacant("media", "song.mp3"); err == nil {
		t.Fatal("accepted existing output")
	}
}

func TestScanImportsBoundedSidecarIdentity(t *testing.T) {
	dir := t.TempDir()
	for name, content := range map[string]string{
		".gather-root": "", "recording.mp3": "media bytes", "recording.info.json": `{"id":"abc123","extractor_key":"Youtube","webpage_url":"https://www.youtube.com/watch?v=abc123","title":"Source title","artist":"Source artist","duration":123.5,"_filename":"/unrelated/path","postprocessor_args":["dangerous"]}`,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	m := New(map[string]string{"media": dir}, t.TempDir())
	st := domain.NewState()
	if err := m.Scan(&st); err != nil {
		t.Fatal(err)
	}
	if len(st.Files) != 1 {
		t.Fatalf("unexpected imports: %+v", st.Files)
	}
	f := st.Files[0]
	if f.SourceID != "youtube:abc123" || f.SourceURL != "https://www.youtube.com/watch?v=abc123" || f.Title != "Source title" || f.Artist != "Source artist" || f.Duration != 123.5 || f.Path != filepath.Join(dir, "recording.mp3") {
		t.Fatalf("metadata not imported safely: %+v", f)
	}
}

func TestScanImportsEmbeddedIdentity(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".gather-root"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "recording.mp3")
	cmd := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "sine=frequency=440:duration=0.2", "-metadata", "title=Embedded title", "-metadata", "artist=Embedded artist", "-metadata", "comment=https://www.youtube.com/watch?v=embedded123", "-q:a", "0", path)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("fixture: %s %v", out, err)
	}
	m := New(map[string]string{"media": dir}, t.TempDir())
	st := domain.NewState()
	if err := m.Scan(&st); err != nil {
		t.Fatal(err)
	}
	if len(st.Files) != 1 || st.Files[0].SourceID != "youtube:embedded123" || st.Files[0].Title != "Embedded title" || st.Files[0].Artist != "Embedded artist" || st.Files[0].Duration <= 0 {
		t.Fatalf("embedded metadata not imported: %+v", st.Files)
	}
}

func TestScanIgnoresOversizedOrSymlinkedSidecar(t *testing.T) {
	for _, mode := range []string{"oversized", "symlink"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, ".gather-root"), nil, 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "recording.mp3"), []byte("media"), 0600); err != nil {
				t.Fatal(err)
			}
			sidecar := filepath.Join(dir, "recording.info.json")
			if mode == "oversized" {
				payload := `{"title":"untrusted","description":"` + strings.Repeat("x", 1<<20) + `"}`
				if err := os.WriteFile(sidecar, []byte(payload), 0600); err != nil {
					t.Fatal(err)
				}
			} else {
				outside := filepath.Join(t.TempDir(), "private.json")
				if err := os.WriteFile(outside, []byte(`{"title":"untrusted"}`), 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(outside, sidecar); err != nil {
					t.Fatal(err)
				}
			}
			st := domain.NewState()
			if err := New(map[string]string{"media": dir}, t.TempDir()).Scan(&st); err != nil {
				t.Fatal(err)
			}
			if len(st.Files) != 1 || st.Files[0].Title != "recording" {
				t.Fatalf("unsafe sidecar imported: %+v", st.Files)
			}
		})
	}
}

func TestScanEnrichesPreviouslyImportedFilenameOnlyRecord(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "recording.mp3")
	for name, content := range map[string]string{".gather-root": "", "recording.mp3": "media", "recording.info.json": `{"id":"known","extractor_key":"Youtube","title":"Source title"}`} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	st := domain.NewState()
	st.Files = append(st.Files, domain.File{ID: "existing", RootID: "media", Path: path, Title: "recording"})
	if err := New(map[string]string{"media": dir}, t.TempDir()).Scan(&st); err != nil {
		t.Fatal(err)
	}
	if len(st.Files) != 1 || st.Files[0].ID != "existing" || st.Files[0].SourceID != "youtube:known" {
		t.Fatalf("existing import not enriched: %+v", st.Files)
	}
}

func TestCheckSpaceRejectsImpossibleCopyWithoutAllocating(t *testing.T) {
	dir := t.TempDir()
	if err := CheckSpace(filepath.Join(dir, "future", "output.mp3"), math.MaxInt64); err == nil {
		t.Fatal("impossible copy admitted")
	}
	if err := CheckSpace(dir, 1); err != nil {
		t.Fatal(err)
	}
	if err := CheckSpace(dir, 0); err != nil {
		t.Fatal("unknown estimate should remain best-effort")
	}
}

func TestScanImportsARDCanonicalIdentity(t *testing.T) {
	const crid = "Y3JpZDovL2V4YW1wbGUvZXBpc29kZQ"
	const source = "https://www.ardmediathek.de/video/episode-title/wdr/" + crid
	for _, mode := range []string{"sidecar", "embedded"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, ".gather-root"), nil, 0600); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(dir, "episode.mp3")
			if mode == "sidecar" {
				if err := os.WriteFile(path, []byte("media"), 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, "episode.info.json"), []byte(`{"id":"12345","extractor_key":"ARDBetaMediathek","webpage_url":"`+source+`","title":"Episode"}`), 0600); err != nil {
					t.Fatal(err)
				}
			} else {
				cmd := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "sine=frequency=440:duration=0.2", "-metadata", "comment="+source, "-q:a", "0", path)
				if out, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("fixture: %s %v", out, err)
				}
			}
			st := domain.NewState()
			if err := New(map[string]string{"media": dir}, t.TempDir()).Scan(&st); err != nil {
				t.Fatal(err)
			}
			if len(st.Files) != 1 || st.Files[0].SourceID != "ardmediathek:"+crid || st.Files[0].SourceURL != source {
				t.Fatalf("ARD import lost canonical identity: %+v", st.Files)
			}
		})
	}
}
