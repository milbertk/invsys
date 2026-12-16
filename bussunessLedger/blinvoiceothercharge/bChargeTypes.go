package blinvoiceothercharge

import (
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/milbertk/invsys/dataBasesLedger/invoiceothercharge"
)

// Types of other charges from the database (invsys #12, 2026-11-28).
//
// The types (Hacienda v4.4 TipoDocumentoOC) live in
// public.tbl_inv_other_charge_type and are changed with SQL only (no
// maintenance screen; see sql/08). They are read again every
// ChargeTypesCacheTTL, so a change in the table is seen without a restart.
//
// The columns turn on rules that stay in the code:
//   fixed_rate         the charge is always that % (06 = 10)
//   needs_type_name    the charge needs the type name (99)
//   needs_third_party  the charge needs the third party ID + name (04)
//   status INACTIVE    not offered for new charges (a charge that already
//                      uses it can keep it)

// ChargeTypesCacheTTL: how long the types are kept in memory.
const ChargeTypesCacheTTL = 5 * time.Minute

// loadChargeTypes reads the table (replaced in the tests).
var loadChargeTypes = invoiceothercharge.SelectChargeTypes

// chargeTypeCatalog is the list of types in screen order plus a map by code.
type chargeTypeCatalog struct {
	list   []invoiceothercharge.OtherChargeTypeS
	byCode map[string]invoiceothercharge.OtherChargeTypeS
}

var chargeTypesCache struct {
	sync.Mutex
	catalog  *chargeTypeCatalog
	loadedAt time.Time
}

// currentChargeTypes returns the types (from memory when they are fresh).
func currentChargeTypes() (*chargeTypeCatalog, bool, error) {
	chargeTypesCache.Lock()
	defer chargeTypesCache.Unlock()
	if chargeTypesCache.catalog != nil && time.Since(chargeTypesCache.loadedAt) < ChargeTypesCacheTTL {
		return chargeTypesCache.catalog, true, nil
	}
	rows, err := loadChargeTypes()
	if err != nil {
		return nil, false, err
	}
	catalog := &chargeTypeCatalog{list: rows, byCode: make(map[string]invoiceothercharge.OtherChargeTypeS, len(rows))}
	for _, row := range rows {
		catalog.byCode[row.TypeCode] = row
	}
	chargeTypesCache.catalog = catalog
	chargeTypesCache.loadedAt = time.Now()
	return catalog, false, nil
}

// resetChargeTypesCache forgets the types in memory (tests).
func resetChargeTypesCache() {
	chargeTypesCache.Lock()
	chargeTypesCache.catalog = nil
	chargeTypesCache.Unlock()
}

// activeCodes returns "06, 01, ... 99" for the error messages.
func (c *chargeTypeCatalog) activeCodes() string {
	codes := []string{}
	for _, t := range c.list {
		if t.Status == invoiceothercharge.StatusActive {
			codes = append(codes, t.TypeCode)
		}
	}
	return strings.Join(codes, ", ")
}

// ChargeTypeListView is the answer of GET .../invoicing/other-charge-types.
type ChargeTypeListView struct {
	Count  int                                   `json:"count"`
	Types  []invoiceothercharge.OtherChargeTypeS `json:"types"`
	Cached bool                                  `json:"-"`
}

// BGetChargeTypes returns the types. status: ACTIVE (default) or ALL.
func BGetChargeTypes(status string) (*ChargeTypeListView, error) {
	status = strings.ToUpper(strings.TrimSpace(status))
	if status == "" {
		status = invoiceothercharge.StatusActive
	}
	if status != invoiceothercharge.StatusActive && status != "ALL" {
		return nil, fmt.Errorf("invalid status filter: use ACTIVE or ALL")
	}
	catalog, cached, err := currentChargeTypes()
	if err != nil {
		return nil, err
	}
	view := &ChargeTypeListView{Types: make([]invoiceothercharge.OtherChargeTypeS, 0, len(catalog.list)), Cached: cached}
	for _, t := range catalog.list {
		if status == "ALL" || t.Status == invoiceothercharge.StatusActive {
			view.Types = append(view.Types, t)
		}
	}
	view.Count = len(view.Types)
	return view, nil
}
