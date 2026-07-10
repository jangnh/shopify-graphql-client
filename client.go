package graphqlclient

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"time"
)

// Client is a reusable Shopify GraphQL client. Create one with New and share it.
type Client struct {
	url        string
	headers    http.Header
	httpClient *http.Client
	retries    int
	logger     Logger
	sdkVariant string
	sdkVersion string
}

// New validates the options and returns a Client.
func New(o Options) (*Client, error) {
	if o.URL == "" {
		return nil, errors.New("graphqlclient: URL is required")
	}
	if _, err := url.ParseRequestURI(o.URL); err != nil {
		return nil, fmt.Errorf("graphqlclient: invalid URL %q: %w", o.URL, err)
	}
	if o.Retries < minRetries || o.Retries > maxRetriesCap {
		return nil, fmt.Errorf("graphqlclient: retries must be between %d and %d", minRetries, maxRetriesCap)
	}

	hc := o.HTTPClient
	if hc == nil {
		hc = &http.Client{Timeout: 30 * time.Second}
	}
	variant := o.SDKVariant
	if variant == "" {
		variant = defaultSDKVariant
	}

	return &Client{
		url:        o.URL,
		headers:    o.Headers.Clone(),
		httpClient: hc,
		retries:    o.Retries,
		logger:     o.Logger,
		sdkVariant: variant,
		sdkVersion: o.SDKVersion,
	}, nil
}

func (c *Client) log(e LogEvent) {
	if c.logger != nil {
		c.logger(e)
	}
}

// Fetch POSTs the operation and returns the raw *http.Response. The caller owns
// and must close the response body. It retries per the client/request settings.
func (c *Client) Fetch(ctx context.Context, operation string, opts *RequestOptions) (*http.Response, error) {
	endpoint := c.url
	retries := c.retries
	var reqHeaders http.Header
	var variables map[string]any

	if opts != nil {
		if opts.URL != "" {
			endpoint = opts.URL
		}
		if opts.Retries != nil {
			retries = *opts.Retries
		}
		reqHeaders = opts.Headers
		variables = opts.Variables
	}
	if retries < minRetries || retries > maxRetriesCap {
		return nil, fmt.Errorf("graphqlclient: retries must be between %d and %d", minRetries, maxRetriesCap)
	}

	body, err := json.Marshal(struct {
		Query     string         `json:"query"`
		Variables map[string]any `json:"variables,omitempty"`
	}{Query: operation, Variables: variables})
	if err != nil {
		return nil, fmt.Errorf("graphqlclient: marshal request body: %w", err)
	}

	buildReq := func() (*http.Request, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		// defaults → client headers → request headers (later wins)
		req.Header.Set("Content-Type", contentTypeJSON)
		req.Header.Set("Accept", contentTypeJSON)
		req.Header.Set(sdkVariantHeader, c.sdkVariant)
		if c.sdkVersion != "" {
			req.Header.Set(sdkVersionHeader, c.sdkVersion)
		}
		mergeHeaders(req.Header, c.headers)
		mergeHeaders(req.Header, reqHeaders)
		return req, nil
	}

	return c.doWithRetry(ctx, buildReq, retries)
}

// Request POSTs the operation and returns the parsed data/extensions.
//
// The returned error is:
//   - nil on success;
//   - GraphQLErrors when the body carried GraphQL errors (the returned *Response
//     still holds any partial data/extensions);
//   - *HTTPError, *UnexpectedContentTypeError, or *EmptyResponseError for a
//     malformed or failing response;
//   - *MaxRetriesError (or a wrapped transport error) when the round-trip failed.
//
// Branch on the concrete types with errors.As.
func (c *Client) Request(ctx context.Context, operation string, opts *RequestOptions) (*Response, error) {
	resp, err := c.Fetch(ctx, operation, opts)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("graphqlclient: read response body: %w", err)
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, &HTTPError{StatusCode: resp.StatusCode, Status: resp.Status, Body: raw, Response: resp}
	}

	contentType := resp.Header.Get("Content-Type")
	if !isJSONResponse(contentType) {
		return nil, &UnexpectedContentTypeError{ContentType: contentType}
	}

	var body struct {
		Data       json.RawMessage `json:"data"`
		Errors     GraphQLErrors   `json:"errors"`
		Extensions map[string]any  `json:"extensions"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		return nil, fmt.Errorf("graphqlclient: decode response: %w", err)
	}

	if len(body.Errors) > 0 {
		// Partial data may accompany GraphQL errors — return both.
		return &Response{Data: body.Data, Extensions: body.Extensions}, body.Errors
	}
	if len(body.Data) == 0 {
		return nil, &EmptyResponseError{}
	}
	return &Response{Data: body.Data, Extensions: body.Extensions}, nil
}

// Request decodes the operation's data into T. It follows Request's error
// contract: a GraphQLErrors error may accompany a non-nil result holding partial
// data. (Methods can't be generic in Go, so this is a package function.)
func Request[T any](ctx context.Context, c *Client, operation string, opts *RequestOptions) (*TypedResponse[T], error) {
	resp, err := c.Request(ctx, operation, opts)
	if resp == nil {
		return nil, err
	}
	out := &TypedResponse[T]{Extensions: resp.Extensions}
	if len(resp.Data) > 0 {
		var t T
		if derr := json.Unmarshal(resp.Data, &t); derr != nil {
			if err != nil {
				return nil, err // prefer the GraphQL error over a decode failure
			}
			return nil, fmt.Errorf("graphqlclient: decode data into %T: %w", t, derr)
		}
		out.Data = &t
	}
	return out, err
}

// isJSONResponse reports whether the Content-Type is JSON or multipart/mixed
// (@defer). Media types are case-insensitive and may carry parameters (e.g.
// "; charset=utf-8"), so parse rather than prefix-match.
func isJSONResponse(contentType string) bool {
	mt, _, err := mime.ParseMediaType(contentType)
	if err != nil {
		return false
	}
	return mt == contentTypeJSON || mt == contentTypeMultipart
}

// mergeHeaders sets each key from src onto dst, replacing any existing values.
func mergeHeaders(dst, src http.Header) {
	for k, vs := range src {
		dst.Del(k)
		for _, v := range vs {
			dst.Add(k, v)
		}
	}
}
