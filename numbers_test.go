package yollavoice

import (
	"context"
	"encoding/json"
	"testing"
)

// A leading + is dropped from every number before the request is sent.
func TestLeadingPlusIsDropped(t *testing.T) {
	ctx := context.Background()
	rt := script(
		respond(201, createdJSON),
		respond(200, priceJSON, "Content-Type", "application/json"),
		respond(200, `{"items":[]}`),
		respond(201, sentJSON),
		respond(200, `{"items":[],"nextCursor":null}`),
		respond(204, ""),
	)
	c := testClient(t, rt)
	from := "+442071234567"
	if _, err := c.Calls.Create(ctx, CreateCallParams{To: "+4915112345678", From: &from, ExternalUserID: "u1"}); err != nil {
		t.Fatal(err)
	}
	if from != "+442071234567" {
		t.Fatalf("the caller's From was changed: %q", from)
	}
	if _, err := c.Pricing.GetNumberPrice(ctx, "+4915112345678"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Verifications.ListMethods(ctx, "+4915112345678"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Verifications.Create(ctx, CreateVerificationParams{Phone: "+4915112345678", ExternalUserID: "u1"}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.VerifiedNumbers.List(ctx, ListVerifiedNumbersParams{Phone: "+4915112345678"}); err != nil {
		t.Fatal(err)
	}
	if err := c.VerifiedNumbers.Delete(ctx, "+4915112345678"); err != nil {
		t.Fatal(err)
	}

	body := func(i int) map[string]any {
		t.Helper()
		var m map[string]any
		if err := json.Unmarshal([]byte(rt.bodies[i]), &m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	if m := body(0); m["to"] != "4915112345678" || m["from"] != "442071234567" {
		t.Errorf("call body %v", m)
	}
	if p := rt.requests[1].URL.Path; p != "/api/v1/pricing/numbers/4915112345678" {
		t.Errorf("pricing path %s", p)
	}
	if q := rt.requests[2].URL.Query().Get("phone"); q != "4915112345678" {
		t.Errorf("methods phone %s", q)
	}
	if m := body(3); m["phone"] != "4915112345678" {
		t.Errorf("verification body %v", m)
	}
	if q := rt.requests[4].URL.Query().Get("phone"); q != "4915112345678" {
		t.Errorf("list phone %s", q)
	}
	if p := rt.requests[5].URL.Path; p != "/api/v1/verified-numbers/4915112345678" {
		t.Errorf("delete path %s", p)
	}
}
