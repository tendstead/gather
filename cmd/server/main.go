package main

import (
	"github.com/tendstead/backend/metrics"

	"context"
	"embed"
	"encoding/json"
	"fmt"
	"github.com/tendstead/gather/internal/downloader"
	"github.com/tendstead/gather/internal/httpapi"
	"github.com/tendstead/gather/internal/jobs"
	"github.com/tendstead/gather/internal/library"
	"github.com/tendstead/gather/internal/store"
	"github.com/tendstead/gather/internal/tools"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"
)

//go:embed all:static
var static embed.FS

func env(k, fallback string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return fallback
}
func main() {
	if len(os.Args) > 1 && os.Args[1] == "--healthcheck" {
		client := &http.Client{Timeout: 3 * time.Second}
		resp, e := client.Get("http://127.0.0.1:" + env("PORT", "8080") + "/api/ready")
		if e != nil {
			os.Exit(1)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != 200 {
			os.Exit(1)
		}
		return
	}
	if e := run(); e != nil {
		log.Print(e)
		os.Exit(1)
	}
}
func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		return fmt.Errorf("DATABASE_URL is required")
	}
	data := env("DATA_DIR", "./data")
	tmp := env("TMP_DIR", filepath.Join(data, "tmp"))
	toolDir := env("TOOLS_DIR", filepath.Join(data, "tools"))
	for _, p := range []string{data, tmp, toolDir} {
		if e := os.MkdirAll(p, 0750); e != nil {
			return fmt.Errorf("application storage is not writable")
		}
	}
	roots := map[string]string{}
	if raw := os.Getenv("LIBRARY_ROOTS"); raw != "" {
		if e := json.Unmarshal([]byte(raw), &roots); e != nil {
			return fmt.Errorf("LIBRARY_ROOTS must be a JSON object mapping root names to absolute paths")
		}
	} else {
		p, e := filepath.Abs(filepath.Join(data, "library"))
		if e != nil {
			return e
		}
		if e = os.MkdirAll(p, 0750); e != nil {
			return e
		}
		marker, e := os.OpenFile(filepath.Join(p, ".gather-root"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0640)
		if e == nil {
			_ = marker.Close()
		} else if !os.IsExist(e) {
			return e
		}
		roots["media"] = p
	}
	for id, p := range roots {
		if id == "" || id != filepath.Base(id) || !filepath.IsAbs(p) {
			return fmt.Errorf("invalid LIBRARY_ROOTS entry")
		}
	}
	st, e := store.Open(ctx, dsn)
	if e != nil {
		return fmt.Errorf("database connection/migration failed: %w", e)
	}
	defer st.Close()
	release, e := st.Singleton(ctx)
	if e != nil {
		return e
	}
	defer release()
	proxy, e := downloader.StartProxy()
	if e != nil {
		return e
	}
	defer proxy.Close()
	tm, e := tools.New(toolDir, os.Getenv("YTDLP_BOOTSTRAP"), os.Getenv("YTDLP_BINARY"))
	if e != nil {
		return e
	}
	dl := &downloader.Downloader{Binary: tm.Binary, ProxyURL: proxy.URL, FFmpeg: env("FFMPEG_BINARY", "ffmpeg"), FFprobe: env("FFPROBE_BINARY", "ffprobe")}
	lib := library.New(roots, tmp)
	lib.FFprobe = dl.FFprobe
	svc := jobs.New(st, lib, dl, tm)
	if e = svc.Start(ctx); e != nil {
		return e
	}
	assets, e := fs.Sub(static, "static")
	if e != nil {
		return e
	}
	handler := httpapi.New(svc, assets)
	srv := &http.Server{Addr: net.JoinHostPort(env("BIND_ADDR", "127.0.0.1"), env("PORT", "8080")), Handler: handler, ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second, IdleTimeout: time.Minute, MaxHeaderBytes: 32 << 10}
	stopMetrics := metrics.Attach(srv, os.Getenv("TENDSTEAD_METRICS_ADDR"))
	defer stopMetrics()
	errs := make(chan error, 1)
	go func() { errs <- srv.ListenAndServe() }()
	log.Print("Gather service started")
	select {
	case e = <-errs:
		stop()
	case <-ctx.Done():
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdown)
	stop()
	svc.Wait()
	if e != nil && e != http.ErrServerClosed {
		return e
	}
	return nil
}
