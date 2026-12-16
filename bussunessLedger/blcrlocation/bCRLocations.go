package blcrlocation

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
)

// Costa Rica location codes for the Ubicacion node of the electronic
// documents (invsys #6, 2026-11-20): Provincia (1 digit), Canton (2) and
// Distrito (2).
//
// Data: Hacienda's official table Codificacionubicacion_V4.4.xlsx (the table
// that goes with "Anexos y Estructuras v4.4"): 7 provinces, 84 cantons,
// 492 districts, including Río Cuarto (2-16), Monteverde (6-12) and
// Puerto Jiménez (6-13). The same JSON is used by the invsys frontend
// (src/Shared/catalogs/crLocations.js): keep both copies equal when
// Hacienda publishes a new table.

//go:embed cr_locations.json
var rawLocations []byte

// District is one district of a canton.
type District struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

// Canton is one canton of a province.
type Canton struct {
	Code      string     `json:"code"`
	Name      string     `json:"name"`
	Districts []District `json:"districts"`
}

// Province is one of the 7 provinces.
type Province struct {
	Code    string   `json:"code"`
	Name    string   `json:"name"`
	Cantons []Canton `json:"cantons"`
}

var (
	loadOnce  sync.Once
	provinces []Province
	loadErr   error
)

// Provinces returns the whole table (read-only).
func Provinces() ([]Province, error) {
	loadOnce.Do(func() {
		loadErr = json.Unmarshal(rawLocations, &provinces)
		if loadErr == nil && len(provinces) != 7 {
			loadErr = fmt.Errorf("location table has %d provinces, expected 7", len(provinces))
		}
	})
	return provinces, loadErr
}

// Validate checks that the province / canton / district combination exists.
// The codes must already be normalized ("1", "03", "01"). The error names
// what was found, e.g. "invalid cantonCode: canton 17 does not exist in
// province 1 (San José)".
func Validate(provinceCode, cantonCode, districtCode string) error {
	list, err := Provinces()
	if err != nil {
		return fmt.Errorf("location table error: %w", err)
	}
	provinceCode = strings.TrimSpace(provinceCode)
	cantonCode = strings.TrimSpace(cantonCode)
	districtCode = strings.TrimSpace(districtCode)

	for _, p := range list {
		if p.Code != provinceCode {
			continue
		}
		for _, c := range p.Cantons {
			if c.Code != cantonCode {
				continue
			}
			for _, d := range c.Districts {
				if d.Code == districtCode {
					return nil
				}
			}
			return fmt.Errorf("invalid districtCode: district %s does not exist in canton %s (%s), province %s (%s)",
				districtCode, cantonCode, c.Name, provinceCode, p.Name)
		}
		return fmt.Errorf("invalid cantonCode: canton %s does not exist in province %s (%s)", cantonCode, provinceCode, p.Name)
	}
	return fmt.Errorf("invalid provinceCode: province %s does not exist (1 to 7)", provinceCode)
}
