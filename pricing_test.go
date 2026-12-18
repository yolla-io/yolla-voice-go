package yollavoice

import (
	"compress/gzip"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"
)

const priceJSON = `{"number":"14155550100","country":"US","rate":{"prefix":"1415","perMinute":{"amount":"0.0100","currency":"USD"},"firstIncrementSec":60,"nextIncrementSec":6}}`

func TestGetNumberPrice(t *testing.T) {
	rt := script(respond(200, priceJSON, "Content-Type", "application/json"))
	c := testClient(t, rt)
	p, err := c.Pricing.GetNumberPrice(context.Background(), "14155550100")
	if err != nil {
		t.Fatal(err)
	}
	if p.Number != "14155550100" || p.Country == nil || *p.Country != "US" || p.Rate.Prefix != "1415" ||
		p.Rate.PerMinute.Amount != "0.0100" || p.Rate.FirstIncrementSec != 60 || p.Rate.NextIncrementSec != 6 {
		t.Fatalf("decoded: %+v", p)
	}
	r := rt.requests[0]
	if r.Method != "GET" || r.URL.EscapedPath() != "/api/v1/pricing/numbers/14155550100" {
		t.Fatalf("request: %s %s", r.Method, r.URL)
	}
}

func TestGetNumberPriceValidation(t *testing.T) {
	rt := script(respond(200, priceJSON, "Content-Type", "application/json"))
	c := testClient(t, rt)
	for _, n := range []string{"++14155550100", "1415abc", "", "../x"} {
		if _, err := c.Pricing.GetNumberPrice(context.Background(), n); !errors.Is(err, ErrValidation) {
			t.Errorf("%q: %v", n, err)
		}
	}
	if _, err := c.Pricing.GetNumberPrice(context.Background(), "14155550100", WithRequestMaxRetries(-1)); !errors.Is(err, ErrValidation) {
		t.Errorf("bad option: %v", err)
	}
	if rt.calls() != 0 {
		t.Fatalf("no request expected, got %d", rt.calls())
	}
}

func TestGetNumberPriceAPIError(t *testing.T) {
	rt := script(respond(404, `{"error":{"code":"not_found","message":"m","requestId":"r"}}`, "Content-Type", "application/json"))
	c := testClient(t, rt)
	if _, err := c.Pricing.GetNumberPrice(context.Background(), "14155550100"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}

const (
	pricingVersion   = "rv_01J9ZK3V6H2M8Q4R5S6T7V8W9X"
	priceListJSON    = `{"version":"rv_01J9ZK3V6H2M8Q4R5S6T7V8W9X","currency":"USD","items":[{"prefix":"4915","description":"Germany Mobile","perMinute":"0.0375","firstIncrementSec":60,"nextIncrementSec":60}]}`
	priceChangesJSON = `{"version":"rv_01J9ZK3V6H2M8Q4R5S6T7V8W9X","currency":"USD","items":[` +
		`{"prefix":"4915","description":"Germany Mobile","kind":"price","direction":"worse","effectiveFrom":"2026-12-10T00:00:00.000Z","old":{"perMinute":"0.0375","firstIncrementSec":60,"nextIncrementSec":60},"new":{"perMinute":"0.0410","firstIncrementSec":60,"nextIncrementSec":60}},` +
		`{"prefix":"4916","description":"Germany Mobile Other","kind":"added","direction":"better","effectiveFrom":"2026-12-10T00:00:00.000Z","old":null,"new":{"perMinute":"0.0400","firstIncrementSec":60,"nextIncrementSec":1}},` +
		`{"prefix":"4917","description":"Germany Old","kind":"removed","direction":"worse","effectiveFrom":"2026-12-11T00:00:00.000Z","old":{"perMinute":"0.0500","firstIncrementSec":1,"nextIncrementSec":1},"new":null}]}`
)

func TestGetPriceList(t *testing.T) {
	rt := script(respond(200, priceListJSON, "ETag", `"`+pricingVersion+`"`))
	c := testClient(t, rt)
	p, err := c.Pricing.GetPriceList(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if p.Version != pricingVersion || p.Currency != "USD" || len(p.Items) != 1 {
		t.Fatalf("decoded: %+v", p)
	}
	if it := p.Items[0]; it.Prefix != "4915" || it.Description != "Germany Mobile" || it.PerMinute != "0.0375" ||
		it.FirstIncrementSec != 60 || it.NextIncrementSec != 60 {
		t.Fatalf("item: %+v", it)
	}
	r := rt.requests[0]
	if r.Method != "GET" || r.URL.EscapedPath() != "/api/v1/pricing" || r.URL.RawQuery != "" {
		t.Fatalf("request: %s %s", r.Method, r.URL)
	}
	if h := r.Header.Get("If-None-Match"); h != "" {
		t.Fatalf("unconditional read sent If-None-Match %q", h)
	}
	if h := r.Header.Get("Accept-Encoding"); h != "" {
		t.Fatalf("Accept-Encoding set by the SDK: %q", h)
	}
	rt.assertClosed(t)
}

func TestGetPriceChanges(t *testing.T) {
	rt := script(respond(200, priceChangesJSON))
	c := testClient(t, rt)
	p, err := c.Pricing.GetPriceChanges(context.Background(), &PricingParams{})
	if err != nil {
		t.Fatal(err)
	}
	if rt.requests[0].URL.EscapedPath() != "/api/v1/pricing/changes" || rt.requests[0].Header.Get("If-None-Match") != "" {
		t.Fatalf("request: %s %v", rt.requests[0].URL, rt.requests[0].Header)
	}
	if p.Version != pricingVersion || p.Currency != "USD" || len(p.Items) != 3 {
		t.Fatalf("decoded: %+v", p)
	}
	price, added, removed := p.Items[0], p.Items[1], p.Items[2]
	if price.Kind != PriceChangeKindPrice || price.Direction != PriceChangeDirectionWorse ||
		!price.EffectiveFrom.Equal(time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)) ||
		price.Old == nil || price.Old.PerMinute != "0.0375" || price.New == nil || price.New.PerMinute != "0.0410" {
		t.Fatalf("price change: %+v", price)
	}
	if added.Kind != PriceChangeKindAdded || added.Direction != PriceChangeDirectionBetter || added.Old != nil ||
		added.New == nil || added.New.NextIncrementSec != 1 {
		t.Fatalf("added: %+v", added)
	}
	if removed.Kind != PriceChangeKindRemoved || removed.New != nil || removed.Old == nil || removed.Old.FirstIncrementSec != 1 {
		t.Fatalf("removed: %+v", removed)
	}
}

func TestPricingConditionalRead(t *testing.T) {
	calls := map[string]func(c *Client, p *PricingParams) (any, error){
		"list": func(c *Client, p *PricingParams) (any, error) { return c.Pricing.GetPriceList(context.Background(), p) },
		"changes": func(c *Client, p *PricingParams) (any, error) {
			return c.Pricing.GetPriceChanges(context.Background(), p)
		},
	}
	for name, call := range calls {
		t.Run(name, func(t *testing.T) {
			rt := script(respond(304, "", "ETag", `"`+pricingVersion+`"`))
			c := testClient(t, rt)
			out, err := call(c, &PricingParams{Version: pricingVersion})
			if !errors.Is(err, ErrNotModified) || err != ErrNotModified {
				t.Fatalf("err = %v, want ErrNotModified", err)
			}
			if !reflect.ValueOf(out).IsNil() {
				t.Fatalf("out = %v, want nil", out)
			}
			var apiErr *APIError
			if errors.As(err, &apiErr) {
				t.Fatal("ErrNotModified must not be an APIError")
			}
			if got := rt.requests[0].Header.Get("If-None-Match"); got != `"`+pricingVersion+`"` {
				t.Fatalf("If-None-Match = %q", got)
			}
			if rt.calls() != 1 {
				t.Fatalf("304 retried: %d calls", rt.calls())
			}
			rt.assertClosed(t)
		})
	}
}

func TestPricingConditionalReadChanged(t *testing.T) {
	rt := script(respond(200, priceListJSON))
	c := testClient(t, rt)
	p, err := c.Pricing.GetPriceList(context.Background(), &PricingParams{Version: "rv_OLD"})
	if err != nil || p.Version != pricingVersion {
		t.Fatalf("p = %+v, err = %v", p, err)
	}
	if got := rt.requests[0].Header.Get("If-None-Match"); got != `"rv_OLD"` {
		t.Fatalf("If-None-Match = %q", got)
	}
}

func TestPricingUnexpected304(t *testing.T) {
	// A 304 to an unconditional read is not a "not modified" answer.
	rt := script(respond(304, ""))
	c := testClient(t, rt)
	if _, err := c.Pricing.GetPriceList(context.Background(), nil); errors.Is(err, ErrNotModified) || err == nil {
		t.Fatalf("err = %v", err)
	}
}

func TestPricingRetries(t *testing.T) {
	rt := script(respond(503, `{"error":{"code":"unavailable","message":"m","requestId":"r"}}`), respond(200, priceChangesJSON))
	c := testClient(t, rt)
	if _, err := c.Pricing.GetPriceChanges(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	if rt.calls() != 2 {
		t.Fatalf("calls = %d, want 2", rt.calls())
	}
}

func TestPricingValidation(t *testing.T) {
	rt := script(respond(200, priceListJSON))
	c := testClient(t, rt)
	for _, v := range []string{`rv_"x`, "rv x", "rv_\x00", "rv_é"} {
		if _, err := c.Pricing.GetPriceList(context.Background(), &PricingParams{Version: v}); !errors.Is(err, ErrValidation) {
			t.Errorf("%q: %v", v, err)
		}
	}
	if _, err := c.Pricing.GetPriceChanges(context.Background(), nil, WithRequestMaxRetries(-1)); !errors.Is(err, ErrValidation) {
		t.Errorf("bad option: %v", err)
	}
	if rt.calls() != 0 {
		t.Fatalf("no request expected, got %d", rt.calls())
	}
}

func TestPriceListAboveDefaultBodyCap(t *testing.T) {
	item := `{"prefix":"4915","description":"Germany Mobile","perMinute":"0.0375","firstIncrementSec":60,"nextIncrementSec":60}`
	n := maxBodySize/len(item) + 10
	body := `{"version":"` + pricingVersion + `","currency":"USD","items":[` + strings.Repeat(item+",", n-1) + item + `]}`
	c := testClient(t, script(respond(200, body)))
	p, err := c.Pricing.GetPriceList(context.Background(), nil)
	if err != nil || len(p.Items) != n {
		t.Fatalf("err = %v", err)
	}
	big := strings.Repeat(" ", maxPricingBodySize) + body
	if _, err := testClient(t, script(respond(200, big))).Pricing.GetPriceList(context.Background(), nil); !errors.Is(err, ErrInvalidResponse) ||
		!strings.Contains(err.Error(), "32 MiB") {
		t.Fatalf("err = %v", err)
	}
}

// rewriteTransport sends every request to a local test server through a real http.Transport, so
// the standard transparent gzip handling is exercised.
type rewriteTransport struct {
	target *url.URL
	base   *http.Transport
}

func (rw rewriteTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	r := req.Clone(req.Context())
	r.URL.Scheme, r.URL.Host = rw.target.Scheme, rw.target.Host
	return rw.base.RoundTrip(r)
}

func TestPriceListGzip(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Accept-Encoding") != "gzip" {
			t.Errorf("Accept-Encoding = %q", r.Header.Get("Accept-Encoding"))
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Content-Encoding", "gzip")
		zw := gzip.NewWriter(w)
		_, _ = zw.Write([]byte(priceListJSON))
		_ = zw.Close()
	}))
	defer srv.Close()
	target, _ := url.Parse(srv.URL)
	base := &http.Transport{}
	defer base.CloseIdleConnections()
	c := testClient(t, rewriteTransport{target: target, base: base})
	p, err := c.Pricing.GetPriceList(context.Background(), nil)
	if err != nil || p.Version != pricingVersion || len(p.Items) != 1 {
		t.Fatalf("p = %+v, err = %v", p, err)
	}
}

const (
	verificationPriceListJSON    = `{"version":"rv_01J9ZK3V6H2M8Q4R5S6T7V8W9X","currency":"USD","items":[{"prefix":"49","method":"sms","price":"0.05"},{"prefix":"49","method":"voice","price":"0.12"}]}`
	verificationPriceChangesJSON = `{"version":"rv_01J9ZK3V6H2M8Q4R5S6T7V8W9X","currency":"USD","items":[{"prefix":"49","method":"sms","kind":"price","direction":"worse","effectiveFrom":"2026-12-10T00:00:00.000Z","old":{"price":"0.05"},"new":{"price":"0.06"}},{"prefix":"44","method":"whatsapp","kind":"added","direction":"better","effectiveFrom":"2026-12-10T00:00:00.000Z","old":null,"new":{"price":"0.04"}}]}`
)

func TestGetVerificationPriceList(t *testing.T) {
	rt := script(respond(200, verificationPriceListJSON), respond(304, ""))
	c := testClient(t, rt)
	p, err := c.Pricing.GetVerificationPriceList(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if p.Version != pricingVersion || p.Currency != "USD" || len(p.Items) != 2 ||
		p.Items[1].Method != VerificationPriceListItemMethodVoice || p.Items[1].Prefix != "49" || p.Items[1].Price != "0.12" {
		t.Fatalf("decoded: %+v", p)
	}
	r := rt.requests[0]
	if r.Method != "GET" || r.URL.Path != "/api/v1/pricing" || r.URL.RawQuery != "product=verification" {
		t.Fatalf("request: %s %s", r.Method, r.URL)
	}
	_, err = c.Pricing.GetVerificationPriceList(context.Background(), &PricingParams{Version: pricingVersion})
	if !errors.Is(err, ErrNotModified) {
		t.Fatalf("304: %v", err)
	}
	if h := rt.requests[1].Header.Get("If-None-Match"); h != `"`+pricingVersion+`"` {
		t.Fatalf("If-None-Match %q", h)
	}
}

func TestGetVerificationPriceChanges(t *testing.T) {
	rt := script(respond(200, verificationPriceChangesJSON))
	c := testClient(t, rt)
	p, err := c.Pricing.GetVerificationPriceChanges(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Items) != 2 || p.Items[0].Kind != VerificationPriceChangeKindPrice || p.Items[0].Old == nil || p.Items[0].New.Price != "0.06" ||
		p.Items[1].Kind != VerificationPriceChangeKindAdded || p.Items[1].Old != nil {
		t.Fatalf("decoded: %+v", p)
	}
	r := rt.requests[0]
	if r.URL.Path != "/api/v1/pricing/changes" || r.URL.RawQuery != "product=verification" {
		t.Fatalf("request: %s", r.URL)
	}
}
