package downloader

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestSafeToolDiagnostics(t *testing.T) {
	for input, code := range map[string]string{
		"HTTP Error 429: Too Many Requests": "rate_limit",
		"Sign in to confirm your age":       "authentication",
		"Requested format is not available": "format",
		"Video unavailable":                 "unavailable",
		"Unsupported URL":                   "unsupported",
		"HTTP Error 403":                    "forbidden",
		"Connection timed out":              "network",
		"No space left on device":           "storage",
		"Postprocessing: failed":            "processing",
		"not a known diagnostic":            "unknown",
	} {
		_, err := Run(context.Background(), "/bin/sh", []string{"-c", `printf '%s' "$1" >&2; exit 7`, "test", input + " https://user:secret@example.invalid/?token=secret Cookie: secret /private/secret"}, nil)
		var tool *ToolError
		if !errors.As(err, &tool) || tool.Code != code || tool.ExitCode != 7 || strings.Contains(err.Error(), "secret") {
			t.Fatalf("%s: unexpected diagnostic %+v", code, err)
		}
	}
}

func TestStderrTail(t *testing.T) {
	var tail stderrTail
	for _, chunk := range []string{strings.Repeat("x", 32768), "last ", "error"} {
		n, err := tail.Write([]byte(chunk))
		if err != nil || n != len(chunk) {
			t.Fatal(n, err)
		}
	}
	if len(tail) != 16384 || !strings.HasSuffix(string(tail), "last error") {
		t.Fatal("incorrect stderr tail")
	}
}
