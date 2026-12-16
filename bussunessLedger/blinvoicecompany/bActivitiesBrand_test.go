package blinvoicecompany

import (
	"strings"
	"testing"

	"github.com/milbertk/invsys/dataBasesLedger/invoicebrand"
	"github.com/milbertk/invsys/dataBasesLedger/invoicecompany"
)

// invsys #46: an activity used by an active brand can not be removed.
func TestActivitiesInUse(t *testing.T) {
	list := []invoicecompany.EconomicActivityS{{ActivityCode: "6209.0"}, {ActivityCode: "4791.0"}}
	if err := activitiesInUse(list, []invoicebrand.BrandActivityS{{Name: "Quantum", ActivityCode: "4791.0"}}); err != nil {
		t.Fatalf("kept: %v", err)
	}
	err := activitiesInUse(list[:1], []invoicebrand.BrandActivityS{{Name: "Quantum", ActivityCode: "4791.0"}})
	if err == nil || !strings.Contains(err.Error(), `brand "Quantum"`) || !strings.HasPrefix(err.Error(), "invalid") {
		t.Fatalf("removed: %v", err)
	}
	if err := activitiesInUse(list[:1], nil); err != nil {
		t.Fatalf("no brands: %v", err)
	}
}
