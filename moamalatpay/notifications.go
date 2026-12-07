package moamalatpay

import (
	"context"
	"encoding/json"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/event"
	"go.laravel.com/schema"
	"go.laravel.com/validation"
	"go.laravel.com/web"

	"github.com/MElkmeshi/laravel-moamalat-pay-go"
)

// Migrations creates the notifications table under the name the PHP
// package's migration has, so a database it migrated is already up to date.
func Migrations(table string) []db.Migration {
	return []db.Migration{{
		Name: "2022_09_12_000000_create_moamalat_pay_notifications_table",
		Run: func(ctx context.Context) error {
			return schema.Create(ctx, table, func(t *schema.Blueprint) {
				t.ID()
				for _, field := range moamalat.NotificationFields {
					t.String(field).Length(190).Nullable()
				}
				t.JSON("request").Nullable()
				t.String("ip").Length(190).Nullable()
				t.Boolean("verified")
				t.Timestamps()
				t.Index("verified", "NetworkReference", "MerchantReference", "MerchantId", "TerminalId").Name("verified_networkRef_merchantRef_mid_tid")
			})
		},
	}}
}

// Record is a row of the notifications table.
type Record struct {
	ID                int64      `db:"id"`
	MerchantID        *string    `db:"MerchantId"`
	TerminalID        *string    `db:"TerminalId"`
	DateTimeLocalTrxn *string    `db:"DateTimeLocalTrxn"`
	TxnType           *string    `db:"TxnType"`
	Message           *string    `db:"Message"`
	PaidThrough       *string    `db:"PaidThrough"`
	SystemReference   *string    `db:"SystemReference"`
	NetworkReference  *string    `db:"NetworkReference"`
	MerchantReference *string    `db:"MerchantReference"`
	Amount            *string    `db:"Amount"`
	Currency          *string    `db:"Currency"`
	PayerAccount      *string    `db:"PayerAccount"`
	PayerName         *string    `db:"PayerName"`
	ActionCode        *string    `db:"ActionCode"`
	Request           *string    `db:"request"`
	IP                *string    `db:"ip"`
	Verified          bool       `db:"verified"`
	CreatedAt         *time.Time `db:"created_at"`
	UpdatedAt         *time.Time `db:"updated_at"`
}

// Notifications queries the notifications table.
func (p *Package) Notifications() *db.Query {
	return db.Table(p.config.NotificationTable)
}

// Approved narrows q to approved transactions (ActionCode 00).
func Approved(q *db.Query) *db.Query {
	return q.WhereEq("ActionCode", "00")
}

// Verified narrows q to notifications whose signature verified.
func Verified(q *db.Query) *db.Query {
	return q.WhereEq("verified", true)
}

// CurrentCredential narrows q to notifications for the configured merchant
// and terminal.
func (p *Package) CurrentCredential(q *db.Query) *db.Query {
	return q.WhereEq("MerchantId", p.config.MerchantID).WhereEq("TerminalId", p.config.TerminalID)
}

// StoredNotification is a notification as saved, which every transaction
// event carries.
type StoredNotification struct {
	ID int64
	moamalat.Notification
	IP        string
	Verified  bool
	CreatedAt time.Time
}

// DisallowedRequest is dispatched for a notification from an address that
// AllowedIPs does not list.
type DisallowedRequest struct {
	IP string
}

// UnverifiedTransaction is dispatched for a notification whose signature did
// not verify.
type UnverifiedTransaction struct{ Notification StoredNotification }

// VerifiedTransaction is dispatched for every notification whose signature
// verified.
type VerifiedTransaction struct{ Notification StoredNotification }

// ApprovedTransaction is dispatched for a verified, approved notification.
type ApprovedTransaction struct{ Notification StoredNotification }

// ApprovedSaleTransaction is dispatched for an approved sale.
type ApprovedSaleTransaction struct{ Notification StoredNotification }

// ApprovedRefundTransaction is dispatched for an approved refund.
type ApprovedRefundTransaction struct{ Notification StoredNotification }

// ApprovedVoidSaleTransaction is dispatched for an approved void of a sale.
type ApprovedVoidSaleTransaction struct{ Notification StoredNotification }

// ApprovedVoidRefundTransaction is dispatched for an approved void of a
// refund.
type ApprovedVoidRefundTransaction struct{ Notification StoredNotification }

func (p *Package) notify(r *web.Request) *web.Response {
	if !moamalat.IPAllowed(p.config.AllowedIPs, r.IP()) {
		if err := event.Dispatch(r, DisallowedRequest{IP: r.IP()}); err != nil {
			return web.Fail(err)
		}

		return web.Abort(403)
	}
	notification, err := moamalat.ParseNotificationRequest(r.Request)
	if err != nil {
		return web.Abort(400)
	}
	request, err := json.Marshal(notification.Raw)
	if err != nil {
		return web.Fail(err)
	}
	now := date.Now(r).UTC()
	stored := StoredNotification{Notification: notification, IP: r.IP(), Verified: p.client.VerifyNotification(notification), CreatedAt: now}
	values := db.Values{"request": string(request), "ip": stored.IP, "verified": stored.Verified, "created_at": now, "updated_at": now}
	for _, field := range moamalat.NotificationFields {
		if value, sent := notification.Raw[field]; sent && value != nil {
			values[field] = notification.Raw.String(field)
		}
	}
	stored.ID, err = p.Notifications().InsertGetID(r, values)
	if err != nil {
		return web.Fail(err)
	}
	for _, dispatched := range transactionEvents(stored) {
		if err := event.Dispatch(r, dispatched); err != nil {
			return web.Fail(err)
		}
	}

	return web.JSON(moamalat.Acknowledgement{Message: "Success", Success: true})
}

func transactionEvents(n StoredNotification) []any {
	if !n.Verified {
		return []any{UnverifiedTransaction{n}}
	}
	if !n.IsApproved() {
		return []any{VerifiedTransaction{n}}
	}
	events := []any{VerifiedTransaction{n}, ApprovedTransaction{n}}
	switch n.Type() {
	case moamalat.TxnSale:
		events = append(events, ApprovedSaleTransaction{n})
	case moamalat.TxnRefund:
		events = append(events, ApprovedRefundTransaction{n})
	case moamalat.TxnVoidSale:
		events = append(events, ApprovedVoidSaleTransaction{n})
	case moamalat.TxnVoidRefund:
		events = append(events, ApprovedVoidRefundTransaction{n})
	}

	return events
}

func (p *Package) secureKey(r *web.Request) *web.Response {
	request, errs := p.client.ParseSecureKeyRequest(r.URL.Query())
	if errs != nil {
		var invalid validation.Errors
		for _, field := range []string{"MID", "TID", "amount"} {
			if messages := errs[field]; len(messages) > 0 {
				invalid = append(invalid, validation.FieldError{Field: field, Messages: messages})
			}
		}

		return web.InvalidErrors(invalid)
	}

	return web.JSON(p.client.Sign(request.Amount, request.MerchantReference))
}
