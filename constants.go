package graphqlclient

import "time"

// Behavior values from @shopify/graphql-client (retry codes, wait, SDK headers).
const (
	minRetries    = 0
	maxRetriesCap = 3
	retryWaitTime = 1000 * time.Millisecond

	sdkVariantHeader  = "X-SDK-Variant"
	sdkVersionHeader  = "X-SDK-Version"
	defaultSDKVariant = "shopify-graphql-client-go"

	contentTypeJSON      = "application/json"
	contentTypeMultipart = "multipart/mixed"

	deprecationHeader = "X-Shopify-API-Deprecated-Reason"
)

// retriableStatusCodes are the HTTP statuses that trigger a retry (429, 503).
var retriableStatusCodes = map[int]bool{
	429: true,
	503: true,
}
