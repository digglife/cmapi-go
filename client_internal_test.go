package cmapi

import (
	"testing"
	"time"
)

func TestDefaultTransportTimeouts(t *testing.T) {
	t.Parallel()
	transport := defaultTransport()
	if transport.DialContext == nil {
		t.Fatal("dial timeout not configured")
	}
	if transport.TLSHandshakeTimeout != 10*time.Second {
		t.Fatalf("unexpected TLS handshake timeout: %v", transport.TLSHandshakeTimeout)
	}
	if transport.ResponseHeaderTimeout != 30*time.Second {
		t.Fatalf("unexpected response header timeout: %v", transport.ResponseHeaderTimeout)
	}
}
