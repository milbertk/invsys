package blinvoiceproduct

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"math"
)

// Hacienda v4.4 catalogs used by the products (invsys #10).

// HaciendaUnit is one unit of measure of UnidadMedidaType.
type HaciendaUnit struct {
	Code        string `json:"code"`
	Description string `json:"description"`
}

//go:embed hacienda_units.json
var haciendaUnitsJSON []byte

var (
	haciendaUnits     []HaciendaUnit
	haciendaUnitCodes = map[string]bool{}
)

func init() {
	var file struct {
		Units []HaciendaUnit `json:"units"`
	}
	if err := json.Unmarshal(haciendaUnitsJSON, &file); err != nil || len(file.Units) == 0 {
		panic(fmt.Sprintf("blinvoiceproduct: hacienda_units.json is invalid: %v", err))
	}
	haciendaUnits = file.Units
	for _, unit := range haciendaUnits {
		haciendaUnitCodes[unit.Code] = true
	}
}

// UnitOtros: with this unit Hacienda needs the description of the unit
// (UnidadMedidaComercial).
const UnitOtros = "Otros"

// IsHaciendaUnit: the code is in Hacienda's list (case sensitive, "Kg" not "kg").
func IsHaciendaUnit(code string) bool {
	return haciendaUnitCodes[code]
}

// HaciendaUnits returns a copy of the list (same order as the XSD).
func HaciendaUnits() []HaciendaUnit {
	return append([]HaciendaUnit(nil), haciendaUnits...)
}

// TaxCodeIVA is the Impuesto/Codigo of the VAT (only VAT for now).
const TaxCodeIVA = "01"

// IvaRates: CodigoTarifaIVA of Hacienda v4.4 -> % (FacturaElectronica_V4.4.xsd).
var IvaRates = map[string]float64{
	"01": 0,   // Tarifa 0% (Artículo 32, num 1, RLIVA)
	"02": 1,   // Tarifa reducida 1%
	"03": 2,   // Tarifa reducida 2%
	"04": 4,   // Tarifa reducida 4%
	"05": 0,   // Transitorio 0%
	"06": 4,   // Transitorio 4%
	"07": 8,   // Tarifa transitoria 8%
	"08": 13,  // Tarifa general 13%
	"09": 0.5, // Tarifa reducida 0.5%
	"10": 0,   // Tarifa Exenta
	"11": 0,   // Tarifa 0% sin derecho a crédito
}

// IvaCodeForRate returns the usual VAT code of a % when it is not ambiguous
// (13 -> 08, 4 -> 04, 2 -> 03, 1 -> 02, 0.5 -> 09). "" for 0% and 8% (several
// codes or transitional ones: the user chooses) (pure, tested).
func IvaCodeForRate(rate float64) string {
	switch {
	case almostEqual(rate, 13):
		return "08"
	case almostEqual(rate, 4):
		return "04"
	case almostEqual(rate, 2):
		return "03"
	case almostEqual(rate, 1):
		return "02"
	case almostEqual(rate, 0.5):
		return "09"
	}
	return ""
}

func almostEqual(a, b float64) bool {
	return math.Abs(a-b) < 0.000001
}
