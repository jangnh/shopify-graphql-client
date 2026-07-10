// Package graphqlclient is a small, dependency-free GraphQL client for Shopify,
// ported from @shopify/graphql-client (shopify-app-js).
//
// It is transport-only: it POSTs a GraphQL operation, retries on throttling
// (HTTP 429/503) and network errors, classifies responses, and emits log events.
// It knows nothing about Shopify auth, API versions, or query cost — those belong
// in a thin layer on top (e.g. a per-shop client factory that injects the
// X-Shopify-Access-Token header and the versioned URL).
//
// Two deliberate deviations from the JavaScript source, both correctness fixes:
//
//   - Retry-After is interpreted as SECONDS (and supports the HTTP-date form).
//     The JS sleeps parseInt(Retry-After) milliseconds.
//   - retries is honored exactly: retries=N performs at most N retries (N+1
//     attempts total). The JS has an off-by-one that performs one extra attempt.
package graphqlclient
