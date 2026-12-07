package moamalatpay_test

import (
	"context"
	"errors"
	"html/template"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/db/sqlite"
	"go.laravel.com/eventtest"
	"go.laravel.com/laraveltest"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"github.com/MElkmeshi/laravel-moamalat-pay-go"
	"github.com/MElkmeshi/laravel-moamalat-pay-go/moamalatpay"
)

const key = "39353638663431622D303136622D343235322D623330632D383361633838383965373965"

var credentials = map[string]string{
	"DATABASE_URL":                 "sqlite::memory:",
	"MOAMALATPAY_MID":              "10004188779",
	"MOAMALATPAY_TID":              "49077229",
	"MOAMALATPAY_KEY":              key,
	"MOAMALATPAY_NOTIFICATION_KEY": key,
}

func newApp(t testing.TB, configure ...func(*moamalatpay.Config)) *laraveltest.Client {
	t.Helper()

	return laraveltest.New(t, laravel.Options{
		Drivers:  []db.Driver{sqlite.Driver},
		Packages: []laravel.Package{moamalatpay.New(configure...)},
		Routes: laravel.Routes{
			Web: func(route *routing.Router, _ *config.Config) {
				route.Get("/checkout", func(r *web.Request) *web.Response {
					script, err := moamalatpay.From(r).Checkout(r, 1000, "order-1")
					if err != nil {
						return web.Fail(err)
					}

					return web.HTML(string(script))
				})
			},
		},
	}, laraveltest.Env(credentials), laraveltest.RefreshDatabase)
}

func fixture(t testing.TB) map[string]any {
	t.Helper()
	raw, err := os.ReadFile("../testdata/notification.json")
	if err != nil {
		t.Fatal(err)
	}
	notification, err := moamalat.ParseNotification(raw)
	if err != nil {
		t.Fatal(err)
	}

	return notification.Raw
}

func TestTheSettingsComeFromTheEnvironment(t *testing.T) {
	client := newApp(t)
	cfg := moamalatpay.From(client.Context()).Config()
	if cfg.MerchantID != "10004188779" || cfg.TerminalID != "49077229" || cfg.Key != key || cfg.NotificationKey != key || cfg.Production {
		t.Errorf("unexpected settings %+v", cfg)
	}
	if cfg.SecureKeyURL != "moamalat-pay/securekey" || cfg.NotificationURL != "moamalat-pay/notify" || cfg.NotificationTable != "moamalat_pay_notifications" || cfg.AllowedIPs[0] != "*" || !cfg.EnableCancelEventOnSuccess {
		t.Errorf("unexpected defaults %+v", cfg)
	}
	if !strings.HasSuffix(client.Route("moamalat_pay.notification"), "/api/moamalat-pay/notify") || !strings.HasSuffix(client.Route("moamalat_pay.generate_securekey"), "/api/moamalat-pay/securekey") {
		t.Error("the routes are not named as the PHP package names them")
	}
}

func TestAnInvalidKeyStopsTheApplication(t *testing.T) {
	_, err := laravel.New(laravel.Options{
		Config:   laraveltest.Config(),
		Env:      config.NewEnv(map[string]string{"MOAMALATPAY_KEY": "not hex"}),
		Packages: []laravel.Package{moamalatpay.New()},
	})
	if !errors.Is(err, moamalat.ErrInvalidKey) {
		t.Errorf("got %v, want ErrInvalidKey", err)
	}
}

func TestTheSecureKeyRouteSignsACheckout(t *testing.T) {
	client := newApp(t)
	client.FreezeSecond()
	res := client.GetJSON("/api/moamalat-pay/securekey?MID=10004188779&TID=49077229&amount=1000&merchantReference=order-1")
	res.AssertOK()
	want := moamalat.CheckoutMessage(1000, client.Now().Unix(), "10004188779", "order-1", "49077229")
	hash, err := moamalat.SecureHash(key, want)
	if err != nil {
		t.Fatal(err)
	}
	res.AssertJSONPath("secureHash", hash)

	client.GetJSON("/api/moamalat-pay/securekey?MID=1&TID=49077229&amount=0").
		AssertStatus(422).
		AssertJSONPath("errors.MID.0", "The MID is incorrect").
		AssertJSONPath("errors.amount.0", "The amount field must be at least 1.")
}

func TestAnApprovedSaleIsSavedAndAnnounced(t *testing.T) {
	cases := map[string]struct {
		txnType  any
		approved func(*eventtest.Fake)
	}{
		"sale":        {1, func(f *eventtest.Fake) { f.AssertDispatchedTimes[moamalatpay.ApprovedSaleTransaction](1) }},
		"refund":      {2, func(f *eventtest.Fake) { f.AssertDispatchedTimes[moamalatpay.ApprovedRefundTransaction](1) }},
		"void sale":   {"3", func(f *eventtest.Fake) { f.AssertDispatchedTimes[moamalatpay.ApprovedVoidSaleTransaction](1) }},
		"void refund": {4, func(f *eventtest.Fake) { f.AssertDispatchedTimes[moamalatpay.ApprovedVoidRefundTransaction](1) }},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			client := newApp(t)
			events := eventtest.New(client)
			body := fixture(t)
			body["TxnType"] = tc.txnType
			client.PostJSON("/api/moamalat-pay/notify", body).AssertOK().AssertExactJSON(map[string]any{"Message": "Success", "Success": true})

			events.AssertDispatchedTimes[moamalatpay.VerifiedTransaction](1)
			events.AssertDispatchedTimes[moamalatpay.ApprovedTransaction](1)
			events.AssertNotDispatched[moamalatpay.UnverifiedTransaction]()
			events.AssertNotDispatched[moamalatpay.DisallowedRequest]()
			tc.approved(events)
			client.AssertDatabaseCount("moamalat_pay_notifications", 1)
		})
	}
}

func TestTheNotificationRowMatchesThePHPPackage(t *testing.T) {
	client := newApp(t)
	events := eventtest.New(client)
	client.PostJSON("/api/moamalat-pay/notify", fixture(t)).AssertOK()
	client.AssertDatabaseHas("moamalat_pay_notifications", db.Values{
		"MerchantId": "10004188779", "TxnType": "1", "Amount": "1000", "ActionCode": "00", "NetworkReference": "224601434990", "verified": true,
	})

	stored := events.Dispatched[moamalatpay.ApprovedSaleTransaction]()[0].Notification
	if stored.ID == 0 || !stored.Verified || stored.Amount != "1000" || stored.IP == "" {
		t.Errorf("unexpected event payload %+v", stored)
	}

	pkg := moamalatpay.From(client.Context())
	rows, err := pkg.CurrentCredential(moamalatpay.Verified(moamalatpay.Approved(pkg.Notifications()))).Get[moamalatpay.Record](client.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || *rows[0].PayerAccount != "639499XXXXXX2740" || rows[0].Message == nil || rows[0].PaidThrough == nil || !strings.Contains(*rows[0].Request, "AuthorizationDateTime") {
		t.Errorf("unexpected rows %+v", rows)
	}
}

func TestAnUnverifiedNotificationIsSavedButNotTrusted(t *testing.T) {
	client := newApp(t)
	events := eventtest.New(client)
	body := fixture(t)
	body["SecureHash"] = "Invaild hash for testing unverfied"
	client.PostJSON("/api/moamalat-pay/notify", body).AssertOK()

	events.AssertDispatchedTimes[moamalatpay.UnverifiedTransaction](1)
	events.AssertNotDispatched[moamalatpay.VerifiedTransaction]()
	events.AssertNotDispatched[moamalatpay.ApprovedTransaction]()
	events.AssertNotDispatched[moamalatpay.ApprovedSaleTransaction]()
	client.AssertDatabaseHas("moamalat_pay_notifications", db.Values{"verified": false})
}

func TestAVerifiedDeclineIsNotApproved(t *testing.T) {
	client := newApp(t)
	events := eventtest.New(client)
	body := fixture(t)
	body["ActionCode"] = "05"
	client.PostJSON("/api/moamalat-pay/notify", body).AssertOK()

	events.AssertDispatchedTimes[moamalatpay.VerifiedTransaction](1)
	events.AssertNotDispatched[moamalatpay.ApprovedTransaction]()
}

func TestADisallowedAddressIsRefused(t *testing.T) {
	client := newApp(t, func(cfg *moamalatpay.Config) { cfg.AllowedIPs = []string{"12.0.0.999"} })
	events := eventtest.New(client)
	client.PostJSON("/api/moamalat-pay/notify", fixture(t)).AssertStatus(403)

	events.AssertDispatchedTimes[moamalatpay.DisallowedRequest](1)
	events.AssertNotDispatched[moamalatpay.UnverifiedTransaction]()
	events.AssertNotDispatched[moamalatpay.VerifiedTransaction]()
	client.AssertDatabaseEmpty("moamalat_pay_notifications")

	allowed := newApp(t, func(cfg *moamalatpay.Config) { cfg.AllowedIPs = []string{"203.0.113.5"} })
	allowed.WithIP("203.0.113.5").PostJSON("/api/moamalat-pay/notify", fixture(t)).AssertOK()
}

func TestTheRoutesFollowTheConfiguredPaths(t *testing.T) {
	client := newApp(t, func(cfg *moamalatpay.Config) {
		cfg.NotificationURL = "/payments/moamalat/webhook"
		cfg.NotificationRouteName = "payments.moamalat.webhook"
		cfg.NotificationTable = "card_notifications"
	})
	client.PostJSON("/api/payments/moamalat/webhook", fixture(t)).AssertOK()
	client.AssertDatabaseCount("card_notifications", 1)
	if !strings.HasSuffix(client.Route("payments.moamalat.webhook"), "/api/payments/moamalat/webhook") {
		t.Error("the route name was not applied")
	}
}

func TestTheClientTalksToTheConfiguredGateway(t *testing.T) {
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		if r.URL.Path != "/cube/paylink.svc/api/FilterTransactions" || !strings.Contains(string(raw), `"MerchantReference":"order-1"`) {
			t.Errorf("unexpected request %s %s", r.URL.Path, raw)
		}
		_, _ = io.WriteString(w, `{"TotalCountAllTransaction":1,"Transactions":[{"DateTransactions":[{"Status":"Approved","AmountTrxn":"1000"}]}]}`)
	}))
	defer gateway.Close()
	client := newApp(t, func(cfg *moamalatpay.Config) { cfg.TestingURL = gateway.URL })
	transaction, err := moamalatpay.From(client.Context()).Client().Transaction(context.Background(), "", "order-1")
	if err != nil || !transaction.CheckApproved(1000, "") {
		t.Errorf("transaction = %v, %v", transaction, err)
	}
}

func TestThePageScripts(t *testing.T) {
	client := newApp(t)
	res := client.Get("/checkout").AssertOK()
	for _, want := range []string{"https://tnpg.moamalat.net:6006/js/lightbox.js", "/api/moamalat-pay/securekey", `window._moamalatPay.pay( 1000 , "order-1")`} {
		res.AssertSee(want)
	}

	pkg := moamalatpay.From(client.Context())
	script, err := pkg.Init(client.Context())
	if err != nil || strings.Contains(string(script), "_moamalatPay.pay(") {
		t.Errorf("Init = %s, %v", script, err)
	}
	if got := pkg.Pay(500, "x"); got != template.HTML(`<script> _moamalatPay.pay( 500 , "x"); </script>`) {
		t.Errorf("Pay = %s", got)
	}
}

func TestMigrationsCanBeSkipped(t *testing.T) {
	client := newApp(t, func(cfg *moamalatpay.Config) { cfg.SkipMigrations = true })
	exists, err := db.From(client.Context()).Schema().HasTable(client.Context(), "moamalat_pay_notifications")
	if err != nil || exists {
		t.Errorf("HasTable = %v, %v", exists, err)
	}
}
