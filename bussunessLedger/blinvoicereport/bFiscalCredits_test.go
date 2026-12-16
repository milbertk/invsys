package blinvoicereport

import (
	"testing"

	"github.com/milbertk/invsys/dataBasesLedger/invoicereport"
)

func TestBuildFiscalCredits(t *testing.T) {
	row := func(status string, sent bool, currency, rate, condition, amount, tax, credit, expense string) invoicereport.FiscalCreditRowS {
		return invoicereport.FiscalCreditRowS{Currency: currency, ExchangeRate: rate, MessageType: "05", Condition: condition,
			AcceptedAmount: amount, AcceptedTax: tax, CreditTax: credit, Expense: expense, AnswerSent: sent, AnswerStatus: status}
	}
	rows := []invoicereport.FiscalCreditRowS{
		row("ACCEPTED", true, "CRC", "0", "01", "1000", "130", "130", "1000"),
		row("ACCEPTED", true, "USD", "500", "02", "10", "1.3", "0.65", "10.65"), // x 500
		row("SENT", true, "CRC", "0", "01", "100", "13", "13", "100"),
		row("NOT_SENT", false, "CRC", "0", "01", "100", "13", "13", "100"), // saved only
		row("REJECTED", true, "CRC", "0", "01", "100", "13", "13", "100"),
	}
	report, totals, err := buildFiscalCredits(Header{}, rows, converter{view: ViewByCurrency, local: "CRC"})
	if err != nil {
		t.Fatal(err)
	}
	if report.Count != 5 || report.Credit != "455.00000" || report.PendingCredit != "13.00000" || report.Expense != "6325.00000" || report.NotCounted != 2 {
		t.Errorf("totals: %+v", report)
	}
	if totals.credit != 45500000 || totals.pending != 1300000 {
		t.Errorf("units: %+v", totals)
	}
	if report.Rows[3].AnswerStatus != "SAVED" || report.Rows[3].Counted != CreditNot || report.Rows[2].Counted != CreditPending {
		t.Errorf("statuses: %+v %+v", report.Rows[3], report.Rows[2])
	}
	if len(report.ByCondition) != 2 || report.ByCondition[1].Condition != "02" || report.ByCondition[1].CreditTax != "325.00000" {
		t.Errorf("by condition: %+v", report.ByCondition)
	}
	if len(report.Notes) != 1 || report.Notes[0] != "CREDITS_NOT_COUNTED" {
		t.Errorf("notes: %v", report.Notes)
	}
	vat := &VatReport{Total: VatRow{NetTax: "1000.00000"}}
	vat.withPurchases(totals, 2)
	if vat.Purchases.Payable != "545.00000" || vat.Purchases.Credit != "455.00000" || vat.Purchases.Documents != 2 {
		t.Errorf("vat purchases: %+v", vat.Purchases)
	}
	vat = &VatReport{Total: VatRow{NetTax: "100.00000"}}
	vat.withPurchases(totals, 2)
	if vat.Purchases.Payable != "-355.00000" {
		t.Errorf("credit balance: %+v", vat.Purchases)
	}
}
