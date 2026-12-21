package downloader

import (
	"context"
	"net"
	"testing"
)

func TestPublicURLRejectsPrivateAndCredentials(t *testing.T) {
	for _, u := range []string{"file:///etc/passwd", "http://127.0.0.1/x", "http://169.254.169.254/", "http://[::1]/", "https://user:pass@example.com/"} {
		if _, e := ValidateURL(context.Background(), u); e == nil {
			t.Fatalf("accepted %s", u)
		}
	}
}
func TestProxyBlocksPrivateConnect(t *testing.T) {
	if PublicIP(net.ParseIP("192.168.1.1")) || PublicIP(net.ParseIP("100.64.0.1")) || PublicIP(net.ParseIP("::ffff:127.0.0.1")) {
		t.Fatal("private egress allowed")
	}
}
