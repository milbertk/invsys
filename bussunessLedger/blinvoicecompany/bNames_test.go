package blinvoicecompany

import (
	"strings"
	"testing"

	"github.com/milbertk/invsys/dataBasesLedger/invoicecompany"
)

// invsys #7: legal / commercial name from the AlephK company.
func TestNamesFromAlephK(t *testing.T) {
	str := func(v string) *string { return &v }

	legal, commercial := NamesFromAlephK(&invoicecompany.InvCompanyS{CompanyName: "Soda La Esquina", LegalName: str(" Quantum  Systems S.A. ")}, nil)
	if legal != "Quantum Systems S.A." || commercial == nil || *commercial != "Soda La Esquina" {
		t.Fatalf("legal + commercial: %q %v", legal, commercial)
	}

	legal, commercial = NamesFromAlephK(&invoicecompany.InvCompanyS{CompanyName: "Kire"}, nil)
	if legal != "Kire" || commercial != nil {
		t.Fatalf("no legal name: %q %v", legal, commercial)
	}

	legal, commercial = NamesFromAlephK(&invoicecompany.InvCompanyS{CompanyName: "kire", LegalName: str("KIRE")}, nil)
	if legal != "KIRE" || commercial != nil {
		t.Fatalf("same name: %q %v", legal, commercial)
	}

	legal, commercial = NamesFromAlephK(&invoicecompany.InvCompanyS{CompanyName: "A", LegalName: str("B S.A.")}, str(" Mi marca "))
	if legal != "B S.A." || *commercial != "Mi marca" {
		t.Fatalf("commercial sent wins: %q %v", legal, *commercial)
	}

	long := strings.Repeat("á", 120)
	legal, commercial = NamesFromAlephK(&invoicecompany.InvCompanyS{CompanyName: long, LegalName: str("X")}, nil)
	if runeCount(legal) != 1 || runeCount(*commercial) != 80 {
		t.Fatalf("limits: %d %d", runeCount(legal), runeCount(*commercial))
	}
	legal, _ = NamesFromAlephK(&invoicecompany.InvCompanyS{CompanyName: long}, nil)
	if runeCount(legal) != 100 {
		t.Fatalf("legal limit: %d", runeCount(legal))
	}
}
