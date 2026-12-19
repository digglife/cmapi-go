package cmapi_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"

	"github.com/digglife/cmapi-go"
)

func ExampleNewClient() {
	// A local mock keeps this example executable without real credentials.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"userId":"example-user"}`)
	}))
	defer server.Close()

	client, err := cmapi.NewClient("example-api-key", cmapi.WithBaseURL(server.URL))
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
