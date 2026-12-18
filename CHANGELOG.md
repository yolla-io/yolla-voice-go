# Changelog

## Unreleased

- A leading `+` is dropped from phone numbers instead of being rejected with `ErrValidation`: `Calls.Create` (`To`,
  `From`), `Pricing.GetNumberPrice`, `Verifications.ListMethods` and `Create`, `VerifiedNumbers.List` (`Phone`),
  `ListAll` and `Delete`. The caller's `From` string is not changed.

## 0.4.0

- Add phone verification: `Verifications.ListMethods`, `Create`, `Get`, `Check` and `Resend`, and
  `VerifiedNumbers.List`, `ListAll` and `Delete`. `Check`, `Resend` and `Delete` are never retried by the SDK.
- Add `Pricing.GetVerificationPriceList` and `Pricing.GetVerificationPriceChanges` for the verification prices.
- Add the `verification.verified` and `verification.failed` webhook events (`EventVerificationVerified`,
  `EventVerificationFailed`), parsed as `*VerificationEvent`.
- `PricingData` has the new `Product` field of `pricing.changed`.

## 0.3.0

- Add `Pricing.GetPriceList` (`GET /v1/pricing`) and `Pricing.GetPriceChanges` (`GET /v1/pricing/changes`) to keep
  a copy of your prices: the whole price list in force now and every approved future change, with the types
  `PriceList`, `PriceListItem`, `PriceChanges`, `PriceChange`, `PricePoint`, `PriceChangeKind` and
  `PriceChangeDirection`. `PricingParams.Version` makes the read conditional (`If-None-Match`); a current version
  returns the new sentinel `ErrNotModified`. These responses may be up to 32 MiB; other responses keep the 1 MiB
  cap.
- Add the `pricing.changed` webhook event (`EventPricingChanged`), parsed as `*PricingEvent` with the new
  `Data.Version`.

## 0.2.0

- Add the `call.billed` webhook event (`EventCallBilled`), parsed as `*CallEvent`. It is sent once per call after
  `call.completed`, when the final billing record is applied; `Call.Price` and `Call.BilledDuration` are final.

## 0.1.0

Initial release: calls, balance, pricing, webhooks.
