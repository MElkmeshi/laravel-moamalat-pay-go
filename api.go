package moamalat

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
)

// APIError is a gateway answer the package treats as a failure: a status
// other than 200, a refund without Success, or a lookup that did not find
// exactly one transaction.
type APIError struct {
	Endpoint   string
	StatusCode int
	Message    string
	Body       []byte
	notFound   bool
}

func (e *APIError) Error() string {
	if e.Message == "" {
		return fmt.Sprintf("moamalat: %s answered HTTP %d", e.Endpoint, e.StatusCode)
	}

	return fmt.Sprintf("moamalat: %s answered HTTP %d: %s", e.Endpoint, e.StatusCode, e.Message)
}

// Is matches ErrTransactionNotFound for a lookup that answered 200 without
// exactly one transaction.
func (e *APIError) Is(target error) bool {
	return e.notFound && target == ErrTransactionNotFound
}

func (c *Client) post(ctx context.Context, endpoint string, payload any) (int, map[string]any, []byte, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return 0, nil, nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL()+"/cube/paylink.svc/api/"+endpoint, bytes.NewReader(body))
	if err != nil {
		return 0, nil, nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	res, err := c.config.HTTPClient.Do(req)
	if err != nil {
		return 0, nil, nil, fmt.Errorf("moamalat: %s: %w", endpoint, err)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 8<<20))
	if err != nil {
		return res.StatusCode, nil, nil, fmt.Errorf("moamalat: %s: %w", endpoint, err)
	}
	decoded := map[string]any{}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&decoded); err != nil && !errors.Is(err, io.EOF) {
		decoded = map[string]any{}
	}

	return res.StatusCode, decoded, raw, nil
}

func (c *Client) signedFields() (int64, string) {
	now := c.now()

	return now, sign(c.key, RequestMessage(now, c.config.MerchantID, c.config.TerminalID))
}
