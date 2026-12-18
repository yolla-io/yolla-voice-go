package yollavoice

import (
	"context"
	"iter"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// VerifiedNumbersService reads and removes your verified numbers.
type VerifiedNumbersService struct{ t *transport }

// ListVerifiedNumbersParams are the filters of VerifiedNumbersService.List. Zero values are not sent.
type ListVerifiedNumbersParams struct {
	// Phone keeps only this number: digits; a leading + is dropped.
	Phone string
	// ExternalUserID keeps only the numbers verified for this user.
	ExternalUserID string
	// Limit is the page size (1 to 100). The API default is 50.
	Limit int
	// Cursor starts the listing at a page returned earlier.
	Cursor string
}

type listVerifiedNumbersResponse struct {
	Items      []VerifiedNumber `json:"items"`
	NextCursor *string          `json:"nextCursor"`
}

// VerifiedNumberPage is one page of verified numbers.
type VerifiedNumberPage struct {
	Items []VerifiedNumber
	// NextCursor is empty on the last page.
	NextCursor string

	svc    *VerifiedNumbersService
	params ListVerifiedNumbersParams
	opts   []RequestOption
}

// HasNextPage reports whether another page follows.
func (p *VerifiedNumberPage) HasNextPage() bool { return p.NextCursor != "" }

// NextPage fetches the next page with the same filters and request options. It returns an error,
// without a request, when there is no next page.
func (p *VerifiedNumberPage) NextPage(ctx context.Context) (*VerifiedNumberPage, error) {
	if !p.HasNextPage() {
		return nil, newValidationError("there is no next page")
	}
	params := p.params
	params.Cursor = p.NextCursor
	return p.svc.List(ctx, params, p.opts...)
}

// List returns one page of your verified numbers, the last verified first (GET /v1/verified-numbers).
func (s *VerifiedNumbersService) List(ctx context.Context, params ListVerifiedNumbersParams, opts ...RequestOption) (*VerifiedNumberPage, error) {
	rc, err := newRequestConfig(opts)
	if err != nil {
		return nil, err
	}
	if params.Limit < 0 {
		return nil, newValidationError("Limit must not be negative")
	}
	q := url.Values{}
	if params.Phone != "" {
		q.Set("phone", strings.TrimPrefix(params.Phone, "+"))
	}
	if params.ExternalUserID != "" {
		q.Set("externalUserId", params.ExternalUserID)
	}
	if params.Limit != 0 {
		q.Set("limit", strconv.Itoa(params.Limit))
	}
	if params.Cursor != "" {
		q.Set("cursor", params.Cursor)
	}
	req := request{requestConfig: rc, method: http.MethodGet, path: "/v1/verified-numbers", query: q}
	var out listVerifiedNumbersResponse
	if _, err := s.t.do(ctx, req, &out); err != nil {
		return nil, err
	}
	page := &VerifiedNumberPage{Items: out.Items, svc: s, params: params, opts: opts}
	if out.NextCursor != nil {
		page.NextCursor = *out.NextCursor
	}
	return page, nil
}

// ListAll iterates over every verified number of all pages, fetching pages lazily. A failure yields
// one (zero VerifiedNumber, error) pair and ends the iteration. params.Cursor applies to the first
// request only.
func (s *VerifiedNumbersService) ListAll(ctx context.Context, params ListVerifiedNumbersParams, opts ...RequestOption) iter.Seq2[VerifiedNumber, error] {
	return func(yield func(VerifiedNumber, error) bool) {
		page, err := s.List(ctx, params, opts...)
		for {
			if err != nil {
				yield(VerifiedNumber{}, err)
				return
			}
			for _, n := range page.Items {
				if !yield(n, nil) {
					return
				}
			}
			if !page.HasNextPage() {
				return
			}
			page, err = page.NextPage(ctx)
		}
	}
}

// Delete removes the number from your verified numbers (DELETE /v1/verified-numbers/{phone}). The
// verifications of the number stay. Delete is not retried by the SDK.
func (s *VerifiedNumbersService) Delete(ctx context.Context, phone string, opts ...RequestOption) error {
	phone, err := normalizePhone("phone", phone)
	if err != nil {
		return err
	}
	rc, err := newRequestConfig(opts)
	if err != nil {
		return err
	}
	req := request{requestConfig: rc, method: http.MethodDelete, path: "/v1/verified-numbers/" + url.PathEscape(phone), noRetry: true}
	_, err = s.t.do(ctx, req, nil)
	return err
}
