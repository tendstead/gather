package downloader

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"
)

var reserved = []netip.Prefix{netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"), netip.MustParsePrefix("192.0.0.0/24"), netip.MustParsePrefix("192.0.2.0/24"), netip.MustParsePrefix("198.18.0.0/15"), netip.MustParsePrefix("198.51.100.0/24"), netip.MustParsePrefix("203.0.113.0/24"), netip.MustParsePrefix("240.0.0.0/4"), netip.MustParsePrefix("2001:db8::/32")}

func PublicIP(ip net.IP) bool {
	a, ok := netip.AddrFromSlice(ip)
	if !ok {
		return false
	}
	a = a.Unmap()
	if !a.IsGlobalUnicast() || a.IsPrivate() || a.IsLoopback() || a.IsLinkLocalUnicast() {
		return false
	}
	for _, p := range reserved {
		if p.Contains(a) {
			return false
		}
	}
	return true
}
func ValidateURL(ctx context.Context, raw string) (*url.URL, error) {
	u, e := url.Parse(raw)
	if e != nil || u.Hostname() == "" || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil {
		return nil, errors.New("a public HTTP(S) URL without credentials is required")
	}
	if _, e = resolvePublic(ctx, u.Hostname()); e != nil {
		return nil, e
	}
	return u, nil
}
func resolvePublic(ctx context.Context, host string) ([]net.IP, error) {
	ips, e := net.DefaultResolver.LookupIP(ctx, "ip", host)
	if e != nil {
		return nil, errors.New("source hostname could not be resolved")
	}
	if len(ips) == 0 {
		return nil, errors.New("source hostname has no address")
	}
	for _, ip := range ips {
		if !PublicIP(ip) {
			return nil, errors.New("private, local and reserved network destinations are blocked")
		}
	}
	return ips, nil
}
func publicDial(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, e := net.SplitHostPort(address)
	if e != nil {
		return nil, e
	}
	if port != "80" && port != "443" {
		return nil, errors.New("only public HTTP/HTTPS ports are allowed")
	}
	ips, e := resolvePublic(ctx, host)
	if e != nil {
		return nil, e
	}
	d := net.Dialer{Timeout: 20 * time.Second}
	var last error
	for _, ip := range ips {
		c, e := d.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		if e == nil {
			return c, nil
		}
		last = e
	}
	return nil, last
}
func PublicClient() *http.Client {
	return &http.Client{Timeout: 30 * time.Second, Transport: &http.Transport{DialContext: publicDial, MaxIdleConns: 8, IdleConnTimeout: time.Minute}, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if len(via) > 5 {
			return errors.New("too many redirects")
		}
		_, e := ValidateURL(r.Context(), r.URL.String())
		return e
	}}
}

type Proxy struct {
	server *http.Server
	URL    string
}

func StartProxy() (*Proxy, error) {
	ln, e := net.Listen("tcp", "127.0.0.1:0")
	if e != nil {
		return nil, e
	}
	p := &Proxy{URL: "http://" + ln.Addr().String()}
	tr := &http.Transport{DialContext: publicDial}
	p.server = &http.Server{ReadHeaderTimeout: 10 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "CONNECT" {
			if strings.ContainsAny(r.Host, "/@\\") {
				http.Error(w, "blocked", http.StatusForbidden)
				return
			}
			up, e := publicDial(r.Context(), "tcp", r.Host)
			if e != nil {
				http.Error(w, "destination blocked", http.StatusForbidden)
				return
			}
			h, ok := w.(http.Hijacker)
			if !ok {
				_ = up.Close()
				return
			}
			down, buf, e := h.Hijack()
			if e != nil {
				_ = up.Close()
				return
			}
			_, _ = fmt.Fprint(buf, "HTTP/1.1 200 Connection Established\r\n\r\n")
			_ = buf.Flush()
			deadline := time.Now().Add(6 * time.Hour)
			_ = down.SetDeadline(deadline)
			_ = up.SetDeadline(deadline)
			go func() {
				defer func() { _ = down.Close() }()
				defer func() { _ = up.Close() }()
				done := make(chan struct{})
				go func() {
					_, _ = io.Copy(up, buf)
					if c, ok := up.(*net.TCPConn); ok {
						_ = c.CloseWrite()
					}
					close(done)
				}()
				_, _ = io.Copy(down, up)
				<-done
			}()
			return
		}
		if _, e := ValidateURL(r.Context(), r.URL.String()); e != nil {
			http.Error(w, "destination blocked", http.StatusForbidden)
			return
		}
		r.RequestURI = ""
		r.Header.Del("Proxy-Authorization")
		resp, e := tr.RoundTrip(r)
		if e != nil {
			http.Error(w, "upstream unavailable", http.StatusBadGateway)
			return
		}
		defer func() { _ = resp.Body.Close() }()
		for k, v := range resp.Header {
			for _, x := range v {
				w.Header().Add(k, x)
			}
		}
		w.WriteHeader(resp.StatusCode)
		_, _ = io.Copy(w, resp.Body)
	})}
	go func() { _ = p.server.Serve(ln) }()
	return p, nil
}
func (p *Proxy) Close() {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_ = p.server.Shutdown(ctx)
}
