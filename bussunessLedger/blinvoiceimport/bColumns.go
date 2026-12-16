package blinvoiceimport

import (
	"strings"
)

// Columns of the import file (invsys #30): one row = one invoice with one
// line. The header can be in English or Spanish (the names of the template
// or the aliases below; accents, spaces and case do not matter). Unknown
// columns are ignored and listed in the answer.

// Column keys.
const (
	colReference     = "reference"
	colDocumentType  = "documentType"
	colIDType        = "customerIdType"
	colID            = "customerId"
	colName          = "customerName"
	colEmail         = "customerEmail"
	colPhone         = "customerPhone"
	colActivity      = "customerActivity"
	colProductCode   = "productCode"
	colCabys         = "cabys"
	colDescription   = "description"
	colQuantity      = "quantity"
	colUnit          = "unit"
	colUnitPrice     = "unitPrice"
	colIncludesVat   = "priceIncludesVat"
	colDiscount      = "discount"
	colVat           = "vatRate"
	colCurrency      = "currency"
	colExchangeRate  = "exchangeRate"
	colSaleCondition = "saleCondition"
	colCreditDays    = "creditDays"
	colPaymentMethod = "paymentMethod"
	colNotes         = "notes"
	colBrand         = "brand" // invsys #45
)

// Column describes one column of the file (also the help of the screen).
type Column struct {
	Key      string `json:"key"`
	HeaderEn string `json:"headerEn"`
	HeaderEs string `json:"headerEs"`
	Required string `json:"required"` // YES | NO | IF (see the help)
	HelpEn   string `json:"helpEn"`
	HelpEs   string `json:"helpEs"`
	Example  string `json:"example"`
	aliases  []string
}

// Columns in the order of the template.
var Columns = []Column{
	{Key: colReference, HeaderEn: "Reference", HeaderEs: "Referencia", Required: "NO", Example: "V-1001",
		HelpEn:  "Your number of the sale (up to 100 characters); it is NOT the consecutive (that one is always automatic). The same reference is never invoiced twice. Empty: an automatic one (IMP-<file>-<row>), so importing exactly the same file again is safe; but if you change the file, its rows without a reference can be invoiced again.",
		HelpEs:  "Su número de la venta (hasta 100 caracteres); NO es el consecutivo (ese siempre es automático). La misma referencia nunca se factura dos veces. Vacía: una automática (IMP-<archivo>-<fila>), así que importar exactamente el mismo archivo otra vez es seguro; pero si cambia el archivo, sus filas sin referencia se pueden facturar otra vez.",
		aliases: []string{"ref", "external id", "externalid", "id venta", "numero venta", "no venta"}},
	{Key: colDocumentType, HeaderEn: "Document type", HeaderEs: "Tipo documento", Required: "NO", Example: "01",
		HelpEn:  "01 electronic invoice, 04 electronic ticket. Empty: 01 when the row has a customer ID, else 04. A company without electronic invoice always makes its internal invoice.",
		HelpEs:  "01 factura electrónica, 04 tiquete electrónico. Vacío: 01 si la fila tiene identificación del cliente, si no 04. Una empresa sin factura electrónica siempre hace su factura interna.",
		aliases: []string{"tipo", "tipo de documento", "type", "document"}},
	{Key: colIDType, HeaderEn: "Customer ID type", HeaderEs: "Tipo identificación", Required: "NO", Example: "02",
		HelpEn:  "01 física, 02 jurídica, 03 DIMEX, 04 NITE, 05 foreign, 06 not a taxpayer. Empty: guessed from the length of the ID (9 física, 10 jurídica, 11-12 DIMEX).",
		HelpEs:  "01 física, 02 jurídica, 03 DIMEX, 04 NITE, 05 extranjero, 06 no contribuyente. Vacío: se deduce por el largo de la identificación (9 física, 10 jurídica, 11-12 DIMEX).",
		aliases: []string{"tipo id", "tipo identificacion cliente", "tipo de identificacion", "id type"}},
	{Key: colID, HeaderEn: "Customer ID", HeaderEs: "Identificación", Required: "IF", Example: "3101123456",
		HelpEn:  "Needed for an invoice (01). A customer saved in Customers with this ID is used as it is; otherwise the data of the row are used.",
		HelpEs:  "Necesaria para una factura (01). Si hay un cliente guardado en Clientes con esa identificación se usa tal cual; si no, se usan los datos de la fila.",
		aliases: []string{"cedula", "identificacion cliente", "cedula cliente", "id", "customer identification", "identification"}},
	{Key: colName, HeaderEn: "Customer name", HeaderEs: "Nombre cliente", Required: "IF", Example: "Comercial Ejemplo S.A.",
		HelpEn:  "Needed when the customer is not saved in Customers.",
		HelpEs:  "Necesario cuando el cliente no está guardado en Clientes.",
		aliases: []string{"cliente", "nombre", "nombre del cliente", "customer", "razon social"}},
	{Key: colEmail, HeaderEn: "Customer e-mail", HeaderEs: "Correo cliente", Required: "NO", Example: "facturas@ejemplo.com",
		HelpEn:  "Where the invoice is sent. With a ticket without customer it is only used for the e-mail.",
		HelpEs:  "A dónde se envía la factura. En un tiquete sin cliente solo se usa para el correo.",
		aliases: []string{"correo", "email", "e-mail", "correo electronico", "customer email"}},
	{Key: colPhone, HeaderEn: "Customer phone", HeaderEs: "Teléfono cliente", Required: "NO", Example: "22223333",
		HelpEn: "Digits only (Costa Rica: 8 digits).", HelpEs: "Solo dígitos (Costa Rica: 8 dígitos).",
		aliases: []string{"telefono", "phone"}},
	{Key: colActivity, HeaderEn: "Customer activity", HeaderEs: "Actividad cliente", Required: "NO", Example: "",
		HelpEn:  "Economic activity code of the customer (if you know it).",
		HelpEs:  "Código de la actividad económica del cliente (si la conoce).",
		aliases: []string{"actividad", "actividad economica", "codigo actividad", "economic activity"}},
	{Key: colProductCode, HeaderEn: "Product code", HeaderEs: "Código producto", Required: "IF", Example: "",
		HelpEn:  "Code of a product saved in Products: it gives the CABYS, description, unit, VAT and price that the row leaves empty.",
		HelpEs:  "Código de un producto guardado en Productos: da el CABYS, la descripción, la unidad, el IVA y el precio que la fila deje vacíos.",
		aliases: []string{"codigo", "codigo del producto", "product", "producto", "sku"}},
	{Key: colCabys, HeaderEn: "CABYS", HeaderEs: "CABYS", Required: "IF", Example: "8314100000100",
		HelpEn:  "13 digits (needed without a product code). It is checked with Hacienda's catalog; 0-4 goods, 5-9 services.",
		HelpEs:  "13 dígitos (necesario sin código de producto). Se revisa con el catálogo de Hacienda; 0-4 bienes, 5-9 servicios.",
		aliases: []string{"codigo cabys", "cabys code"}},
	{Key: colDescription, HeaderEn: "Description", HeaderEs: "Descripción", Required: "IF", Example: "Servicio de soporte diciembre",
		HelpEn: "3 to 200 characters (needed without a product code).", HelpEs: "De 3 a 200 caracteres (necesaria sin código de producto).",
		aliases: []string{"detalle", "descripcion del producto", "concepto", "detail"}},
	{Key: colQuantity, HeaderEn: "Quantity", HeaderEs: "Cantidad", Required: "NO", Example: "1",
		HelpEn: "Empty: 1. Up to 3 decimals.", HelpEs: "Vacío: 1. Hasta 3 decimales.",
		aliases: []string{"cant", "qty"}},
	{Key: colUnit, HeaderEn: "Unit", HeaderEs: "Unidad", Required: "NO", Example: "Sp",
		HelpEn:  "Unit of measure of Hacienda (Unid, Sp, kg, h...). Empty: the product's, else Sp for a service CABYS and Unid for goods.",
		HelpEs:  "Unidad de medida de Hacienda (Unid, Sp, kg, h...). Vacío: la del producto, si no Sp para un CABYS de servicio y Unid para bienes.",
		aliases: []string{"unidad de medida", "unidad medida", "unit of measure", "uom"}},
	{Key: colUnitPrice, HeaderEn: "Unit price", HeaderEs: "Precio unitario", Required: "IF", Example: "50000",
		HelpEn:  "Price of one unit WITHOUT VAT (unless \"Price includes VAT\" says yes). Empty: the product's price. No thousands separators; 1234.50 or 1234,50.",
		HelpEs:  "Precio de una unidad SIN IVA (salvo que \"Precio incluye IVA\" diga sí). Vacío: el precio del producto. Sin separador de miles; 1234.50 o 1234,50.",
		aliases: []string{"precio", "precio sin iva", "price", "unit price without vat"}},
	{Key: colIncludesVat, HeaderEn: "Price includes VAT", HeaderEs: "Precio incluye IVA", Required: "NO", Example: "no",
		HelpEn:  "yes / no (empty: no). With yes, the VAT is taken out of the price.",
		HelpEs:  "sí / no (vacío: no). Con sí, el IVA se rebaja del precio.",
		aliases: []string{"incluye iva", "iva incluido", "price with vat", "includes vat"}},
	{Key: colDiscount, HeaderEn: "Discount", HeaderEs: "Descuento", Required: "NO", Example: "0",
		HelpEn: "Discount AMOUNT of the line, without VAT (not a percentage). Empty: 0.", HelpEs: "MONTO de descuento de la línea, sin IVA (no porcentaje). Vacío: 0.",
		aliases: []string{"descuento monto", "discount amount"}},
	{Key: colVat, HeaderEn: "VAT rate", HeaderEs: "Tarifa IVA", Required: "NO", Example: "13",
		HelpEn:  "Percentage (13, 4, 2, 1, 0.5, 8) or Hacienda's code with 2 digits (01-11; for 0 % use 01, 05, 10 or 11). Empty: the product's, else the rate of the CABYS code in Hacienda's catalog.",
		HelpEs:  "Porcentaje (13, 4, 2, 1, 0.5, 8) o el código de Hacienda de 2 dígitos (01-11; para 0 % use 01, 05, 10 u 11). Vacío: la del producto, si no la tarifa del CABYS en el catálogo de Hacienda.",
		aliases: []string{"iva", "tarifa", "impuesto", "vat", "tax", "codigo tarifa"}},
	{Key: colCurrency, HeaderEn: "Currency", HeaderEs: "Moneda", Required: "NO", Example: "CRC",
		HelpEn: "CRC or USD. Empty: CRC.", HelpEs: "CRC o USD. Vacío: CRC.",
		aliases: []string{"divisa"}},
	{Key: colExchangeRate, HeaderEn: "Exchange rate", HeaderEs: "Tipo de cambio", Required: "IF", Example: "",
		HelpEn: "Needed with USD (colones per dollar).", HelpEs: "Necesario con USD (colones por dólar).",
		aliases: []string{"tipo cambio", "tc"}},
	{Key: colSaleCondition, HeaderEn: "Sale condition", HeaderEs: "Condición venta", Required: "NO", Example: "01",
		HelpEn: "01 cash, 02 credit (or Hacienda's code). Empty: 01.", HelpEs: "01 contado, 02 crédito (o el código de Hacienda). Vacío: 01.",
		aliases: []string{"condicion", "condicion de venta", "condition"}},
	{Key: colCreditDays, HeaderEn: "Credit days", HeaderEs: "Días crédito", Required: "IF", Example: "",
		HelpEn: "Needed with credit (02).", HelpEs: "Necesario con crédito (02).",
		aliases: []string{"plazo", "dias de credito", "plazo credito", "credit term"}},
	{Key: colPaymentMethod, HeaderEn: "Payment method", HeaderEs: "Medio pago", Required: "NO", Example: "04",
		HelpEn:  "01 cash, 02 card, 03 check, 04 transfer, 05 collected by third parties, 06 SINPE Móvil, 07 digital platform. Empty: 01 (none with credit).",
		HelpEs:  "01 efectivo, 02 tarjeta, 03 cheque, 04 transferencia, 05 recaudado por terceros, 06 SINPE Móvil, 07 plataforma digital. Vacío: 01 (ninguno con crédito).",
		aliases: []string{"medio de pago", "forma de pago", "forma pago", "payment"}},
	{Key: colNotes, HeaderEn: "Notes", HeaderEs: "Notas", Required: "NO", Example: "",
		HelpEn: "Up to 500 characters; printed on the document.", HelpEs: "Hasta 500 caracteres; se imprimen en el documento.",
		aliases: []string{"observaciones", "nota", "comentarios", "comments"}},
	{Key: colBrand, HeaderEn: "Brand", HeaderEs: "Marca", Required: "NO", Example: "",
		HelpEn:  "Only with Multi-brand on (Settings > Brands): the name of an active brand of the company. Empty: the brand of the branch of the cash register, or the company.",
		HelpEs:  "Solo con Multimarca activa (Configuración > Marcas): el nombre de una marca activa de la empresa. Vacío: la marca de la sucursal de la caja, o la empresa.",
		aliases: []string{"nombre comercial", "trade name", "marca comercial"}},
}

// headerKeys: every accepted header (normalized) -> column key.
var headerKeys = func() map[string]string {
	keys := map[string]string{}
	for _, c := range Columns {
		for _, name := range append([]string{c.Key, c.HeaderEn, c.HeaderEs}, c.aliases...) {
			keys[headerName(name)] = c.Key
		}
	}
	return keys
}()

// headerName: lower case, no accents, only letters and digits ("Tipo de
// identificación" -> "tipodeidentificacion") (pure, tested).
func headerName(value string) string {
	var b strings.Builder
	for _, r := range accents.Replace(strings.ToLower(strings.TrimSpace(value))) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// accents: the letters with accents of Spanish (no extra dependency).
var accents = strings.NewReplacer("á", "a", "é", "e", "í", "i", "ó", "o", "ú", "u", "ü", "u", "ñ", "n",
	"Á", "a", "É", "e", "Í", "i", "Ó", "o", "Ú", "u", "Ü", "u", "Ñ", "n")

// mapHeader returns the position of each known column and the unknown
// headers (pure, tested).
func mapHeader(header []string) (map[string]int, []string, error) {
	positions := map[string]int{}
	unknown := []string{}
	for i, cell := range header {
		if strings.TrimSpace(cell) == "" {
			continue
		}
		key, ok := headerKeys[headerName(cell)]
		if !ok {
			unknown = append(unknown, cell)
			continue
		}
		if _, repeated := positions[key]; repeated {
			return nil, nil, invalid("the column %q is repeated in the header", cell)
		}
		positions[key] = i
	}
	// 2026-12-13: Reference is optional (automatic when empty); the header
	// needs at least one column of the template.
	if len(positions) == 0 {
		return nil, nil, invalid("the first row must be the header, with the columns of the template; download the template")
	}
	return positions, unknown, nil
}
