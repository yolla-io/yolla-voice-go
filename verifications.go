package yollavoice

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"unicode/utf8"
)

const maxExternalUserIDBytes = 128

// VerificationsService sends and checks phone verification codes.
type VerificationsService struct{ t *transport }

// CreateVerificationParams are the parameters of VerificationsService.Create.
type CreateVerificationParams struct {
	// Phone is the number to verify: 7 to 15 digits, international format, no leading 0 or +.
	Phone string `json:"phone"`
	// ExternalUserID is your identifier of the user the number is verified for: 1 to 128 bytes of
	// UTF-8, no control characters.
	ExternalUserID string `json:"externalUserId"`
	// Method is how the code is sent. Empty uses the first method of ListMethods.
	Method VerificationMethodName `json:"method,omitempty"`
	// Language is the language of a voice code, one of Languages of the method. Required for
	// VerificationMethodNameVoice.
	Language string `json:"language,omitempty"`
}

// ResendVerificationParams are the optional parameters of VerificationsService.Resend. Zero values
// keep the method (and language) of the last send.
type ResendVerificationParams struct {
	Method   VerificationMethodName `json:"method,omitempty"`
	Language string                 `json:"language,omitempty"`
}

// ListMethods returns the methods a code can be sent to the number by, in the recommended order
// (the first is the default of Create), each with its price (GET /v1/verifications/methods). A
// number with no available method gives an empty slice.
func (s *VerificationsService) ListMethods(ctx context.Context, phone string, opts ...RequestOption) ([]VerificationMethod, error) {
	if err := validatePhone("phone", phone); err != nil {
		return nil, err
	}
	rc, err := newRequestConfig(opts)
	if err != nil {
		return nil, err
	}
	req := request{requestConfig: rc, method: http.MethodGet, path: "/v1/verifications/methods", query: url.Values{"phone": {phone}}}
	var out struct {
		Items []VerificationMethod `json:"items"`
	}
	if _, err := s.t.do(ctx, req, &out); err != nil {
		return nil, err
	}
	return out.Items, nil
}

// Create sends a code to the number (POST /v1/verifications). The price of the send is charged
// before the code goes out. The idempotency key defaults to a random UUID v4 that stays the same
// across the SDK's own retries; WithIdempotencyKey overrides it (at most 128 characters).
func (s *VerificationsService) Create(ctx context.Context, params CreateVerificationParams, opts ...RequestOption) (*VerificationSent, error) {
	rc, err := newRequestConfig(opts)
	if err != nil {
		return nil, err
	}
	key := rc.idempotencyKey
	if utf8.RuneCountInString(key) > maxIdempotencyKeyLength {
		return nil, newValidationError(fmt.Sprintf("idempotency key must be at most %d characters", maxIdempotencyKeyLength))
	}
	if err := validatePhone("Phone", params.Phone); err != nil {
		return nil, err
	}
	if params.ExternalUserID == "" || len(params.ExternalUserID) > maxExternalUserIDBytes {
		return nil, newValidationError(fmt.Sprintf("ExternalUserID: must be 1 to %d bytes", maxExternalUserIDBytes))
	}
	if key == "" {
		key = newUUID()
	}
	req := request{
		requestConfig: rc,
		method:        http.MethodPost,
		path:          "/v1/verifications",
		body:          params,
		header:        http.Header{"Idempotency-Key": {key}},
	}
	var out VerificationSent
	if _, err := s.t.do(ctx, req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Get returns a verification with its status and the sends made for it
// (GET /v1/verifications/{verificationId}). The code is never returned.
func (s *VerificationsService) Get(ctx context.Context, verificationID string, opts ...RequestOption) (*Verification, error) {
	var out Verification
	if err := s.call(ctx, http.MethodGet, verificationID, "", nil, false, opts, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Check checks the code the user typed (POST /v1/verifications/{verificationId}/check). A right
// code verifies the number. A wrong code returns an *APIError with Status 422 and Code
// "invalid_code" and uses one of the 5 checks. Check is not retried by the SDK: a repeat could use
// another check.
func (s *VerificationsService) Check(ctx context.Context, verificationID, code string, opts ...RequestOption) (*VerificationChecked, error) {
	var out VerificationChecked
	body := CheckVerificationRequest{Code: code}
	if err := s.call(ctx, http.MethodPost, verificationID, "/check", body, true, opts, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Resend sends a new code, by the same method or by the one in params, and charges the price of the
// send (POST /v1/verifications/{verificationId}/resend). Pass nil to keep the method of the last
// send. Resend is not retried by the SDK: a repeat could charge twice.
func (s *VerificationsService) Resend(ctx context.Context, verificationID string, params *ResendVerificationParams, opts ...RequestOption) (*VerificationSent, error) {
	body := ResendVerificationParams{}
	if params != nil {
		body = *params
	}
	var out VerificationSent
	if err := s.call(ctx, http.MethodPost, verificationID, "/resend", body, true, opts, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (s *VerificationsService) call(ctx context.Context, method, verificationID, suffix string, body any, noRetry bool, opts []RequestOption, out any) error {
	rc, err := newRequestConfig(opts)
	if err != nil {
		return err
	}
	if verificationID == "" {
		return newValidationError("verificationID must not be empty")
	}
	req := request{
		requestConfig: rc,
		method:        method,
		path:          "/v1/verifications/" + url.PathEscape(verificationID) + suffix,
		body:          body,
		noRetry:       noRetry,
	}
	_, err = s.t.do(ctx, req, out)
	return err
}

// validatePhone checks a number for the verification endpoints: 7 to 15 digits, no leading 0 or +.
func validatePhone(field, value string) error {
	if len(value) > 0 && value[0] == '+' {
		return newValidationError(field + ": drop the leading +, use digits only")
	}
	ok := len(value) >= 7 && len(value) <= 15 && value[0] != '0'
	for i := 0; ok && i < len(value); i++ {
		ok = value[i] >= '0' && value[i] <= '9'
	}
	if !ok {
		return newValidationError(field + ": must be 7 to 15 digits in international format without a leading 0 or +")
	}
	return nil
}
