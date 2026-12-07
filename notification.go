package moamalat

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strings"
)

// TransactionType is a notification's TxnType.
type TransactionType string

// The transaction types a notification reports.
const (
	TxnSale       TransactionType = "1"
	TxnRefund     TransactionType = "2"
	TxnVoidSale   TransactionType = "3"
	TxnVoidRefund TransactionType = "4"
)

// NotificationFields are the notification fields the PHP package stores in
// their own columns, in its order.
var NotificationFields = []string{
	"MerchantId", "TerminalId", "DateTimeLocalTrxn", "TxnType", "Message", "PaidThrough", "SystemReference",
	"NetworkReference", "MerchantReference", "Amount", "Currency", "PayerAccount", "PayerName", "ActionCode",
}

// Notification is a transaction notification the gateway posted to the
// merchant's webhook. Fields hold each value as PHP would print it, and Raw
// holds the whole decoded input.
type Notification struct {
	MerchantID        string `json:"MerchantId"`
	TerminalID        string `json:"TerminalId"`
	DateTimeLocalTrxn string `json:"DateTimeLocalTrxn"`
	TxnType           string `json:"TxnType"`
	Message           string `json:"Message"`
	PaidThrough       string `json:"PaidThrough"`
	SystemReference   string `json:"SystemReference"`
	NetworkReference  string `json:"NetworkReference"`
	MerchantReference string `json:"MerchantReference"`
	Amount            string `json:"Amount"`
	Currency          string `json:"Currency"`
	PayerAccount      string `json:"PayerAccount"`
	PayerName         string `json:"PayerName"`
	ActionCode        string `json:"ActionCode"`
	SecureHash        string `json:"SecureHash"`
	Raw               Values `json:"-"`
}

// ErrInvalidNotification is returned for a notification body that is not a
// JSON object.
var ErrInvalidNotification = errors.New("moamalat: the notification is not a JSON object")

// ParseNotification decodes a JSON notification body.
func ParseNotification(body []byte) (Notification, error) {
	values := Values{}
	if len(bytes.TrimSpace(body)) == 0 {
		return NotificationFromValues(values), nil
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	if err := decoder.Decode(&values); err != nil {
		return Notification{}, ErrInvalidNotification
	}

	return NotificationFromValues(values), nil
}

// ParseNotificationRequest reads a notification from a JSON or form encoded
// request. Like Laravel's input, query string values are included and body
// values win.
func ParseNotificationRequest(r *http.Request) (Notification, error) {
	values := Values{}
	for key, list := range r.URL.Query() {
		values[key] = list[len(list)-1]
	}
	mediaType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	switch {
	case mediaType == "application/json" || strings.HasSuffix(mediaType, "+json"):
		body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		if err != nil {
			return Notification{}, err
		}
		parsed, err := ParseNotification(body)
		if err != nil {
			return Notification{}, err
		}
		for key, value := range parsed.Raw {
			values[key] = value
		}
	case mediaType == "application/x-www-form-urlencoded":
		body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		if err != nil {
			return Notification{}, err
		}
		form, err := url.ParseQuery(string(body))
		if err != nil {
			return Notification{}, err
		}
		for key, list := range form {
			values[key] = list[len(list)-1]
		}
	}

	return NotificationFromValues(values), nil
}

// NotificationFromValues builds a Notification from decoded input.
func NotificationFromValues(values Values) Notification {
	return Notification{
		MerchantID:        values.String("MerchantId"),
		TerminalID:        values.String("TerminalId"),
		DateTimeLocalTrxn: values.String("DateTimeLocalTrxn"),
		TxnType:           values.String("TxnType"),
		Message:           values.String("Message"),
		PaidThrough:       values.String("PaidThrough"),
		SystemReference:   values.String("SystemReference"),
		NetworkReference:  values.String("NetworkReference"),
		MerchantReference: values.String("MerchantReference"),
		Amount:            values.String("Amount"),
		Currency:          values.String("Currency"),
		PayerAccount:      values.String("PayerAccount"),
		PayerName:         values.String("PayerName"),
		ActionCode:        values.String("ActionCode"),
		SecureHash:        values.String("SecureHash"),
		Raw:               values,
	}
}

// SignedMessage is the string the notification's SecureHash covers.
func (n Notification) SignedMessage() string {
	return NotificationMessage(n.Amount, n.Currency, n.DateTimeLocalTrxn, n.MerchantID, n.TerminalID)
}

// Verify reports whether the notification's SecureHash was made with the
// hex-encoded notification key.
func (n Notification) Verify(hexKey string) bool {
	return VerifyNotificationHash(hexKey, n.SignedMessage(), n.SecureHash)
}

// IsApproved reports whether the gateway approved the transaction, which
// it marks with ActionCode "00".
func (n Notification) IsApproved() bool {
	return n.ActionCode == "00"
}

// Type is the notification's TxnType.
func (n Notification) Type() TransactionType {
	return TransactionType(n.TxnType)
}

// VerifyNotification reports whether n was signed with the client's
// notification key. It is false when no notification key is configured.
func (c *Client) VerifyNotification(n Notification) bool {
	return c.config.NotificationKey != "" && n.Verify(c.config.NotificationKey)
}
