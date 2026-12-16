package blinvoiceproduct

import (
	"errors"
	"fmt"
)

// Products and services catalog (invsys #10, 2026-11-26).
//
// The rules depend on the company's billing mode:
//   - HACIENDA (Costa Rica electronic invoice, v4.4): CABYS required (13 digits),
//     unit from Hacienda's list (hacienda_units.json, case sensitive), VAT from
//     the v4.4 codes CodigoTarifaIVA 01..11 (the % comes from the code), tariff
//     code (partida arancelaria, 12 digits) optional, commercial unit required
//     with the unit "Otros".
//   - NO_ELECTRONIC (and US companies): the tax is a % typed by the user, the
//     unit is free text; CABYS / tariff code optional (kept if typed, useful
//     if the company changes to electronic invoice later).
//
// Prices: salePrice is the price as typed; unitPrice is always WITHOUT tax
// (when "price includes tax", unitPrice = salePrice / (1 + rate/100), 5 decimals).

var (
	// ErrSetupFirst: the company has no invoicing setup yet.
	ErrSetupFirst = errors.New("invalid product: complete the Company configuration first")
	// ErrProductNotFound: the product does not exist in this company.
	ErrProductNotFound = errors.New("product not found")
	// ErrDuplicateCode: another product of the company uses that code.
	ErrDuplicateCode = errors.New("invalid product: another product already uses this code")
	// ErrCabysQuery: the CABYS search needs 3 to 100 characters (or a 13-digit code).
	ErrCabysQuery = errors.New("invalid CABYS search: write at least 3 characters or the 13-digit code")
	// ErrCabysUnavailable: Hacienda's CABYS service did not answer (or answered an error).
	ErrCabysUnavailable = errors.New("the CABYS service of Hacienda is not available right now, try again in a moment")
	// ErrCabysBusy: Hacienda limited the number of queries (HTTP 429).
	ErrCabysBusy = errors.New("the CABYS service of Hacienda received too many queries, try again in a few minutes")
)

// ErrProductInUse: the product is used in issued documents, so it is not
// deleted (invsys #25). Use errors.As with *ProductInUseError for the count.
var ErrProductInUse = errors.New("the product is used in issued documents")

// ProductInUseError says in how many issued documents the product is used.
type ProductInUseError struct {
	Documents int
}

func (e *ProductInUseError) Error() string {
	return fmt.Sprintf("this product is used in %d issued document(s): set it as Inactive instead of deleting it (inactive products are not offered in new documents)", e.Documents)
}

// Is makes errors.Is(err, ErrProductInUse) true.
func (e *ProductInUseError) Is(target error) bool { return target == ErrProductInUse }
