package cmapi

import (
	"net/url"
	"testing"
	"time"
)

func TestSameOrigin(t *testing.T) {
	t.Parallel()
	tests := []struct {
		a, b string
		want bool
	}{
		{"https://example.com/v2", "https://example.com/other", true},
		{"https://example.com/v2", "https://example.com:443/other", true},
		{"https://example.com:443/v2", "https://example.com/other", true},
		{"http://127.0.0.1:8080/v2", "http://127.0.0.1:8080/other", true},
		{"http://example.com/v2", "http://example.com:80/other", true},
		{"https://example.com./v2", "https://example.com/other", true},
		{"https://EXAMPLE.com/v2", "https://example.com/other", true},
		{"https://example.com/v2", "https://example.com:8443/other", false},
		{"https://example.com/v2", "http://example.com/other", false},
		{"https://example.com/v2", "https://other.example.com/other", false},
		{"http://127.0.0.1:8080/v2", "http://127.0.0.1:9090/other", false},
	}
	for _, tt := range tests {
		a, err := url.Parse(tt.a)
		if err != nil {
			t.Fatal(err)
		}
		b, err := url.Parse(tt.b)
		if err != nil {
			t.Fatal(err)
		}
		if got := sameOrigin(a, b); got != tt.want {
			t.Errorf("sameOrigin(%s, %s) = %v, want %v", tt.a, tt.b, got, tt.want)
		}
	}
}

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
