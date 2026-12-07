// Package moamalat integrates the Moamalat (Libya) NPG payment gateway: the
// Lightbox checkout signature, transaction lookups, refunds and the
// notification (webhook) signature check. It depends only on the standard
// library. The moamalatpay subpackage installs it in a Laravel Go application.
package moamalat

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// The gateway hosts that Config.Production chooses between when
// Config.ProductionURL or Config.TestingURL is empty.
const (
	DefaultProductionURL = "https://npg.moamalat.net"
	DefaultTestingURL    = "https://tnpg.moamalat.net"
)

var (
	// ErrInvalidKey is returned for a secret key that is not hexadecimal.
	ErrInvalidKey = errors.New("moamalat: the key is not a hexadecimal string")
	// ErrTransactionNotFound matches an *APIError for a lookup that did not
	// find exactly one transaction.
	ErrTransactionNotFound = errors.New("moamalat: the gateway did not find exactly one transaction")
)

// Config holds the merchant's credentials and the gateway to talk to.
type Config struct {
	MerchantID      string
	TerminalID      string
	SecretKey       string
	NotificationKey string
	Production      bool
	ProductionURL   string
	TestingURL      string
	HTTPClient      *http.Client
	Now             func() time.Time
}

// Client signs checkouts and calls the gateway for one merchant terminal. It
// is safe for concurrent use.
type Client struct {
	config Config
	key    []byte
}

// New returns a Client for config, filling in the default URLs, a 30 second
// HTTP client and the system clock. It fails when SecretKey is not hex.
func New(config Config) (*Client, error) {
	key, err := decodeHex(config.SecretKey)
	if err != nil {
		return nil, err
	}
	if config.ProductionURL == "" {
		config.ProductionURL = DefaultProductionURL
	}
	if config.TestingURL == "" {
		config.TestingURL = DefaultTestingURL
	}
	if config.HTTPClient == nil {
		config.HTTPClient = &http.Client{Timeout: 30 * time.Second}
	}
	if config.Now == nil {
		config.Now = time.Now
	}

	return &Client{config: config, key: key}, nil
}

// Config returns the client's configuration with its defaults filled in.
func (c *Client) Config() Config {
	return c.config
}

// BaseURL is the gateway host the client calls: the production URL when
// Config.Production is set and the testing URL otherwise.
func (c *Client) BaseURL() string {
	if c.config.Production {
		return strings.TrimRight(c.config.ProductionURL, "/")
	}

	return strings.TrimRight(c.config.TestingURL, "/")
}

// LightboxScriptURL is the address of the gateway's lightbox.js, served on
// port 6006 of the gateway host.
func (c *Client) LightboxScriptURL() string {
	base, err := url.Parse(c.BaseURL())
	if err != nil || base.Host == "" {
		return c.BaseURL() + "/js/lightbox.js"
	}

	return fmt.Sprintf("%s://%s:6006/js/lightbox.js", base.Scheme, base.Hostname())
}

func (c *Client) now() int64 {
	return c.config.Now().Unix()
}
