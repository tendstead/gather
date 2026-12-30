package downloader

import (
	"os/exec"
	"strings"
)

// Keep only the tail, where yt-dlp normally reports the final error. Never
// return or log these bytes: tool output can contain credentials and paths.
type stderrTail []byte

func (b *stderrTail) Write(p []byte) (int, error) {
	const limit = 16 << 10
	n := len(p)
	if n >= limit {
		*b = append((*b)[:0], p[n-limit:]...)
	} else {
		if excess := len(*b) + n - limit; excess > 0 {
			*b = (*b)[:copy(*b, (*b)[excess:])]
		}
		*b = append(*b, p...)
	}
	return n, nil
}

type ToolError struct {
	Code     string
	ExitCode int
	message  string
}

func (e *ToolError) Error() string { return e.message }

func classifyFailure(stderr stderrTail, cause error) *ToolError {
	exit, ok := cause.(*exec.ExitError)
	if !ok {
		return &ToolError{"execution", -1, "The media tool could not run successfully. Check the server installation and output limits."}
	}
	text := strings.ToLower(string(stderr))
	for _, rule := range []struct {
		code, message string
		markers       []string
	}{
		{"rate_limit", "The source is rate limiting requests. Wait before retrying.", []string{"http error 429", "too many requests", "rate limit exceeded"}},
		{"authentication", "The source requires sign-in or verification. Try a publicly accessible link.", []string{"sign in", "log in to", "login required", "authentication required", "http error 401", "private video", "members-only"}},
		{"format", "The requested format is unavailable. Try a different recipe.", []string{"requested format is not available", "requested format not available", "no video formats found", "no suitable formats"}},
		{"unsupported", "This link is unsupported. Check the source URL and downloader version.", []string{"unsupported url", "no suitable extractor"}},
		{"unavailable", "The media is unavailable. Check that the original link still works.", []string{"video unavailable", "video is unavailable", "has been removed", "http error 404", "not available in your country"}},
		{"forbidden", "The source denied access (HTTP 403). Check access and the downloader version.", []string{"http error 403", "403 forbidden"}},
		{"network", "Could not reach the source. Check the server connection before retrying.", []string{"timed out", "name resolution", "connection refused", "connection reset", "network is unreachable"}},
		{"storage", "The server is out of space. Free space before retrying.", []string{"no space left on device", "disk quota exceeded"}},
		{"processing", "Media processing failed. Check FFmpeg and the chosen recipe.", []string{"postprocessing:", "ffmpeg exited", "ffmpeg not found", "ffprobe and ffmpeg not found"}},
	} {
		for _, marker := range rule.markers {
			if strings.Contains(text, marker) {
				return &ToolError{rule.code, exit.ExitCode(), rule.message}
			}
		}
	}
	return &ToolError{"unknown", exit.ExitCode(), "The media tool failed. Check the source and downloader version before retrying."}
}
