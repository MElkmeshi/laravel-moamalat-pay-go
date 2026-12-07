package moamalat

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

type phpMerchant struct {
	MerchantID string `json:"merchant_id"`
	TerminalID string `json:"terminal_id"`
	Key        string `json:"key"`
	Production bool   `json:"production"`
	Time       int64  `json:"time"`
}

type phpRequest struct {
	URL  string         `json:"url"`
	Body map[string]any `json:"body"`
}

type phpVectors struct {
	Checkouts []struct {
		phpMerchant
		Amount            int64     `json:"amount"`
		MerchantReference string    `json:"merchantReference"`
		Result            Signature `json:"result"`
	} `json:"checkouts"`
	Transactions []struct {
		phpMerchant
		NetworkReference  string          `json:"networkReference"`
		MerchantReference string          `json:"merchantReference"`
		Request           phpRequest      `json:"request"`
		CheckApproved     map[string]bool `json:"checkApproved"`
	} `json:"transactions"`
	Refunds []struct {
		phpMerchant
		Method    string     `json:"method"`
		Reference string     `json:"reference"`
		Amount    int64      `json:"amount"`
		Request   phpRequest `json:"request"`
		RefNumber string     `json:"refNumber"`
	} `json:"refunds"`
	Notifications []struct {
		Name     string `json:"name"`
		Key      string `json:"key"`
		Body     string `json:"body"`
		Verified bool   `json:"verified"`
	} `json:"notifications"`
	Strings []struct {
		JSON   string `json:"json"`
		String string `json:"string"`
	} `json:"strings"`
	Integers []struct {
		Value string `json:"value"`
		Valid bool   `json:"valid"`
	} `json:"integers"`
}

func loadVectors(t *testing.T) phpVectors {
	t.Helper()
	raw, err := os.ReadFile("testdata/php_vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var vectors phpVectors
	if err := json.Unmarshal(raw, &vectors); err != nil {
		t.Fatal(err)
	}

	return vectors
}

type recorded struct {
	path string
	body map[string]any
}

func fakeGateway(t *testing.T, answer string) (*httptest.Server, *[]recorded) {
	t.Helper()
	var requests []recorded
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		body := map[string]any{}
		if err := json.Unmarshal(raw, &body); err != nil {
			t.Errorf("the request body is not JSON: %s", raw)
		}
		if r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("Content-Type = %q", r.Header.Get("Content-Type"))
		}
		requests = append(requests, recorded{path: r.URL.Path, body: body})
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, answer)
	}))
	t.Cleanup(server.Close)

	return server, &requests
}

func vectorClient(t *testing.T, merchant phpMerchant, server *httptest.Server) *Client {
	t.Helper()
	config := Config{
		MerchantID: merchant.MerchantID,
		TerminalID: merchant.TerminalID,
		SecretKey:  merchant.Key,
		Production: merchant.Production,
		Now:        func() time.Time { return time.Unix(merchant.Time, 0) },
	}
	if server != nil {
		config.ProductionURL = server.URL + "/production"
		config.TestingURL = server.URL + "/testing"
	}
	client, err := New(config)
	if err != nil {
		t.Fatal(err)
	}

	return client
}

func expectedPath(t *testing.T, phpURL string) string {
	t.Helper()
	parsed, err := url.Parse(phpURL)
	if err != nil {
		t.Fatal(err)
	}
	switch parsed.Host {
	case "npg.moamalat.net":
		return "/production" + parsed.Path
	case "tnpg.moamalat.net":
		return "/testing" + parsed.Path
	}
	t.Fatalf("unexpected host in %s", phpURL)

	return ""
}

func TestCheckoutSignaturesMatchThePHPPackage(t *testing.T) {
	for _, vector := range loadVectors(t).Checkouts {
		client := vectorClient(t, vector.phpMerchant, nil)
		if got := client.Sign(vector.Amount, vector.MerchantReference); got != vector.Result {
			t.Errorf("Sign(%d, %q) = %+v, PHP gave %+v", vector.Amount, vector.MerchantReference, got, vector.Result)
		}
		checkout := client.Checkout(vector.Amount, vector.MerchantReference)
		if checkout.SecureHash != vector.Result.SecureHash || checkout.TrxDateTime != vector.Result.DateTimeLocalTrxn {
			t.Errorf("Checkout(%d, %q) = %+v, PHP gave %+v", vector.Amount, vector.MerchantReference, checkout, vector.Result)
		}
		hash, err := SecureHash(vector.Key, CheckoutMessage(vector.Amount, vector.Time, vector.MerchantID, vector.MerchantReference, vector.TerminalID))
		if err != nil || hash != vector.Result.SecureHash {
			t.Errorf("SecureHash = %q, %v, PHP gave %q", hash, err, vector.Result.SecureHash)
		}
	}
}

func TestTransactionLookupsSendWhatThePHPPackageSends(t *testing.T) {
	answer := `{"TotalCountAllTransaction":1,"Transactions":[{"DateTransactions":[{"Status":"Approved","AmountTrxn":"1000","CardNo":"639499XXXXXX2740"}]}]}`
	for _, vector := range loadVectors(t).Transactions {
		server, requests := fakeGateway(t, answer)
		client := vectorClient(t, vector.phpMerchant, server)
		transaction, err := client.Transaction(context.Background(), vector.NetworkReference, vector.MerchantReference)
		if err != nil {
			t.Fatal(err)
		}
		request := (*requests)[0]
		if want := expectedPath(t, vector.Request.URL); request.path != want {
			t.Errorf("path = %s, want %s", request.path, want)
		}
		if !reflect.DeepEqual(request.body, vector.Request.Body) {
			t.Errorf("body = %v, PHP sent %v", request.body, vector.Request.Body)
		}
		got := map[string]bool{
			"none":        transaction.CheckApproved(0, ""),
			"amount":      transaction.CheckApproved(1000, ""),
			"wrongAmount": transaction.CheckApproved(999, ""),
			"card":        transaction.CheckApproved(1000, "639499XXXXXX2740"),
			"wrongCard":   transaction.CheckApproved(1000, "639499XXXXXX0000"),
		}
		if !reflect.DeepEqual(got, vector.CheckApproved) {
			t.Errorf("CheckApproved = %v, PHP gave %v", got, vector.CheckApproved)
		}
	}
}

func TestRefundsSendWhatThePHPPackageSends(t *testing.T) {
	for _, vector := range loadVectors(t).Refunds {
		server, requests := fakeGateway(t, `{"Success":true,"Message":"Approved","RefNumber":"1301681"}`)
		client := vectorClient(t, vector.phpMerchant, server)
		var refund *Refund
		var err error
		switch vector.Method {
		case "refundBySystemReference":
			refund, err = client.RefundBySystemReference(context.Background(), vector.Reference, vector.Amount)
		case "refundByNetworkReference":
			refund, err = client.RefundByNetworkReference(context.Background(), vector.Reference, vector.Amount)
		default:
			t.Fatalf("unknown method %s", vector.Method)
		}
		if err != nil {
			t.Fatal(err)
		}
		request := (*requests)[0]
		if want := expectedPath(t, vector.Request.URL); request.path != want {
			t.Errorf("path = %s, want %s", request.path, want)
		}
		if !reflect.DeepEqual(request.body, vector.Request.Body) {
			t.Errorf("body = %v, PHP sent %v", request.body, vector.Request.Body)
		}
		if refund.RefNumber() != vector.RefNumber {
			t.Errorf("RefNumber = %q, PHP gave %q", refund.RefNumber(), vector.RefNumber)
		}
	}
}

func TestNotificationVerificationMatchesThePHPPackage(t *testing.T) {
	for _, vector := range loadVectors(t).Notifications {
		t.Run(vector.Name, func(t *testing.T) {
			notification, err := ParseNotification([]byte(vector.Body))
			if err != nil {
				t.Fatal(err)
			}
			if got := notification.Verify(vector.Key); got != vector.Verified {
				t.Errorf("Verify = %v, PHP gave %v for %s", got, vector.Verified, vector.Body)
			}
		})
	}
}

func TestValuesPrintAsPHPPrintsThem(t *testing.T) {
	for _, vector := range loadVectors(t).Strings {
		notification, err := ParseNotification([]byte(`{"Amount":` + vector.JSON + `}`))
		if err != nil {
			t.Fatal(err)
		}
		if notification.Amount != vector.String {
			t.Errorf("%s printed as %q, PHP printed %q", vector.JSON, notification.Amount, vector.String)
		}
	}
}

func TestAmountsAreIntegersWhenPHPSaysSo(t *testing.T) {
	client := vectorClient(t, phpMerchant{MerchantID: "1", TerminalID: "2"}, nil)
	for _, vector := range loadVectors(t).Integers {
		if strings.TrimSpace(vector.Value) == "" {
			continue
		}
		_, errs := client.ParseSecureKeyRequest(url.Values{"MID": {"1"}, "TID": {"2"}, "amount": {vector.Value}})
		integer := true
		for _, message := range errs["amount"] {
			if strings.Contains(message, "integer") {
				integer = false
			}
		}
		if integer != vector.Valid {
			t.Errorf("%q integer = %v, PHP said %v", vector.Value, integer, vector.Valid)
		}
	}
}
