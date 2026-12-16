package blinvoicecustomer

import (
	"fmt"
	"regexp"
	"strings"
)

// Hacienda v4.4 identification types (IdentificacionType/Tipo).
const (
	IDFisica          = "01" // cédula física: 9 digits
	IDJuridica        = "02" // cédula jurídica: 10 digits, or 10 digits and capital letters (#29)
	IDDimex           = "03" // DIMEX: 11 or 12 digits
	IDNite            = "04" // NITE: 10 digits
	IDForeign         = "05" // Extranjero No Domiciliado: up to 20 letters / digits
	IDNotTaxpayer     = "06" // No Contribuyente: up to 20 letters / digits
	maxIdentification = 20
)

// IdentificationTypes: every type with its name (for messages).
var IdentificationTypes = map[string]string{
	IDFisica:      "física",
	IDJuridica:    "jurídica",
	IDDimex:       "DIMEX",
	IDNite:        "NITE",
	IDForeign:     "extranjero no domiciliado",
	IDNotTaxpayer: "no contribuyente",
}

// digitLengths: the digits allowed for the Costa Rica registry types.
var digitLengths = map[string][]int{
	IDFisica:   {9},
	IDJuridica: {10},
	IDDimex:    {11, 12},
	IDNite:     {10},
}

var (
	digitsPattern  = regexp.MustCompile(`^[0-9]+$`)
	foreignPattern = regexp.MustCompile(`^[A-Z0-9-]{1,20}$`)
	// juridicaAlphanumeric: Hacienda's v4.4 update of 2026-04-22 lets new
	// legal persons have letters in the cédula jurídica (e.g. 3-101-A00001):
	// class and type stay digits, the last 6 can be digits or capital letters
	// (invsys #29).
	juridicaAlphanumeric = regexp.MustCompile(`^[0-9]{4}[0-9A-Z]{6}$`)
)

// padType: "1" -> "01".
func padType(value string) string {
	value = strings.TrimSpace(value)
	if len(value) == 1 && value[0] >= '0' && value[0] <= '9' {
		return "0" + value
	}
	return value
}

// IsRegistryType: types 01 to 04 are in Hacienda's registry (the fe/ae search
// works only with them).
func IsRegistryType(idType string) bool {
	_, ok := digitLengths[idType]
	return ok
}

// NormalizeIdentification checks an ID type and number with Hacienda's rules
// and returns them clean ("1", "1-1234-0567" -> "01", "112340567") (pure,
// tested). field names the value in the messages ("identification",
// "thirdPartyIdentification").
func NormalizeIdentification(idType, number, field string) (string, string, error) {
	idType = padType(idType)
	if _, ok := IdentificationTypes[idType]; !ok {
		return "", "", fmt.Errorf("invalid %sType: use 01 (física), 02 (jurídica), 03 (DIMEX), 04 (NITE), 05 (extranjero no domiciliado) or 06 (no contribuyente)", field)
	}
	clean := strings.NewReplacer("-", "", " ", "", ".", "").Replace(strings.TrimSpace(number))
	if clean == "" {
		return "", "", fmt.Errorf("%sNumber is required", field)
	}

	lengths, registry := digitLengths[idType]
	if !registry {
		// 05 / 06: passports and foreign IDs can have letters (dashes are kept).
		clean = strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(number), " ", ""))
		if !foreignPattern.MatchString(clean) {
			return "", "", fmt.Errorf("invalid %sNumber: up to %d letters or digits", field, maxIdentification)
		}
		return idType, clean, nil
	}

	if idType == IDJuridica {
		upper := strings.ToUpper(clean)
		if juridicaAlphanumeric.MatchString(upper) {
			return idType, upper, nil
		}
		return "", "", fmt.Errorf("invalid %sNumber: a cédula jurídica has 10 digits, or 10 digits and capital letters for new companies (e.g. 3101A00001), without dashes", field)
	}
	if !digitsPattern.MatchString(clean) {
		return "", "", fmt.Errorf("invalid %sNumber: digits only, without dashes", field)
	}
	if idType == IDFisica && len(clean) == 10 && clean[0] == '0' {
		return "", "", fmt.Errorf("invalid %sNumber: a cédula física has 9 digits, write it without the 0 at the start", field)
	}
	for _, n := range lengths {
		if len(clean) == n {
			return idType, clean, nil
		}
	}
	if len(lengths) == 2 {
		return "", "", fmt.Errorf("invalid %sNumber: type %s (%s) needs %d or %d digits", field, idType, IdentificationTypes[idType], lengths[0], lengths[1])
	}
	return "", "", fmt.Errorf("invalid %sNumber: type %s (%s) needs %d digits", field, idType, IdentificationTypes[idType], lengths[0])
}

// IdentificationTypeOf guesses the ID type of a Costa Rica ID by its length
// ("" when it cannot tell): 9 digits física, 10 jurídica (starts with 2, 3 or
// 4, or has letters) or NITE, 11-12 DIMEX (the import of invoices, invsys
// #30; pure, tested).
func IdentificationTypeOf(number string) string {
	clean := strings.ToUpper(strings.NewReplacer("-", "", " ", "", ".", "").Replace(strings.TrimSpace(number)))
	if clean == "" {
		return ""
	}
	if !digitsPattern.MatchString(clean) {
		if juridicaAlphanumeric.MatchString(clean) {
			return IDJuridica
		}
		return ""
	}
	return typeByLength(clean)
}
