package domain

// Phase 15: currency hygiene for international payments. ISO-4217 validation
// and the zero-decimal table — amount_minor arithmetic is only correct when
// the exponent is known (¥100 is 100 minor units, not 10 000).

import (
	"strings"

	"concierge-engine/services/core-api/internal/httpx"
)

// zeroDecimalCurrencies have no minor unit (ISO-4217 exponent 0): the minor
// amount equals the major amount. Everything else we serve is exponent 2.
var zeroDecimalCurrencies = map[string]bool{
	"BIF": true, "CLP": true, "DJF": true, "GNF": true, "JPY": true,
	"KMF": true, "KRW": true, "MGA": true, "PYG": true, "RWF": true,
	"UGX": true, "VND": true, "VUV": true, "XAF": true, "XOF": true,
}

// MinorExponent returns the ISO-4217 exponent we support (0 or 2).
func MinorExponent(currency string) int {
	if zeroDecimalCurrencies[strings.ToUpper(currency)] {
		return 0
	}
	return 2
}

// validateCurrency enforces ISO-4217 shape (3 uppercase letters). The set of
// codes a tenant actually accepts is a tenant pricing decision, not a code
// constant — this only rejects malformed input.
func validateCurrency(currency string) error {
	c := strings.ToUpper(strings.TrimSpace(currency))
	if len(c) != 3 {
		return httpx.ErrValidation
	}
	for _, r := range c {
		if r < 'A' || r > 'Z' {
			return httpx.ErrValidation
		}
	}
	return nil
}

// PaymentMethod describes one PSP rail available for a currency — the
// answer to "how can this customer actually pay?" per market.
type PaymentMethod struct {
	PSP      string   `json:"psp"`
	Currency string   `json:"currency"`
	Channels []string `json:"channels"` // card | bank_transfer | ussd | mobile_money | ...
	Live     bool     `json:"live"`     // false = sandbox (no PSP key configured)
}

// paystackMarkets maps currencies where Paystack is the default rail
// (Nigeria first — card, bank transfer, USSD; Ghana mobile money).
var paystackCurrencies = map[string][]string{
	"NGN": {"card", "bank_transfer", "ussd"},
	"GHS": {"card", "mobile_money"},
	"ZAR": {"card"},
	"KES": {"card", "mobile_money"},
}

// stripeRails maps currencies to the Stripe Checkout payment_method_types
// that convert in that market (Phase 16: EU/US-first launch). Local rails
// matter: a Dutch customer expects iDEAL, a German giropay/Sofort, a US
// customer ACH — card-only checkout leaves real conversion on the table.
// Wallets (Apple Pay / Google Pay / Link) attach automatically to card in
// Checkout, so they are not separate types.
var stripeRails = map[string][]string{
	"EUR": {"card", "sepa_debit", "ideal", "bancontact", "giropay", "sofort", "klarna"},
	"USD": {"card", "us_bank_account", "cashapp", "klarna", "link"},
	"GBP": {"card", "bacs_debit", "klarna"},
	"CHF": {"card", "twint", "klarna"},
	"CAD": {"card", "acss_debit"},
	"AUD": {"card", "au_becs_debit"},
	"SEK": {"card", "klarna"}, "NOK": {"card", "klarna"}, "DKK": {"card", "klarna"},
	"PLN": {"card", "blik", "p24"},
}

// stripeChannelsFor returns the Checkout payment rails for a currency;
// unknown currencies get card (universally supported).
func stripeChannelsFor(currency string) []string {
	if rails, ok := stripeRails[strings.ToUpper(currency)]; ok {
		return rails
	}
	return []string{"card"}
}

// isoCurrencies is the ISO-4217 list of currencies in use (plus the gold/SDR/
// test codes left out). Prices may only be set in a real currency.
var isoCurrencies = func() map[string]bool {
	m := map[string]bool{}
	for _, c := range strings.Fields(`AED AFN ALL AMD ANG AOA ARS AUD AWG AZN BAM BBD BDT BGN BHD BIF BMD BND BOB BRL BSD
BTN BWP BYN BZD CAD CDF CHF CLP CNY COP CRC CUP CVE CZK DJF DKK DOP DZD EGP ERN ETB EUR FJD FKP GBP GEL GHS GIP GMD
GNF GTQ GYD HKD HNL HTG HUF IDR ILS INR IQD IRR ISK JMD JOD JPY KES KGS KHR KMF KPW KRW KWD KYD KZT LAK LBP LKR LRD
LSL LYD MAD MDL MGA MKD MMK MNT MOP MRU MUR MVR MWK MXN MYR MZN NAD NGN NIO NOK NPR NZD OMR PAB PEN PGK PHP PKR PLN
PYG QAR RON RSD RUB RWF SAR SBD SCR SDG SEK SGD SHP SLE SOS SRD SSP STN SVC SYP SZL THB TJS TMT TND TOP TRY TTD TWD
TZS UAH UGX USD UYU UZS VES VND VUV WST XAF XCD XCG XOF XPF YER ZAR ZMW ZWG`) {
		m[c] = true
	}
	return m
}()

// IsISOCurrency reports whether code is a real ISO-4217 currency (upper case).
func IsISOCurrency(code string) bool { return isoCurrencies[code] }
