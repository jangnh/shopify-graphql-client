package graphqlclient

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func newClient(t *testing.T, url string, retries int, opts ...func(*Options)) *Client {
	t.Helper()
	o := Options{URL: url, Headers: http.Header{"X-Test": {"client"}}, Retries: retries}
	for _, f := range opts {
		f(&o)
	}
	c, err := New(o)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return c
}

func jsonServer(t *testing.T, status int, body string, headers map[string]string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		for k, v := range headers {
			w.Header().Set(k, v)
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
}

func TestRequest_Success(t *testing.T) {
	srv := jsonServer(t, 200, `{"data":{"shop":{"name":"Acme"}},"extensions":{"cost":1}}`, nil)
	defer srv.Close()

	type data struct {
		Shop struct{ Name string } `json:"shop"`
	}
	resp, err := Request[data](context.Background(), newClient(t, srv.URL, 0), `{shop{name}}`, nil)
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if resp.Data == nil || resp.Data.Shop.Name != "Acme" {
		t.Fatalf("bad data: %+v", resp.Data)
	}
	if resp.Extensions["cost"] != float64(1) {
		t.Fatalf("bad extensions: %+v", resp.Extensions)
	}
}

func TestRequest_GraphQLErrors_WithPartialData(t *testing.T) {
	srv := jsonServer(t, 200, `{"data":{"shop":null},"errors":[{"message":"boom","path":["shop"]}]}`, nil)
	defer srv.Close()

	resp, err := newClient(t, srv.URL, 0).Request(context.Background(), `{shop{name}}`, nil)

	var ge GraphQLErrors
	if !errors.As(err, &ge) {
		t.Fatalf("want GraphQLErrors, got %v", err)
	}
	if len(ge) != 1 || ge[0].Message != "boom" {
		t.Fatalf("bad graphql errors: %+v", ge)
	}
	if resp == nil { // partial data must still be returned
		t.Fatal("expected a (partial) response alongside the GraphQL error")
	}
}

func TestRequest_HTTPError(t *testing.T) {
	srv := jsonServer(t, 500, `{"data":null}`, nil)
	defer srv.Close()

	_, err := newClient(t, srv.URL, 0).Request(context.Background(), `{x}`, nil)
	var he *HTTPError
	if !errors.As(err, &he) || he.StatusCode != 500 {
		t.Fatalf("want *HTTPError 500, got %v", err)
	}
}

func TestRequest_UnexpectedContentType(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte("nope"))
	}))
	defer srv.Close()

	_, err := newClient(t, srv.URL, 0).Request(context.Background(), `{x}`, nil)
	var ce *UnexpectedContentTypeError
	if !errors.As(err, &ce) {
		t.Fatalf("want *UnexpectedContentTypeError, got %v", err)
	}
}

func TestRequest_ContentTypeCaseInsensitive(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// HTTP media types are case-insensitive and may carry parameters.
		w.Header().Set("Content-Type", "Application/JSON; charset=utf-8")
		_, _ = w.Write([]byte(`{"data":{"ok":true}}`))
	}))
	defer srv.Close()

	if _, err := newClient(t, srv.URL, 0).Request(context.Background(), `{x}`, nil); err != nil {
		t.Fatalf("an uppercase/parameterized JSON Content-Type must be accepted, got %v", err)
	}
}

func TestRequest_EmptyResponse(t *testing.T) {
	srv := jsonServer(t, 200, `{}`, nil)
	defer srv.Close()

	_, err := newClient(t, srv.URL, 0).Request(context.Background(), `{x}`, nil)
	var ee *EmptyResponseError
	if !errors.As(err, &ee) {
		t.Fatalf("want *EmptyResponseError, got %v", err)
	}
}

func TestFetch_RetryThenSuccess(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&calls, 1)
		w.Header().Set("Content-Type", "application/json")
		if n < 3 {
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(429)
			return
		}
		_, _ = w.Write([]byte(`{"data":{"ok":true}}`))
	}))
	defer srv.Close()

	resp, err := newClient(t, srv.URL, 3).Fetch(context.Background(), `{ok}`, nil)
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("want 200, got %d", resp.StatusCode)
	}
	if got := atomic.LoadInt32(&calls); got != 3 {
		t.Fatalf("want 3 calls, got %d", got)
	}
}

func TestFetch_RetriableExhausted_ReturnsResponse(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Retry-After", "0")
		w.WriteHeader(503)
	}))
	defer srv.Close()

	resp, err := newClient(t, srv.URL, 1).Fetch(context.Background(), `{x}`, nil)
	if err != nil {
		t.Fatalf("expected the 503 response, not an error: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 503 {
		t.Fatalf("want 503, got %d", resp.StatusCode)
	}
	if got := atomic.LoadInt32(&calls); got != 2 { // retries(1)+1
		t.Fatalf("want 2 calls, got %d", got)
	}
}

func TestRetries_Zero_NoRetry(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Retry-After", "0")
		w.WriteHeader(429)
	}))
	defer srv.Close()

	resp, err := newClient(t, srv.URL, 0).Fetch(context.Background(), `{x}`, nil)
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	defer resp.Body.Close()
	if got := atomic.LoadInt32(&calls); got != 1 { // fix: retries=0 → exactly 1 attempt
		t.Fatalf("want 1 call with retries=0, got %d", got)
	}
}

type errTransport struct{ calls *int32 }

func (t errTransport) RoundTrip(*http.Request) (*http.Response, error) {
	atomic.AddInt32(t.calls, 1)
	return nil, errors.New("dial boom")
}

func TestFetch_NetworkError_MaxRetries(t *testing.T) {
	var calls int32
	c := newClient(t, "https://example.com/graphql", 2, func(o *Options) {
		o.HTTPClient = &http.Client{Transport: errTransport{calls: &calls}}
	})
	_, err := c.Fetch(context.Background(), `{x}`, nil)
	var mre *MaxRetriesError
	if !errors.As(err, &mre) {
		t.Fatalf("want *MaxRetriesError, got %v", err)
	}
	if mre.Retries != 2 {
		t.Fatalf("want Retries=2, got %d", mre.Retries)
	}
	if got := atomic.LoadInt32(&calls); got != 3 { // retries(2)+1
		t.Fatalf("want 3 attempts, got %d", got)
	}
}

func TestHeaderMerge(t *testing.T) {
	got := make(chan http.Header, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got <- r.Header.Clone()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":{}}`))
	}))
	defer srv.Close()

	c := newClient(t, srv.URL, 0)
	_, err := c.Request(context.Background(), `{x}`, &RequestOptions{
		Headers: http.Header{"X-Test": {"request"}}, // overrides client's "client"
	})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	h := <-got
	if h.Get("X-Test") != "request" {
		t.Fatalf("request header should win, got %q", h.Get("X-Test"))
	}
	if h.Get(sdkVariantHeader) != defaultSDKVariant {
		t.Fatalf("sdk variant header missing, got %q", h.Get(sdkVariantHeader))
	}
	if h.Get("Content-Type") != contentTypeJSON {
		t.Fatalf("content-type wrong: %q", h.Get("Content-Type"))
	}
}

func TestDeprecationLog(t *testing.T) {
	srv := jsonServer(t, 200, `{"data":{}}`, map[string]string{deprecationHeader: "use v2"})
	defer srv.Close()

	var events []LogEvent
	c := newClient(t, srv.URL, 0, func(o *Options) {
		o.Logger = func(e LogEvent) { events = append(events, e) }
	})
	if _, err := c.Request(context.Background(), `{x}`, nil); err != nil {
		t.Fatalf("Request: %v", err)
	}
	var saw bool
	for _, e := range events {
		if d, ok := e.(DeprecationLog); ok && d.Reason == "use v2" {
			saw = true
		}
	}
	if !saw {
		t.Fatalf("expected a DeprecationLog event, got %+v", events)
	}
}

func TestContextCancel_DuringRetryWait(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Retry-After", "3600") // long wait so cancel wins
		w.WriteHeader(429)
	}))
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(20 * time.Millisecond); cancel() }()

	start := time.Now()
	_, err := newClient(t, srv.URL, 2).Fetch(ctx, `{x}`, nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("want context.Canceled, got %v", err)
	}
	if time.Since(start) > time.Second {
		t.Fatalf("cancel should abort the wait promptly")
	}
}

func TestContextCancel_NotWrappedAsMaxRetries(t *testing.T) {
	srv := jsonServer(t, 200, `{"data":{"ok":true}}`, nil)
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	cancel() // already cancelled → the transport fails with context.Canceled

	_, err := newClient(t, srv.URL, 0).Fetch(ctx, `{x}`, nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("want context.Canceled, got %v", err)
	}
	var mre *MaxRetriesError
	if errors.As(err, &mre) {
		t.Fatalf("a cancellation must not be reported as *MaxRetriesError: %v", err)
	}
}

func TestNew_Validation(t *testing.T) {
	if _, err := New(Options{URL: ""}); err == nil {
		t.Fatal("expected error for empty URL")
	}
	if _, err := New(Options{URL: "https://x/y", Retries: 4}); err == nil {
		t.Fatal("expected error for retries > 3")
	}
}
