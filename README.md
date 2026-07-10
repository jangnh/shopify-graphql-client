# shopify-graphql-client (Go)

A small, **dependency-free** GraphQL client for Shopify — a Go port of
[`@shopify/graphql-client`](https://github.com/Shopify/shopify-app-js/tree/main/packages/api-clients/graphql-client).

It is **transport-only**: POST a GraphQL operation, retry on throttling (HTTP 429/503) and network
errors, classify the response, and emit log events. It knows nothing about Shopify auth, API versions, or
query cost — put those in a thin layer on top (e.g. a per-shop factory that injects the
`X-Shopify-Access-Token` header and the versioned URL).

```go
import graphqlclient "github.com/giangnh/shopify-graphql-client"
```

## Quickstart

```go
c, err := graphqlclient.New(graphqlclient.Options{
    URL:     "https://shop.myshopify.com/admin/api/2026-04/graphql.json",
    Headers: map[string][]string{"X-Shopify-Access-Token": {token}},
    Retries: 2,
})

// Typed:
type data struct{ Shop struct{ Name string } `json:"shop"` }
res, err := graphqlclient.Request[data](ctx, c, `{ shop { name } }`, nil)
if err != nil {
    var ge graphqlclient.GraphQLErrors
    if errors.As(err, &ge) { /* GraphQL errors; res may hold partial data */ }
    // else: *HTTPError, *UnexpectedContentTypeError, *EmptyResponseError, *MaxRetriesError
}
if res != nil { fmt.Println(res.Data.Shop.Name) }

// Raw response (you own Body):
resp, err := c.Fetch(ctx, `{ shop { name } }`, nil)

// Untyped normalized:
r, err := c.Request(ctx, `mutation(...) {...}`, &graphqlclient.RequestOptions{
    Variables: map[string]any{"id": "gid://shopify/Product/1"},
})
```

## Error model (idiomatic Go — typed errors, `errors.As`)

All failures are Go `error` values:

- `GraphQLErrors` (`[]GraphQLError`) — GraphQL errors in the body; **partial `data` is still returned**.
- `*HTTPError` — non-2xx.
- `*UnexpectedContentTypeError` — non-JSON response.
- `*EmptyResponseError` — 2xx with neither data nor errors.
- `*MaxRetriesError` — network/transport failure after retries.

## Retries

`Retries` ∈ [0,3] (per client, overridable per request). Retries on `429`/`503` and network errors, with
a fixed 1s wait or the response's `Retry-After`. Context cancellation aborts the wait.

## Deviations from the JS source (both correctness fixes)

1. `Retry-After` is interpreted as **seconds** (+ HTTP-date form). The JS sleeps `parseInt(Retry-After)`
   milliseconds.
2. `retries=N` performs **exactly N retries** (`N+1` attempts). The JS off-by-one does one extra attempt.

## Not yet implemented

`@defer` / `requestStream` (`multipart/mixed` incremental responses) — phase 2.

## Test

```
go test -covermode=atomic -coverprofile=cover.out ./...
```
