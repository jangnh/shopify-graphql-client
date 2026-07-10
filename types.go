package graphqlclient

import (
	"encoding/json"
	"net/http"
)

// Options configures a Client. URL is required.
type Options struct {
	// URL is the GraphQL endpoint, e.g. https://shop.myshopify.com/admin/api/2026-04/graphql.json.
	URL string
	// Headers are sent on every request (e.g. the access-token header). Request-level
	// headers are merged over these.
	Headers http.Header
	// HTTPClient overrides the transport. Defaults to a client with a 30s timeout.
	HTTPClient *http.Client
	// Retries is the default retry count. Must be in [0,3]; New rejects
	// out-of-range values.
	Retries int
	// Logger, if set, receives log events. A nil Logger is a no-op.
	Logger Logger
	// SDKVariant/SDKVersion set the X-SDK-Variant / X-SDK-Version headers.
	SDKVariant string
	SDKVersion string
}

// RequestOptions overrides settings for a single request.
type RequestOptions struct {
	Variables map[string]any // GraphQL variables
	Headers   http.Header    // merged over the client headers (request wins)
	URL       string         // optional per-request endpoint override
	Retries   *int           // optional per-request retry override (nil = client default); must be in [0,3]
}

// Response is the normalized result of Request. Data holds the raw "data" object
// (decode it, or use the generic Request[T]); Extensions holds "extensions".
// GraphQL errors are returned as a GraphQLErrors error, not carried on this struct.
type Response struct {
	Data       json.RawMessage
	Extensions map[string]any
}

// TypedResponse is the result of the generic Request[T] helper.
type TypedResponse[T any] struct {
	Data       *T
	Extensions map[string]any
}

// Logger receives log events emitted during a request. A nil Logger is a no-op.
type Logger func(LogEvent)

// LogEvent is one of ResponseLog, RetryLog, or DeprecationLog.
type LogEvent interface{ isLogEvent() }

// ResponseLog is emitted for every HTTP response.
type ResponseLog struct {
	RequestURL string
	Response   *http.Response
}

// RetryLog is emitted before each retry.
type RetryLog struct {
	RequestURL   string
	LastResponse *http.Response // nil if the last attempt was a network error; its Body is already drained/closed
	Attempt      int            // zero-based attempt that just failed
	MaxRetries   int
}

// DeprecationLog is emitted when a response carries X-Shopify-API-Deprecated-Reason.
type DeprecationLog struct {
	RequestURL string
	Reason     string
}

func (ResponseLog) isLogEvent()    {}
func (RetryLog) isLogEvent()       {}
func (DeprecationLog) isLogEvent() {}
