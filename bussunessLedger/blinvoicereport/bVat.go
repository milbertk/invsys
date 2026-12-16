package blinvoicereport

import (
	"sort"

	"github.com/milbertk/invsys/dataBasesLedger/invoicereport"
)

// VAT summary (help for the D-104): the sales of the period by tax rate, in
// the local currency, with the credit notes subtracted; exports are in their
// rate. A Hacienda company only counts its electronic documents. Rejected
// documents are left out. invsys #40: a Costa Rica company also sees the
// purchases side (the VAT credit of its answers accepted by Hacienda) and the
// VAT to pay.

// VatRow is one tax rate (amounts in the local currency).
type VatRow struct {
	TaxCode       string `json:"taxCode"`  // 01 = IVA
	RateCode      string `json:"rateCode"` // CodigoTarifaIVA (08 = 13 %, 10 = exempt...)
	Rate          string `json:"rate"`     // 13.00
	GoodsBase     string `json:"goodsBase"`
	ServicesBase  string `json:"servicesBase"`
	SalesBase     string `json:"salesBase"` // sales and debit notes
	SalesTax      string `json:"salesTax"`
	CreditBase    string `json:"creditBase"` // credit notes and annulments (positive)
	CreditTax     string `json:"creditTax"`
	NetBase       string `json:"netBase"` // sales - credit notes
	NetTax        string `json:"netTax"`
	Lines         int    `json:"lines"`
	ExoneratedTax string `json:"exoneratedTax"` // tax - net tax (exonerations, plan #37)
}

// VatReport is the VAT summary.
type VatReport struct {
	Header
	Currency       string   `json:"currency"`
	ElectronicOnly bool     `json:"electronicOnly"`
	Rows           []VatRow `json:"rows"`
	Total          VatRow   `json:"total"`
	// invsys #40: purchases side (Costa Rica companies; nil otherwise).
	Purchases *VatPurchases `json:"purchases,omitempty"`
}

// withPurchases adds the purchases side to the VAT summary (pure, tested).
func (r *VatReport) withPurchases(totals fiscalTotals, documents int) {
	netTax, _ := units(r.Total.NetTax)
	r.Purchases = &VatPurchases{
		Credit: money(totals.credit), PendingCredit: money(totals.pending),
		Payable: money(netTax - totals.credit), Documents: documents,
	}
}

type vatAcc struct {
	goods, services, salesBase, salesTax, creditBase, creditTax, exonerated int64
	lines                                                                   int
}

func (a *vatAcc) row(taxCode, rateCode, rate string) VatRow {
	return VatRow{
		TaxCode: taxCode, RateCode: rateCode, Rate: rate, GoodsBase: money(a.goods), ServicesBase: money(a.services),
		SalesBase: money(a.salesBase), SalesTax: money(a.salesTax), CreditBase: money(a.creditBase),
		CreditTax: money(a.creditTax), NetBase: money(a.salesBase - a.creditBase), NetTax: money(a.salesTax - a.creditTax),
		Lines: a.lines, ExoneratedTax: money(a.exonerated),
	}
}

// buildVat adds the lines by rate in the local currency (pure, tested). The
// base is the SubTotal of the lines; the tax is the net tax (after
// exonerations). Goods and services are the net base of each.
func buildVat(header Header, electronicOnly bool, lines []invoicereport.TaxLineS, conv converter) (*VatReport, error) {
	report := &VatReport{Header: header, Currency: conv.local, ElectronicOnly: electronicOnly, Rows: []VatRow{}}
	if electronicOnly {
		report.note("ELECTRONIC_ONLY")
	}
	type key struct{ taxCode, rateCode, rate string }
	rows := map[key]*vatAcc{}
	total := &vatAcc{}
	for _, l := range lines {
		rate, err := units(l.ExchangeRate)
		if err != nil {
			return nil, err
		}
		values, skip := [3]int64{}, false
		for i, text := range []string{l.Net, l.Tax, l.NetTax} {
			value, err := units(text)
			if err != nil {
				return nil, err
			}
			converted, currency, err := conv.convert(value, l.Currency, rate)
			if err != nil {
				return nil, err
			}
			if currency != conv.local {
				// It can not be converted (colones of a US company): left out, with a note.
				report.note("NOT_CONVERTED")
				skip = true
				break
			}
			values[i] = converted
		}
		if skip {
			continue
		}
		k := key{l.TaxCode, l.RateCode, l.Rate}
		a := rows[k]
		if a == nil {
			a = &vatAcc{}
			rows[k] = a
		}
		for _, x := range []*vatAcc{a, total} {
			x.lines += l.Lines
			net, tax, exonerated := values[0], values[2], values[1]-values[2]
			if l.Sign < 0 {
				x.creditBase += net
				x.creditTax += tax
				x.exonerated -= exonerated
				net = -net
			} else {
				x.salesBase += net
				x.salesTax += tax
				x.exonerated += exonerated
			}
			if l.IsService {
				x.services += net
			} else {
				x.goods += net
			}
		}
	}
	keys := make([]key, 0, len(rows))
	for k := range rows {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		a, b := keys[i], keys[j]
		if a.taxCode != b.taxCode {
			return a.taxCode < b.taxCode
		}
		ra, _ := units(a.rate)
		rb, _ := units(b.rate)
		if ra != rb {
			return ra > rb
		}
		return a.rateCode < b.rateCode
	})
	for _, k := range keys {
		report.Rows = append(report.Rows, rows[k].row(k.taxCode, k.rateCode, k.rate))
	}
	report.Total = total.row("", "", "")
	return report, nil
}
