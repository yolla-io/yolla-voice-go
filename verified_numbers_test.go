package yollavoice

import (
	"context"
	"errors"
	"testing"
)

const verifiedJSON = `{"phone":"4915112345678","externalUserId":"u1","source":"api","method":"sms","verificationId":"ver_1","verifiedAt":"2026-12-03T10:05:12.000Z"}`

func TestVerifiedNumbersList(t *testing.T) {
	rt := script(respond(200, `{"items":[`+verifiedJSON+`],"nextCursor":"c2"}`), respond(200, `{"items":[`+verifiedJSON+`,`+verifiedJSON+`],"nextCursor":null}`))
	c := testClient(t, rt)
	page, err := c.VerifiedNumbers.List(context.Background(), ListVerifiedNumbersParams{ExternalUserID: "u1", Limit: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 || page.Items[0].Source != VerifiedNumberSourceAPI || page.Items[0].Method != VerificationMethodNameSms ||
		!page.HasNextPage() || page.NextCursor != "c2" {
		t.Fatalf("%+v", page)
	}
	q := rt.requests[0].URL.Query()
	if rt.requests[0].URL.Path != "/api/v1/verified-numbers" || q.Get("externalUserId") != "u1" || q.Get("limit") != "1" || q.Has("cursor") || q.Has("phone") {
		t.Fatalf("query %s", rt.requests[0].URL.RawQuery)
	}
	next, err := page.NextPage(context.Background())
	if err != nil || len(next.Items) != 2 || next.HasNextPage() {
		t.Fatalf("%v %+v", err, next)
	}
	if q := rt.requests[1].URL.Query(); q.Get("cursor") != "c2" || q.Get("externalUserId") != "u1" {
		t.Fatalf("next query %s", rt.requests[1].URL.RawQuery)
	}
	if _, err := next.NextPage(context.Background()); !errors.Is(err, ErrValidation) || rt.calls() != 2 {
		t.Fatalf("past the last page: %v", err)
	}
	if _, err := c.VerifiedNumbers.List(context.Background(), ListVerifiedNumbersParams{Limit: -1}); !errors.Is(err, ErrValidation) {
		t.Fatalf("negative limit: %v", err)
	}
}

func TestVerifiedNumbersListAll(t *testing.T) {
	rt := script(respond(200, `{"items":[`+verifiedJSON+`],"nextCursor":"c2"}`), respond(200, `{"items":[`+verifiedJSON+`],"nextCursor":null}`))
	c := testClient(t, rt)
	n := 0
	for number, err := range c.VerifiedNumbers.ListAll(context.Background(), ListVerifiedNumbersParams{}) {
		if err != nil || number.Phone != "4915112345678" {
			t.Fatalf("%v %+v", err, number)
		}
		n++
	}
	if n != 2 || rt.calls() != 2 {
		t.Fatalf("items %d calls %d", n, rt.calls())
	}
	failing := testClient(t, script(respond(401, apiErrJSON("invalid_api_key"))))
	seen := 0
	for _, err := range failing.VerifiedNumbers.ListAll(context.Background(), ListVerifiedNumbersParams{}) {
		seen++
		if !errors.Is(err, ErrAuthentication) {
			t.Fatalf("err %v", err)
		}
	}
	if seen != 1 {
		t.Fatalf("failure yielded %d pairs", seen)
	}
}

func TestVerifiedNumbersDelete(t *testing.T) {
	rt := script(respond(204, ""))
	c := testClient(t, rt)
	if err := c.VerifiedNumbers.Delete(context.Background(), "4915112345678"); err != nil {
		t.Fatal(err)
	}
	if r := rt.requests[0]; r.Method != "DELETE" || r.URL.Path != "/api/v1/verified-numbers/4915112345678" {
		t.Fatalf("request %s %s", r.Method, r.URL.Path)
	}
	if err := c.VerifiedNumbers.Delete(context.Background(), "++4915112345678"); !errors.Is(err, ErrValidation) || rt.calls() != 1 {
		t.Fatalf("two pluses: %v", err)
	}
	nf := testClient(t, script(respond(404, apiErrJSON("verified_number_not_found"))))
	if err := nf.VerifiedNumbers.Delete(context.Background(), "4915112345678"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("404: %v", err)
	}
	rt = script(respond(503, apiErrJSON("service_unavailable")), respond(204, ""))
	if err := testClient(t, rt).VerifiedNumbers.Delete(context.Background(), "4915112345678"); !errors.Is(err, ErrServer) || rt.calls() != 1 {
		t.Fatalf("delete retried: %v, %d calls", err, rt.calls())
	}
}
