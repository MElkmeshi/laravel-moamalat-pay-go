package moamalat

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

const testKey = "39353638663431622D303136622D343235322D623330632D383361633838383965373965"

func testClient(t *testing.T, gateway string, change ...func(*Config)) *Client {
	t.Helper()
	config := Config{
		MerchantID:      "10004188779",
		TerminalID:      "49077229",
		SecretKey:       testKey,
		NotificationKey: testKey,
		TestingURL:      gateway,
		Now:             func() time.Time { return time.Unix(1700000000, 0) },
	}
	for _, apply := range change {
		apply(&config)
	}
	client, err := New(config)
	if err != nil {
		t.Fatal(err)
	}

	return client
}

func answering(t *testing.T, status int, body string) string {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(server.Close)

	return server.URL
}

func TestNewRejectsAKeyThatIsNotHex(t *testing.T) {
	for _, key := range []string{"abc", "zz", "12 34"} {
		if _, err := New(Config{SecretKey: key}); !errors.Is(err, ErrInvalidKey) {
			t.Errorf("New with key %q = %v, want ErrInvalidKey", key, err)
		}
	}
	if _, err := SecureHash("xyz1", "message"); !errors.Is(err, ErrInvalidKey) {
		t.Errorf("SecureHash = %v, want ErrInvalidKey", err)
	}
}

func TestTheGatewayHostFollowsProduction(t *testing.T) {
	sandbox := testClient(t, "", func(c *Config) { c.TestingURL = "" })
	if sandbox.BaseURL() != DefaultTestingURL || sandbox.LightboxScriptURL() != "https://tnpg.moamalat.net:6006/js/lightbox.js" {
		t.Errorf("testing = %s, %s", sandbox.BaseURL(), sandbox.LightboxScriptURL())
	}
	production := testClient(t, "", func(c *Config) { c.Production = true })
	if production.BaseURL() != DefaultProductionURL || production.LightboxScriptURL() != "https://npg.moamalat.net:6006/js/lightbox.js" {
		t.Errorf("production = %s, %s", production.BaseURL(), production.LightboxScriptURL())
	}
	custom := testClient(t, "https://gateway.test/", func(c *Config) { c.ProductionURL = "https://live.test" })
	if custom.BaseURL() != "https://gateway.test" {
		t.Errorf("custom = %s", custom.BaseURL())
	}
}

func TestTransactionAccessors(t *testing.T) {
	gateway := answering(t, 200, `{"TotalCountAllTransaction":"1","Transactions":[{"DateTransactions":[{"Status":"Approved","AmountTrxn":"1000.000","CardNo":"639504XXXXXX0860","TerminalId":49077229}]}]}`)
	transaction, err := testClient(t, gateway).Transaction(context.Background(), "223414600869", "")
	if err != nil {
		t.Fatal(err)
	}
	if !transaction.IsApproved() || transaction.Status() != "Approved" || transaction.CardNumber() != "639504XXXXXX0860" || transaction.Amount() != "1000.000" {
		t.Errorf("unexpected transaction %v", transaction.All())
	}
	if !transaction.CheckApproved(1000, "639504XXXXXX0860") || transaction.CheckApproved(1001, "") {
		t.Error("CheckApproved compares the amount numerically")
	}
	if transaction.String("TerminalId") != "49077229" || transaction.GetOr("Missing", "fallback") != "fallback" {
		t.Error("unexpected field values")
	}
	if _, ok := transaction.Get("Missing"); ok {
		t.Error("Get found a missing field")
	}
	if transaction.Response().String("TotalCountAllTransaction") != "1" {
		t.Error("Response lost the envelope")
	}
}

func TestTransactionErrors(t *testing.T) {
	notFound := answering(t, 200, `{"TotalCountAllTransaction":0,"Message":"No transactions"}`)
	_, err := testClient(t, notFound).Transaction(context.Background(), "", "missing")
	var apiErr *APIError
	if !errors.Is(err, ErrTransactionNotFound) || !errors.As(err, &apiErr) || apiErr.Message != "No transactions" {
		t.Errorf("not found = %v", err)
	}

	failing := answering(t, 500, `{"Message":"Internal error"}`)
	_, err = testClient(t, failing).Transaction(context.Background(), "1", "")
	if errors.Is(err, ErrTransactionNotFound) || !errors.As(err, &apiErr) || apiErr.StatusCode != 500 || !strings.Contains(err.Error(), "Internal error") {
		t.Errorf("server error = %v", err)
	}

	empty := answering(t, 200, `{"TotalCountAllTransaction":1,"Transactions":[]}`)
	if _, err := testClient(t, empty).Transaction(context.Background(), "1", ""); !errors.Is(err, ErrTransactionNotFound) {
		t.Errorf("empty list = %v", err)
	}

	closed := httptest.NewServer(http.NotFoundHandler())
	closed.Close()
	if _, err := testClient(t, closed.URL).Transaction(context.Background(), "1", ""); err == nil || errors.As(err, &apiErr) {
		t.Errorf("unreachable gateway = %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := testClient(t, notFound).Transaction(ctx, "1", ""); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled = %v", err)
	}
}

func TestRefundErrors(t *testing.T) {
	for _, body := range []string{`{"Success":false,"Message":"Declined"}`, `{"Message":"Declined"}`, `not json`} {
		gateway := answering(t, 200, body)
		_, err := testClient(t, gateway).RefundBySystemReference(context.Background(), "1", 10)
		var apiErr *APIError
		if !errors.As(err, &apiErr) || errors.Is(err, ErrTransactionNotFound) {
			t.Errorf("%s = %v", body, err)
		}
	}
	gateway := answering(t, 200, `{"Success":"1","RefNumber":1301681}`)
	refund, err := testClient(t, gateway).RefundByNetworkReference(context.Background(), "1", 10)
	if err != nil || refund.RefNumber() != "1301681" || refund.All().String("Success") != "1" {
		t.Errorf("refund = %v, %v", refund, err)
	}
}

func TestLightboxScript(t *testing.T) {
	client := testClient(t, "")
	script, err := client.LightboxScript(ScriptOptions{SecureKeyURL: "/api/moamalat-pay/securekey", ShowLogs: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`<script src="https://tnpg.moamalat.net:6006/js/lightbox.js"></script>`,
		`new URL("/api/moamalat-pay/securekey", window.location.href)`,
		`new MoamalatPay("10004188779", "49077229", 0, "",  false ,  true )`,
	} {
		if !strings.Contains(string(script), want) {
			t.Errorf("the script lacks %s:\n%s", want, script)
		}
	}
	if strings.Contains(string(script), "_moamalatPay.pay(") {
		t.Error("the script pays without an amount")
	}

	paying, err := client.LightboxScript(ScriptOptions{SecureKeyURL: "/k", Amount: 1000, MerchantReference: "</script><b>"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(paying), `window._moamalatPay.pay( 1000 , "\u003c/script\u003e\u003cb\u003e");`) {
		t.Errorf("the script does not pay safely:\n%s", paying)
	}
}

func TestPayScriptEscapesTheReference(t *testing.T) {
	got := PayScript(2500, "</script>")
	if want := `<script> _moamalatPay.pay( 2500 , "\u003c/script\u003e"); </script>`; string(got) != want {
		t.Errorf("PayScript = %s, want %s", got, want)
	}
}

func TestSecureKeyHandler(t *testing.T) {
	handler := testClient(t, "").SecureKeyHandler()
	get := func(query string) (int, map[string]any) {
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/securekey?"+query, nil))
		body := map[string]any{}
		_ = json.Unmarshal(recorder.Body.Bytes(), &body)

		return recorder.Code, body
	}

	status, body := get("MID=10004188779&TID=49077229&amount=1000&merchantReference=")
	if status != 200 || body["secureHash"] != "b9af6aac0d5a21bf5a1e14b3743442de08e0a1c2334af0b58f4aa46e2c1e39d2" || body["DateTimeLocalTrxn"] != float64(1700000000) {
		t.Errorf("valid request = %d %v", status, body)
	}

	status, body = get("MID=1&TID=49077229&amount=0")
	errs, _ := body["errors"].(map[string]any)
	if status != 422 || body["message"] != "The MID is incorrect (and 1 more error)" || len(errs) != 2 {
		t.Errorf("invalid request = %d %v", status, body)
	}

	status, body = get("")
	if status != 422 || body["message"] != "The MID field is required. (and 2 more errors)" {
		t.Errorf("empty request = %d %v", status, body)
	}

	status, body = get("MID=10004188779&TID=4&amount=1.5")
	if status != 422 || body["message"] != "The TID is incorrect (and 1 more error)" {
		t.Errorf("decimal amount = %d %v", status, body)
	}
}

func TestNotificationHandler(t *testing.T) {
	fixture, err := os.ReadFile("testdata/notification.json")
	if err != nil {
		t.Fatal(err)
	}
	client := testClient(t, "")
	type received struct {
		notification Notification
		verified     bool
	}
	var calls []received
	handler := client.NotificationHandler([]string{"192.0.2.1"}, func(ctx context.Context, n Notification, verified bool) error {
		calls = append(calls, received{n, verified})
		if n.MerchantReference == "fail" {
			return errors.New("listener failed")
		}

		return nil
	})
	post := func(remote, contentType, body string) *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodPost, "/notify", strings.NewReader(body))
		request.RemoteAddr = remote
		request.Header.Set("Content-Type", contentType)
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, request)

		return recorder
	}

	if recorder := post("198.51.100.7:4000", "application/json", string(fixture)); recorder.Code != 403 || len(calls) != 0 {
		t.Errorf("disallowed ip = %d, %d calls", recorder.Code, len(calls))
	}

	recorder := post("192.0.2.1:4000", "application/json", string(fixture))
	if recorder.Code != 200 || strings.TrimSpace(recorder.Body.String()) != `{"Message":"Success","Success":true}` {
		t.Errorf("notification = %d %s", recorder.Code, recorder.Body)
	}
	last := calls[len(calls)-1]
	if !last.verified || !last.notification.IsApproved() || last.notification.Type() != TxnSale || last.notification.Amount != "1000" || last.notification.Raw.String("Tip") != "0" {
		t.Errorf("unexpected notification %+v", last)
	}

	form := url.Values{"Amount": {"1000"}, "Currency": {"434"}, "DateTimeLocalTrxn": {"20220903014410"}, "MerchantId": {"10004188779"}, "TerminalId": {"49077229"}, "SecureHash": {"5c919ea5a619d33101aa761b8dfb332c8993c867cb8e5e567770185b71ed72e6"}, "TxnType": {"2"}}
	if recorder := post("192.0.2.1:4000", "application/x-www-form-urlencoded", form.Encode()); recorder.Code != 200 {
		t.Errorf("form notification = %d", recorder.Code)
	}
	if last := calls[len(calls)-1]; !last.verified || last.notification.Type() != TxnRefund {
		t.Errorf("form notification = %+v", last)
	}

	if recorder := post("192.0.2.1:4000", "application/json", `{"MerchantReference":"fail"}`); recorder.Code != 500 {
		t.Errorf("failing handler = %d", recorder.Code)
	}
	if recorder := post("192.0.2.1:4000", "application/json", `[1,2]`); recorder.Code != 400 {
		t.Errorf("array body = %d", recorder.Code)
	}
}

func TestANotificationNeverVerifiesWithoutAKey(t *testing.T) {
	notification, err := ParseNotification([]byte(`{"SecureHash":"0000"}`))
	if err != nil {
		t.Fatal(err)
	}
	if testClient(t, "", func(c *Config) { c.NotificationKey = "" }).VerifyNotification(notification) {
		t.Error("an unconfigured notification key verified a notification")
	}
}

func TestIPAllowed(t *testing.T) {
	if !IPAllowed([]string{"*"}, "203.0.113.9") || !IPAllowed([]string{"203.0.113.9"}, "203.0.113.9") || IPAllowed([]string{"12.0.0.999"}, "203.0.113.9") || IPAllowed(nil, "203.0.113.9") {
		t.Error("IPAllowed is wrong")
	}
}
