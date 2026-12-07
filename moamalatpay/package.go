// Package moamalatpay installs the Moamalat gateway in a Laravel Go
// application, as the alifaraun/laravel-moamalat-pay service provider does for
// Laravel: configuration from MOAMALATPAY_* variables, the secure key and
// notification routes, the notifications table, transaction events and view
// functions that render the Lightbox script.
package moamalatpay

import (
	"context"
	"html/template"
	"net/http"
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/routing"
	"go.laravel.com/urls"

	"github.com/MElkmeshi/laravel-moamalat-pay-go"
)

// Config is the package's settings, the Go form of config/moamalat-pay.php.
type Config struct {
	MerchantID                 string
	TerminalID                 string
	Key                        string
	Production                 bool
	ShowLogs                   bool
	EnableCancelEventOnSuccess bool
	SecureKeyURL               string
	SecureKeyRouteName         string
	NotificationKey            string
	NotificationURL            string
	NotificationRouteName      string
	NotificationTable          string
	AllowedIPs                 []string
	SkipMigrations             bool
	ProductionURL              string
	TestingURL                 string
	HTTPClient                 *http.Client
}

// Package is the installed gateway. Reach it from a handler, job or command
// with From.
type Package struct {
	configure []func(*Config)
	config    Config
	client    *moamalat.Client
}

// New returns the package for laravel.Options.Packages. Each configure
// function changes the settings after they are read from the environment.
func New(configure ...func(cfg *Config)) *Package {
	return &Package{configure: configure}
}

// From returns the Package installed in ctx's application.
func From(ctx context.Context) *Package {
	return laravel.ServicesOf[*Package](ctx)
}

// Register reads the settings and adds the package's services, routes,
// migration and view functions to the application.
func (p *Package) Register(app *laravel.Registrar) error {
	env := app.Env()
	cfg := Config{
		MerchantID:                 env.String("MOAMALATPAY_MID", ""),
		TerminalID:                 env.String("MOAMALATPAY_TID", ""),
		Key:                        env.String("MOAMALATPAY_KEY", ""),
		Production:                 env.Bool("MOAMALATPAY_PRODUCTION", false),
		ShowLogs:                   false,
		EnableCancelEventOnSuccess: true,
		SecureKeyURL:               "moamalat-pay/securekey",
		SecureKeyRouteName:         "moamalat_pay.generate_securekey",
		NotificationKey:            env.String("MOAMALATPAY_NOTIFICATION_KEY", ""),
		NotificationURL:            "moamalat-pay/notify",
		NotificationRouteName:      "moamalat_pay.notification",
		NotificationTable:          "moamalat_pay_notifications",
		AllowedIPs:                 []string{"*"},
	}
	for _, change := range p.configure {
		change(&cfg)
	}
	client, err := moamalat.New(moamalat.Config{
		MerchantID:      cfg.MerchantID,
		TerminalID:      cfg.TerminalID,
		SecretKey:       cfg.Key,
		NotificationKey: cfg.NotificationKey,
		Production:      cfg.Production,
		ProductionURL:   cfg.ProductionURL,
		TestingURL:      cfg.TestingURL,
		HTTPClient:      cfg.HTTPClient,
	})
	if err != nil {
		return err
	}
	p.config, p.client = cfg, client

	app.Services(p)
	app.API(func(route *routing.Router, _ *config.Config) {
		route.Post("/"+strings.TrimPrefix(cfg.NotificationURL, "/"), p.notify).Name(cfg.NotificationRouteName)
		route.Get("/"+strings.TrimPrefix(cfg.SecureKeyURL, "/"), p.secureKey).Name(cfg.SecureKeyRouteName)
	})
	if !cfg.SkipMigrations {
		app.Migrations(Migrations(cfg.NotificationTable)...)
	}
	app.ViewFuncs(func(ctx context.Context) template.FuncMap {
		return template.FuncMap{
			"moamalatPayInit": func() (template.HTML, error) { return p.Init(ctx) },
			"moamalatPay":     p.Pay,
		}
	})

	return nil
}

// Config returns the settings the package was installed with.
func (p *Package) Config() Config {
	return p.config
}

// Client returns the gateway client, for transactions and refunds.
func (p *Package) Client() *moamalat.Client {
	return p.client
}

// Init renders the Lightbox script for a page, as the PHP package's
// app('moamalat-pay')->init() does. Render it once per page.
func (p *Package) Init(ctx context.Context) (template.HTML, error) {
	return p.Checkout(ctx, 0, "")
}

// Checkout renders the Lightbox script and opens the Lightbox for amount
// dirhams at once, as the <x-moamalat-pay amount="..." /> component does.
func (p *Package) Checkout(ctx context.Context, amount int64, merchantReference string) (template.HTML, error) {
	secureKeyURL, err := urls.Route(ctx, p.config.SecureKeyRouteName)
	if err != nil {
		return "", err
	}

	return p.client.LightboxScript(moamalat.ScriptOptions{
		SecureKeyURL:               secureKeyURL,
		EnableCancelEventOnSuccess: p.config.EnableCancelEventOnSuccess,
		ShowLogs:                   p.config.ShowLogs,
		Amount:                     amount,
		MerchantReference:          merchantReference,
	})
}

// Pay renders a script that opens the Lightbox for amount dirhams on a page
// that has Init, as app('moamalat-pay')->pay() does.
func (p *Package) Pay(amount int64, merchantReference string) template.HTML {
	return moamalat.PayScript(amount, merchantReference)
}
