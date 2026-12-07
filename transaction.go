package moamalat

import (
	"context"
	"net/http"
)

// Transaction is the first transaction the FilterTransactions API returned.
type Transaction struct {
	Values
	response Values
}

type filterTransactionsRequest struct {
	NetworkReference  string `json:"NetworkReference"`
	MerchantReference string `json:"MerchantReference"`
	TerminalID        string `json:"TerminalId"`
	MerchantID        string `json:"MerchantId"`
	DisplayLength     int    `json:"DisplayLength"`
	DisplayStart      int    `json:"DisplayStart"`
	DateTimeLocalTrxn int64  `json:"DateTimeLocalTrxn"`
	SecureHash        string `json:"SecureHash"`
}

// Transaction looks a transaction up by its network reference, its merchant
// reference, or both; pass "" for the one you don't have. It returns an
// *APIError matching ErrTransactionNotFound unless the gateway finds exactly
// one transaction.
func (c *Client) Transaction(ctx context.Context, networkReference, merchantReference string) (*Transaction, error) {
	now, hash := c.signedFields()
	status, body, raw, err := c.post(ctx, "FilterTransactions", filterTransactionsRequest{
		NetworkReference:  networkReference,
		MerchantReference: merchantReference,
		TerminalID:        c.config.TerminalID,
		MerchantID:        c.config.MerchantID,
		DisplayLength:     1,
		DisplayStart:      0,
		DateTimeLocalTrxn: now,
		SecureHash:        hash,
	})
	if err != nil {
		return nil, err
	}
	response := Values(body)
	if status != http.StatusOK || !phpEqualsInt(body["TotalCountAllTransaction"], 1) {
		return nil, &APIError{Endpoint: "FilterTransactions", StatusCode: status, Message: response.String("Message"), Body: raw, notFound: status == http.StatusOK}
	}
	transaction := firstTransaction(body)
	if transaction == nil {
		return nil, &APIError{Endpoint: "FilterTransactions", StatusCode: status, Message: "the response has no transaction", Body: raw, notFound: true}
	}

	return &Transaction{Values: transaction, response: response}, nil
}

func firstTransaction(body map[string]any) Values {
	groups, _ := body["Transactions"].([]any)
	if len(groups) == 0 {
		return nil
	}
	group, _ := groups[0].(map[string]any)
	days, _ := group["DateTransactions"].([]any)
	if len(days) == 0 {
		return nil
	}
	transaction, _ := days[0].(map[string]any)

	return transaction
}

// All returns every field of the transaction.
func (t *Transaction) All() Values {
	return t.Values
}

// Response returns the whole FilterTransactions response.
func (t *Transaction) Response() Values {
	return t.response
}

// Status is the transaction's Status, such as "Approved".
func (t *Transaction) Status() string {
	return t.String("Status")
}

// CardNumber is the masked card number in CardNo.
func (t *Transaction) CardNumber() string {
	return t.String("CardNo")
}

// Amount is AmountTrxn, the amount in dirhams as the gateway wrote it.
func (t *Transaction) Amount() string {
	return t.String("AmountTrxn")
}

// IsApproved reports whether the transaction's Status is "Approved".
func (t *Transaction) IsApproved() bool {
	return t.Status() == "Approved"
}

// CheckApproved reports whether the transaction is approved, for amount
// dirhams when amount is not zero and on card when card is not empty, as the
// PHP package's checkApproved does.
func (t *Transaction) CheckApproved(amount int64, card string) bool {
	if amount != 0 && !phpEqualsInt(t.Values["AmountTrxn"], amount) {
		return false
	}
	if card != "" && t.CardNumber() != card {
		return false
	}

	return t.IsApproved()
}
