package graphqlclient

import (
	"context"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// doWithRetry runs buildReq up to maxRetries+1 times, retrying on retriable HTTP
// status codes (429/503) and on network errors. A retriable status that survives
// all retries is returned as the (failed) response; a network error that survives
// all retries becomes a *MaxRetriesError.
func (c *Client) doWithRetry(ctx context.Context, buildReq func() (*http.Request, error), maxRetries int) (*http.Response, error) {
	var lastResp *http.Response

	for attempt := 0; ; attempt++ {
		req, err := buildReq()
		if err != nil {
			return nil, err
		}

		resp, doErr := c.httpClient.Do(req)
		if doErr == nil {
			c.log(ResponseLog{RequestURL: req.URL.String(), Response: resp})

			if !retriableStatusCodes[resp.StatusCode] || attempt >= maxRetries {
				if notice := resp.Header.Get(deprecationHeader); notice != "" {
					c.log(DeprecationLog{RequestURL: req.URL.String(), Reason: notice})
				}
				return resp, nil
			}
			// retriable status with retries remaining
			lastResp = resp
		} else {
			// A cancelled/expired context is not a retriable failure — return it
			// as-is rather than dressing it up as a retry exhaustion.
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			// network/transport error
			if attempt >= maxRetries {
				return nil, &MaxRetriesError{Retries: maxRetries, LastStatus: statusOf(lastResp), Err: doErr}
			}
			lastResp = nil
		}

		wait := retryAfterOrDefault(lastResp)
		if lastResp != nil {
			drainClose(lastResp.Body)
		}
		if err := sleepCtx(ctx, wait); err != nil {
			return nil, err
		}
		c.log(RetryLog{
			RequestURL:   req.URL.String(),
			LastResponse: lastResp,
			Attempt:      attempt,
			MaxRetries:   maxRetries,
		})
	}
}

// retryAfterOrDefault reads the Retry-After header (seconds, or an HTTP-date) and
// falls back to retryWaitTime. Unlike the JS source, seconds are treated as seconds.
func retryAfterOrDefault(resp *http.Response) time.Duration {
	if resp == nil {
		return retryWaitTime
	}
	v := strings.TrimSpace(resp.Header.Get("Retry-After"))
	if v == "" {
		return retryWaitTime
	}
	if secs, err := strconv.Atoi(v); err == nil && secs >= 0 {
		return time.Duration(secs) * time.Second
	}
	if t, err := http.ParseTime(v); err == nil {
		if d := time.Until(t); d > 0 {
			return d
		}
	}
	return retryWaitTime
}

// sleepCtx waits for d or until ctx is done, whichever comes first.
func sleepCtx(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func drainClose(rc io.ReadCloser) {
	if rc != nil {
		_, _ = io.Copy(io.Discard, rc)
		_ = rc.Close()
	}
}

func statusOf(r *http.Response) int {
	if r == nil {
		return 0
	}
	return r.StatusCode
}
