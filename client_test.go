package cmapi_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/digglife/cmapi-go"
	"github.com/digglife/cmapi-go/api"
)

func testClient(t *testing.T, handler http.HandlerFunc, opts ...cmapi.Option) *cmapi.Client {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	opts = append([]cmapi.Option{cmapi.WithBaseURL(server.URL + "/v2")}, opts...)
	client, err := cmapi.NewClient("test-key", opts...)
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func TestClient_GetMe(t *testing.T) {
	t.Parallel()
	client := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/v2/me" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("X-API-KEY") != "test-key" || r.Header.Get("User-Agent") != "test-agent" {
			t.Errorf("unexpected authentication or user agent")
		}
		if r.Header.Get("Authorization") != "" {
			t.Error("unexpected basic authentication")
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"userId":"user-123","email":null,"name":"Alice","mfa":false,"accessedAt":null,"authorities":[],"organizations":[]}`)
	}, cmapi.WithUserAgent("test-agent"))
	result, err := client.GetMeWithResponse(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if result.JSON200 == nil || result.JSON200.UserId != "user-123" || result.JSON200.Email != nil || result.JSON200.Mfa == nil || *result.JSON200.Mfa {
		t.Fatalf("unexpected result: %+v", result.JSON200)
	}
}

func TestClient_ListOrganizations(t *testing.T) {
	t.Parallel()
	page, size, q, sort := "2", "25", "組織 & example", "name,desc"
	client := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		values := r.URL.Query()
		if values.Get("page") != page || values.Get("size") != size || values.Get("q") != q || values.Get("sort") != sort {
			t.Errorf("unexpected query: %s", r.URL.RawQuery)
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"content":[{"id":7,"name":"Example","options":[1,"two"]}],"page":{"number":2,"size":25,"totalElements":26,"totalPages":2}}`)
	})
	result, err := client.ListOrganizationsWithResponse(t.Context(), &api.ListOrganizationsParams{
		Page: &page, Size: &size, Q: &q, Sort: &sort,
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.JSON200 == nil || len(result.JSON200.Content) != 1 || result.JSON200.Content[0].Id != 7 || result.JSON200.Page.TotalPages != 2 {
		t.Fatalf("unexpected result: %+v", result.JSON200)
	}
	options := result.JSON200.Content[0].Options
	if options == nil || string(*options) != `[1,"two"]` {
		t.Fatalf("arbitrary JSON options lost: %v", options)
	}
}

func TestClient_WriteAndNoContent(t *testing.T) {
	t.Parallel()
	var calls atomic.Int32
	client := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != http.MethodPut || r.URL.Path != "/v2/orgs/1/projects/2/name" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		if body["name"] != "Renamed" {
			t.Errorf("unexpected body: %v", body)
		}
		w.WriteHeader(http.StatusNoContent)
	})
	// The raw-body method also supports future fields without model changes.
	result, err := client.UpdateProjectNameWithBodyWithResponse(t.Context(), 1, 2, "application/json", strings.NewReader(`{"name":"Renamed"}`))
	if err != nil {
		t.Fatal(err)
	}
	if result.StatusCode() != http.StatusNoContent || calls.Load() != 1 {
		t.Fatal("unexpected status or retry")
	}
}

func TestClient_HTTPError(t *testing.T) {
	t.Parallel()
	for _, status := range []int{400, 401, 403, 404, 429, 500} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			t.Parallel()
			var calls atomic.Int32
			client := testClient(t, func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				w.Header().Set("Content-Type", "application/problem+json")
				w.Header().Set("Retry-After", "60")
				w.WriteHeader(status)
				fmt.Fprintf(w, `{"type":"about:blank","title":"Denied","status":%d,"detail":"secret-data"}`, status)
			})
			result, err := client.GetMeWithResponse(t.Context())
			var httpErr *cmapi.HTTPError
			if !errors.As(err, &httpErr) {
				t.Fatalf("expected HTTPError, got %v", err)
			}
			if result != nil || httpErr.StatusCode != status || httpErr.Problem == nil || httpErr.Problem.Detail != "secret-data" || httpErr.Header.Get("Retry-After") != "60" {
				t.Fatalf("unexpected error: %+v", httpErr)
			}
			if strings.Contains(err.Error(), "secret-data") || strings.Contains(err.Error(), "test-key") {
				t.Fatal("error exposes sensitive data")
			}
			if calls.Load() != 1 {
				t.Fatal("request was retried")
			}
		})
	}
}

func TestClient_ErrorBody(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, body string
		truncated  bool
	}{
		{"empty", "", false},
		{"non-json", "<html>error</html>", false},
		{"oversized", strings.Repeat("x", cmapi.MaxErrorBodyBytes+10), true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			client := testClient(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(502)
				fmt.Fprint(w, tt.body)
			})
			_, err := client.GetMeWithResponse(t.Context())
			var httpErr *cmapi.HTTPError
			if !errors.As(err, &httpErr) {
				t.Fatalf("expected HTTPError: %v", err)
			}
			if len(httpErr.Body) != min(len(tt.body), cmapi.MaxErrorBodyBytes) || httpErr.Truncated != tt.truncated || httpErr.Problem != nil {
				t.Fatalf("unexpected body capture: %+v", httpErr)
			}
		})
	}
}

func TestClient_Download(t *testing.T) {
	t.Parallel()
	pdf := "%PDF-1.7\nexample"
	client := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v2/orgs/1/invoices/invoice-2/download" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/pdf")
		fmt.Fprint(w, pdf)
	})
	typed, err := client.DownloadInvoiceWithResponse(t.Context(), 1, "invoice-2")
	if err != nil {
		t.Fatal(err)
	}
	if string(typed.Body) != pdf {
		t.Fatalf("unexpected download: %q", typed.Body)
	}
	raw, err := client.DownloadInvoice(t.Context(), 1, "invoice-2")
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Body.Close()
	body, err := io.ReadAll(raw.Body)
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != pdf {
		t.Fatalf("unexpected streaming download: %q", body)
	}
}

func TestClient_Redirects(t *testing.T) {
	t.Parallel()
	t.Run("same-origin", func(t *testing.T) {
		t.Parallel()
		client := testClient(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/v2/me" {
				http.Redirect(w, r, "/v2/target", http.StatusPermanentRedirect)
				return
			}
			if r.Header.Get("X-API-KEY") != "test-key" {
				t.Error("redirect lost API key")
			}
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"userId":"redirected"}`)
		})
		result, err := client.GetMeWithResponse(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if result.JSON200 == nil || result.JSON200.UserId != "redirected" {
			t.Fatal("redirect not followed")
		}
	})
	t.Run("cross-origin", func(t *testing.T) {
		t.Parallel()
		var leaked atomic.Bool
		target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { leaked.Store(true) }))
		defer target.Close()
		original := &http.Client{Timeout: time.Second}
		client := testClient(t, func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, target.URL, http.StatusFound)
		}, cmapi.WithHTTPClient(original))
		_, err := client.GetMeWithResponse(t.Context())
		if !errors.Is(err, cmapi.ErrUnsafeRedirect) {
			t.Fatalf("expected unsafe redirect error: %v", err)
		}
		if leaked.Load() {
			t.Fatal("request leaked to target")
		}
		if original.CheckRedirect != nil {
			t.Fatal("original client was mutated")
		}
	})
	t.Run("editor-cannot-leak-key", func(t *testing.T) {
		t.Parallel()
		client := testClient(t, func(w http.ResponseWriter, r *http.Request) { t.Error("request should not be sent") })
		_, err := client.GetMeWithResponse(t.Context(), func(ctx context.Context, req *http.Request) error {
			req.URL.Host = "example.invalid"
			return nil
		})
		if !errors.Is(err, cmapi.ErrUnsafeRedirect) {
			t.Fatalf("expected unsafe redirect error: %v", err)
		}
	})
	t.Run("caller-can-disable", func(t *testing.T) {
		t.Parallel()
		original := &http.Client{CheckRedirect: func(r *http.Request, via []*http.Request) error { return http.ErrUseLastResponse }}
		client := testClient(t, func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "/v2/target", http.StatusPermanentRedirect)
		}, cmapi.WithHTTPClient(original))
		_, err := client.GetMeWithResponse(t.Context())
		var httpErr *cmapi.HTTPError
		if !errors.As(err, &httpErr) || httpErr.StatusCode != 308 {
			t.Fatalf("unexpected redirect error: %v", err)
		}
	})
}

func TestClient_Context(t *testing.T) {
	t.Parallel()
	client := testClient(t, func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() })
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := client.GetMeWithResponse(ctx)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation: %v", err)
	}
	ctx, cancel = context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	_, err = client.GetMeWithResponse(ctx)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected timeout: %v", err)
	}
}

func TestNewClient_Validation(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, key string
		opts      []cmapi.Option
	}{
		{"empty-key", "", nil},
		{"whitespace-key", "  ", nil},
		{"header-injection", "secret\r\nX-Test: injected", nil},
		{"control-character", "secret\x00", nil},
		{"nil-option", "key", []cmapi.Option{nil}},
		{"nil-http-client", "key", []cmapi.Option{cmapi.WithHTTPClient(nil)}},
		{"relative-url", "key", []cmapi.Option{cmapi.WithBaseURL("/v2")}},
		{"wrong-scheme", "key", []cmapi.Option{cmapi.WithBaseURL("ftp://example.com")}},
		{"http-remote-host", "key", []cmapi.Option{cmapi.WithBaseURL("http://example.com/v2")}},
		{"http-remote-ip", "key", []cmapi.Option{cmapi.WithBaseURL("http://192.0.2.1/v2")}},
		{"url-credentials", "key", []cmapi.Option{cmapi.WithBaseURL("https://user:pass@example.com")}},
		{"url-query", "key", []cmapi.Option{cmapi.WithBaseURL("https://example.com/v2?a=b")}},
		{"url-fragment", "key", []cmapi.Option{cmapi.WithBaseURL("https://example.com/v2#fragment")}},
		{"invalid-url", "key", []cmapi.Option{cmapi.WithBaseURL("://bad")}},
		{"invalid-user-agent", "key", []cmapi.Option{cmapi.WithUserAgent("agent\n")}},
		{"negative-timeout", "key", []cmapi.Option{cmapi.WithTimeout(-time.Second)}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			client, err := cmapi.NewClient(tt.key, tt.opts...)
			if err == nil || client != nil {
				t.Fatal("expected validation error")
			}
			if tt.key != "" && strings.TrimSpace(tt.key) != "" && strings.Contains(err.Error(), tt.key) {
				t.Fatal("validation error exposes API key")
			}
		})
	}
	client, err := cmapi.NewClient("key")
	if err != nil {
		t.Fatal(err)
	}
	if client.ClientInterface == nil || client.ClientWithResponsesInterface == nil {
		t.Fatal("missing generated client")
	}
}

func TestNewClient_LoopbackHTTPBaseURL(t *testing.T) {
	t.Parallel()
	for _, baseURL := range []string{
		"http://localhost:8080/v2",
		"http://dev.localhost/v2",
		"http://127.0.0.1:8080/v2",
		"http://[::1]:8080/v2",
		"https://example.com/v2",
	} {
		if _, err := cmapi.NewClient("key", cmapi.WithBaseURL(baseURL)); err != nil {
			t.Errorf("%s rejected: %v", baseURL, err)
		}
	}
}

func TestClient_SlowDownloadBody(t *testing.T) {
	t.Parallel()
	// Headers arrive immediately; the body trickles. The default client must
	// not cut the download off, while WithTimeout bounds the whole request.
	handler := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/pdf")
		fmt.Fprint(w, "%PDF-")
		if flusher, ok := w.(http.Flusher); ok {
			flusher.Flush()
		}
		select {
		case <-time.After(300 * time.Millisecond):
		case <-r.Context().Done():
			return
		}
		fmt.Fprint(w, "rest")
	}

	client := testClient(t, handler)
	raw, err := client.DownloadInvoice(t.Context(), 1, "invoice-2")
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(raw.Body)
	raw.Body.Close()
	if err != nil {
		t.Fatalf("default client cut off slow download: %v", err)
	}
	if string(body) != "%PDF-rest" {
		t.Fatalf("unexpected download: %q", body)
	}

	limited := testClient(t, handler, cmapi.WithTimeout(50*time.Millisecond))
	raw, err = limited.DownloadInvoice(t.Context(), 1, "invoice-2")
	if err != nil {
		t.Fatal(err) // headers are fast; the limit hits during body read
	}
	_, err = io.ReadAll(raw.Body)
	raw.Body.Close()
	if err == nil {
		t.Fatal("WithTimeout did not bound the download body")
	}
}
