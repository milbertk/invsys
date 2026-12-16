package blinvoiceissued

import (
	"fmt"
	"sort"
	"time"

	"github.com/milbertk/invsys/dataBasesLedger/invoiceissued"
)

// Amounts of a document, always calculated by the server (invsys #21; the
// screen only shows a preview). Hacienda v4.4, per line:
//
//	MontoTotal      = Cantidad x PrecioUnitario
//	SubTotal        = MontoTotal - Descuento
//	BaseImponible   = SubTotal
//	Impuesto/Monto  = BaseImponible x Tarifa / 100
//	MontoExoneracion = BaseImponible x TarifaExonerada / 100 (invsys #41,
//	                  only lines with an exoneration; TarifaExonerada is at
//	                  most the rate of the line)
//	ImpuestoNeto    = Impuesto/Monto - MontoExoneracion
//	MontoTotalLinea = SubTotal + ImpuestoNeto
//
// Summary (ResumenFactura): each line goes to services or goods, and to
// taxed (rate > 0) or exempt (rate 0); an exonerated line puts the part
// MontoTotal x TarifaExonerada / Tarifa in exonerated and the rest in taxed
// (#41); TotalVenta = taxed + exempt + exonerated,
// TotalVentaNeta = TotalVenta - discounts, TotalComprobante = net + tax +
// other charges. A charge with a percentage is a percentage of TotalVentaNeta
// (e.g. the 10 % service charge). Everything rounded HALF UP to 5 decimals.

// discountCode: CodigoDescuento of the line discounts (07 Descuento comercial).
const discountCode = "07"

// lineData is a line ready to calculate (product data already applied).
type lineData struct {
	ProductID      *int64
	Code           string
	Cabys          string
	Tariff         string // PartidaArancelaria (export invoice, 12 digits)
	Description    string
	Unit           string
	CommercialUnit string
	IsService      bool
	Quantity       int64 // 0.001
	UnitPrice      int64 // 0.00001
	Discount       int64 // 0.00001
	RateCode       string
	SourceLine     *int // line of the referenced document it credits (credit notes, invsys #23)
	// Exo: the exoneration of the line (invsys #41): the customer's document
	// chosen on the invoice, or the one of the credited line.
	Exo *exonerationData
}

// exonerationData is the Exoneracion of a line (Hacienda v4.4).
type exonerationData struct {
	DocumentType      string
	DocumentTypeOther string
	Number            string
	Article           *int
	Clause            *int
	Institution       string
	InstitutionOther  string
	IssuedAt          time.Time
	Rate              int64 // TarifaExonerada, 0.01 %
}

// calcLine is a calculated line.
type calcLine struct {
	lineData
	Number   int
	Amount   int64
	Subtotal int64
	TaxBase  int64
	Rate     int64 // 0.01 %
	Tax      int64
	ExoRate  int64 // TarifaExonerada of the line (0 = no exoneration), 0.01 %
	ExoTax   int64 // MontoExoneracion
	NetTax   int64
	Total    int64
}

// chargeData is an other charge (Percent nil = fixed amount).
type chargeData struct {
	ChargeID     *int64
	Type         string
	TypeName     string // TipoDocumentoOTROS (99)
	ThirdIDType  string
	ThirdID      string
	ThirdName    string
	Description  string
	Percent      *int64 // 0.00001 %
	Amount       int64
	ChargeNumber int
	SourceCharge *int // other charge of the referenced document it credits (credit notes, invsys #23)
}

// taxTotal is one line of TotalDesgloseImpuesto.
type taxTotal struct {
	Code     string
	RateCode string
	Amount   int64
}

// summary is the ResumenFactura of the document.
type summary struct {
	ServTaxed, ServExempt, ServExonerated, ServNonSubject     int64
	GoodsTaxed, GoodsExempt, GoodsExonerated, GoodsNonSubject int64
	Taxed, Exempt, Exonerated, NonSubject                     int64
	Sale, Discount, Net                                       int64
	Taxes                                                     []taxTotal
	Tax, OtherCharges, Total                                  int64
}

// calculate returns the calculated lines, the charges with their amounts and
// the summary (pure, tested).
func calculate(lines []lineData, charges []chargeData) ([]calcLine, []chargeData, summary, error) {
	result := make([]calcLine, 0, len(lines))
	var s summary
	taxes := map[string]*taxTotal{}
	for i, line := range lines {
		rate, ok := ivaRates[line.RateCode]
		if !ok {
			return nil, nil, s, invalid("line %d: unknown VAT code %q", i+1, line.RateCode)
		}
		c := calcLine{lineData: line, Number: i + 1, Rate: rate}
		c.Amount = mulDiv(line.Quantity, line.UnitPrice, quantityScale)
		if line.Discount < 0 || line.Discount > c.Amount {
			return nil, nil, s, invalid("line %d: the discount must be between 0 and the line amount", i+1)
		}
		c.Subtotal = c.Amount - line.Discount
		c.TaxBase = c.Subtotal
		c.Tax = mulDiv(c.TaxBase, rate, 100*rateScale)
		c.NetTax = c.Tax
		var exonerated int64 // part of MontoTotal that goes to the exonerated totals (#41)
		if line.Exo != nil && rate > 0 {
			c.ExoRate = line.Exo.Rate
			if c.ExoRate > rate {
				c.ExoRate = rate
			}
			c.ExoTax = mulDiv(c.TaxBase, c.ExoRate, 100*rateScale)
			if c.ExoTax > c.Tax {
				c.ExoTax = c.Tax
			}
			c.NetTax = c.Tax - c.ExoTax
			exonerated = mulDiv(c.Amount, c.ExoRate, rate)
		}
		c.Total = c.Subtotal + c.NetTax
		if c.Amount > maxMoney || c.Total > maxMoney {
			return nil, nil, s, invalid("line %d: the amount is too big", i+1)
		}

		switch {
		case line.IsService && rate > 0:
			s.ServTaxed += c.Amount - exonerated
			s.ServExonerated += exonerated
		case line.IsService:
			s.ServExempt += c.Amount
		case rate > 0:
			s.GoodsTaxed += c.Amount - exonerated
			s.GoodsExonerated += exonerated
		default:
			s.GoodsExempt += c.Amount
		}
		s.Discount += line.Discount
		s.Tax += c.NetTax
		key := "01|" + line.RateCode
		if taxes[key] == nil {
			taxes[key] = &taxTotal{Code: "01", RateCode: line.RateCode}
		}
		taxes[key].Amount += c.NetTax
		result = append(result, c)
	}
	s.Taxed = s.ServTaxed + s.GoodsTaxed
	s.Exempt = s.ServExempt + s.GoodsExempt
	s.Exonerated = s.ServExonerated + s.GoodsExonerated
	s.NonSubject = s.ServNonSubject + s.GoodsNonSubject
	s.Sale = s.Taxed + s.Exempt + s.Exonerated + s.NonSubject
	s.Net = s.Sale - s.Discount

	keys := make([]string, 0, len(taxes))
	for key := range taxes {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		s.Taxes = append(s.Taxes, *taxes[key])
	}

	calculated := make([]chargeData, 0, len(charges))
	for i, charge := range charges {
		if charge.Percent != nil {
			charge.Amount = mulDiv(s.Net, *charge.Percent, 100*percentScale)
		}
		if charge.Amount < 0 || charge.Amount > maxMoney {
			return nil, nil, s, invalid("other charge %d: the amount must be 0 or more", i+1)
		}
		charge.ChargeNumber = i + 1
		s.OtherCharges += charge.Amount
		calculated = append(calculated, charge)
	}
	s.Total = s.Net + s.Tax + s.OtherCharges
	if s.Total > maxMoney {
		return nil, nil, s, invalid("the total is too big")
	}
	return result, calculated, s, nil
}

// SummaryView is the summary saved with the document (column summary) and
// shown on the screen. Exact decimals.
type SummaryView struct {
	ServTaxed       invoiceissued.Decimal `json:"totalServTaxed"`
	ServExempt      invoiceissued.Decimal `json:"totalServExempt"`
	ServExonerated  invoiceissued.Decimal `json:"totalServExonerated"`
	ServNonSubject  invoiceissued.Decimal `json:"totalServNonSubject"`
	GoodsTaxed      invoiceissued.Decimal `json:"totalGoodsTaxed"`
	GoodsExempt     invoiceissued.Decimal `json:"totalGoodsExempt"`
	GoodsExonerated invoiceissued.Decimal `json:"totalGoodsExonerated"`
	GoodsNonSubject invoiceissued.Decimal `json:"totalGoodsNonSubject"`
	Taxed           invoiceissued.Decimal `json:"totalTaxed"`
	Exempt          invoiceissued.Decimal `json:"totalExempt"`
	Exonerated      invoiceissued.Decimal `json:"totalExonerated"`
	NonSubject      invoiceissued.Decimal `json:"totalNonSubject"`
	Sale            invoiceissued.Decimal `json:"totalSale"`
	Discount        invoiceissued.Decimal `json:"totalDiscount"`
	Net             invoiceissued.Decimal `json:"totalNet"`
	Taxes           []TaxTotalView        `json:"taxBreakdown"`
	Tax             invoiceissued.Decimal `json:"totalTax"`
	OtherCharges    invoiceissued.Decimal `json:"totalOtherCharges"`
	Total           invoiceissued.Decimal `json:"total"`
}

// TaxTotalView is one line of the tax breakdown.
type TaxTotalView struct {
	Code     string                `json:"code"`
	RateCode string                `json:"rateCode"`
	Amount   invoiceissued.Decimal `json:"amount"`
}

func (s summary) view() SummaryView {
	d := func(v int64) invoiceissued.Decimal { return invoiceissued.Decimal(money(v)) }
	v := SummaryView{
		ServTaxed: d(s.ServTaxed), ServExempt: d(s.ServExempt), ServExonerated: d(s.ServExonerated), ServNonSubject: d(s.ServNonSubject),
		GoodsTaxed: d(s.GoodsTaxed), GoodsExempt: d(s.GoodsExempt), GoodsExonerated: d(s.GoodsExonerated), GoodsNonSubject: d(s.GoodsNonSubject),
		Taxed: d(s.Taxed), Exempt: d(s.Exempt), Exonerated: d(s.Exonerated), NonSubject: d(s.NonSubject),
		Sale: d(s.Sale), Discount: d(s.Discount), Net: d(s.Net), Tax: d(s.Tax), OtherCharges: d(s.OtherCharges), Total: d(s.Total),
		Taxes: []TaxTotalView{},
	}
	for _, t := range s.Taxes {
		v.Taxes = append(v.Taxes, TaxTotalView{Code: t.Code, RateCode: t.RateCode, Amount: d(t.Amount)})
	}
	return v
}

// dbLines converts the calculated lines to rows.
func dbLines(lines []calcLine) []invoiceissued.IssuedLineS {
	rows := make([]invoiceissued.IssuedLineS, 0, len(lines))
	for _, l := range lines {
		row := invoiceissued.IssuedLineS{
			LineNumber:     l.Number,
			ProductID:      l.ProductID,
			Code:           optional(l.Code),
			CabysCode:      optional(l.Cabys),
			Description:    l.Description,
			Quantity:       invoiceissued.Decimal(quantityText(l.Quantity)),
			UnitOfMeasure:  l.Unit,
			CommercialUnit: optional(l.CommercialUnit),
			IsService:      l.IsService,
			UnitPrice:      invoiceissued.Decimal(money(l.UnitPrice)),
			Amount:         invoiceissued.Decimal(money(l.Amount)),
			Discount:       invoiceissued.Decimal(money(l.Discount)),
			Subtotal:       invoiceissued.Decimal(money(l.Subtotal)),
			TaxBase:        invoiceissued.Decimal(money(l.TaxBase)),
			TaxCode:        "01",
			IvaRateCode:    l.RateCode,
			TaxRate:        invoiceissued.Decimal(text(l.Rate, rateDecimals)),
			TaxAmount:      invoiceissued.Decimal(money(l.Tax)),
			NetTax:         invoiceissued.Decimal(money(l.NetTax)),
			LineTotal:      invoiceissued.Decimal(money(l.Total)),
			SourceLine:     l.SourceLine,
			TariffCode:     optional(l.Tariff),
		}
		if l.Discount > 0 {
			row.DiscountCode = optional(discountCode)
		}
		if l.Exo != nil && l.ExoRate > 0 { // #41
			row.Exoneration = &invoiceissued.LineExonerationS{
				DocumentType: l.Exo.DocumentType, DocumentTypeOther: optional(l.Exo.DocumentTypeOther),
				DocumentNumber: l.Exo.Number, Article: l.Exo.Article, Clause: l.Exo.Clause,
				Institution: l.Exo.Institution, InstitutionOther: optional(l.Exo.InstitutionOther),
				IssuedAt: l.Exo.IssuedAt, Rate: invoiceissued.Decimal(text(l.ExoRate, rateDecimals)),
				Amount: invoiceissued.Decimal(money(l.ExoTax)),
			}
		}
		rows = append(rows, row)
	}
	return rows
}

// dbCharges converts the calculated charges to rows.
func dbCharges(charges []chargeData) []invoiceissued.IssuedChargeS {
	rows := make([]invoiceissued.IssuedChargeS, 0, len(charges))
	for _, c := range charges {
		row := invoiceissued.IssuedChargeS{
			ChargeNumber:     c.ChargeNumber,
			ChargeID:         c.ChargeID,
			ChargeType:       c.Type,
			OtherTypeName:    optional(c.TypeName),
			ThirdPartyIDType: optional(c.ThirdIDType),
			ThirdPartyID:     optional(c.ThirdID),
			ThirdPartyName:   optional(c.ThirdName),
			Description:      c.Description,
			Amount:           invoiceissued.Decimal(money(c.Amount)),
			SourceCharge:     c.SourceCharge,
		}
		if c.Percent != nil {
			p := invoiceissued.Decimal(text(*c.Percent, percentDecimals))
			row.Percentage = &p
		}
		rows = append(rows, row)
	}
	return rows
}

func optional(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}

// String helpers for errors.
func lineLabel(i int) string { return fmt.Sprintf("line %d", i+1) }
