package blcrlocation

import (
	"strings"
	"testing"
)

func TestTableSize(t *testing.T) {
	list, err := Provinces()
	if err != nil {
		t.Fatal(err)
	}
	cantons, districts := 0, 0
	for _, p := range list {
		cantons += len(p.Cantons)
		for _, c := range p.Cantons {
			districts += len(c.Districts)
		}
	}
	if len(list) != 7 || cantons != 84 || districts != 492 {
		t.Fatalf("unexpected size: %d provinces, %d cantons, %d districts", len(list), cantons, districts)
	}
}

func TestValidateKnownPlaces(t *testing.T) {
	ok := [][3]string{
		{"1", "03", "01"}, // San José, Desamparados, Desamparados
		{"1", "01", "03"}, // San José, San José, Hospital
		{"2", "16", "01"}, // Alajuela, Río Cuarto (new canton)
		{"6", "12", "01"}, // Puntarenas, Monteverde (new canton)
		{"6", "13", "01"}, // Puntarenas, Puerto Jiménez (new canton)
		{"7", "06", "05"}, // Limón, Guácimo, Duacarí
	}
	for _, c := range ok {
		if err := Validate(c[0], c[1], c[2]); err != nil {
			t.Errorf("%v must be valid: %v", c, err)
		}
	}
}

func TestValidateErrors(t *testing.T) {
	cases := map[[3]string]string{
		{"8", "01", "01"}: "provinceCode",
		{"1", "21", "01"}: "cantonCode",   // San José has 20 cantons
		{"7", "07", "01"}: "cantonCode",   // Limón has 6
		{"1", "03", "14"}: "districtCode", // Desamparados has 13 districts
		{"6", "12", "02"}: "districtCode", // Monteverde has 1
	}
	for in, want := range cases {
		err := Validate(in[0], in[1], in[2])
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v: expected an error about %s, got %v", in, want, err)
		}
	}
}
