package blinvoicecustomer

import (
	"database/sql"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strings"
	"time"

	"github.com/milbertk/invsys/bussunessLedger/blinvoicecompany"
	dbmanager "github.com/milbertk/invsys/dataBasesLedger/dbManager"
	"github.com/milbertk/invsys/dataBasesLedger/invoicecustomer"
)

// Exoneration documents of a customer (invsys #41, 2026-12-07). Only for
// companies with electronic invoice (Hacienda). Any member sees them (the
// invoice offers them); only OWNER / MANAGER save them (they change the tax).
//
// Hacienda v4.4 Exoneracion:
//
//	TipoDocumentoEX1   01 Compras autorizadas DGT, 02 Ventas exentas a
//	                   diplomáticos, 03 Ley especial, 04 DGH autorización local
//	                   genérica, 05 Transitorio V, 06 Servicios turísticos ICT,
//	                   07 Transitorio XVII, 08 Zona franca, 09 Servicios
//	                   complementarios exportación, 10 Corporaciones municipales,
//	                   11 DGH autorización local concreta, 99 Otros (+ text 5..100)
//	NumeroDocumento    3..40
//	Articulo, Inciso   optional numbers (up to 6 digits)
//	NombreInstitucion  01..12, 99 (+ text 5..160)
//	FechaEmisionEX     date of the document
//	TarifaExonerada    percentage points exonerated (0.01..13; 13 = all the VAT)

// ErrExonerationNotFound: the exoneration does not exist for this customer.
var ErrExonerationNotFound = errors.New("exoneration not found")

// ErrDuplicateExoneration: the customer already has that document number.
var ErrDuplicateExoneration = errors.New("invalid exoneration: the customer already has a document with this number")

var (
	exonerationTypes        = regexp.MustCompile(`^(0[1-9]|1[01]|99)$`)
	exonerationInstitutions = regexp.MustCompile(`^(0[1-9]|1[0-2]|99)$`)
	costaRicaZone           = time.FixedZone("CST", -6*3600)
)

// ExonerationInput is the body of POST / PUT .../customers/{customerId}/exonerations.
type ExonerationInput struct {
	DocumentType      string   `json:"documentType"`
	DocumentTypeOther string   `json:"documentTypeOther"`
	DocumentNumber    string   `json:"documentNumber"`
	Article           *int     `json:"article"`
	Clause            *int     `json:"clause"`
	Institution       string   `json:"institution"`
	InstitutionOther  string   `json:"institutionOther"`
	IssuedAt          string   `json:"issuedAt"`  // YYYY-MM-DD
	ExpiresOn         string   `json:"expiresOn"` // YYYY-MM-DD ("" = no expiry)
	ExoneratedRate    *float64 `json:"exoneratedRate"`
	Status            string   `json:"status"` // ACTIVE (default) | INACTIVE
}

// ExonerationView is one exoneration document as the screens receive it.
type ExonerationView struct {
	invoicecustomer.CustomerExonerationS
	// Usable: active, not expired and already issued: the invoice offers it.
	Usable bool `json:"usable"`
}

// ExonerationListView is the answer of GET .../customers/{customerId}/exonerations.
type ExonerationListView struct {
	CustomerID   int64             `json:"customerId"`
	Exonerations []ExonerationView `json:"exonerations"`
}

func parseDate(value, name string) (*time.Time, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil, nil
	}
	day, err := time.ParseInLocation("2006-01-02", value, costaRicaZone)
	if err != nil || day.Year() < 1990 || day.Year() > 2100 {
		return nil, badExoneration("%s must be a date YYYY-MM-DD", name)
	}
	return &day, nil
}

// NormalizeExoneration checks an exoneration document (pure, tested).
func NormalizeExoneration(input ExonerationInput, now time.Time) (*invoicecustomer.CustomerExonerationS, error) {
	e := &invoicecustomer.CustomerExonerationS{
		DocumentType:   strings.TrimSpace(input.DocumentType),
		DocumentNumber: cleanText(input.DocumentNumber),
		Institution:    strings.TrimSpace(input.Institution),
		Article:        input.Article,
		Clause:         input.Clause,
		Status:         strings.ToUpper(strings.TrimSpace(input.Status)),
	}
	if !exonerationTypes.MatchString(e.DocumentType) {
		return nil, badExoneration("choose the type of document (01 to 11 or 99)")
	}
	if e.DocumentType == "99" {
		other := cleanText(input.DocumentTypeOther)
		if n := runeCount(other); n < 5 || n > 100 {
			return nil, badExoneration("describe the other type of document (5 to 100 characters)")
		}
		e.DocumentTypeOther = &other
	}
	if n := runeCount(e.DocumentNumber); n < 3 || n > 40 || hasControlChars(e.DocumentNumber) {
		return nil, badExoneration("the document number must have 3 to 40 characters")
	}
	for _, v := range []*int{e.Article, e.Clause} {
		if v != nil && (*v < 0 || *v > 999999) {
			return nil, badExoneration("the article and the clause are numbers of up to 6 digits")
		}
	}
	if !exonerationInstitutions.MatchString(e.Institution) {
		return nil, badExoneration("choose the institution (01 to 12 or 99)")
	}
	if e.Institution == "99" {
		other := cleanText(input.InstitutionOther)
		if n := runeCount(other); n < 5 || n > 160 {
			return nil, badExoneration("write the name of the institution (5 to 160 characters)")
		}
		e.InstitutionOther = &other
	}
	issued, err := parseDate(input.IssuedAt, "issuedAt")
	if err != nil {
		return nil, err
	}
	if issued == nil {
		return nil, badExoneration("write the date of the document")
	}
	if issued.After(now.In(costaRicaZone)) {
		return nil, badExoneration("the date of the document can not be in the future")
	}
	e.IssuedAt = *issued
	if e.ExpiresOn, err = parseDate(input.ExpiresOn, "expiresOn"); err != nil {
		return nil, err
	}
	if e.ExpiresOn != nil && e.ExpiresOn.Before(*issued) {
		return nil, badExoneration("the expiry date is before the date of the document")
	}
	if input.ExoneratedRate == nil {
		return nil, badExoneration("write the exonerated rate (percentage points, 13 = all the VAT)")
	}
	rate := math.Round(*input.ExoneratedRate*100) / 100
	if math.IsNaN(rate) || rate <= 0 || rate > 13 {
		return nil, badExoneration("the exonerated rate must be more than 0 and at most 13")
	}
	e.ExoneratedRate = fmt.Sprintf("%.2f", rate)
	switch e.Status {
	case "":
		e.Status = invoicecustomer.StatusActive
	case invoicecustomer.StatusActive, invoicecustomer.StatusInactive:
	default:
		return nil, badExoneration("status ACTIVE or INACTIVE")
	}
	return e, nil
}

// ExonerationUsable: active, issued and not expired on the day of now
// (Costa Rica). Used by the invoice too.
func ExonerationUsable(e invoicecustomer.CustomerExonerationS, now time.Time) bool {
	if e.Status != invoicecustomer.StatusActive {
		return false
	}
	today := now.In(costaRicaZone)
	day := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, costaRicaZone)
	if e.IssuedAt.After(today) {
		return false
	}
	if e.ExpiresOn != nil {
		expiry := time.Date(e.ExpiresOn.Year(), e.ExpiresOn.Month(), e.ExpiresOn.Day(), 0, 0, 0, 0, costaRicaZone)
		if expiry.Before(day) {
			return false
		}
	}
	return true
}

// checkHaciendaCustomer: the company uses Hacienda and the customer exists.
func checkHaciendaCustomer(companyID string, customerID int64) error {
	mode, err := companyBillingMode(companyID)
	if err != nil {
		return err
	}
	if mode != blinvoicecompany.BillingModeHacienda {
		return badExoneration("exonerations are only for companies with electronic invoice (Hacienda)")
	}
	customer := &invoicecustomer.CustomerS{CustomerID: customerID, CompanyID: companyID}
	if err := customer.Select(); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrCustomerNotFound
		}
		return err
	}
	return nil
}

// BListExonerations returns the exoneration documents of a customer.
func BListExonerations(companyID string, customerID int64) (*ExonerationListView, error) {
	companyID = strings.TrimSpace(companyID)
	if err := checkHaciendaCustomer(companyID, customerID); err != nil {
		return nil, err
	}
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return nil, fmt.Errorf("database connection error: %w", err)
	}
	rows, err := invoicecustomer.SelectExonerations(db, companyID, customerID)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	view := &ExonerationListView{CustomerID: customerID, Exonerations: make([]ExonerationView, 0, len(rows))}
	for _, row := range rows {
		view.Exonerations = append(view.Exonerations, ExonerationView{CustomerExonerationS: row, Usable: ExonerationUsable(row, now)})
	}
	return view, nil
}

// BSaveExoneration creates (exonerationID 0) or updates an exoneration document.
func BSaveExoneration(companyID string, customerID, exonerationID int64, user Requester, input ExonerationInput) (*ExonerationView, error) {
	companyID = strings.TrimSpace(companyID)
	if err := checkHaciendaCustomer(companyID, customerID); err != nil {
		return nil, err
	}
	now := time.Now()
	e, err := NormalizeExoneration(input, now)
	if err != nil {
		return nil, err
	}
	e.CompanyID, e.CustomerID = companyID, customerID
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return nil, fmt.Errorf("database connection error: %w", err)
	}
	if exonerationID == 0 {
		e.CreatedBy = userLabel(user)
		err = e.Insert(db)
	} else {
		e.ExonerationID, e.UpdatedBy = exonerationID, userLabel(user)
		var found bool
		found, err = e.Update(db)
		if err == nil && !found {
			return nil, ErrExonerationNotFound
		}
	}
	if errors.Is(err, invoicecustomer.ErrDuplicateExoneration) {
		return nil, ErrDuplicateExoneration
	}
	if err != nil {
		return nil, err
	}
	return &ExonerationView{CustomerExonerationS: *e, Usable: ExonerationUsable(*e, now)}, nil
}

// badExoneration is a validation error of an exoneration (400).
func badExoneration(format string, args ...any) error {
	return fmt.Errorf("invalid exoneration: "+format, args...)
}
