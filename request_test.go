package cmpapi_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/digglife/go-cmapi"
)

func TestClient_Do(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-KEY") != "test-key" {
			t.Error("missing authentication")
		}
		if r.URL.Path != "/v2/new-endpoint" {
			t.Error("unexpected path")
		}
		w.WriteHeader(204)
	}))
	defer server.Close()
	client, err := cmpapi.NewClient("test-key", cmpapi.WithBaseURL(server.URL+"/v2"))
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequestWithContext(t.Context(), "GET", server.URL+"/v2/new-endpoint", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header = nil
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if err := resp.Body.Close(); err != nil {
		t.Fatal(err)
	}
	if req.Header != nil {
		t.Fatal("caller headers were mutated")
	}
	req.URL.Host = "example.invalid"
	if _, err := client.Do(req); !errors.Is(err, cmpapi.ErrUnsafeRedirect) {
		t.Fatalf("unsafe origin accepted: %v", err)
	}
	if _, err := client.Do(nil); err == nil {
		t.Fatal("nil request accepted")
	}
	var zero cmpapi.Client
	if _, err := zero.Do(req); err == nil {
		t.Fatal("zero client accepted")
	}
	if _, err := (*cmpapi.Client)(nil).Do(req); err == nil {
		t.Fatal("nil client accepted")
	}
}
