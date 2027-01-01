package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/whysignage/whysignage-core/server/internal/db"
)

// These are routing hints for the merchant's fiscal system. It remains the
// issuer and must decide tax treatment, numbering and permitted document type.
var fiscalProfiles = map[string]string{
	"IT": "Documento commerciale / SdI", "ES": "Factura simplificada / completa", "IC": "Canarias · IGIC",
	"DE": "Kassenbeleg / TSE", "FR": "Ticket de caisse / facture", "GB": "VAT receipt / invoice",
	"US": "State & local sales tax", "CA": "GST / HST / PST", "BR": "NFC-e / NF-e", "JP": "Qualified invoice",
	"AU": "GST tax invoice", "IN": "GST invoice", "MX": "CFDI", "PT": "Fatura / AT", "NL": "BTW", "BE": "GKS / SCE",
	"CH": "MWST / TVA", "AT": "RKSV", "PL": "Paragon / KSeF", "CN": "Fapiao", "SG": "GST", "AE": "VAT", "OTHER": "Local POS",
}

type checkoutConfig struct {
	Mode                       string // off, demo, stripe, pos
	Country                    string
	Fiscal                     string // manual, pos or odoo
	Timing                     string // anytime or served
	Split, Tips, Invoice, Cash bool
	Label                      string
	Currency                   string
	Methods                    []string
}

type charge struct {
	ID, Status, Method, Session, Intent, URL, RefundID string
	Parts                                              []int
	Base, Tip, Refunded, RefundPending                 int
	Started, RefundStarted                             int64
}
type bill struct {
	Config                           checkoutConfig
	Account                          string
	Kind                             string
	Amounts                          []int
	Names                            []string
	Charges                          []charge
	Invoice                          bool
	Document, Reference, DocumentURL string
	Revision                         int
}

func venueSecret(venue, key string) string {
	return os.Getenv("WHY_MENU_" + strings.ToUpper(strings.ReplaceAll(venue, "-", "_")) + "_" + key)
}

func checkoutDefaults() checkoutConfig {
	return checkoutConfig{Mode: "off", Country: "IT", Fiscal: "manual", Timing: "anytime", Split: true, Cash: true, Invoice: true}
}

func readConfig(raw string) (checkoutConfig, error) {
	c := checkoutDefaults()
	if raw != "" {
		if err := json.Unmarshal([]byte(raw), &c); err != nil {
			return c, err
		}
	}
	return c, nil
}

func (c checkoutConfig) validate(id string) error {
	if c.Mode == "off" {
		return nil
	}
	if fiscalProfiles[c.Country] == "" || len(c.Label) > 80 || (c.Timing != "anytime" && c.Timing != "served") || (c.Fiscal != "manual" && c.Fiscal != "pos" && c.Fiscal != "odoo") {
		return errors.New("invalid checkout settings")
	}
	if c.Mode == "demo" && len(c.Currency) == 3 {
		return nil
	}
	if c.Mode != "stripe" && c.Mode != "pos" {
		return errors.New("invalid provider")
	}
	if !strings.Contains(" EUR USD GBP CAD AUD NZD CHF BRL MXN INR PLN SEK NOK DKK AED SGD HKD CNY JPY CZK HUF THB ZAR TRY ", " "+c.Currency+" ") || len(c.Currency) != 3 {
		return errors.New("unsupported currency")
	}
	if c.Mode == "stripe" && (!strings.HasPrefix(venueSecret(id, "ACCOUNT"), "acct_") || os.Getenv("WHY_STRIPE_KEY") == "" || os.Getenv("WHY_STRIPE_WEBHOOK") == "" || !safeHTTPS(os.Getenv("WHY_MENU_ORIGIN"))) {
		return errors.New("Stripe Connect not provisioned for venue")
	}
	if c.Fiscal == "odoo" && (!safeHTTPS(venueSecret(id, "ODOO_URL")) || venueSecret(id, "ODOO_KEY") == "" || venueSecret(id, "ODOO_DB") == "") {
		return errors.New("Odoo not provisioned for venue")
	}
	if (c.Mode == "pos" || c.Fiscal == "pos") && (!safeHTTPS(venueSecret(id, "POS_URL")) || venueSecret(id, "POS_KEY") == "") {
		return errors.New("POS not provisioned for venue")
	}
	return nil
}

func (b *bill) totals() (paid, refunded int) {
	for _, p := range b.Charges {
		if p.Status == "paid" {
			paid += p.Base
			refunded += p.Refunded
		}
	}
	return
}
func (b *bill) payment(o *db.MenuOrder) string {
	if b.Config.Mode == "demo" {
		return o.PaymentStatus
	}
	paid, refunded := b.totals()
	if refunded > 0 {
		gross := paid
		for _, c := range b.Charges {
			if c.Status == "paid" {
				gross += c.Tip
			}
		}
		if refunded == gross {
			return "refunded"
		}
		return "partial_refund"
	}
	if paid == o.TotalCents {
		return "paid"
	}
	if paid > 0 {
		return "partial"
	}
	return "unpaid"
}

func (b *bill) plan(o *db.MenuOrder, kind string, count int) error {
	total := o.TotalCents
	if total <= 0 || total > 99999999 {
		return errors.New("invalid total")
	}
	unit := 1
	if b.Config.Currency == "JPY" {
		unit = 100
	}
	if total%unit != 0 {
		return errors.New("currency precision")
	}
	if !b.Config.Split && kind != "full" {
		return errors.New("split disabled")
	}
	if len(b.Amounts) > 0 {
		if b.Kind != kind || kind == "equal" && len(b.Amounts) != count {
			return errors.New("split changed")
		}
		return nil
	}
	b.Kind = kind
	switch kind {
	case "full":
		b.Amounts = []int{total}
		b.Names = []string{o.OrderCode}
	case "equal":
		if count < 2 || count > 32 || count > total/unit {
			return errors.New("invalid number of guests")
		}
		for i := 0; i < count; i++ {
			value := total / unit / count
			if i < total/unit%count {
				value++
			}
			b.Amounts = append(b.Amounts, value*unit)
			b.Names = append(b.Names, fmt.Sprintf("%d / %d", i+1, count))
		}
	case "items":
		// Allocate discounts and service pro rata, rounding cumulative amounts once.
		if o.SubtotalCents <= 0 || o.SubtotalCents > 99999999 {
			return errors.New("invalid subtotal")
		}
		sum, allocated := 0, 0
		for _, item := range o.Items {
			if item.UnitPriceCents < 0 || item.Quantity < 1 || item.Quantity > 500 {
				return errors.New("invalid line")
			}
			for n := 0; n < item.Quantity; n++ {
				sum += item.UnitPriceCents
				if sum > o.SubtotalCents {
					return errors.New("invalid prices")
				}
				next := int(int64(sum)*int64(total/unit)/int64(o.SubtotalCents)) * unit
				if next > allocated {
					b.Amounts = append(b.Amounts, next-allocated)
					b.Names = append(b.Names, item.ItemName)
				}
				allocated = next
			}
		}
		if allocated != total {
			return errors.New("invalid item allocation")
		}
	default:
		return errors.New("invalid split")
	}
	return nil
}

type checkoutRequest struct {
	Action, Kind, ID, Method, Reference, Currency, Code string
	Count, Tip, Amount, AlreadyRefunded                 int
	Parts                                               []int
	Invoice                                             bool
}

func (b *bill) reserve(o *db.MenuOrder, q checkoutRequest) (*charge, error) {
	if b.Config.Mode == "off" || o.Status == "cancelled" || o.Status == "paid" || o.PaymentStatus == "paid" || b.Config.Timing == "served" && o.Status != "served" {
		return nil, errors.New("checkout unavailable")
	}
	if len(b.Charges) >= 128 {
		return nil, errors.New("too many attempts")
	}
	if err := b.plan(o, q.Kind, q.Count); err != nil {
		return nil, err
	}
	if len(q.Parts) == 0 {
		return nil, errors.New("select a share")
	}
	used := map[int]bool{}
	for _, p := range b.Charges {
		if p.Status == "failed" {
			continue
		}
		if p.Refunded > 0 || p.RefundPending > 0 {
			return nil, errors.New("refund in progress")
		}
		for _, i := range p.Parts {
			used[i] = true
		}
	}
	c := charge{ID: uuid.NewString(), Parts: q.Parts, Tip: q.Tip, Status: "pending", Started: time.Now().Unix(), Method: q.Method}
	for _, i := range q.Parts {
		if i < 0 || i >= len(b.Amounts) || used[i] {
			return nil, errors.New("share unavailable")
		}
		used[i] = true
		c.Base += b.Amounts[i]
	}
	if q.Amount != c.Base || q.Currency != b.Config.Currency {
		return nil, errors.New("bill changed, reload the quote")
	}
	if c.Tip < 0 || c.Tip > c.Base || !b.Config.Tips && c.Tip != 0 || b.Config.Currency == "JPY" && c.Tip%100 != 0 {
		return nil, errors.New("invalid tip")
	}
	if q.Invoice && !b.Config.Invoice {
		return nil, errors.New("invoice disabled")
	}
	b.Invoice = b.Invoice || q.Invoice
	b.Charges = append(b.Charges, c)
	return &b.Charges[len(b.Charges)-1], nil
}
