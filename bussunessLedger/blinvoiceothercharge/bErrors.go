package blinvoiceothercharge

import "errors"

// Catalog of other charges (OtrosCargos) (invsys #11, 2026-11-27).
// Since invsys #12 (2026-11-28) the list of types below lives in
// public.tbl_inv_other_charge_type (sql/08), changed with SQL only.
//
// The rules depend on the company's billing mode:
//   - HACIENDA (v4.4 OtrosCargos): the type TipoDocumentoOC is required:
//     01 Contribución parafiscal, 02 Timbre de la Cruz Roja, 03 Timbre de
//     Benemérito Cuerpo de Bomberos, 04 Cobro de un tercero, 05 Costos de
//     exportación, 06 Impuesto de servicio 10%, 07 Timbre de Colegios
//     Profesionales, 08 Depósitos de garantía, 09 Multas o penalizaciones,
//     10 Intereses moratorios, 99 Otros cargos.
//     99 needs the type name (TipoDocumentoOTROS, 5..100); 04 needs the third
//     party (IdentificacionTercero + NombreTercero 5..100); 06 is always 10%.
//     The name is the Detalle (up to 160).
//   - NO_ELECTRONIC: the type is not asked (saved as 99, or the type it had);
//     only the name, % or fixed amount, and "add automatically".
//
// Invoices keep their own copy of each charge, so editing or deleting a charge
// never changes an invoice that was already issued.

var (
	// ErrSetupFirst: the company has no invoicing setup yet.
	ErrSetupFirst = errors.New("invalid charge: complete the Company configuration first")
	// ErrChargeNotFound: the charge does not exist in this company.
	ErrChargeNotFound = errors.New("charge not found")
	// ErrDuplicateName: another charge of the company uses that name.
	ErrDuplicateName = errors.New("invalid charge: another charge already uses this name")
	// ErrUnknownType: the type is not in tbl_inv_other_charge_type (invsys #12).
	ErrUnknownType = errors.New("invalid charge: the chargeType is not in the list of types")
)
