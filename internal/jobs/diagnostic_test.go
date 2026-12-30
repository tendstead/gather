package jobs

import (
	"bytes"
	"context"
	"github.com/tendstead/gather/internal/downloader"
	"log/slog"
	"strings"
	"testing"
)

func TestLogFailureUsesOnlySafeFields(t *testing.T) {
	_, err := downloader.Run(context.Background(), "/bin/sh", []string{"-c", "echo 'HTTP Error 429 https://example.invalid/secret Cookie: secret /private/secret' >&2; exit 7"}, nil)
	for version, want := range map[string]string{"2026.10.26": "2026.10.26", "secret/path": "unknown"} {
		var buf bytes.Buffer
		logger := slog.New(slog.NewTextHandler(&buf, nil))
		code := logFailure(logger, "fixture", "download", version, err)
		if code != "rate_limit" || strings.Contains(buf.String(), "secret") {
			t.Fatal("incorrect or unsafe failure log")
		}
		for _, field := range []string{"job_id=fixture", "stage=download", "exit_code=7", "reason=rate_limit", "yt_dlp_version=" + want} {
			if !strings.Contains(buf.String(), field) {
				t.Errorf("missing %s", field)
			}
		}
	}
}
