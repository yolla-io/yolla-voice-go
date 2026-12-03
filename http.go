package yollavoice

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"mime"
	"net/http"
	"net/url"
	"runtime"
	"strings"
	"time"
)

const (
	baseURL = "https://platform.yolla.io/api"
	// maxBodySize caps the response body the SDK reads, unless a request sets its own cap.
	maxBodySize = 1 << 20
)

// transport sends API requests with authentication, retries and response decoding. It is safe for
// concurrent use.
type transport struct {
	httpClient *http.Client // a copy that never follows redirects
	apiKey     string
	timeout    time.Duration // per attempt; 0 or less means none
	maxRetries int
	userAgent  string

	now   func() time.Time
	sleep func(ctx context.Context, d time.Duration) error
	rand  func() float64 // in [0, 1]
}

// newTransport builds a transport. httpClient may be nil; a given client is copied, not modified.
func newTransport(httpClient *http.Client, apiKey string, timeout time.Duration, maxRetries int) *transport {
	var c http.Client
	if httpClient != nil {
		c = *httpClient
	}
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &transport{
		httpClient: &c,
		apiKey:     apiKey,
		timeout:    timeout,
		maxRetries: maxRetries,
		userAgent:  "yolla-voice-go/" + Version + " go/" + strings.TrimPrefix(runtime.Version(), "go"),
		now:        time.Now,
		sleep:      sleepContext,
		rand:       rand.Float64,
	}
}

// request is one API operation. The embedded requestConfig holds the per-call overrides.
type request struct {
	requestConfig
	method string
	path   string // already escaped, starts with "/"
	query  url.Values
	body   any         // JSON-encoded when non-nil
	header http.Header // extra headers, set after the defaults
	// noRetry sends the request once, whatever the retry settings: a repeat could use another check
	// or charge twice.
	noRetry bool
	// maxBody caps the decoded response body; 0 means maxBodySize.
	maxBody int64
}

// attemptResult is the outcome of one attempt.
type attemptResult struct {
	status        int
	err           error
	retry         bool
	retryAfter    time.Duration // from Retry-After, already capped
	hasRetryAfter bool          // a readable Retry-After was present
}

// do sends req with retries and decodes a 2xx JSON body into out (when out is non-nil). It returns the
// status of the last response, if any. Cancellation of ctx returns ctx.Err() unwrapped.
func (t *transport) do(ctx context.Context, req request, out any) (int, error) {
	var body []byte
	if req.body != nil {
		b, err := json.Marshal(req.body)
		if err != nil {
			return 0, err
		}
		body = b
	}
	target := baseURL + req.path
	if len(req.query) > 0 {
		target += "?" + req.query.Encode()
	}
	timeout := t.timeout
	if req.timeout != nil {
		timeout = *req.timeout
	}
	maxRetries := t.maxRetries
	if req.maxRetries != nil {
		maxRetries = *req.maxRetries
	}
	if req.noRetry {
		maxRetries = 0
	}

	for attempt := 1; ; attempt++ {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		r := t.attempt(ctx, req, target, body, timeout, out)
		if r.err == nil || !r.retry || attempt > maxRetries {
			return r.status, r.err
		}
		if err := t.sleep(ctx, backoff(attempt, r.retryAfter, r.hasRetryAfter, t.rand)); err != nil {
			return 0, err
		}
	}
}

func (t *transport) attempt(ctx context.Context, req request, target string, body []byte, timeout time.Duration, out any) attemptResult {
	var actx context.Context
	var cancel context.CancelFunc
	if timeout > 0 {
		actx, cancel = context.WithTimeout(ctx, timeout)
	} else {
		actx, cancel = context.WithCancel(ctx)
	}
	defer cancel()

	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	hreq, err := http.NewRequestWithContext(actx, req.method, target, reader)
	if err != nil {
		return attemptResult{err: err}
	}
	hreq.Header.Set("Authorization", "Bearer "+t.apiKey)
	hreq.Header.Set("Accept", "application/json")
	hreq.Header.Set("User-Agent", t.userAgent)
	if body != nil {
		hreq.Header.Set("Content-Type", "application/json")
	}
	for k, v := range req.header {
		hreq.Header[http.CanonicalHeaderKey(k)] = v
	}

	resp, err := t.httpClient.Do(hreq)
	if err != nil {
		return t.failure(ctx, actx, err)
	}
	defer resp.Body.Close()
	limit := req.maxBody
	if limit <= 0 {
		limit = maxBodySize
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return t.failure(ctx, actx, err)
	}
	r := attemptResult{status: resp.StatusCode}
	// A conditional request answered with 304 has no body: the caller's copy is current.
	if resp.StatusCode == http.StatusNotModified && hreq.Header.Get("If-None-Match") != "" {
		r.err = ErrNotModified
		return r
	}
	jsonBody := isJSON(resp.Header.Get("Content-Type"))

	if resp.StatusCode >= 200 && resp.StatusCode <= 299 {
		if out != nil {
			r.err = decode(resp, data, limit, jsonBody, out)
		}
		return r
	}

	if !jsonBody {
		data = nil
	}
	apiErr := parseAPIError(resp.StatusCode, resp.Header, data, t.now())
	r.err = apiErr
	r.retry = resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 && resp.StatusCode <= 599
	if r.retry {
		r.retryAfter, r.hasRetryAfter = parseRetryAfter(resp.Header.Get("Retry-After"), t.now())
		r.retryAfter = min(r.retryAfter, maxRetryAfter)
		if apiErr.RetryAfter > 0 {
			apiErr.RetryAfter = r.retryAfter
		}
	}
	return r
}

// failure classifies an attempt that got no complete response: caller cancellation (not retried), a
// per-attempt timeout or a connection error (both retried).
func (t *transport) failure(ctx, actx context.Context, err error) attemptResult {
	if ctx.Err() != nil {
		return attemptResult{err: ctx.Err()}
	}
	if errors.Is(actx.Err(), context.DeadlineExceeded) {
		return attemptResult{err: &timeoutError{}, retry: true}
	}
	return attemptResult{err: &ConnectionError{Err: err}, retry: true}
}

// decode parses a 2xx body into out. limit is the body cap the attempt read with.
func decode(resp *http.Response, data []byte, limit int64, jsonBody bool, out any) error {
	var cause error
	switch {
	case int64(len(data)) > limit:
		cause = fmt.Errorf("response body exceeds %d MiB", limit>>20)
	case !jsonBody:
		cause = errors.New("response is not JSON")
	case len(data) == 0:
		cause = errors.New("empty response body")
	case string(bytes.TrimSpace(data)) == "null":
		cause = errors.New("response body is null")
	default:
		cause = json.Unmarshal(data, out)
	}
	if cause == nil {
		return nil
	}
	return &invalidResponseError{Status: resp.StatusCode, RequestID: resp.Header.Get("X-Request-Id"), Err: cause}
}

// isJSON reports whether a Content-Type is application/json or a +json type.
func isJSON(contentType string) bool {
	mt, _, err := mime.ParseMediaType(contentType)
	return err == nil && (mt == "application/json" || strings.HasSuffix(mt, "+json"))
}
