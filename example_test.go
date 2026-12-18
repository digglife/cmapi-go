package cmpapi_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"

	"github.com/digglife/go-cmapi"
)

func ExampleNewClient() {
	// A local mock keeps this example executable without real credentials.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"userId":"example-user"}`)
	}))
	defer server.Close()

	client, err := cmpapi.NewClient("example-api-key", cmpapi.WithBaseURL(server.URL))
	if err != nil {
		panic(err)
	}
	response, err := client.GetMeWithResponse(context.Background())
	if err != nil {
		panic(err)
	}
	if response.JSON200 == nil {
		panic("unexpected response")
	}
	fmt.Println(response.JSON200.UserId)
	// Output: example-user
}
