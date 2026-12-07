package moamalat

import (
	"context"
	"net/http"
)

// Refund is the gateway's answer to an approved refund. A refund sent before
// the day's settlement voids the transaction instead.
type Refund struct {
	Values
}

type refundRequest struct {
	TerminalID        string  `json:"TerminalId"`
	MerchantID        string  `json:"MerchantId"`
	DateTimeLocalTrxn int64   `json:"DateTimeLocalTrxn"`
	SecureHash        string  `json:"SecureHash"`
	SystemReference   *string `json:"SystemReference,omitempty"`
	NetworkReference  *string `json:"NetworkReference,omitempty"`
	AmountTrxn        int64   `json:"AmountTrxn"`
}

// RefundBySystemReference refunds amount dirhams of the transaction with
// the system reference.
func (c *Client) RefundBySystemReference(ctx context.Context, systemReference string, amount int64) (*Refund, error) {
	return c.refund(ctx, refundRequest{SystemReference: &systemReference, AmountTrxn: amount})
}

// RefundByNetworkReference refunds amount dirhams of the transaction with
// the network reference.
func (c *Client) RefundByNetworkReference(ctx context.Context, networkReference string, amount int64) (*Refund, error) {
	return c.refund(ctx, refundRequest{NetworkReference: &networkReference, AmountTrxn: amount})
}

func (c *Client) refund(ctx context.Context, request refundRequest) (*Refund, error) {
	request.DateTimeLocalTrxn, request.SecureHash = c.signedFields()
	request.TerminalID, request.MerchantID = c.config.TerminalID, c.config.MerchantID
	status, body, raw, err := c.post(ctx, "RefundTransaction", request)
	if err != nil {
		return nil, err
	}
	response := Values(body)
	if status != http.StatusOK || !phpTruthy(body["Success"]) {
		return nil, &APIError{Endpoint: "RefundTransaction", StatusCode: status, Message: response.String("Message"), Body: raw}
	}

	return &Refund{Values: response}, nil
}

// All returns the whole response.
func (r *Refund) All() Values {
	return r.Values
}

// RefNumber is the system reference of the new refund transaction.
func (r *Refund) RefNumber() string {
	return r.String("RefNumber")
}
