package yollavoice

import (
	"context"
	"net/http"
	"net/url"
)

// maxPricingBodySize caps the decoded body of the price list and the price changes. They come
// whole, without pages, so they may exceed the default cap.
const maxPricingBodySize = 32 << 20

// PricingService reads call rates and phone verification prices.
type PricingService struct{ t *transport }

// PricingParams makes a price list read conditional.
type PricingParams struct {
	// Version is the version you already hold (PriceList.Version or PriceChanges.Version). When it
	// is set and still current, the call returns ErrNotModified instead of the body. Empty reads
	// unconditionally.
	Version PricingVersion
}

// GetNumberPrice returns the rate for a destination number (GET /v1/pricing/numbers/{number}).
// The number is digits only; a leading + is dropped.
func (s *PricingService) GetNumberPrice(ctx context.Context, number string, opts ...RequestOption) (*NumberPrice, error) {
	number, err := normalizeNumber("number", number)
	if err != nil {
		return nil, err
	}
	rc, err := newRequestConfig(opts)
	if err != nil {
		return nil, err
	}
	req := request{requestConfig: rc, method: http.MethodGet, path: "/v1/pricing/numbers/" + url.PathEscape(number)}
	var out NumberPrice
	if _, err := s.t.do(ctx, req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetPriceList returns the whole price list in force now, ordered by prefix (GET /v1/pricing).
// There are no pages. With params.Version set it returns ErrNotModified when that version is still
// current. The response is gzip-compressed in transit by the standard HTTP transport.
func (s *PricingService) GetPriceList(ctx context.Context, params *PricingParams, opts ...RequestOption) (*PriceList, error) {
	var out PriceList
	if err := s.getPricing(ctx, "/v1/pricing", params, opts, &out, nil); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetPriceChanges returns every approved price change that takes effect in the future, ordered by
// EffectiveFrom, then by prefix (GET /v1/pricing/changes). It is a snapshot: replace your set of
// future prices with it as a whole. With params.Version set it returns ErrNotModified when that
// version is still current.
func (s *PricingService) GetPriceChanges(ctx context.Context, params *PricingParams, opts ...RequestOption) (*PriceChanges, error) {
	var out PriceChanges
	if err := s.getPricing(ctx, "/v1/pricing/changes", params, opts, &out, nil); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetVerificationPriceList returns your phone verification prices by prefix, then method: the price
// of one code (GET /v1/pricing?product=verification). The longest prefix of the number wins, and a
// code is charged rounded up to the cent. It shares the version of GetPriceList. With params.Version
// set it returns ErrNotModified when that version is still current.
func (s *PricingService) GetVerificationPriceList(ctx context.Context, params *PricingParams, opts ...RequestOption) (*VerificationPriceList, error) {
	var out VerificationPriceList
	if err := s.getPricing(ctx, "/v1/pricing", params, opts, &out, verificationProduct); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetVerificationPriceChanges returns every approved change of the verification prices that takes
// effect in the future (GET /v1/pricing/changes?product=verification). Like GetPriceChanges it is a
// snapshot.
func (s *PricingService) GetVerificationPriceChanges(ctx context.Context, params *PricingParams, opts ...RequestOption) (*VerificationPriceChanges, error) {
	var out VerificationPriceChanges
	if err := s.getPricing(ctx, "/v1/pricing/changes", params, opts, &out, verificationProduct); err != nil {
		return nil, err
	}
	return &out, nil
}

// verificationProduct is the query of the verification price reads.
var verificationProduct = url.Values{"product": {string(PricingProductVerification)}}

func (s *PricingService) getPricing(ctx context.Context, path string, params *PricingParams, opts []RequestOption, out any, query url.Values) error {
	var header http.Header
	if params != nil && params.Version != "" {
		if !validETagValue(params.Version) {
			return newValidationError("version must be printable ASCII without quotes or spaces")
		}
		header = http.Header{"If-None-Match": {`"` + params.Version + `"`}}
	}
	rc, err := newRequestConfig(opts)
	if err != nil {
		return err
	}
	req := request{requestConfig: rc, method: http.MethodGet, path: path, query: query, header: header, maxBody: maxPricingBodySize}
	_, err = s.t.do(ctx, req, out)
	return err
}

// validETagValue reports whether v can go inside a quoted entity tag.
func validETagValue(v string) bool {
	for i := 0; i < len(v); i++ {
		if c := v[i]; c <= ' ' || c == '"' || c >= 0x7f {
			return false
		}
	}
	return true
}
