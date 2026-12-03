package yollavoice

import (
	"encoding/json"
	"reflect"
	"slices"
	"strconv"
	"testing"
	"time"
)

func TestEventConstants(t *testing.T) {
	want := map[string]string{
		EventCallInitiated: "call.initiated", EventCallAnswered: "call.answered", EventCallHeld: "call.held",
		EventCallUnheld: "call.unheld", EventCallHoldFailed: "call.hold_failed", EventCallCompleted: "call.completed", EventCallBilled: "call.billed",
		EventCallExpired: "call.expired", EventCallQuality: "call.quality", EventBalanceLow: "balance.low",
		EventPricingChanged: "pricing.changed", EventVerificationVerified: "verification.verified",
		EventVerificationFailed: "verification.failed", EventWebhookTest: "webhook.test",
	}
	for got, w := range want {
		if got != w {
			t.Fatalf("%q != %q", got, w)
		}
	}
}

func TestParseWebhookEvent(t *testing.T) {
	ev, err := ParseWebhookEvent([]byte(`{"id":"e1","type":"call.completed","seq":6,"createdAt":"2026-11-23T10:15:00.250Z","data":{"call":{"id":"call_1","status":"completed"}}}`))
	if err != nil {
		t.Fatal(err)
	}
	c, ok := ev.(*CallEvent)
	if !ok || c.Data.Call.ID != "call_1" || ev.ID() != "e1" || ev.Seq() != 6 ||
		!ev.CreatedAt().Equal(time.Date(2026, 11, 23, 10, 15, 0, 250e6, time.UTC)) {
		t.Fatalf("%#v", ev)
	}
	if _, err := ParseWebhookEvent([]byte(`{"type":"x"}`)); err == nil {
		t.Fatal("missing id must fail")
	}
}

func TestHoldConstantsMatchContract(t *testing.T) {
	data := contractSchema(t, "CallEvent")["allOf"].([]any)[1].(map[string]any)["properties"].(map[string]any)["data"]
	hold := data.(map[string]any)["properties"].(map[string]any)["hold"].(map[string]any)["properties"].(map[string]any)
	enum := func(name string) []string {
		var values []string
		for _, v := range hold[name].(map[string]any)["enum"].([]any) {
			values = append(values, v.(string))
		}
		slices.Sort(values)
		return values
	}
	cases := map[string][]string{
		"action":    {string(HoldActionHold), string(HoldActionUnhold)},
		"initiator": {string(HoldInitiatorClient), string(HoldInitiatorServer)},
		"leg":       {string(HoldLegCallee), string(HoldLegCaller)},
	}
	for name, got := range cases {
		if want := enum(name); !slices.Equal(got, want) {
			t.Errorf("hold %s constants = %v, contract = %v", name, got, want)
		}
	}
}

func TestOnlyPointerEventsImplementEvent(t *testing.T) {
	event := reflect.TypeFor[Event]()
	for _, v := range []any{CallEvent{}, QualityEvent{}, BalanceEvent{}, PricingEvent{}, VerificationEvent{}, TestEvent{}, UnknownEvent{}} {
		typ := reflect.TypeOf(v)
		if typ.Implements(event) {
			t.Errorf("%s implements Event; only *%s must", typ, typ.Name())
		}
		if !reflect.PointerTo(typ).Implements(event) {
			t.Errorf("*%s does not implement Event", typ.Name())
		}
	}
}

func TestEventMarshalRoundTrip(t *testing.T) {
	f := loadWebhookFixture(t)
	bodies := append([]json.RawMessage{}, f.Events...)
	bodies = append(bodies,
		json.RawMessage(`{"id":"evt_u","type":"call.transferred","seq":4,"createdAt":"2026-11-23T10:15:00.25Z","data":{"to":"x","n":[1,2.50],"s":"é"}}`),
		json.RawMessage(`{"id":"evt_v","type":"call.transferred"}`),
	)
	for _, body := range bodies {
		ev, err := ParseWebhookEvent(body)
		if err != nil {
			t.Fatalf("%s: %v", body, err)
		}
		out, err := json.Marshal(ev)
		if err != nil {
			t.Fatal(err)
		}
		var wire map[string]json.RawMessage
		if err := json.Unmarshal(out, &wire); err != nil {
			t.Fatal(err)
		}
		if string(wire["id"]) != strconv.Quote(ev.ID()) || string(wire["type"]) != strconv.Quote(ev.Type()) {
			t.Fatalf("wire shape lost the envelope: %s", out)
		}
		back, err := ParseWebhookEvent(out)
		if err != nil {
			t.Fatalf("%s: %v", out, err)
		}
		if !reflect.DeepEqual(back, ev) {
			t.Fatalf("round trip changed the event:\n got %#v\nwant %#v", back, ev)
		}
	}
	u, _ := ParseWebhookEvent(bodies[len(bodies)-2])
	out, _ := json.Marshal(u)
	back, _ := ParseWebhookEvent(out)
	if got := string(back.(*UnknownEvent).Data); got != `{"to":"x","n":[1,2.50],"s":"é"}` {
		t.Fatalf("unknown data changed: %s", got)
	}
}

func TestParseUnknownEventLenientEnvelope(t *testing.T) {
	for _, body := range []string{
		`{"id":"e1","type":"call.transferred","seq":1.5,"data":{"a":1}}`,
		`{"id":"e1","type":"call.transferred","seq":"x","createdAt":"yesterday","data":{"a":1}}`,
	} {
		ev, err := ParseWebhookEvent([]byte(body))
		if err != nil {
			t.Fatalf("%s: %v", body, err)
		}
		u, ok := ev.(*UnknownEvent)
		if !ok || u.ID() != "e1" || u.Seq() != 0 || !u.CreatedAt().IsZero() || string(u.Data) != `{"a":1}` {
			t.Fatalf("%s: %#v", body, ev)
		}
	}
	// Known types keep the strict envelope.
	for _, body := range []string{
		`{"id":"e1","type":"webhook.test","seq":1.5,"data":{}}`,
		`{"id":"e1","type":"webhook.test","createdAt":"yesterday","data":{}}`,
		`{"id":1,"type":"call.transferred"}`,
		`{"id":"e1","type":null}`,
	} {
		if _, err := ParseWebhookEvent([]byte(body)); err == nil {
			t.Fatalf("%s: want an error", body)
		}
	}
}

func TestParseCallBilled(t *testing.T) {
	ev, err := ParseWebhookEvent([]byte(`{"id":"e9","type":"call.billed","seq":7,"createdAt":"2026-11-23T10:15:05Z","data":{"call":{"id":"call_1","status":"completed","billedDuration":42,"price":{"amount":"0.1260","currency":"USD"}}}}`))
	if err != nil {
		t.Fatal(err)
	}
	c, ok := ev.(*CallEvent)
	if !ok || ev.Type() != EventCallBilled || ev.Seq() != 7 || c.Data.Call.Price == nil ||
		c.Data.Call.BilledDuration == nil || *c.Data.Call.BilledDuration != 42 {
		t.Fatalf("%#v", ev)
	}
}

func TestParsePricingChanged(t *testing.T) {
	ev, err := ParseWebhookEvent([]byte(`{"id":"evt_p","type":"pricing.changed","seq":0,"createdAt":"2026-12-02T15:20:00.000Z","data":{"version":"rv_01J9ZK3V6H2M8Q4R5S6T7V8W9X"}}`))
	if err != nil {
		t.Fatal(err)
	}
	p, ok := ev.(*PricingEvent)
	if !ok || ev.Type() != EventPricingChanged || ev.Seq() != 0 || p.Data.Version != "rv_01J9ZK3V6H2M8Q4R5S6T7V8W9X" {
		t.Fatalf("%#v", ev)
	}
	for _, body := range []string{
		`{"id":"evt_p","type":"pricing.changed","seq":0}`,
		`{"id":"evt_p","type":"pricing.changed","seq":0,"data":{"version":1}}`,
	} {
		if _, err := ParseWebhookEvent([]byte(body)); err == nil {
			t.Errorf("%s: want an error", body)
		}
	}
}

func TestPricingDataMatchesContract(t *testing.T) {
	data := contractSchema(t, "PricingEvent")["allOf"].([]any)[1].(map[string]any)["properties"].(map[string]any)["data"].(map[string]any)
	if got, want := jsonTags(reflect.TypeOf(PricingData{})), sortedKeys(data["properties"].(map[string]any)); !reflect.DeepEqual(got, want) {
		t.Fatalf("PricingData tags %v, contract properties %v", got, want)
	}
}

func TestParsePricingChangedProduct(t *testing.T) {
	for body, want := range map[string]*PricingProduct{
		`{"id":"e","type":"pricing.changed","seq":0,"data":{"version":"rv_1","product":"verification"}}`: Ptr(PricingProductVerification),
		`{"id":"e","type":"pricing.changed","seq":0,"data":{"version":"rv_1","product":"call"}}`:         Ptr(PricingProductCall),
		`{"id":"e","type":"pricing.changed","seq":0,"data":{"version":"rv_1","product":null}}`:           nil,
	} {
		ev, err := ParseWebhookEvent([]byte(body))
		if err != nil {
			t.Fatal(err)
		}
		got := ev.(*PricingEvent).Data.Product
		if (got == nil) != (want == nil) || got != nil && *got != *want {
			t.Errorf("%s: product %v", body, got)
		}
	}
}

func TestParseVerificationEvents(t *testing.T) {
	ev, err := ParseWebhookEvent([]byte(`{"id":"e1","type":"verification.verified","seq":0,"createdAt":"2026-12-03T10:05:12.000Z","data":{"verificationId":"ver_1","phone":"4915112345678","externalUserId":"u1","method":"sms","source":"api"}}`))
	if err != nil {
		t.Fatal(err)
	}
	v, ok := ev.(*VerificationEvent)
	if !ok || ev.Type() != EventVerificationVerified || ev.Seq() != 0 || v.Data.VerificationID != "ver_1" || v.Data.Phone != "4915112345678" ||
		v.Data.ExternalUserID == nil || *v.Data.ExternalUserID != "u1" || v.Data.Method != VerificationMethodNameSms ||
		v.Data.Source != VerificationSourceAPI || v.Data.Reason != "" {
		t.Fatalf("%#v", ev)
	}
	ev, err = ParseWebhookEvent([]byte(`{"id":"e2","type":"verification.failed","seq":0,"data":{"verificationId":"ver_2","phone":"4915112345678","externalUserId":null,"method":"voice","source":"dashboard","reason":"checks_exhausted"}}`))
	if err != nil {
		t.Fatal(err)
	}
	v, ok = ev.(*VerificationEvent)
	if !ok || ev.Type() != EventVerificationFailed || v.Data.ExternalUserID != nil || v.Data.Reason != VerificationFailChecksExhausted || v.Data.Source != VerificationSourceDashboard {
		t.Fatalf("%#v", ev)
	}
	if _, err := ParseWebhookEvent([]byte(`{"id":"e3","type":"verification.failed","seq":0}`)); err == nil {
		t.Fatal("missing data must fail")
	}
	out, err := json.Marshal(ev)
	if err != nil {
		t.Fatal(err)
	}
	back, err := ParseWebhookEvent(out)
	if err != nil || !reflect.DeepEqual(back, ev) {
		t.Fatalf("round trip: %v\n got %#v\nwant %#v", err, back, ev)
	}
}

func TestVerificationDataMatchesContract(t *testing.T) {
	failed := contractSchema(t, "VerificationFailedEvent")["allOf"].([]any)[1].(map[string]any)["properties"].(map[string]any)["data"].(map[string]any)
	props := map[string]bool{}
	for k := range contractSchema(t, "VerificationEventData")["properties"].(map[string]any) {
		props[k] = true
	}
	for _, part := range failed["allOf"].([]any) {
		inline, _ := part.(map[string]any)["properties"].(map[string]any)
		for k := range inline {
			props[k] = true
		}
	}
	var want []string
	for k := range props {
		want = append(want, k)
	}
	slices.Sort(want)
	if got := jsonTags(reflect.TypeOf(VerificationData{})); !slices.Equal(got, want) {
		t.Fatalf("VerificationData tags %v, contract properties %v", got, want)
	}
	reasons := contractSchemaReasons(failed)
	if got := []string{string(VerificationFailChecksExhausted), string(VerificationFailExpired)}; !slices.Equal(got, reasons) {
		t.Fatalf("reason constants %v, contract %v", got, reasons)
	}
}

func contractSchemaReasons(failed map[string]any) []string {
	var out []string
	for _, part := range failed["allOf"].([]any) {
		inline, _ := part.(map[string]any)["properties"].(map[string]any)
		if r, ok := inline["reason"].(map[string]any); ok {
			for _, v := range r["enum"].([]any) {
				out = append(out, v.(string))
			}
		}
	}
	slices.Sort(out)
	return out
}
