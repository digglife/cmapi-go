package cmpapi_test

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/digglife/go-cmapi"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type trackedBody struct {
	io.Reader
	closed   bool
	closeErr error
}

func (b *trackedBody) Close() error {
	b.closed = true
	return b.closeErr
}

type failedReader struct{ err error }

func (r failedReader) Read(p []byte) (int, error) { return 0, r.err }

func TestClient_ErrorClosesBody(t *testing.T) {
	t.Parallel()
	readErr := errors.New("read failed")
	closeErr := errors.New("close failed")
	for _, tt := range []struct {
		name                string
		reader              io.Reader
		closeErr            error
		wantRead, wantClose bool
	}{
		{"normal", strings.NewReader(`{"title":"Denied"}`), nil, false, false},
		{"read-and-close-failure", failedReader{readErr}, closeErr, true, true},
		{"close-failure", strings.NewReader("error"), closeErr, false, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			body := &trackedBody{Reader: tt.reader, closeErr: tt.closeErr}
			transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: 403, Header: http.Header{}, Body: body, Request: r}, nil
			})
			client, err := cmpapi.NewClient("test-key", cmpapi.WithHTTPClient(&http.Client{Transport: transport}))
			if err != nil {
				t.Fatal(err)
			}
			_, err = client.GetMeWithResponse(t.Context())
			var httpErr *cmpapi.HTTPError
			if !errors.As(err, &httpErr) {
				t.Fatalf("expected HTTPError: %v", err)
			}
			if !body.closed {
				t.Fatal("error response body not closed")
			}
			if errors.Is(err, readErr) != tt.wantRead || errors.Is(err, closeErr) != tt.wantClose {
				t.Fatalf("unexpected cause: %v", httpErr.Cause)
			}
		})
	}
}

func TestClient_ProductionURLAndCustomClient(t *testing.T) {
	t.Parallel()
	// A custom transport verifies the production URL without a live API call.
	original := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != cmpapi.DefaultBaseURL+"/me" {
			t.Errorf("unexpected URL: %s", r.URL)
		}
		if r.Header.Get("X-API-KEY") != "test-key" {
			t.Error("missing API key")
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"userId":"test"}`)), Request: r}, nil
	})}
	client, err := cmpapi.NewClient("test-key", cmpapi.WithHTTPClient(original))
	if err != nil {
		t.Fatal(err)
	}
	result, err := client.GetMeWithResponse(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if result.JSON200 == nil || result.JSON200.UserId != "test" {
		t.Fatal("unexpected result")
	}
	if original.Timeout != 0 || original.CheckRedirect != nil {
		t.Fatal("supplied client was modified")
	}
}
