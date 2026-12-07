# Moamalat Pay for Go and Laravel Go

[![Tests](https://img.shields.io/github/actions/workflow/status/MElkmeshi/laravel-moamalat-pay-go/ci.yml?branch=main&style=flat-square)](https://github.com/MElkmeshi/laravel-moamalat-pay-go/actions/workflows/ci.yml)
[![Go Reference](https://pkg.go.dev/badge/github.com/MElkmeshi/laravel-moamalat-pay-go.svg)](https://pkg.go.dev/github.com/MElkmeshi/laravel-moamalat-pay-go)

Accept card payments through the [Moamalat](https://moamalat.net) (Libya) NPG gateway and its [Lightbox](https://docs.moamalat.net/lightBox.html) checkout. This is a Go port of [alifaraun/laravel-moamalat-pay](https://github.com/alifaraun/laravel-moamalat-pay), and it signs and verifies exactly as that package does, byte for byte.

The module has two packages:

- `github.com/MElkmeshi/laravel-moamalat-pay-go` (package `moamalat`) is the core. It depends only on the standard library and works in any Go program: checkout signatures, the Lightbox script, transaction lookups, refunds, notification (webhook) verification and plain `net/http` handlers.
- `github.com/MElkmeshi/laravel-moamalat-pay-go/moamalatpay` installs the core in a [Laravel Go](https://go.laravel.com) application, as the PHP package's service provider does: `MOAMALATPAY_*` settings, the secure key and notification routes, the notifications table, transaction events and view functions.

This is not an official Moamalat library.

## Installation

Requires Go 1.27 or newer. The Laravel integration targets `go.laravel.com v0.2.0`.

```sh
go get github.com/MElkmeshi/laravel-moamalat-pay-go
```

## Configuration

| Setting | Environment variable (Laravel Go) | PHP config key | Default |
| --- | --- | --- | --- |
| Merchant ID (MID) | `MOAMALATPAY_MID` | `moamalat-pay.merchant_id` | |
| Terminal ID (TID) | `MOAMALATPAY_TID` | `moamalat-pay.terminal_id` | |
| Secure key, hex | `MOAMALATPAY_KEY` | `moamalat-pay.key` | |
| Production gateway | `MOAMALATPAY_PRODUCTION` | `moamalat-pay.production` | `false` |
| Notification key, hex | `MOAMALATPAY_NOTIFICATION_KEY` | `moamalat-pay.notification.key` | |
| Production URL | | | `https://npg.moamalat.net` |
| Testing URL | | | `https://tnpg.moamalat.net` |

The environment variables are the PHP package's, so an application moving from PHP keeps its `.env`. Amounts are always in dirhams: 1 LYD is 1000 dirhams.

Moamalat's public test merchant is MID `10081014649`, TID `99179395`, key `3a488a89b3f7993476c252f017c488bb`, with test cards such as `6395043835180860` (expiry 01/27, OTP 111111).

## Usage without a framework

```go
client, err := moamalat.New(moamalat.Config{
    MerchantID:      os.Getenv("MOAMALATPAY_MID"),
    TerminalID:      os.Getenv("MOAMALATPAY_TID"),
    SecretKey:       os.Getenv("MOAMALATPAY_KEY"),
    NotificationKey: os.Getenv("MOAMALATPAY_NOTIFICATION_KEY"),
    Production:      os.Getenv("MOAMALATPAY_PRODUCTION") == "true",
})
```

`Config` also takes `ProductionURL` and `TestingURL` (to point at a proxy or a fake), an `HTTPClient` (30 second timeout by default) and a `Now` clock.

### Checkout

Serve the secure key endpoint the Lightbox script asks for a signature, and render the script on the payment page:

```go
http.Handle("GET /api/moamalat-pay/securekey", client.SecureKeyHandler())

script, err := client.LightboxScript(moamalat.ScriptOptions{
    SecureKeyURL:               "/api/moamalat-pay/securekey",
    EnableCancelEventOnSuccess: true,
})
```

Render `script` once per page (it is `template.HTML`). It loads the gateway's `lightbox.js` and defines `window._moamalatPay`. Open the Lightbox from JavaScript with `_moamalatPay.pay(amount, reference)`, from Go with `moamalat.PayScript(amount, reference)`, or set `ScriptOptions.Amount` to open it as soon as the page loads. The page receives the same browser events as with the PHP package:

```js
addEventListener("moamalatCompleted", (e) => console.log(e.detail));
addEventListener("moamalatError", (e) => console.log(e.detail));
addEventListener("moamalatCancel", () => {});
```

When you build the Lightbox configuration yourself, `client.Sign(amount, reference)` returns the `Signature` the endpoint answers with, and `client.Checkout(amount, reference)` the whole `Lightbox.Checkout.configure` object without its callbacks.

### Checking a transaction

Never trust the browser's `moamalatCompleted` event alone. Ask the gateway:

```go
transaction, err := client.Transaction(ctx, networkReference, merchantReference)
if errors.Is(err, moamalat.ErrTransactionNotFound) {
    // The gateway has no transaction, or more than one, for these references.
}
if transaction.CheckApproved(1000, "") {
    // Approved for 1000 dirhams on any card.
}
```

Pass `""` for the reference you don't have. `CheckApproved(amount, card)` skips the amount when it is 0 and the card when it is empty, and compares the amount numerically, so `"1000.000"` equals 1000. A `Transaction` also has `IsApproved`, `Status`, `Amount`, `CardNumber`, `All`, `Get`, `GetOr`, `String` (a field as PHP would print it) and `Response` (the whole answer). Numbers keep their exact text as `json.Number`.

Gateway failures are `*moamalat.APIError` values with the endpoint, HTTP status, Moamalat's `Message` and the raw body. Network failures are returned wrapped.

### Refunds

```go
refund, err := client.RefundBySystemReference(ctx, systemReference, 1000)
refund, err = client.RefundByNetworkReference(ctx, networkReference, 1000)
refund.RefNumber()
```

A refund sent before the day's settlement voids the transaction instead. A response without `Success` is an `*APIError`.

### Notifications (webhook)

```go
http.Handle("POST /api/moamalat-pay/notify", client.NotificationHandler(
    []string{"*"},
    func(ctx context.Context, n moamalat.Notification, verified bool) error {
        if verified && n.IsApproved() && n.Type() == moamalat.TxnSale {
            // Credit the order n.MerchantReference with n.Amount dirhams.
        }
        return nil
    },
))
```

The handler answers HTTP 403 to an address not in the list (`"*"` allows any; ask Moamalat for their servers' addresses), passes every other notification with whether its `SecureHash` verified, and acknowledges with `{"Message":"Success","Success":true}`, or HTTP 500 when your function fails. It reads the client address from `RemoteAddr`, so put a proxy-aware middleware in front of it when needed. To verify without the handler, use `moamalat.ParseNotification(body)` or `ParseNotificationRequest(r)` and `client.VerifyNotification(n)`.

Notification fields hold each value as PHP prints it (numbers in PHP's form, `true` as `"1"`, `null` as `""`), because the signature covers that text. `Raw` holds the whole input.

## Usage in Laravel Go

List the package in `bootstrap/app.go`:

```go
import "github.com/MElkmeshi/laravel-moamalat-pay-go/moamalatpay"

Packages: []laravel.Package{moamalatpay.New()},
```

It reads the `MOAMALATPAY_*` variables above, and refuses to start with a key that is not hex. Change any other setting in code:

```go
moamalatpay.New(func(cfg *moamalatpay.Config) {
    cfg.AllowedIPs = []string{"192.0.2.10"}
    cfg.ShowLogs = true
})
```

| `Config` field | Default | PHP config key |
| --- | --- | --- |
| `ShowLogs` | `false` | `show_logs` |
| `EnableCancelEventOnSuccess` | `true` | `enable_cancel_event_on_success` |
| `SecureKeyURL`, `SecureKeyRouteName` | `moamalat-pay/securekey`, `moamalat_pay.generate_securekey` | `generate-securekey.url`, `.route_name` |
| `NotificationURL`, `NotificationRouteName` | `moamalat-pay/notify`, `moamalat_pay.notification` | `notification.url`, `.route_name` |
| `NotificationTable` | `moamalat_pay_notifications` | `notification.table` |
| `AllowedIPs` | `["*"]` | `notification.allowed_ips` |
| `SkipMigrations` | `false` | |
| `ProductionURL`, `TestingURL`, `HTTPClient` | gateway defaults | |

The package adds:

- `GET /api/moamalat-pay/securekey` and `POST /api/moamalat-pay/notify` in the API group, with the PHP package's route names.
- The notifications table, with the PHP migration's name (`2022_09_12_000000_create_moamalat_pay_notifications_table`), columns and index, so a database the PHP package migrated is already up to date.
- The view functions `{{moamalatPayInit}}`, which renders the Lightbox script, and `{{moamalatPay 1000 "reference"}}`, which opens it.

From a handler, job or command:

```go
pay := moamalatpay.From(ctx)
transaction, err := pay.Client().Transaction(ctx, "", "order-42")
refund, err := pay.Client().RefundByNetworkReference(ctx, networkReference, 1000)
script, err := pay.Init(ctx)
script, err = pay.Checkout(ctx, 1000, "order-42")
```

`Checkout` is the `<x-moamalat-pay amount="1000" />` component: the script, opening the Lightbox at once.

### Notifications and events

Every notification from an allowed address is saved, whether or not it verifies, and these events are dispatched, as in PHP. Each carries `Notification`, a `StoredNotification` with the row's `ID`, the notification fields, `IP`, `Verified` and `CreatedAt`.

| Go event | PHP event | When |
| --- | --- | --- |
| `DisallowedRequest` | `DisallowedRequestEvent` | The address is not allowed (HTTP 403, nothing saved) |
| `UnverifiedTransaction` | `UnverfiedTransaction` | The signature did not verify |
| `VerifiedTransaction` | `VerfiedTransaction` | The signature verified |
| `ApprovedTransaction` | `ApprovedTransaction` | Verified and `ActionCode` is `00` |
| `ApprovedSaleTransaction` | `ApprovedSaleTransaction` | Approved, `TxnType` 1 |
| `ApprovedRefundTransaction` | `ApprovedRefundTransaction` | Approved, `TxnType` 2 |
| `ApprovedVoidSaleTransaction` | `ApprovedVoidSaleTransaction` | Approved, `TxnType` 3 |
| `ApprovedVoidRefundTransaction` | `ApprovedVoidRefundTransaction` | Approved, `TxnType` 4 |

```go
laravel.Listen(func(ctx context.Context, e moamalatpay.ApprovedSaleTransaction) error {
    return orders.MarkPaid(ctx, e.Notification.MerchantReference, e.Notification.Amount)
}),
```

Query the saved notifications with the PHP model's scopes:

```go
pay := moamalatpay.From(ctx)
rows, err := pay.CurrentCredential(moamalatpay.Verified(moamalatpay.Approved(pay.Notifications()))).Get[moamalatpay.Record](ctx)
```

## Differences from the PHP package

- Event names fix the PHP spelling (`Verfied` is `Verified`).
- The Lightbox script escapes the merchant reference and other values for JavaScript, accepts a relative secure key URL, and no longer loads the unused crypto-js scripts.
- `moamalatPayInit` is not deduplicated per page as Blade's `@once` is: render it once.
- A secret key that is not hex stops the application at startup instead of failing each request.
- `Client.VerifyNotification` never verifies when no notification key is configured. PHP signs with an empty key in that case, which anyone can reproduce. The lower-level `VerifyNotificationHash` keeps PHP's behaviour.
- The secure key endpoint signs the amount in its canonical form (`+1000` signs as `1000`, which is what the Lightbox sends) and trims input as Laravel's TrimStrings middleware does.
- Signatures are compared in constant time.

## Testing

```sh
go test -race ./...
```

No test calls Moamalat: the gateway is faked with `httptest`. The checkout, request and notification signatures, the request bodies, `checkApproved` and PHP's number printing are checked against `testdata/php_vectors.json`, which [scripts/php-vectors/generate.php](scripts/php-vectors/generate.php) builds by running the PHP package's own classes. To regenerate it:

```sh
git clone https://github.com/alifaraun/laravel-moamalat-pay /tmp/laravel-moamalat-pay
php scripts/php-vectors/generate.php /tmp/laravel-moamalat-pay > testdata/php_vectors.json
```

## Changelog

See [CHANGELOG](CHANGELOG.md).

## Credits

- [Ali Faraun](https://github.com/alifaraun) for the PHP package this ports
- [All contributors](../../contributors)

## License

The MIT License (MIT). See the [license file](LICENSE.md).
