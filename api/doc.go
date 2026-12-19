// Package api contains the typed CMAPI regular-user endpoints and models
// generated from the bundled OpenAPI specification. Prefer cmapi.NewClient
// for API-key authentication and secure redirect handling.
//
// Generated WithResponse methods return non-2xx HTTP responses without a Go
// error; inspect StatusCode and the corresponding JSON fields when using this
// package directly. Through cmapi.NewClient those same responses instead
// become *cmapi.HTTPError with a nil result, so the typed JSON error fields
// are only reachable via this package directly. Raw methods leave response
// body ownership to the caller.
package api

//go:generate python3 generate.py
