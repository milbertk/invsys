package blinvoicereport

import (
	"strings"
	"testing"
	"time"

	"github.com/milbertk/invsys/dataBasesLedger/invoicereport"
)

// invsys #53 (2026-12-14): received invoices and the balance sales - purchases.

func TestCheckInputReceivedAndBalance(t *testing.T) {
	fixNow(t, time.Date(2026, 12, 14, 18, 0, 0, 0, time.UTC))
	o, err := checkInput(ReportReceived, ReportInput{})
	if err != nil || o.Received != FilterAll || o.View != ViewLocal {
		t.Fatalf("received defaults: %+v %v", o, err)
	}
	o, err = checkInput(ReportBalance, ReportInput{})
	if err != nil || o.Received != FilterAcceptedAny || o.Sales != FilterAccepted || o.Purchases != FilterAccepted {
		t.Fatalf("balance defaults: %+v %v", o, err)
	}
	o, err = checkInput(ReportBalance, ReportInput{Received: "pending", Sales: "all", Purchases: "Rejected"})
	if err != nil || o.Received != FilterPending || o.Sales != FilterAll || o.Purchases != FilterRejected {
		t.Fatalf("balance filters: %+v %v", o, err)
	}
	for _, in := range []ReportInput{{Received: "LOST"}, {Sales: "PARTIAL"}, {Purchases: "X"}} {
		if _, err := checkInput(ReportBalance, in); err == nil {
			t.Fatalf("%+v must fail", in)
		}
	}
	if issuedStatuses[FilterAccepted][1] != "NA" || len(receivedStatuses[FilterAcceptedAny]) != 2 || receivedStatuses[FilterAll] != nil {
		t.Fatal("status maps")
	}
}

func received(id int64, docType, status, msg, currency, rate, tax, total, accAmount, accTax, accTotal string) invoicereport.ReceivedRowS {
	day := time.Date(2026, 11, 10, 15, 0, 0, 0, time.UTC)
	return invoicereport.ReceivedRowS{ReceivedID: id, IssueDate: &day, DocumentType: docType, Status: status, MessageType: msg,
		IssuerName: "Proveedor", Currency: currency, ExchangeRate: rate, TotalTax: tax, Total: total,
		AcceptedAmount: accAmount, AcceptedTax: accTax, AcceptedTotal: accTotal, AnswerSent: msg != "", AnswerStatus: "ACCEPTED"}
}

func sampleReceived() []invoicereport.ReceivedRowS {
	return []invoicereport.ReceivedRowS{
		received(1, "01", "ACCEPTED", "05", "CRC", "1", "130", "1130", "1000", "130", "1130"),
		received(2, "01", "PARTIAL", "06", "CRC", "1", "130", "1130", "500", "65", "565"),
		received(3, "01", "PENDING", "", "USD", "500", "13", "113", "", "", ""),
		received(4, "03", "ACCEPTED", "05", "CRC", "1", "13", "113", "100", "13", "113"),
		received(5, "01", "REJECTED", "07", "CRC", "1", "26", "226", "", "", ""),
	}
}

func TestBuildReceived(t *testing.T) {
	report, sums, err := buildReceived(Header{Notes: []string{}}, FilterAll, sampleReceived(), converter{view: ViewByCurrency, local: "CRC"})
	if err != nil {
		t.Fatal(err)
	}
	if report.Count != 5 || report.Currency != "CRC" {
		t.Fatalf("report: %+v", report)
	}
	// partial: the accepted amount; pending USD: converted (113 x 500); credit note: subtracts.
	if report.Rows[1].Total != "565.00000" || report.Rows[1].DocumentTotal != "1130.00000" {
		t.Fatalf("partial row: %+v", report.Rows[1])
	}
	if report.Rows[2].Total != "56500.00000" || report.Rows[2].Net != "50000.00000" || report.Rows[2].AnswerStatus != "" {
		t.Fatalf("pending USD row: %+v", report.Rows[2])
	}
	if report.Rows[3].Sign != -1 || report.Rows[4].AnswerStatus != "ACCEPTED" {
		t.Fatalf("rows: %+v", report.Rows)
	}
	// 1130 + 565 + 56500 - 113 + 226
	if report.Total != "58308.00000" || sums.total != 5830800000 {
		t.Fatalf("total %s %d", report.Total, sums.total)
	}
	statuses := []string{}
	for _, s := range report.ByStatus {
		statuses = append(statuses, s.Status+"="+s.Total)
	}
	if strings.Join(statuses, ",") != "ACCEPTED=1017.00000,PARTIAL=565.00000,PENDING=56500.00000,REJECTED=226.00000" {
		t.Fatalf("by status: %v", statuses)
	}
}

func TestBuildBalance(t *testing.T) {
	at := time.Date(2026, 11, 5, 15, 0, 0, 0, time.UTC)
	sales := []invoicereport.DocumentRowS{
		doc(1, "01", "SALE", "NORMAL", "CRC", "1", "10000", "1300", "11300", "ACCEPTED", 1, at),
		doc(2, "03", "SALE", "NORMAL", "CRC", "1", "1000", "130", "1130", "ACCEPTED", -1, at),
		doc(3, "01", "SALE", "NORMAL", "USD", "500", "10", "1.3", "11.3", "ACCEPTED", 1, at),
	}
	purchases := []invoicereport.DocumentRowS{
		doc(4, "08", "PURCHASE", "NORMAL", "CRC", "1", "2000", "260", "2260", "ACCEPTED", -1, at),
	}
	accepted := sampleReceived()[:2] // 1130 + 565
	o := options{Sales: FilterAccepted, Purchases: FilterAccepted, Received: FilterAcceptedAny}
	report, err := buildBalance(Header{Notes: []string{}}, o, sales, purchases, accepted, converter{view: ViewByCurrency, local: "CRC"})
	if err != nil {
		t.Fatal(err)
	}
	// Sales: 11300 - 1130 + 5650 = 15820; received 1695; purchase invoices 2260 (turned to +).
	if report.Sales.Total != "15820.00000" || report.Sales.Count != 3 || report.Sales.Rows[1].Sign != -1 {
		t.Fatalf("sales: %+v", report.Sales)
	}
	if report.Received.Total != "1695.00000" || report.Received.Count != 2 || report.Received.Filter != FilterAcceptedAny {
		t.Fatalf("received: %+v", report.Received)
	}
	if report.Purchases.Total != "2260.00000" || report.Purchases.Rows[0].Sign != 1 {
		t.Fatalf("purchases: %+v", report.Purchases)
	}
	if report.Spending.Total != "3955.00000" || report.Balance.Total != "11865.00000" || report.Count != 6 {
		t.Fatalf("spending %+v balance %+v count %d", report.Spending, report.Balance, report.Count)
	}
	// Net and VAT: sales net 10000 - 1000 + 5000 = 14000; spending net 1000 + 500 + 2000 = 3500.
	if report.Balance.Net != "10500.00000" || report.Balance.Tax != "1365.00000" {
		t.Fatalf("balance net/tax: %+v", report.Balance)
	}
}
