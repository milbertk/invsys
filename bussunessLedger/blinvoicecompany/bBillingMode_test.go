package blinvoicecompany

import "testing"

// invsys #11 (2026-11-27): billing mode shared by the catalogs.

func TestModeOf(t *testing.T) {
	if ModeOf("CR", true) != BillingModeHacienda || ModeOf(" cr ", true) != BillingModeHacienda {
		t.Fatal("CR + Hacienda must be HACIENDA")
	}
	if ModeOf("CR", false) != BillingModeNoElectronic || ModeOf("US", true) != BillingModeNoElectronic || ModeOf("", false) != BillingModeNoElectronic {
		t.Fatal("everything else is NO_ELECTRONIC")
	}
}
