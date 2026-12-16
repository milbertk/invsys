package blinvoicecustomer

import "errors"

// Customers (receivers) catalog (invsys #11, 2026-11-27).
//
// The rules depend on the company's billing mode:
//   - HACIENDA (Costa Rica electronic invoice, v4.4 Receptor): name 3..100 and
//     an ID are required. ID types: 01 Física (9 digits), 02 Jurídica (10),
//     03 DIMEX (11 or 12), 04 NITE (10), 05 Extranjero No Domiciliado and
//     06 No Contribuyente (up to 20 letters / digits). Commercial name 3..80.
//     Address (optional): province + canton + district (Hacienda codes, checked
//     with blcrlocation) + other signs 5..250, barrio 5..50; type 05 uses the
//     foreign address (OtrasSenasExtranjero 5..300) instead. Email with
//     Hacienda's pattern, up to 160 (optional: the screen warns when empty,
//     because without it the customer never receives the invoice).
//     Economic activity of the receiver (optional; required by Hacienda only in
//     purchase invoices). The Hacienda search (fe/ae) is only for this mode.
//   - NO_ELECTRONIC: only the name is required; the ID is optional (checked
//     with the same rules when typed); the address can be only text.
//
// A customer can also be a supplier (isSupplier): purchase invoices offer only
// those rows. Invoices keep their own copy of the receiver, so editing or
// deleting a customer never changes an invoice that was already issued.

var (
	// ErrSetupFirst: the company has no invoicing setup yet.
	ErrSetupFirst = errors.New("invalid customer: complete the Company configuration first")
	// ErrCustomerNotFound: the customer does not exist in this company.
	ErrCustomerNotFound = errors.New("customer not found")
	// ErrDuplicateIdentification: another customer of the company has that ID.
	ErrDuplicateIdentification = errors.New("invalid customer: another customer already has this ID type and number")
	// ErrHaciendaOnly: the Hacienda search is only for companies with electronic invoice.
	ErrHaciendaOnly = errors.New("invalid search: the Hacienda search is only for companies with electronic invoice")
	// ErrTaxpayerQuery: the Hacienda search needs an ID of 9 to 12 digits.
	ErrTaxpayerQuery = errors.New("invalid taxpayer search: write the ID with 9 to 12 digits, without dashes")
	// ErrTaxpayerUnavailable: Hacienda's taxpayer service did not answer (or answered an error).
	ErrTaxpayerUnavailable = errors.New("the taxpayer service of Hacienda is not available right now, try again in a moment")
	// ErrTaxpayerBusy: Hacienda limited the number of queries (HTTP 429).
	ErrTaxpayerBusy = errors.New("the taxpayer service of Hacienda received too many queries, try again in a few minutes")
)
