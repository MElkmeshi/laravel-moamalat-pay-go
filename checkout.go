package moamalat

import (
	"bytes"
	_ "embed"
	"html/template"
)

// Signature is what the secure key endpoint returns to the Lightbox script:
// the checkout's SecureHash and the Unix time it signed.
type Signature struct {
	SecureHash        string `json:"secureHash"`
	DateTimeLocalTrxn int64  `json:"DateTimeLocalTrxn"`
}

// Checkout is the object the browser assigns to Lightbox.Checkout.configure,
// without the callbacks.
type Checkout struct {
	MID               string `json:"MID"`
	TID               string `json:"TID"`
	AmountTrxn        int64  `json:"AmountTrxn"`
	MerchantReference string `json:"MerchantReference"`
	TrxDateTime       int64  `json:"TrxDateTime"`
	SecureHash        string `json:"SecureHash"`
}

// Sign signs a checkout of amount dirhams (1 LYD is 1000 dirhams) with the
// merchant reference, which may be empty, at the current time.
func (c *Client) Sign(amount int64, merchantReference string) Signature {
	now := c.now()
	message := CheckoutMessage(amount, now, c.config.MerchantID, merchantReference, c.config.TerminalID)

	return Signature{SecureHash: sign(c.key, message), DateTimeLocalTrxn: now}
}

// Checkout returns the signed Lightbox configuration for amount dirhams.
func (c *Client) Checkout(amount int64, merchantReference string) Checkout {
	signature := c.Sign(amount, merchantReference)

	return Checkout{
		MID:               c.config.MerchantID,
		TID:               c.config.TerminalID,
		AmountTrxn:        amount,
		MerchantReference: merchantReference,
		TrxDateTime:       signature.DateTimeLocalTrxn,
		SecureHash:        signature.SecureHash,
	}
}

// ScriptOptions configures the browser script that LightboxScript renders.
type ScriptOptions struct {
	SecureKeyURL               string
	EnableCancelEventOnSuccess bool
	ShowLogs                   bool
	Amount                     int64
	MerchantReference          string
}

//go:embed lightbox.html.tmpl
var lightboxTemplate string

var lightbox = template.Must(template.New("lightbox").Parse(lightboxTemplate))

// LightboxScript renders the script tags that load lightbox.js and define
// window._moamalatPay, whose pay(amount, reference) fetches a signature from
// options.SecureKeyURL and opens the Lightbox. When options.Amount is set the
// Lightbox opens at once. Render it once per page.
func (c *Client) LightboxScript(options ScriptOptions) (template.HTML, error) {
	var out bytes.Buffer
	err := lightbox.Execute(&out, map[string]any{
		"ScriptURL":    c.LightboxScriptURL(),
		"SecureKeyURL": options.SecureKeyURL,
		"MID":          c.config.MerchantID,
		"TID":          c.config.TerminalID,
		"Production":   c.config.Production,
		"Cancel":       options.EnableCancelEventOnSuccess,
		"Debug":        options.ShowLogs,
		"Amount":       options.Amount,
		"Reference":    options.MerchantReference,
	})
	if err != nil {
		return "", err
	}

	return template.HTML(out.String()), nil
}

var payScript = template.Must(template.New("pay").Parse(`<script> _moamalatPay.pay({{.Amount}}, {{.Reference}}); </script>`))

// PayScript renders a script that opens the Lightbox for amount dirhams on a
// page that already has LightboxScript.
func PayScript(amount int64, merchantReference string) template.HTML {
	var out bytes.Buffer
	_ = payScript.Execute(&out, map[string]any{"Amount": amount, "Reference": merchantReference})

	return template.HTML(out.String())
}
