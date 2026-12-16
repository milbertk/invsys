package blinvoiceimport

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/milbertk/invsys/bussunessLedger/blinvoicecashregister"
	"github.com/milbertk/invsys/bussunessLedger/blinvoicecompany"
	"github.com/milbertk/invsys/bussunessLedger/blinvoicecompanyuser"
	"github.com/milbertk/invsys/bussunessLedger/blinvoiceissued"
	"github.com/milbertk/invsys/bussunessLedger/blinvoiceproduct"
	dbmanager "github.com/milbertk/invsys/dataBasesLedger/dbManager"
	"github.com/milbertk/invsys/dataBasesLedger/invoicebrand"
	"github.com/milbertk/invsys/dataBasesLedger/invoicecustomer"
	"github.com/milbertk/invsys/dataBasesLedger/invoiceissued"
	"github.com/milbertk/invsys/dataBasesLedger/invoiceproduct"
)

// Import invoices from Excel / CSV (invsys #30, 2026-12-06).
//
//  1. The screen downloads the template (BImportTemplate) and the user fills
//     one row per invoice (one line each).
//  2. BCheckImport reads the file and checks EVERY row with the rules of a
//     save (nothing is saved): the answer has, per row, READY + the body of
//     the document, ERROR + the reason, or ALREADY_INVOICED + the document
//     of that reference.
//  3. The screen issues the READY rows one by one with the normal
//     POST .../issued-documents (source IMPORT, externalId = the reference):
//     the same checks, tracking and Hacienda sending of every document, and
//     a reference is never invoiced twice (#29).

// ImportOption: the invsys option of the screen (menu key).
const ImportOption = "INV_IMPORT_DOCUMENTS_ACCESS"

// Row status.
const (
	RowReady   = "READY"
	RowError   = "ERROR"
	RowAlready = "ALREADY_INVOICED"
)

// ImportOptions: the choices of the screen.
type ImportOptions struct {
	SaveCustomers bool // new customers of the file are also saved in Customers
	// CashRegisterID (2026-12-13): the register (branch + terminal) of every
	// document of the file; nil = the suggested one, as before. Checked with
	// the rules of an invoice (the registers the user may use, his open shift).
	CashRegisterID *int64
	// ConfirmSecondShift (invsys #52): the user confirmed that the file opens a
	// second register (a register that controls shifts, while he has one open).
	ConfirmSecondShift bool
}

// RegisterView: the register chosen for the file (2026-12-13).
type RegisterView struct {
	CashRegisterID int64  `json:"cashRegisterId"`
	Name           string `json:"name"`
	BranchCode     string `json:"branchCode"`
	TerminalCode   string `json:"terminalCode"`
}

// RowCheck is the check of one row.
type RowCheck struct {
	Row          int                                     `json:"row"` // row of the file (the header is row 1)
	Reference    string                                  `json:"reference"`
	AutoRef      bool                                    `json:"autoReference,omitempty"` // 2026-12-13: made by the import
	Status       string                                  `json:"status"`
	DocumentType string                                  `json:"documentType,omitempty"`
	CustomerName string                                  `json:"customerName,omitempty"`
	CustomerID   string                                  `json:"customerId,omitempty"` // the ID number of the customer
	Saved        bool                                    `json:"savedCustomer"`        // a customer of Customers
	NewCustomer  bool                                    `json:"newCustomer"`          // will be saved in Customers
	Description  string                                  `json:"description,omitempty"`
	Currency     string                                  `json:"currency,omitempty"`
	Total        invoiceissued.Decimal                   `json:"total,omitempty"`
	Warnings     []string                                `json:"warnings"`
	Error        string                                  `json:"error,omitempty"`
	Existing     *blinvoiceissued.DuplicateExternalError `json:"existing,omitempty"`
	Document     *blinvoiceissued.IssueInput             `json:"document,omitempty"` // READY: the body to issue
}

// ImportCheckView is the answer of POST .../issued-documents/import/check.
type ImportCheckView struct {
	Format          string     `json:"format"` // XLSX | CSV
	Source          string     `json:"source"` // IMPORT
	Electronic      bool       `json:"electronic"`
	Rows            []RowCheck `json:"rows"`
	Count           int        `json:"count"`
	Ready           int        `json:"ready"`
	WithErrors      int        `json:"withErrors"`
	AlreadyInvoiced int        `json:"alreadyInvoiced"`
	NewCustomers    int        `json:"newCustomers"`  // distinct IDs
	DocumentsLeft   *int64     `json:"documentsLeft"` // of the plan in this period (null = no limit)
	UnknownColumns  []string   `json:"unknownColumns"`
	Warnings        []string   `json:"warnings"` // of the whole file
	// 2026-12-13: rows that got an automatic reference, and the chosen register.
	AutoReferences int           `json:"autoReferences"`
	Register       *RegisterView `json:"register,omitempty"`
}

// checkDocumentFn checks one document (replaced in tests).
var checkDocumentFn = blinvoiceissued.BValidateDocument

// resolveRegisterFn checks the register chosen for the file (replaced in tests).
var resolveRegisterFn = func(companyID string, user blinvoiceissued.Issuer, id int64) (*RegisterView, error) {
	requester := blinvoicecashregister.Requester{UID: user.UID, Email: user.Email, Role: user.Role}
	choice, err := blinvoicecashregister.ResolveRegister(companyID, requester, &id)
	if err != nil {
		return nil, err
	}
	return &RegisterView{CashRegisterID: choice.RegisterID, Name: choice.RegisterName, BranchCode: choice.BranchCode, TerminalCode: choice.TerminalCode}, nil
}

// fileFingerprint: 8 hex characters of the cells of the file (header and
// rows), so the same data gives the same automatic references even when the
// file is saved again (pure, tested).
func fileFingerprint(sheet [][]string) string {
	h := sha256.New()
	for _, row := range sheet {
		for _, cell := range row {
			h.Write([]byte(strings.TrimSpace(cell)))
			h.Write([]byte{0x1f})
		}
		h.Write([]byte{0x1e})
	}
	return hex.EncodeToString(h.Sum(nil))[:8]
}

// autoReference: the reference of a row without one, "IMP-<file>-<row>" (pure, tested).
func autoReference(fingerprint string, row int) string {
	return fmt.Sprintf("IMP-%s-%04d", strings.ToUpper(fingerprint), row)
}

// BCheckImport reads the file and checks every row (nothing is saved).
func BCheckImport(companyID string, user blinvoiceissued.Issuer, fileName string, data []byte, options ImportOptions) (*ImportCheckView, error) {
	companyID = strings.TrimSpace(companyID)
	sheet, format, err := readSheet(fileName, data)
	if err != nil {
		return nil, err
	}

	// The header: the first row with something.
	start := 0
	for start < len(sheet) && len(sheet[start]) == 0 {
		start++
	}
	if start == len(sheet) {
		return nil, invalid("the file is empty")
	}
	positions, unknown, err := mapHeader(sheet[start])
	if err != nil {
		return nil, err
	}

	mode, err := blinvoicecompany.CompanyBillingMode(companyID)
	if errors.Is(err, blinvoicecompany.ErrNoInvoicingSetup) {
		return nil, fmt.Errorf("%w: the company has no invoicing setup", blinvoiceissued.ErrSetupIncomplete)
	}
	if err != nil {
		return nil, err
	}
	left, err := blinvoiceissued.DocumentsLeft(companyID)
	if err != nil {
		return nil, err
	}

	view := &ImportCheckView{
		Format: format, Source: SourceImport, Electronic: mode == blinvoicecompany.BillingModeHacienda,
		Rows: []RowCheck{}, DocumentsLeft: left, UnknownColumns: unknown, Warnings: []string{},
	}
	// 2026-12-13: the register of the file, checked once (a register the user
	// may not use stops the check with its message).
	if options.CashRegisterID != nil {
		if *options.CashRegisterID <= 0 {
			return nil, invalid("cashRegisterId must be a positive number")
		}
		if view.Register, err = resolveRegisterFn(companyID, user, *options.CashRegisterID); err != nil {
			return nil, err
		}
	}
	fingerprint := fileFingerprint(sheet[start:])
	lk, err := newLookups(companyID, view.Electronic)
	if err != nil {
		return nil, err
	}

	// The rows with something, and the references repeated in the file.
	type fileRow struct {
		number int
		values map[string]string
		auto   bool
	}
	rows := []fileRow{}
	seen := map[string][]int{}
	for i := start + 1; i < len(sheet); i++ {
		if len(sheet[i]) == 0 {
			continue
		}
		values := map[string]string{}
		for key, position := range positions {
			if position < len(sheet[i]) {
				values[key] = sheet[i][position]
			}
		}
		if allBlank(values) {
			continue
		}
		auto := strings.TrimSpace(values[colReference]) == ""
		if auto { // 2026-12-13: no reference -> an automatic one
			values[colReference] = autoReference(fingerprint, i+1)
		}
		rows = append(rows, fileRow{number: i + 1, values: values, auto: auto})
		if ref := strings.ToUpper(values[colReference]); ref != "" {
			seen[ref] = append(seen[ref], i+1)
		}
	}
	if len(rows) == 0 {
		return nil, invalid("the file has the header but no invoices")
	}
	if len(rows) > MaxRows {
		return nil, invalid("the file has %d invoices; the maximum is %d per file", len(rows), MaxRows)
	}

	allowed := map[string]bool{}
	newCustomers := map[string]bool{}
	for _, row := range rows {
		check := RowCheck{Row: row.number, Reference: row.values[colReference], AutoRef: row.auto, Warnings: []string{}}
		if row.auto {
			view.AutoReferences++
		}
		if numbers := seen[strings.ToUpper(check.Reference)]; len(numbers) > 1 {
			check.fail(fmt.Sprintf("the reference %s is repeated in the rows %s of the file", check.Reference, joinInts(numbers)))
			view.add(check)
			continue
		}
		result, err := buildRow(row.values, lk, options.SaveCustomers)
		if err != nil {
			if !isRowError(err) {
				return nil, err
			}
			check.fail(rowMessage(err))
			view.add(check)
			continue
		}
		if view.Register != nil { // 2026-12-13: every document of the file on that register
			id := view.Register.CashRegisterID
			result.Input.CashRegisterID = &id
			result.Input.ConfirmSecondShift = options.ConfirmSecondShift // #52
		}
		check.DocumentType = result.Input.DocumentType
		check.CustomerName, check.CustomerID = result.CustomerName, result.CustomerID
		check.Saved, check.Description = result.SavedCustom, result.Description
		check.Warnings = append(check.Warnings, result.Warnings...)

		// The option of the type (the issue checks it again).
		option := blinvoiceissued.OptionFor(result.Input.DocumentType)
		ok, asked := allowed[option]
		if !asked {
			if ok, err = blinvoicecompanyuser.HasOption(companyID, user.UID, user.Role, option); err != nil {
				return nil, err
			}
			allowed[option] = ok
		}
		if !ok {
			check.fail("you do not have the option to issue this document type: ask the owner or a manager of the company")
			view.add(check)
			continue
		}

		checked, err := checkDocumentFn(companyID, user, result.Input)
		var duplicate *blinvoiceissued.DuplicateExternalError
		switch {
		case errors.As(err, &duplicate):
			check.Status, check.Existing = RowAlready, duplicate
			check.Error = duplicate.Error()
		case err != nil && isRowError(err):
			check.fail(rowMessage(err))
		case err != nil:
			return nil, err
		default:
			check.Status = RowReady
			check.Currency, check.Total = checked.Currency, checked.Total
			if checked.ReceiverName != "" {
				check.CustomerName = checked.ReceiverName
			}
			check.Warnings = append(check.Warnings, checked.Warnings...)
			check.NewCustomer = result.NewCustomer
			if result.NewCustomer {
				newCustomers[result.CustomerID] = true
			}
			document := result.Input
			check.Document = &document
		}
		view.add(check)
	}
	view.NewCustomers = len(newCustomers)
	if view.AutoReferences > 0 {
		view.Warnings = append(view.Warnings, fmt.Sprintf(
			"rows without a reference: %d; they got an automatic one (IMP-...): importing exactly the same file again is safe, but if you change the file and import it again, those rows can be invoiced twice", view.AutoReferences))
	}
	if left != nil && int64(view.Ready) > *left {
		view.Warnings = append(view.Warnings, fmt.Sprintf(
			"your plan allows %d more documents in this period and the file has %d ready: the rest will fail; choose a bigger plan in Plans first", *left, view.Ready))
	}
	return view, nil
}

func (c *RowCheck) fail(message string) {
	c.Status, c.Error = RowError, message
}

func (v *ImportCheckView) add(check RowCheck) {
	v.Rows = append(v.Rows, check)
	v.Count++
	switch check.Status {
	case RowReady:
		v.Ready++
	case RowAlready:
		v.AlreadyInvoiced++
	default:
		v.WithErrors++
	}
}

// newLookups: the customers, products and CABYS codes of the company (each
// one asked once per file).
func newLookups(companyID string, electronic bool) (lookups, error) {
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return lookups{}, fmt.Errorf("database connection error: %w", err)
	}
	customers := map[string]*invoicecustomer.CustomerS{}
	products := map[string]*invoiceproduct.ProductS{}
	cabys := map[string]blinvoiceproduct.CabysCheck{}
	// invsys #45: the active brands of the company, read once per file.
	multiBrand, err := invoicebrand.SelectMultiBrand(db, companyID)
	if err != nil {
		return lookups{}, err
	}
	brands := map[string]int64{}
	if multiBrand {
		rows, err := invoicebrand.SelectBrands(db, companyID)
		if err != nil {
			return lookups{}, err
		}
		for _, b := range rows {
			if b.Active {
				brands[brandKey(b.Name)] = b.BrandID
			}
		}
	}
	return lookups{
		electronic: electronic,
		multiBrand: multiBrand,
		brandByName: func(name string) (int64, bool) {
			id, ok := brands[brandKey(name)]
			return id, ok
		},
		customerByID: func(idType, idNumber string) (*invoicecustomer.CustomerS, error) {
			key := idType + "|" + strings.ToUpper(idNumber)
			if c, ok := customers[key]; ok {
				return c, nil
			}
			c, err := invoicecustomer.SelectByIdentification(db, companyID, idType, idNumber, false)
			if err != nil {
				return nil, err
			}
			customers[key] = c
			return c, nil
		},
		productByCode: func(code string) (*invoiceproduct.ProductS, error) {
			key := strings.ToLower(code)
			if p, ok := products[key]; ok {
				return p, nil
			}
			p, err := invoiceproduct.SelectByCode(companyID, code)
			if err != nil {
				return nil, err
			}
			products[key] = p
			return p, nil
		},
		cabysCheck: func(code string) (blinvoiceproduct.CabysCheck, error) {
			if c, ok := cabys[code]; ok {
				return c, nil
			}
			checks, err := blinvoiceproduct.CheckCabysCodes([]string{code})
			if err != nil {
				return blinvoiceproduct.CabysCheck{}, err
			}
			c := checks[code]
			cabys[code] = c
			return c, nil
		},
	}, nil
}

// brandKey: the name of a brand without case or repeated spaces.
func brandKey(name string) string {
	return strings.ToLower(strings.Join(strings.Fields(name), " "))
}

// rowErrors: the errors of a save that belong to the row (shown in the
// table); any other error stops the check (500, internal details hidden).
var rowErrors = []error{
	blinvoiceissued.ErrNotFound, blinvoiceissued.ErrSetupIncomplete, blinvoiceissued.ErrNoActivePlan,
	blinvoiceissued.ErrPlanLimit, blinvoiceissued.ErrTypeNotAllowed, blinvoiceissued.ErrPosShiftRequired,
	blinvoiceissued.ErrReceiverConflict,
	blinvoicecashregister.ErrRegisterNotFound, blinvoicecashregister.ErrRegisterNotAllowed,
	blinvoicecashregister.ErrRegisterInactive, blinvoicecashregister.ErrNoRegister,
	blinvoicecashregister.ErrShiftOnOtherRegister, blinvoicecashregister.ErrSetupFirst,
	blinvoicecashregister.ErrRegisterBusy, blinvoicecashregister.ErrUserHasOpenShift, // #51
	blinvoicecashregister.ErrSecondShiftNotConfirmed, // #52
}

func isRowError(err error) bool {
	var re rowError
	if errors.As(err, &re) {
		return true
	}
	for _, known := range rowErrors {
		if errors.Is(err, known) {
			return true
		}
	}
	m := strings.ToLower(err.Error())
	return strings.HasPrefix(m, "invalid") || strings.Contains(m, "is required")
}

func rowMessage(err error) string {
	return strings.TrimPrefix(err.Error(), "invalid: ")
}

func allBlank(values map[string]string) bool {
	for _, v := range values {
		if v != "" {
			return false
		}
	}
	return true
}

func joinInts(numbers []int) string {
	sort.Ints(numbers)
	parts := make([]string, len(numbers))
	for i, n := range numbers {
		parts[i] = fmt.Sprint(n)
	}
	return strings.Join(parts, ", ")
}

func invalid(format string, args ...any) error {
	return fmt.Errorf("invalid: "+format, args...)
}
