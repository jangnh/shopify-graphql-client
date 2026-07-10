package graphqlclient

import (
	"fmt"
	"net/http"
)

// HTTPError is returned when the server responds with a non-2xx status.
type HTTPError struct {
	StatusCode int
	Status     string
	Body       []byte
	Response   *http.Response // body already consumed
}

func (e *HTTPError) Error() string {
	return fmt.Sprintf("graphqlclient: unexpected HTTP status %s", e.Status)
}

// UnexpectedContentTypeError is returned when the response is not JSON (or
// multipart/mixed for @defer).
type UnexpectedContentTypeError struct {
	ContentType string
}

func (e *UnexpectedContentTypeError) Error() string {
	return fmt.Sprintf("graphqlclient: unexpected Content-Type %q", e.ContentType)
}

// EmptyResponseError is returned when a 2xx response contains neither "data" nor
// "errors".
type EmptyResponseError struct{}

func (e *EmptyResponseError) Error() string {
	return "graphqlclient: response contained neither data nor errors"
}

// GraphQLError is a single entry from a GraphQL response's "errors" array.
type GraphQLError struct {
	Message    string                 `json:"message"`
	Locations  []GraphQLErrorLocation `json:"locations,omitempty"`
	Path       []any                  `json:"path,omitempty"`
	Extensions map[string]any         `json:"extensions,omitempty"`
}

// GraphQLErrorLocation is a source position in a GraphQL error.
type GraphQLErrorLocation struct {
	Line   int `json:"line"`
	Column int `json:"column"`
}

// GraphQLErrors is returned when the response body carries one or more GraphQL
// errors. When the server also returned partial data, Request/Request[T] return
// both the (partial) response and this error — check with errors.As.
type GraphQLErrors []GraphQLError

func (e GraphQLErrors) Error() string {
	switch len(e) {
	case 0:
		return "graphqlclient: graphql error"
	case 1:
		return "graphqlclient: " + e[0].Message
	default:
		return fmt.Sprintf("graphqlclient: %d graphql errors (first: %s)", len(e), e[0].Message)
	}
}

// MaxRetriesError is returned when the request could not complete due to a
// network/transport error that persisted after all retries. (A retriable HTTP
// status that survives all retries is returned as an *HTTPError, not this.)
type MaxRetriesError struct {
	Retries    int
	LastStatus int
	Err        error
}

func (e *MaxRetriesError) Error() string {
	if e.Retries > 0 {
		return fmt.Sprintf("graphqlclient: giving up after %d retries: %v", e.Retries, e.Err)
	}
	return fmt.Sprintf("graphqlclient: request failed: %v", e.Err)
}

func (e *MaxRetriesError) Unwrap() error { return e.Err }
