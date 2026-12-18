package cmpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
)

// MaxErrorBodyBytes bounds the captured body of an unsuccessful response.
const MaxErrorBodyBytes = 64 * 1024

// HTTPError describes an unsuccessful HTTP response, including permission
// failures (typically 401 or 403). Use errors.As to inspect it. Body and Header
// may contain sensitive data; Error deliberately excludes them and the URL.
// The response body has already been closed when this error is returned.
type HTTPError struct {
	StatusCode int
	Header     http.Header
	Body       []byte
	Truncated  bool
	Problem    *ProblemDetail
	// Cause records a failure to read or close the response body, if any.
	Cause error
}

// ProblemDetail is CMAPI's RFC 9457-style error document. Extension members
// remain available in HTTPError.Body, including undocumented fields.
type ProblemDetail struct {
	Type       string         `json:"type,omitempty"`
	Title      string         `json:"title,omitempty"`
	Status     int            `json:"status,omitzero"`
	Detail     string         `json:"detail,omitempty"`
	Instance   string         `json:"instance,omitempty"`
	Properties map[string]any `json:"properties,omitempty"`
}

func (e *HTTPError) Error() string {
	return fmt.Sprintf("cmpapi: http %d %s", e.StatusCode, http.StatusText(e.StatusCode))
}

// Unwrap exposes an error reading or closing the response body.
func (e *HTTPError) Unwrap() error { return e.Cause }

func readHTTPError(resp *http.Response) *HTTPError {
	body, err := io.ReadAll(io.LimitReader(resp.Body, MaxErrorBodyBytes+1))
	err = errors.Join(err, resp.Body.Close())
	result := &HTTPError{
		StatusCode: resp.StatusCode,
		Header:     resp.Header.Clone(),
		Body:       body,
		Cause:      err,
	}
	if len(body) > MaxErrorBodyBytes {
		result.Truncated = true
		result.Body = body[:MaxErrorBodyBytes]
	}
	var problem ProblemDetail
	if json.Unmarshal(result.Body, &problem) == nil &&
		(problem.Title != "" || problem.Type != "" || problem.Detail != "" || problem.Status != 0) {
		result.Problem = &problem
	}
	return result
}
