package httpapi

import (
	"bytes"
	"github.com/tendstead/gather/internal/downloader"
	"image"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"io"
	"net/http"
)

func (a *API) thumbnail(w http.ResponseWriter, r *http.Request) {
	select {
	case a.images <- struct{}{}:
		defer func() { <-a.images }()
	default:
		http.Error(w, "thumbnail queue busy", http.StatusTooManyRequests)
		return
	}
	u, e := downloader.ValidateURL(r.Context(), r.URL.Query().Get("url"))
	if e != nil {
		http.Error(w, "invalid thumbnail source", 400)
		return
	}
	req, e := http.NewRequestWithContext(r.Context(), "GET", u.String(), nil)
	if e != nil {
		http.Error(w, "invalid thumbnail source", 400)
		return
	}
	resp, e := downloader.PublicClient().Do(req)
	if e != nil {
		http.Error(w, "thumbnail unavailable", http.StatusBadGateway)
		return
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != 200 {
		http.Error(w, "thumbnail unavailable", http.StatusBadGateway)
		return
	}
	b, e := io.ReadAll(io.LimitReader(resp.Body, (4<<20)+1))
	if e != nil || len(b) > 4<<20 {
		http.Error(w, "thumbnail exceeds size limit", http.StatusRequestEntityTooLarge)
		return
	}
	cfg, _, e := image.DecodeConfig(bytes.NewReader(b))
	if e != nil || cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > 8000 || cfg.Height > 8000 || cfg.Width*cfg.Height > 20_000_000 {
		http.Error(w, "invalid thumbnail", http.StatusUnsupportedMediaType)
		return
	}
	src, _, e := image.Decode(bytes.NewReader(b))
	if e != nil {
		http.Error(w, "unsupported thumbnail", http.StatusUnsupportedMediaType)
		return
	}
	width := min(480, cfg.Width)
	height := max(1, cfg.Height*width/cfg.Width)
	dst := image.NewRGBA(image.Rect(0, 0, width, height))
	bounds := src.Bounds()
	for y := range height {
		for x := range width {
			dst.Set(x, y, src.At(bounds.Min.X+x*cfg.Width/width, bounds.Min.Y+y*cfg.Height/height))
		}
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	_ = jpeg.Encode(w, dst, &jpeg.Options{Quality: 80})
}
