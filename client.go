// Package cmapi provides an API-key authenticated client for the Classmethod
// Members API (CMAPI). API calls run with the issuing Classmethod ID user's
// permissions. Swagger UI credentials are not API credentials.
//
// Client embeds the generated operation interfaces, providing every
// regular-user operation from the bundled specification. Use WithResponse
// methods for typed JSON, or
// raw methods for streaming downloads. Raw response bodies must be closed by
// the caller. Requests are never retried automatically, including writes, and
// pagination remains caller-controlled.
//
// Error model: every non-2xx response is converted to a *HTTPError and the
// operation returns a nil result. This is deliberate, so callers have exactly
// one error path; it also means the generated results' typed error fields
// (JSON400, JSON401, and so on) are never populated through this package.
// Inspect HTTPError.StatusCode, HTTPError.Problem, and HTTPError.Body
// instead, unmarshalling Body if a typed error payload is needed. A nil
// JSON200 with a nil error therefore means only a 2xx response without a
// JSON body of the expected shape.
//
// Clients can be shared between goroutines. The generated client's mutable
// internals (server, transport, request editors) are not exposed, so the
// authenticated transport cannot be reconfigured after creation.
package cmapi

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/digglife/cmapi-go/api"
)

// DefaultBaseURL is the production CMAPI v2 endpoint.
const DefaultBaseURL = "https://api.members.classmethod.net/v2"

// ErrUnsafeRedirect indicates a redirect to another origin. API keys must not
// be forwarded to other hosts, ports, or schemes.
var ErrUnsafeRedirect = errors.New("cmapi: refused cross-origin redirect")

// Client exposes all generated CMAPI operations with authenticated transport.
// Only the operation interfaces are embedded, not the generated struct, so
// its mutable configuration (server URL, HTTP doer, request editors) cannot
// be reached or changed through a Client.
type Client struct {
	api.ClientInterface
	api.ClientWithResponsesInterface
	doer *authenticatedDoer
}

// Do sends a custom request with API-key authentication, timeout, redirect
// protection, and HTTPError handling. The URL must be absolute and on the
// configured server's origin. The caller must close successful response bodies.
// This supports new endpoints before regenerating the typed API client.
func (c *Client) Do(req *http.Request) (*http.Response, error) {
	if c == nil || c.doer == nil {
		return nil, errors.New("cmapi: client must be constructed with NewClient")
	}
	if req == nil || req.URL == nil {
		return nil, errors.New("cmapi: request and url must not be nil")
	}
	return c.doer.Do(req)
}

type config struct {
	baseURL    string
	httpClient *http.Client
	userAgent  string
	timeout    time.Duration
	timeoutSet bool
}

// Option configures a Client before use.
type Option func(*config) error

// WithBaseURL overrides the server, preserving its path prefix. Plain HTTP
// is accepted only for loopback hosts (local testing), so an API key cannot
// be sent in cleartext to a remote host by mistake; use HTTPS otherwise.
func WithBaseURL(baseURL string) Option {
	return func(c *config) error {
		c.baseURL = baseURL
		return nil
	}
}

// WithTimeout sets a total time limit for each request, including reading
// the response body. It takes precedence over a Timeout configured on a
// client supplied with WithHTTPClient. Zero means no total limit. By default
// there is no total limit, so large streaming downloads are not cut off;
// connection setup and waiting for response headers are still bounded (see
// NewClient), and the request context bounds the rest.
func WithTimeout(timeout time.Duration) Option {
	return func(c *config) error {
		if timeout < 0 {
			return errors.New("cmapi: timeout must not be negative")
		}
		c.timeout = timeout
		c.timeoutSet = true
		return nil
	}
}

// WithHTTPClient supplies a custom client. Its configuration is copied so that
// secure redirect handling does not mutate the supplied client. Its Transport
// remains shared; configure it before creating clients. A zero Timeout on a
// supplied client means no timeout; use request contexts to bound such requests.
// Note that a nonzero Timeout also bounds streaming download bodies; prefer
// WithTimeout or per-request contexts when downloads must not be cut off.
func WithHTTPClient(client *http.Client) Option {
	return func(c *config) error {
		if client == nil {
			return errors.New("cmapi: http client must not be nil")
		}
		c.httpClient = client
		return nil
	}
}

// WithUserAgent overrides the identifying User-Agent header.
func WithUserAgent(userAgent string) Option {
	return func(c *config) error {
		if !validHeader(userAgent) {
			return errors.New("cmapi: invalid user agent")
		}
		c.userAgent = userAgent
		return nil
	}
}

// NewClient constructs a client using an API key issued for a Classmethod ID.
// By default there is no total request timeout, so streaming downloads of
// PDFs, CSVs, and ZIPs are not cut off mid-body; instead the default
// transport bounds connection setup (10s dial, 10s TLS handshake) and
// waiting for response headers (30s). Bound the total time per request with
// its context, or for all requests with WithTimeout. The API key is not
// validated against the remote service until an operation is called.
func NewClient(apiKey string, opts ...Option) (*Client, error) {
	if strings.TrimSpace(apiKey) == "" || !validHeader(apiKey) {
		return nil, errors.New("cmapi: api key must be nonempty and contain no control characters")
	}
	cfg := config{
		baseURL:    DefaultBaseURL,
		httpClient: &http.Client{Transport: defaultTransport()},
		userAgent:  "cmapi-go",
	}
	for _, opt := range opts {
		if opt == nil {
			return nil, errors.New("cmapi: option must not be nil")
		}
		if err := opt(&cfg); err != nil {
			return nil, err
		}
	}
	base, err := url.Parse(cfg.baseURL)
	if err != nil || base.Host == "" || base.Hostname() == "" ||
		(base.Scheme != "https" && base.Scheme != "http") ||
		base.User != nil || base.RawQuery != "" || base.ForceQuery || base.Fragment != "" || base.Opaque != "" {
		return nil, errors.New("cmapi: base url must be an absolute http(s) url without credentials, query, or fragment")
	}
	if base.Scheme == "http" && !isLoopbackHost(base.Hostname()) {
		return nil, errors.New("cmapi: plain http base url is only allowed for loopback hosts; use https")
	}
	httpClient := *cfg.httpClient
	if cfg.timeoutSet {
		httpClient.Timeout = cfg.timeout
	}
	originalRedirect := httpClient.CheckRedirect
	httpClient.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if !sameOrigin(base, req.URL) || req.URL.User != nil {
			return ErrUnsafeRedirect
		}
		if originalRedirect != nil {
			if err := originalRedirect(req, via); err != nil {
				return err
			}
		} else if len(via) >= 10 {
			return errors.New("cmapi: stopped after 10 redirects")
		}
		// Recheck after caller hooks, which may modify the redirect request.
		if !sameOrigin(base, req.URL) || req.URL.User != nil {
			return ErrUnsafeRedirect
		}
		req.Header.Set("X-API-KEY", apiKey)
		return nil
	}
	doer := &authenticatedDoer{
		client: &httpClient, base: base, apiKey: apiKey, userAgent: cfg.userAgent,
	}
	generated, err := api.NewClientWithResponses(strings.TrimRight(cfg.baseURL, "/"), api.WithHTTPClient(doer))
	if err != nil {
		return nil, fmt.Errorf("cmapi: create client: %w", err)
	}
	return &Client{
		ClientInterface:              generated,
		ClientWithResponsesInterface: generated,
		doer:                         doer,
	}, nil
}

// defaultTransport bounds connection setup and header waits without imposing
// a total deadline, so long streaming downloads can complete. The request
// context (or WithTimeout) bounds total time.
func defaultTransport() *http.Transport {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.DialContext = (&net.Dialer{
		Timeout:   10 * time.Second,
		KeepAlive: 30 * time.Second,
	}).DialContext
	transport.TLSHandshakeTimeout = 10 * time.Second
	transport.ResponseHeaderTimeout = 30 * time.Second
	transport.ExpectContinueTimeout = time.Second
	return transport
}

// isLoopbackHost reports whether hostname is localhost or a loopback IP,
// the only hosts a plain-HTTP base URL may target.
func isLoopbackHost(hostname string) bool {
	host := strings.TrimSuffix(strings.ToLower(hostname), ".")
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func validHeader(value string) bool {
	for i := range len(value) {
		if value[i] < 32 || value[i] == 127 {
			return false
		}
	}
	return true
}

// sameOrigin compares scheme, hostname, and effective port, so an explicit
// default port (https://host:443) matches the implicit one (https://host)
// and a trailing-dot hostname matches the bare name.
func sameOrigin(a, b *url.URL) bool {
	return strings.EqualFold(a.Scheme, b.Scheme) &&
		strings.EqualFold(normalizeHostname(a.Hostname()), normalizeHostname(b.Hostname())) &&
		effectivePort(a) == effectivePort(b)
}

func normalizeHostname(hostname string) string {
	return strings.TrimSuffix(hostname, ".")
}

func effectivePort(u *url.URL) string {
	if port := u.Port(); port != "" {
		return port
	}
	switch strings.ToLower(u.Scheme) {
	case "https":
		return "443"
	case "http":
		return "80"
	default:
		return ""
	}
}

type authenticatedDoer struct {
	client    *http.Client
	base      *url.URL
	apiKey    string
	userAgent string
}

func (d *authenticatedDoer) Do(req *http.Request) (*http.Response, error) {
	// Generated request editors cannot redirect the API key to another origin.
	if !sameOrigin(d.base, req.URL) || req.URL.User != nil {
		return nil, ErrUnsafeRedirect
	}
	req = req.Clone(req.Context())
	if req.Header == nil {
		req.Header = make(http.Header)
	}
	req.Header.Set("X-API-KEY", d.apiKey)
	req.Header.Set("User-Agent", d.userAgent)
	resp, err := d.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("cmapi: send request: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, readHTTPError(resp)
	}
	return resp, nil
}
