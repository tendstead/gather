package downloader

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/tendstead/gather/internal/domain"
	"math"
)

// SizeEstimate separates source transfer bytes from the resulting library file.
// Zero means unknown, never a zero-cost download. Container overhead is approximate.
type SizeEstimate struct {
	NetworkBytes int64
	OutputBytes  int64
	Approximate  bool
}
type sizeMetadata struct {
	Filesize    int64          `json:"filesize"`
	Approximate int64          `json:"filesize_approx"`
	Bitrate     float64        `json:"tbr"`
	Duration    float64        `json:"duration"`
	Formats     []sizeMetadata `json:"requested_formats"`
}

func (m sizeMetadata) bytes(duration float64) (int64, bool) {
	if len(m.Formats) > 0 {
		var total int64
		approximate := false
		for _, f := range m.Formats {
			n, a := f.bytes(duration)
			if n == 0 {
				return 0, true
			}
			if n > math.MaxInt64-total {
				return 0, true
			}
			total += n
			approximate = approximate || a
		}
		return total, approximate
	}
	if m.Filesize > 0 {
		return m.Filesize, false
	}
	if m.Approximate > 0 {
		return m.Approximate, true
	}
	if m.Duration > 0 {
		duration = m.Duration
	}
	n := m.Bitrate * 1000 * duration / 8
	if n > 0 && n < math.MaxInt64 && !math.IsNaN(n) {
		return int64(n), true
	}
	return 0, true
}
func (d *Downloader) Estimate(ctx context.Context, u string, r domain.Recipe) (SizeEstimate, error) {
	if _, err := ValidateURL(ctx, u); err != nil {
		return SizeEstimate{}, err
	}
	if d.Binary == nil || d.Binary() == "" {
		return SizeEstimate{}, errors.New("downloader unavailable")
	}
	format := "bv*+ba/b"
	if r.Mode == "audio" {
		format = "bestaudio/best"
	}
	args := append(d.args(), "--dump-single-json", "--skip-download", "--no-playlist", "--format", format, "--", u)
	raw, err := Run(ctx, d.Binary(), args, d.env())
	if err != nil {
		return SizeEstimate{}, err
	}
	var m sizeMetadata
	if err = json.Unmarshal(raw, &m); err != nil {
		return SizeEstimate{}, errors.New("invalid size metadata")
	}
	network, approximate := m.bytes(m.Duration)
	out := network
	if r.Mode == "audio" {
		// LAME VBR target averages, not hard limits; content changes the actual bitrate.
		rates := []float64{245, 225, 190, 175, 165, 130, 115, 100, 85, 65}
		quality := r.AudioQuality
		if quality < 0 || quality >= len(rates) {
			return SizeEstimate{}, errors.New("invalid audio quality")
		}
		n := m.Duration * rates[quality] * 1000 / 8
		out = 0
		if n > 0 && n < math.MaxInt64 && !math.IsNaN(n) {
			out = int64(n)
		}
		approximate = true
	}
	return SizeEstimate{NetworkBytes: network, OutputBytes: out, Approximate: approximate}, nil
}
