package graphqlclient

import (
	"net/http"
	"time"
)

// Behavior values from @shopify/graphql-client (retry codes, wait, SDK headers).
const (
	minRetries    = 0
	maxRetriesCap = 3
	retryWaitTime = time.Second

	sdkVariantHeader  = "X-SDK-Variant"
	sdkVersionHeader  = "X-SDK-Version"
	defaultSDKVariant = "shopify-graphql-client-go"

	contentTypeJSON      = "application/json"
	contentTypeMultipart = "multipart/mixed"

	deprecationHeader = "X-Shopify-API-Deprecated-Reason"
)

// retriableStatusCodes are the HTTP statuses that trigger a retry.
var retriableStatusCodes = map[int]bool{
	http.StatusTooManyRequests:    true, // 429
	http.StatusServiceUnavailable: true, // 503
}
