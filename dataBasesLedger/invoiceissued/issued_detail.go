package invoiceissued

import (
	"fmt"
	"time"

	dbmanager "github.com/milbertk/invsys/dataBasesLedger/dbManager"
)

// Lines, other charges, files and history of an issued document (invsys #21).

// IssuedLineS represents one row of public.tbl_inv_issued_line.
type IssuedLineS struct {
	IssuedID       int64   `json:"-"`
	LineNumber     int     `json:"lineNumber"`
	ProductID      *int64  `json:"productId"`
	Code           *string `json:"code"`
	CabysCode      *string `json:"cabysCode"`
	Description    string  `json:"description"`
	Quantity       Decimal `json:"quantity"`
	UnitOfMeasure  string  `json:"unitOfMeasure"`
	CommercialUnit *string `json:"commercialUnit"`
	IsService      bool    `json:"isService"`
	UnitPrice      Decimal `json:"unitPrice"`
	Amount         Decimal `json:"amount"` // quantity x price
	Discount       Decimal `json:"discount"`
	DiscountCode   *string `json:"discountCode"`
	Subtotal       Decimal `json:"subtotal"`
	TaxBase        Decimal `json:"taxBase"`
	TaxCode        string  `json:"taxCode"`
	IvaRateCode    string  `json:"taxRateCode"`
	TaxRate        Decimal `json:"taxRate"`
	TaxAmount      Decimal `json:"taxAmount"`
	NetTax         Decimal `json:"netTax"`
	LineTotal      Decimal `json:"lineTotal"`
	SourceLine     *int    `json:"sourceLine"` // line of the referenced document it credits (sql/14, invsys #23)
	TariffCode     *string `json:"tariffCode"` // PartidaArancelaria (sql/14, invsys #23)
	// Exoneration of the line (sql/26, invsys #41): as it was when the
	// document was made; nil = no exoneration.
	Exoneration *LineExonerationS `json:"exoneration"`
}

// LineExonerationS is the Exoneracion of a line (Hacienda v4.4).
type LineExonerationS struct {
	DocumentType      string    `json:"documentType"`      // TipoDocumentoEX1
	DocumentTypeOther *string   `json:"documentTypeOther"` // TipoDocumentoOTRO (99)
	DocumentNumber    string    `json:"documentNumber"`
	Article           *int      `json:"article"`
	Clause            *int      `json:"clause"`
	Institution       string    `json:"institution"`      // NombreInstitucion
	InstitutionOther  *string   `json:"institutionOther"` // NombreInstitucionOtros (99)
	IssuedAt          time.Time `json:"issuedAt"`         // FechaEmisionEX
	Rate              Decimal   `json:"rate"`             // TarifaExonerada
	Amount            Decimal   `json:"amount"`           // MontoExoneracion
}

// InsertLines saves the lines of a document (inside its transaction).
func InsertLines(exec dbmanager.Executor, issuedID int64, lines []IssuedLineS) error {
	for _, l := range lines {
		if _, err := exec.Exec(`
			INSERT INTO public.tbl_inv_issued_line (
				issued_id, line_number, product_id, code, cabys_code, description, quantity, unit_of_measure,
				commercial_unit, is_service, unit_price, amount, discount, discount_code, subtotal, tax_base,
				tax_code, iva_rate_code, tax_rate, tax_amount, net_tax, line_total, source_line_number, tariff_code,
				exo_document_type, exo_document_type_other, exo_document_number, exo_article, exo_clause,
				exo_institution, exo_institution_other, exo_issued_at, exo_rate, exo_amount
			) VALUES ($1, $2, $3, $4, $5, $6, $7::numeric(16,3), $8, $9, $10, $11::numeric(18,5), $12::numeric(18,5),
				$13::numeric(18,5), $14, $15::numeric(18,5), $16::numeric(18,5), $17, $18, $19::numeric(6,2),
				$20::numeric(18,5), $21::numeric(18,5), $22::numeric(18,5), $23, $24,
				$25, $26, $27, $28, $29, $30, $31, $32, $33::numeric(4,2), $34::numeric(18,5))
		`, append([]any{issuedID, l.LineNumber, l.ProductID, l.Code, l.CabysCode, l.Description, string(l.Quantity), l.UnitOfMeasure,
			l.CommercialUnit, l.IsService, string(l.UnitPrice), string(l.Amount), string(l.Discount), l.DiscountCode,
			string(l.Subtotal), string(l.TaxBase), l.TaxCode, l.IvaRateCode, string(l.TaxRate), string(l.TaxAmount),
			string(l.NetTax), string(l.LineTotal), l.SourceLine, l.TariffCode}, exonerationArgs(l.Exoneration)...)...); err != nil {
			return fmt.Errorf("failed to insert line %d: %w", l.LineNumber, err)
		}
	}
	return nil
}

// SelectLines returns the lines of a document in order.
func SelectLines(exec dbmanager.Executor, issuedID int64) ([]IssuedLineS, error) {
	rows, err := exec.Query(`
		SELECT issued_id, line_number, product_id, code, cabys_code, description, quantity::text, unit_of_measure,
		       commercial_unit, is_service, unit_price::text, amount::text, discount::text, discount_code,
		       subtotal::text, tax_base::text, tax_code, iva_rate_code, tax_rate::text, tax_amount::text,
		       net_tax::text, line_total::text, source_line_number, tariff_code,
		       exo_document_type, exo_document_type_other, exo_document_number, exo_article, exo_clause,
		       exo_institution, exo_institution_other, exo_issued_at, exo_rate::text, exo_amount::text
		FROM public.tbl_inv_issued_line
		WHERE issued_id = $1
		ORDER BY line_number
	`, issuedID)
	if err != nil {
		return nil, fmt.Errorf("failed to select lines: %w", err)
	}
	defer rows.Close()
	list := []IssuedLineS{}
	for rows.Next() {
		var l IssuedLineS
		var e exonerationScan
		if err := rows.Scan(&l.IssuedID, &l.LineNumber, &l.ProductID, &l.Code, &l.CabysCode, &l.Description, &l.Quantity,
			&l.UnitOfMeasure, &l.CommercialUnit, &l.IsService, &l.UnitPrice, &l.Amount, &l.Discount, &l.DiscountCode,
			&l.Subtotal, &l.TaxBase, &l.TaxCode, &l.IvaRateCode, &l.TaxRate, &l.TaxAmount, &l.NetTax, &l.LineTotal,
			&l.SourceLine, &l.TariffCode, &e.DocumentType, &e.DocumentTypeOther, &e.DocumentNumber, &e.Article, &e.Clause,
			&e.Institution, &e.InstitutionOther, &e.IssuedAt, &e.Rate, &e.Amount); err != nil {
			return nil, fmt.Errorf("failed to read line: %w", err)
		}
		l.Exoneration = e.line()
		list = append(list, l)
	}
	return list, rows.Err()
}

// IssuedChargeS represents one row of public.tbl_inv_issued_charge.
type IssuedChargeS struct {
	IssuedID         int64    `json:"-"`
	ChargeNumber     int      `json:"chargeNumber"`
	ChargeID         *int64   `json:"chargeId"`
	ChargeType       string   `json:"chargeType"`
	OtherTypeName    *string  `json:"otherTypeName"`
	ThirdPartyIDType *string  `json:"thirdPartyIdType"`
	ThirdPartyID     *string  `json:"thirdPartyId"`
	ThirdPartyName   *string  `json:"thirdPartyName"`
	Description      string   `json:"description"`
	Percentage       *Decimal `json:"percentage"`
	Amount           Decimal  `json:"amount"`
	SourceCharge     *int     `json:"sourceCharge"` // other charge of the referenced document it credits (sql/14, invsys #23)
}

// InsertCharges saves the other charges of a document (inside its transaction).
func InsertCharges(exec dbmanager.Executor, issuedID int64, charges []IssuedChargeS) error {
	for _, c := range charges {
		var percentage *string
		if c.Percentage != nil {
			text := string(*c.Percentage)
			percentage = &text
		}
		if _, err := exec.Exec(`
			INSERT INTO public.tbl_inv_issued_charge (
				issued_id, charge_number, charge_id, charge_type, other_type_name, third_party_id_type,
				third_party_id, third_party_name, description, percentage, amount, source_charge_number
			) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10::numeric(9,5), $11::numeric(18,5), $12)
		`, issuedID, c.ChargeNumber, c.ChargeID, c.ChargeType, c.OtherTypeName, c.ThirdPartyIDType,
			c.ThirdPartyID, c.ThirdPartyName, c.Description, percentage, string(c.Amount), c.SourceCharge); err != nil {
			return fmt.Errorf("failed to insert charge %d: %w", c.ChargeNumber, err)
		}
	}
	return nil
}

// SelectCharges returns the other charges of a document in order.
func SelectCharges(exec dbmanager.Executor, issuedID int64) ([]IssuedChargeS, error) {
	rows, err := exec.Query(`
		SELECT issued_id, charge_number, charge_id, charge_type, other_type_name, third_party_id_type,
		       third_party_id, third_party_name, description, percentage::text, amount::text, source_charge_number
		FROM public.tbl_inv_issued_charge
		WHERE issued_id = $1
		ORDER BY charge_number
	`, issuedID)
	if err != nil {
		return nil, fmt.Errorf("failed to select charges: %w", err)
	}
	defer rows.Close()
	list := []IssuedChargeS{}
	for rows.Next() {
		var c IssuedChargeS
		var percentage *string
		if err := rows.Scan(&c.IssuedID, &c.ChargeNumber, &c.ChargeID, &c.ChargeType, &c.OtherTypeName, &c.ThirdPartyIDType,
			&c.ThirdPartyID, &c.ThirdPartyName, &c.Description, &percentage, &c.Amount, &c.SourceCharge); err != nil {
			return nil, fmt.Errorf("failed to read charge: %w", err)
		}
		if percentage != nil {
			value := Decimal(*percentage)
			c.Percentage = &value
		}
		list = append(list, c)
	}
	return list, rows.Err()
}

// File kinds (tbl_inv_issued_file.kind).
const (
	FileXML         = "XML"          // the v4.4 XML made by invsys (not signed)
	FileSignedXML   = "SIGNED_XML"   // #23
	FileHaciendaXML = "HACIENDA_XML" // the answer of Hacienda (#24)
)

// IssuedFileS represents one row of public.tbl_inv_issued_file (Content is
// only loaded by SelectFileContent).
type IssuedFileS struct {
	FileID    int64     `json:"fileId"`
	IssuedID  int64     `json:"-"`
	Kind      string    `json:"kind"`
	FileName  string    `json:"fileName"`
	SizeBytes int       `json:"sizeBytes"`
	Content   []byte    `json:"-"`
	CreatedAt time.Time `json:"createdAt"`
}

// InsertFile saves a file of a document (one per kind).
func InsertFile(exec dbmanager.Executor, issuedID int64, kind, fileName string, content []byte) error {
	if _, err := exec.Exec(`
		INSERT INTO public.tbl_inv_issued_file (issued_id, kind, file_name, content, size_bytes)
		VALUES ($1, $2, $3, $4, $5)
	`, issuedID, kind, fileName, content, len(content)); err != nil {
		return fmt.Errorf("failed to insert file %s: %w", kind, err)
	}
	return nil
}

// SelectFiles returns the files of a document (without content).
func SelectFiles(exec dbmanager.Executor, issuedID int64) ([]IssuedFileS, error) {
	rows, err := exec.Query(`
		SELECT file_id, issued_id, kind, file_name, size_bytes, created_at
		FROM public.tbl_inv_issued_file
		WHERE issued_id = $1
		ORDER BY file_id
	`, issuedID)
	if err != nil {
		return nil, fmt.Errorf("failed to select files: %w", err)
	}
	defer rows.Close()
	list := []IssuedFileS{}
	for rows.Next() {
		var f IssuedFileS
		if err := rows.Scan(&f.FileID, &f.IssuedID, &f.Kind, &f.FileName, &f.SizeBytes, &f.CreatedAt); err != nil {
			return nil, fmt.Errorf("failed to read file: %w", err)
		}
		list = append(list, f)
	}
	return list, rows.Err()
}

// SelectFileContent returns one file (with content) of a document of the
// company, or (nil, nil).
func SelectFileContent(companyID string, issuedID int64, kind string) (*IssuedFileS, error) {
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return nil, fmt.Errorf("database connection error: %w", err)
	}
	rows, err := db.Query(`
		SELECT f.file_id, f.issued_id, f.kind, f.file_name, f.size_bytes, f.content, f.created_at
		FROM public.tbl_inv_issued_file f
		JOIN public.tbl_inv_issued_document d ON d.issued_id = f.issued_id
		WHERE d.company_id = $1 AND f.issued_id = $2 AND f.kind = $3
	`, companyID, issuedID, kind)
	if err != nil {
		return nil, fmt.Errorf("failed to select file: %w", err)
	}
	defer rows.Close()
	if !rows.Next() {
		return nil, rows.Err()
	}
	f := &IssuedFileS{}
	if err := rows.Scan(&f.FileID, &f.IssuedID, &f.Kind, &f.FileName, &f.SizeBytes, &f.Content, &f.CreatedAt); err != nil {
		return nil, fmt.Errorf("failed to read file: %w", err)
	}
	return f, nil
}

// IssuedEventS represents one row of public.tbl_inv_issued_event.
type IssuedEventS struct {
	EventID         int64     `json:"eventId"`
	IssuedID        int64     `json:"-"`
	EventType       string    `json:"eventType"`
	Detail          *string   `json:"detail"`
	RelatedIssuedID *int64    `json:"relatedIssuedId"`
	UserID          *string   `json:"-"`
	CreatedAt       time.Time `json:"createdAt"`
}

// InsertEvent adds a line to the history of a document.
func InsertEvent(exec dbmanager.Executor, issuedID int64, eventType string, detail *string, relatedID *int64, userID string) error {
	if _, err := exec.Exec(`
		INSERT INTO public.tbl_inv_issued_event (issued_id, event_type, detail, related_issued_id, user_id)
		VALUES ($1, $2, $3, $4, NULLIF($5, ''))
	`, issuedID, eventType, cutPtr(detail, 500), relatedID, userID); err != nil {
		return fmt.Errorf("failed to insert event: %w", err)
	}
	return nil
}

// SelectEvents returns the history of a document (oldest first).
func SelectEvents(exec dbmanager.Executor, issuedID int64) ([]IssuedEventS, error) {
	rows, err := exec.Query(`
		SELECT event_id, issued_id, event_type, detail, related_issued_id, user_id, created_at
		FROM public.tbl_inv_issued_event
		WHERE issued_id = $1
		ORDER BY created_at, event_id
	`, issuedID)
	if err != nil {
		return nil, fmt.Errorf("failed to select events: %w", err)
	}
	defer rows.Close()
	list := []IssuedEventS{}
	for rows.Next() {
		var e IssuedEventS
		if err := rows.Scan(&e.EventID, &e.IssuedID, &e.EventType, &e.Detail, &e.RelatedIssuedID, &e.UserID, &e.CreatedAt); err != nil {
			return nil, fmt.Errorf("failed to read event: %w", err)
		}
		list = append(list, e)
	}
	return list, rows.Err()
}

// exonerationArgs are the 10 exo_* values of a line (all NULL without one).
func exonerationArgs(e *LineExonerationS) []any {
	if e == nil {
		return []any{nil, nil, nil, nil, nil, nil, nil, nil, nil, nil}
	}
	return []any{e.DocumentType, e.DocumentTypeOther, e.DocumentNumber, e.Article, e.Clause,
		e.Institution, e.InstitutionOther, e.IssuedAt, string(e.Rate), string(e.Amount)}
}

// exonerationScan reads the exo_* columns of a line.
type exonerationScan struct {
	DocumentType, DocumentTypeOther, DocumentNumber *string
	Article, Clause                                 *int
	Institution, InstitutionOther                   *string
	IssuedAt                                        *time.Time
	Rate, Amount                                    *string
}

func (e exonerationScan) line() *LineExonerationS {
	if e.Rate == nil || e.DocumentType == nil || e.DocumentNumber == nil || e.Institution == nil || e.IssuedAt == nil {
		return nil
	}
	amount := "0"
	if e.Amount != nil {
		amount = *e.Amount
	}
	return &LineExonerationS{
		DocumentType: *e.DocumentType, DocumentTypeOther: e.DocumentTypeOther, DocumentNumber: *e.DocumentNumber,
		Article: e.Article, Clause: e.Clause, Institution: *e.Institution, InstitutionOther: e.InstitutionOther,
		IssuedAt: *e.IssuedAt, Rate: Decimal(*e.Rate), Amount: Decimal(amount),
	}
}
