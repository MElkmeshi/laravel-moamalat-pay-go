package moamalat

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// SecureKeyRequest is a validated request for a checkout signature.
type SecureKeyRequest struct {
	Amount            int64
	MerchantReference string
}

// ValidationErrors maps each invalid field to its messages.
type ValidationErrors map[string][]string

func (e ValidationErrors) add(field, message string) {
	e[field] = append(e[field], message)
}

var integerPattern = regexp.MustCompile(`^[+-]?(0|[1-9][0-9]*)$`)

// ParseSecureKeyRequest validates the query the Lightbox script sends for a
// signature as the PHP package's GenerateSecureKeyRequest does: MID and TID
// must be the client's, and amount a whole number of dirhams of at least 1.
// Values are trimmed first, as Laravel's TrimStrings middleware does.
func (c *Client) ParseSecureKeyRequest(query url.Values) (SecureKeyRequest, ValidationErrors) {
	errs := ValidationErrors{}
	mid, tid := strings.TrimSpace(query.Get("MID")), strings.TrimSpace(query.Get("TID"))
	switch {
	case mid == "":
		errs.add("MID", "The MID field is required.")
	case mid != c.config.MerchantID:
		errs.add("MID", "The MID is incorrect")
	}
	switch {
	case tid == "":
		errs.add("TID", "The TID field is required.")
	case tid != c.config.TerminalID:
		errs.add("TID", "The TID is incorrect")
	}
	amountText := strings.TrimSpace(query.Get("amount"))
	var amount int64
	switch {
	case amountText == "":
		errs.add("amount", "The amount field is required.")
	case !integerPattern.MatchString(amountText):
		errs.add("amount", "The amount field must be an integer.")
	default:
		parsed, err := strconv.ParseInt(amountText, 10, 64)
		if err != nil {
			errs.add("amount", "The amount field must be an integer.")
		} else if parsed < 1 {
			errs.add("amount", "The amount field must be at least 1.")
		}
		amount = parsed
	}
	if len(errs) > 0 {
		return SecureKeyRequest{}, errs
	}

	return SecureKeyRequest{Amount: amount, MerchantReference: strings.TrimSpace(query.Get("merchantReference"))}, nil
}

// SecureKeyHandler answers the Lightbox script's GET request for a checkout
// signature with a Signature, or with HTTP 422 and Laravel-style validation
// errors.
func (c *Client) SecureKeyHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		request, errs := c.ParseSecureKeyRequest(r.URL.Query())
		if errs != nil {
			writeJSON(w, http.StatusUnprocessableEntity, errs.Response())
			return
		}
		writeJSON(w, http.StatusOK, c.Sign(request.Amount, request.MerchantReference))
	})
}

// Response is the body Laravel sends for a failed validation.
func (e ValidationErrors) Response() map[string]any {
	fields := make([]string, 0, len(e))
	count := 0
	for field, messages := range e {
		fields = append(fields, field)
		count += len(messages)
	}
	order := []string{"MID", "TID", "amount"}
	slices.SortFunc(fields, func(a, b string) int { return slices.Index(order, a) - slices.Index(order, b) })
	message := e[fields[0]][0]
	if count > 1 {
		noun := "errors"
		if count == 2 {
			noun = "error"
		}
		message = fmt.Sprintf("%s (and %d more %s)", message, count-1, noun)
	}

	return map[string]any{"message": message, "errors": map[string][]string(e)}
}

// IPAllowed reports whether ip may send notifications: allowed lists the
// addresses, and "*" allows any.
func IPAllowed(allowed []string, ip string) bool {
	return slices.Contains(allowed, "*") || slices.Contains(allowed, ip)
}

// Acknowledgement is the body the webhook answers the gateway with.
type Acknowledgement struct {
	Message string `json:"Message"`
	Success bool   `json:"Success"`
}

// NotificationHandler receives the gateway's notifications. A request from
// an address not in allowedIPs gets HTTP 403. Otherwise handle receives the
// notification and whether its signature verified, and the gateway gets an
// Acknowledgement, or HTTP 500 when handle fails. The client address is the
// request's RemoteAddr; put a proxy-aware middleware in front when needed.
func (c *Client) NotificationHandler(allowedIPs []string, handle func(ctx context.Context, n Notification, verified bool) error) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, err := net.SplitHostPort(r.RemoteAddr)
		if err != nil {
			host = r.RemoteAddr
		}
		if !IPAllowed(allowedIPs, host) {
			http.Error(w, http.StatusText(http.StatusForbidden), http.StatusForbidden)
			return
		}
		notification, err := ParseNotificationRequest(r)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if err := handle(r.Context(), notification, c.VerifyNotification(notification)); err != nil {
			http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
			return
		}
		writeJSON(w, http.StatusOK, Acknowledgement{Message: "Success", Success: true})
	})
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
