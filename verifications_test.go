package yollavoice

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
)

const sentJSON = `{"verificationId":"ver_1","method":"sms","expiresAt":"2026-12-03T10:10:12.000Z","codeLength":6,"price":"0.02","currency":"USD"}`

func apiErrJSON(code string) string {
	return `{"error":{"code":"` + code + `","message":"m","requestId":"r"}}`
}

func validVerification() CreateVerificationParams {
	return CreateVerificationParams{Phone: "4915112345678", ExternalUserID: "u1"}
}

func TestListMethods(t *testing.T) {
	rt := script(respond(200, `{"items":[{"method":"sms","price":"0.02","currency":"USD","codeLength":6,"codeTtlSeconds":600},{"method":"voice","price":"0.05","currency":"USD","codeLength":6,"codeTtlSeconds":600,"languages":["en","de"]}]}`))
	c := testClient(t, rt)
	got, err := c.Verifications.ListMethods(context.Background(), "4915112345678")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Method != VerificationMethodNameSms || got[1].Method != VerificationMethodNameVoice ||
		!reflect.DeepEqual(got[1].Languages, []string{"en", "de"}) || got[0].CodeTTLSeconds != 600 {
		t.Fatalf("%+v", got)
	}
	r := rt.requests[0]
	if r.Method != "GET" || r.URL.Path != "/api/v1/verifications/methods" || r.URL.Query().Get("phone") != "4915112345678" {
		t.Fatalf("request %s %s", r.Method, r.URL)
	}
	for _, p := range []string{"++4915112345678", "123456", "0491511234567", "49151x"} {
		if _, err := c.Verifications.ListMethods(context.Background(), p); !errors.Is(err, ErrValidation) {
			t.Errorf("%q: %v", p, err)
		}
	}
	if rt.calls() != 1 {
		t.Fatal("validation must not do I/O")
	}
	empty := testClient(t, script(respond(200, `{"items":[]}`)))
	if got, err := empty.Verifications.ListMethods(context.Background(), "4915112345678"); err != nil || len(got) != 0 {
		t.Fatalf("empty list: %v %v", got, err)
	}
}

func TestVerificationCreate(t *testing.T) {
	rt := script(respond(201, sentJSON))
	c := testClient(t, rt)
	got, err := c.Verifications.Create(context.Background(), validVerification())
	if err != nil {
		t.Fatal(err)
	}
	if got.VerificationID != "ver_1" || got.Method != VerificationMethodNameSms || got.CodeLength != 6 || got.Price != "0.02" || got.ExpiresAt.IsZero() {
		t.Fatalf("%+v", got)
	}
	r := rt.requests[0]
	if r.Method != "POST" || r.URL.Path != "/api/v1/verifications" || !uuidV4.MatchString(r.Header.Get("Idempotency-Key")) {
		t.Fatalf("request %s %s key %q", r.Method, r.URL.Path, r.Header.Get("Idempotency-Key"))
	}
	if rt.bodies[0] != `{"phone":"4915112345678","externalUserId":"u1"}` {
		t.Fatalf("body %s", rt.bodies[0])
	}

	rt = script(respond(201, sentJSON))
	c = testClient(t, rt)
	p := validVerification()
	p.Method, p.Language = VerificationMethodNameVoice, "en"
	if _, err := c.Verifications.Create(context.Background(), p, WithIdempotencyKey("k1")); err != nil {
		t.Fatal(err)
	}
	if rt.bodies[0] != `{"phone":"4915112345678","externalUserId":"u1","method":"voice","language":"en"}` ||
		rt.requests[0].Header.Get("Idempotency-Key") != "k1" {
		t.Fatalf("body %s key %q", rt.bodies[0], rt.requests[0].Header.Get("Idempotency-Key"))
	}
}

func TestVerificationCreateRetriesWithSameKey(t *testing.T) {
	rt := script(respond(503, apiErrJSON("provider_unavailable")), respond(201, sentJSON))
	c := testClient(t, rt)
	if _, err := c.Verifications.Create(context.Background(), validVerification()); err != nil {
		t.Fatal(err)
	}
	k1, k2 := rt.requests[0].Header.Get("Idempotency-Key"), rt.requests[1].Header.Get("Idempotency-Key")
	if rt.calls() != 2 || k1 == "" || k1 != k2 {
		t.Fatalf("keys %q %q calls %d", k1, k2, rt.calls())
	}
}

func TestVerificationCreateValidation(t *testing.T) {
	rt := script(respond(201, sentJSON))
	c := testClient(t, rt)
	bad := []CreateVerificationParams{
		{Phone: "++4915112345678", ExternalUserID: "u1"},
		{Phone: "123", ExternalUserID: "u1"},
		{Phone: "4915112345678"},
		{Phone: "4915112345678", ExternalUserID: strings.Repeat("u", 129)},
	}
	for _, p := range bad {
		if _, err := c.Verifications.Create(context.Background(), p); !errors.Is(err, ErrValidation) {
			t.Errorf("%+v: %v", p, err)
		}
	}
	_, err := c.Verifications.Create(context.Background(), validVerification(), WithIdempotencyKey(strings.Repeat("k", 129)))
	if !errors.Is(err, ErrValidation) || rt.calls() != 0 {
		t.Fatalf("long key: %v, calls %d", err, rt.calls())
	}
}

func TestVerificationCreateErrors(t *testing.T) {
	cases := []struct {
		status   int
		code     string
		sentinel error
	}{
		{402, "insufficient_funds", ErrInsufficientBalance},
		{403, "destination_blocked", ErrPermission},
		{409, "idempotency_conflict", ErrConflict},
		{422, "invalid_params", ErrValidation},
	}
	for _, tc := range cases {
		c := testClient(t, script(respond(tc.status, apiErrJSON(tc.code))))
		_, err := c.Verifications.Create(context.Background(), validVerification())
		var apiErr *APIError
		if !errors.Is(err, tc.sentinel) || !errors.As(err, &apiErr) || apiErr.Code != tc.code {
			t.Errorf("%d: %v", tc.status, err)
		}
	}
}

func TestVerificationGet(t *testing.T) {
	rt := script(respond(200, `{"verificationId":"a/b","phone":"4915112345678","externalUserId":null,"source":"dashboard","status":"pending","codeLength":6,"expiresAt":"2026-12-03T10:10:12.000Z","checks":1,"resends":0,"createdAt":"2026-12-03T10:00:12.000Z","verifiedAt":null,"attempts":[{"attemptId":"vat_1","method":"voice","language":"en","deliveryStatus":"sent","price":"0.05","currency":"USD","createdAt":"2026-12-03T10:00:12.000Z"}]}`))
	c := testClient(t, rt)
	v, err := c.Verifications.Get(context.Background(), "a/b")
	if err != nil {
		t.Fatal(err)
	}
	if v.ExternalUserID != nil || v.VerifiedAt != nil || v.Source != VerificationSourceDashboard || v.Status != VerificationStatusPending ||
		v.Checks != 1 || len(v.Attempts) != 1 || v.Attempts[0].DeliveryStatus != VerificationAttemptDeliveryStatusSent {
		t.Fatalf("%+v", v)
	}
	if r := rt.requests[0]; r.Method != "GET" || r.URL.EscapedPath() != "/api/v1/verifications/a%2Fb" {
		t.Fatalf("request %s %s", r.Method, r.URL.EscapedPath())
	}
	if _, err := c.Verifications.Get(context.Background(), ""); !errors.Is(err, ErrValidation) {
		t.Fatalf("empty id: %v", err)
	}
	nf := testClient(t, script(respond(404, apiErrJSON("verification_not_found"))))
	if _, err := nf.Verifications.Get(context.Background(), "x"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("404: %v", err)
	}
}

func TestVerificationCheck(t *testing.T) {
	rt := script(respond(200, `{"status":"verified","phone":"4915112345678","externalUserId":"u1"}`))
	c := testClient(t, rt)
	got, err := c.Verifications.Check(context.Background(), "ver_1", "482913")
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != VerificationCheckedStatusVerified || got.ExternalUserID == nil || *got.ExternalUserID != "u1" {
		t.Fatalf("%+v", got)
	}
	if r := rt.requests[0]; r.Method != "POST" || r.URL.Path != "/api/v1/verifications/ver_1/check" || rt.bodies[0] != `{"code":"482913"}` {
		t.Fatalf("request %s %s body %s", r.Method, r.URL.Path, rt.bodies[0])
	}
}

func TestVerificationCheckErrors(t *testing.T) {
	c := testClient(t, script(respond(422, apiErrJSON("invalid_code"))))
	_, err := c.Verifications.Check(context.Background(), "ver_1", "1")
	var apiErr *APIError
	if !errors.Is(err, ErrValidation) || !errors.As(err, &apiErr) || apiErr.Code != "invalid_code" {
		t.Fatalf("wrong code: %v", err)
	}
	c = testClient(t, script(respond(410, apiErrJSON("verification_expired"))))
	if _, err := c.Verifications.Check(context.Background(), "ver_1", "1"); !errors.As(err, &apiErr) || apiErr.Status != 410 || apiErr.Code != "verification_expired" {
		t.Fatalf("expired: %v", err)
	}
}

func TestVerificationCheckAndResendAreNotRetried(t *testing.T) {
	rt := script(respond(503, apiErrJSON("service_unavailable")), respond(200, `{"status":"verified","phone":"4915112345678","externalUserId":null}`))
	c := testClient(t, rt)
	if _, err := c.Verifications.Check(context.Background(), "ver_1", "1"); !errors.Is(err, ErrServer) {
		t.Fatalf("check: %v", err)
	}
	if rt.calls() != 1 {
		t.Fatalf("check retried: %d calls", rt.calls())
	}
	rt = script(respond(503, apiErrJSON("provider_unavailable")), respond(200, sentJSON))
	c = testClient(t, rt)
	if _, err := c.Verifications.Resend(context.Background(), "ver_1", nil); !errors.Is(err, ErrServer) || rt.calls() != 1 {
		t.Fatalf("resend retried: %v, %d calls", err, rt.calls())
	}
}

func TestVerificationResend(t *testing.T) {
	rt := script(respond(200, sentJSON), respond(200, sentJSON))
	c := testClient(t, rt)
	if _, err := c.Verifications.Resend(context.Background(), "ver_1", nil); err != nil {
		t.Fatal(err)
	}
	if r := rt.requests[0]; r.Method != "POST" || r.URL.Path != "/api/v1/verifications/ver_1/resend" || rt.bodies[0] != `{}` {
		t.Fatalf("request %s %s body %s", r.Method, r.URL.Path, rt.bodies[0])
	}
	got, err := c.Verifications.Resend(context.Background(), "ver_1", &ResendVerificationParams{Method: VerificationMethodNameVoice, Language: "en"})
	if err != nil || got.VerificationID != "ver_1" {
		t.Fatalf("%v %+v", err, got)
	}
	if rt.bodies[1] != `{"method":"voice","language":"en"}` {
		t.Fatalf("body %s", rt.bodies[1])
	}
	rl := testClient(t, script(respond(429, apiErrJSON("rate_limited"), "Retry-After", "42")))
	_, err = rl.Verifications.Resend(context.Background(), "ver_1", nil, WithRequestMaxRetries(0))
	var apiErr *APIError
	if !errors.Is(err, ErrRateLimit) || !errors.As(err, &apiErr) || apiErr.RetryAfter.Seconds() != 42 {
		t.Fatalf("429: %v", err)
	}
}

func TestCreateVerificationParamsMatchContract(t *testing.T) {
	doc := loadContract(t)
	schemas := doc["components"].(map[string]any)["schemas"].(map[string]any)
	for name, typ := range map[string]reflect.Type{
		"CreateVerificationRequest": reflect.TypeOf(CreateVerificationParams{}),
		"ResendVerificationRequest": reflect.TypeOf(ResendVerificationParams{}),
	} {
		want := sortedKeys(schemas[name].(map[string]any)["properties"].(map[string]any))
		if got := jsonTags(typ); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: JSON tags %v, contract properties %v", typ.Name(), got, want)
		}
	}
}

func TestVerificationMethodNamesMatchContract(t *testing.T) {
	got := []string{string(VerificationMethodNameFlashCall), string(VerificationMethodNameSms), string(VerificationMethodNameVoice), string(VerificationMethodNameWhatsapp)}
	if want := contractEnum(t, "VerificationMethodName"); !reflect.DeepEqual(got, want) {
		t.Fatalf("constants %v, contract %v", got, want)
	}
}
