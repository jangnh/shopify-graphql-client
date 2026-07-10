package graphqlclient

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"
)

func mkResp(headers map[string]string) *http.Response {
	r := &http.Response{Header: http.Header{}}
	for k, v := range headers {
		r.Header.Set(k, v)
	}
	return r
}

func TestRetryAfterOrDefault(t *testing.T) {
	future := time.Now().Add(90 * time.Second).UTC().Format(http.TimeFormat)
	past := time.Now().Add(-90 * time.Second).UTC().Format(http.TimeFormat)

	cases := []struct {
		name string
		resp *http.Response
		want time.Duration // -1 means "> 0 and <= 2m" (date form)
	}{
		{"nil", nil, retryWaitTime},
		{"empty", mkResp(nil), retryWaitTime},
		{"zero", mkResp(map[string]string{"Retry-After": "0"}), 0},
		{"seconds", mkResp(map[string]string{"Retry-After": "2"}), 2 * time.Second},
		{"garbage", mkResp(map[string]string{"Retry-After": "soon"}), retryWaitTime},
		{"past-date", mkResp(map[string]string{"Retry-After": past}), retryWaitTime},
		{"future-date", mkResp(map[string]string{"Retry-After": future}), -1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := retryAfterOrDefault(tc.resp)
			if tc.want == -1 {
				if got <= 0 || got > 2*time.Minute {
					t.Fatalf("date form: got %v", got)
				}
				return
			}
			if got != tc.want {
				t.Fatalf("want %v, got %v", tc.want, got)
			}
		})
	}
}

func TestStatusOf(t *testing.T) {
	if statusOf(nil) != 0 {
		t.Fatal("nil should be 0")
	}
	if statusOf(&http.Response{StatusCode: 503}) != 503 {
		t.Fatal("want 503")
	}
}

func TestMaxRetriesError(t *testing.T) {
	base := errors.New("dial boom")
	e := &MaxRetriesError{Retries: 2, Err: base}
	if !strings.Contains(e.Error(), "after 2 retries") {
		t.Fatalf("message missing retry count: %q", e.Error())
	}
	if !errors.Is(e, base) {
		t.Fatal("Unwrap should expose the underlying error")
	}
	e0 := &MaxRetriesError{Retries: 0, Err: base}
	if strings.Contains(e0.Error(), "retries") {
		t.Fatalf("retries=0 should not mention retries: %q", e0.Error())
	}
}

func TestFetch_PerRequestOverrides(t *testing.T) {
	srv := jsonServer(t, 200, `{"data":{}}`, nil)
	defer srv.Close()

	// client URL is bogus; the request-level URL override must take effect.
	c := newClient(t, "https://invalid.invalid/graphql", 0)
	resp, err := c.Fetch(context.Background(), `{x}`, &RequestOptions{URL: srv.URL, Retries: intPtr(0)})
	if err != nil {
		t.Fatalf("Fetch with URL override: %v", err)
	}
	resp.Body.Close()
}

func TestFetch_RetriesOutOfRange(t *testing.T) {
	c := newClient(t, "https://example.com/graphql", 0)
	if _, err := c.Fetch(context.Background(), `{x}`, &RequestOptions{Retries: intPtr(4)}); err == nil {
		t.Fatal("expected error for per-request retries > 3")
	}
}

func TestTypedRequest_DecodeError(t *testing.T) {
	srv := jsonServer(t, 200, `{"data":"not-an-object"}`, nil)
	defer srv.Close()

	type data struct {
		Shop string `json:"shop"`
	}
	if _, err := Request[data](context.Background(), newClient(t, srv.URL, 0), `{x}`, nil); err == nil {
		t.Fatal("expected decode error when data shape mismatches T")
	}
}

func TestErrorMessages(t *testing.T) {
	cases := []struct {
		err  error
		want string
	}{
		{&HTTPError{Status: "500 Internal Server Error"}, "HTTP status 500"},
		{&UnexpectedContentTypeError{ContentType: "text/plain"}, "text/plain"},
		{&EmptyResponseError{}, "neither data nor errors"},
		{GraphQLErrors{}, "graphql error"},
		{GraphQLErrors{{Message: "boom"}}, "boom"},
		{GraphQLErrors{{Message: "a"}, {Message: "b"}}, "2 graphql errors"},
	}
	for _, tc := range cases {
		if !strings.Contains(tc.err.Error(), tc.want) {
			t.Errorf("%T.Error() = %q, want substring %q", tc.err, tc.err.Error(), tc.want)
		}
	}
}

func TestNew_InvalidURL(t *testing.T) {
	if _, err := New(Options{URL: "://bad"}); err == nil {
		t.Fatal("expected error for malformed URL")
	}
}

func TestLogEventMarkers(t *testing.T) {
	// exercise the marker methods so the interface contract is covered
	var es = []LogEvent{ResponseLog{}, RetryLog{}, DeprecationLog{}}
	for _, e := range es {
		e.isLogEvent()
	}
	// sanity: a nil logger must be a no-op
	(&Client{}).log(ResponseLog{})
}

func intPtr(i int) *int { return &i }
