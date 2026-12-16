package blinvoicecompany

import (
	"strings"
	"testing"
)

// invsys #6: the address must exist in Hacienda's location table.
func TestValidateHaciendaInputLocation(t *testing.T) {
	in := validHacienda()
	in.ProvinceCode, in.CantonCode, in.DistrictCode = "1", "3", "1" // San José, Desamparados, Desamparados
	if err := ValidateHaciendaInput(&in); err != nil {
		t.Fatalf("Desamparados must be valid: %v", err)
	}
	if in.CantonCode != "03" || in.DistrictCode != "01" {
		t.Fatalf("codes not padded: %s %s", in.CantonCode, in.DistrictCode)
	}

	in = validHacienda()
	in.ProvinceCode, in.CantonCode, in.DistrictCode = "7", "07", "01" // Limón has 6 cantons
	if err := ValidateHaciendaInput(&in); err == nil || !strings.Contains(err.Error(), "cantonCode") {
		t.Fatalf("Limón canton 07 must fail on cantonCode, got %v", err)
	}

	in = validHacienda()
	in.ProvinceCode, in.CantonCode, in.DistrictCode = "1", "03", "14" // Desamparados has 13 districts
	if err := ValidateHaciendaInput(&in); err == nil || !strings.Contains(err.Error(), "Desamparados") {
		t.Fatalf("district 14 must fail and name the canton, got %v", err)
	}
}
