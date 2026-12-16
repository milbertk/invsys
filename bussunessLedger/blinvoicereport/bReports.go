package blinvoicereport

import (
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/milbertk/invsys/bussunessLedger/blinvoicecashregister"
	"github.com/milbertk/invsys/bussunessLedger/blinvoicecompanyuser"
	dbmanager "github.com/milbertk/invsys/dataBasesLedger/dbManager"
	"github.com/milbertk/invsys/dataBasesLedger/invoicebrand"
	"github.com/milbertk/invsys/dataBasesLedger/invoicecashregister"
	"github.com/milbertk/invsys/dataBasesLedger/invoicecompany"
	"github.com/milbertk/invsys/dataBasesLedger/invoiceissued"
	"github.com/milbertk/invsys/dataBasesLedger/invoicereport"
)

// ErrSetupFirst: the company has no invoicing setup yet.
var ErrSetupFirst = errors.New("complete the Company configuration first")

// company is what the reports need of the company.
type company struct {
	country         string
	haciendaEnabled bool
}

// loadCompany reads the invoicing country (replaced in the tests).
var loadCompany = func(companyID string) (company, error) {
	c := &invoicecompany.InvCompanyS{CompanyID: strings.TrimSpace(companyID)}
	if err := c.Select(); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return company{}, ErrSetupFirst
		}
		return company{}, err
	}
	if c.InvoicingCountry == nil || strings.TrimSpace(*c.InvoicingCountry) == "" {
		return company{}, ErrSetupFirst
	}
	return company{country: strings.ToUpper(strings.TrimSpace(*c.InvoicingCountry)), haciendaEnabled: c.HaciendaEnabled}, nil
}

// BGetReport builds one report. It returns the report and how many rows it
// has (for the tracking).
func BGetReport(companyID, report string, in ReportInput) (any, int, error) {
	companyID = strings.TrimSpace(companyID)
	report = strings.ToUpper(strings.TrimSpace(report))
	o, err := checkInput(report, in)
	if err != nil {
		return nil, 0, err
	}
	c, err := loadCompany(companyID)
	if err != nil {
		return nil, 0, err
	}
	conv := converter{view: o.View, local: localCurrency(c.country)}
	header := Header{
		Report: report, DateFrom: o.DateFrom, DateTo: o.DateTo, View: o.View, LocalCurrency: conv.local,
		Country: c.country, GeneratedAt: time.Now().UTC(), Notes: []string{},
	}
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return nil, 0, fmt.Errorf("database connection error: %w", err)
	}

	switch report {
	case ReportCatalog:
		header.DateFrom, header.DateTo = "", "" // the catalog is not filtered by date
		rows, err := invoicereport.SelectCatalog(db, companyID, o.Status, MaxCatalog)
		if err != nil {
			return nil, 0, err
		}
		if len(rows) > MaxCatalog {
			return nil, 0, invalid("catalog: there are more than %d products; filter by status", MaxCatalog)
		}
		result := buildCatalog(header, o.Status, rows)
		return result, result.Count, nil

	case ReportShifts:
		return shiftsReport(db, companyID, header, o)

	case ReportReceived: // invsys #53
		rows, err := invoicereport.SelectReceivedRows(db, companyID, o.Filter.From, o.Filter.To, receivedStatuses[o.Received], MaxDocuments)
		if err != nil {
			return nil, 0, err
		}
		if len(rows) > MaxDocuments {
			return nil, 0, ErrTooManyDocuments
		}
		result, _, err := buildReceived(header, o.Received, rows, conv)
		if err != nil {
			return nil, 0, err
		}
		return result, result.Count, nil
	case ReportBalance: // invsys #53
		return balanceReport(db, companyID, header, o, conv)
	case ReportFiscalCredits: // invsys #40
		header.View = ViewLocal
		rows, err := invoicereport.SelectFiscalCredits(db, companyID, o.Filter.From, o.Filter.To, MaxDocuments)
		if err != nil {
			return nil, 0, err
		}
		if len(rows) > MaxDocuments {
			return nil, 0, ErrTooManyDocuments
		}
		result, _, err := buildFiscalCredits(header, rows, conv)
		if err != nil {
			return nil, 0, err
		}
		return result, result.Count, nil

	case ReportProductsSold, ReportTopProducts, ReportVat:
		f := o.Filter
		f.SkipRejected = true
		electronicOnly := report == ReportVat && c.country == "CR" && c.haciendaEnabled
		f.ElectronicOnly = electronicOnly
		count, err := invoicereport.CountDocuments(db, companyID, f)
		if err != nil {
			return nil, 0, err
		}
		if count > MaxDocuments {
			return nil, 0, ErrTooManyDocuments
		}
		if report == ReportVat {
			lines, err := invoicereport.SelectTaxLines(db, companyID, f)
			if err != nil {
				return nil, 0, err
			}
			result, err := buildVat(header, electronicOnly, lines, conv)
			if err != nil {
				return nil, 0, err
			}
			if c.country == "CR" { // invsys #40: purchases side
				credits, err := invoicereport.SelectFiscalCredits(db, companyID, o.Filter.From, o.Filter.To, MaxDocuments)
				if err != nil {
					return nil, 0, err
				}
				if len(credits) > MaxDocuments {
					return nil, 0, ErrTooManyDocuments
				}
				fiscal, totals, err := buildFiscalCredits(Header{}, credits, conv)
				if err != nil {
					return nil, 0, err
				}
				counted := 0
				for _, row := range fiscal.Rows {
					if row.Counted == CreditCounted {
						counted++
					}
				}
				result.withPurchases(totals, counted)
			}
			return result, len(result.Rows), nil
		}
		sales, err := invoicereport.SelectProductSales(db, companyID, f)
		if err != nil {
			return nil, 0, err
		}
		top := 0
		if report == ReportTopProducts {
			top = o.Top
		}
		result, err := buildProducts(header, o.RankBy, top, sales, conv)
		if err != nil {
			return nil, 0, err
		}
		rows := 0
		for _, block := range result.Blocks {
			rows += len(block.Rows)
		}
		return result, rows, nil
	}

	// Reports over the documents.
	rows, err := invoicereport.SelectDocumentRows(db, companyID, o.Filter, MaxDocuments)
	if err != nil {
		return nil, 0, err
	}
	if len(rows) > MaxDocuments {
		return nil, 0, ErrTooManyDocuments
	}
	switch report {
	case ReportMovements:
		result, err := buildMovements(header, rows, conv)
		if err != nil {
			return nil, 0, err
		}
		return result, result.Count, nil
	case ReportSummary:
		var payments []invoicereport.PaymentRowS
		if o.GroupBy == GroupPaymentMethod {
			if payments, err = invoicereport.SelectPaymentRows(db, companyID, o.Filter); err != nil {
				return nil, 0, err
			}
		}
		result, err := buildSummary(header, o.GroupBy, rows, payments, conv)
		if err != nil {
			return nil, 0, err
		}
		return result, len(rows), nil
	case ReportTopCustomers:
		result, err := buildTopCustomers(header, o.Top, rows, conv)
		if err != nil {
			return nil, 0, err
		}
		return result, len(rows), nil
	}
	result, err := buildDocuments(header, rows, conv)
	if err != nil {
		return nil, 0, err
	}
	return result, result.Count, nil
}

// shiftsReport reads the shifts of the period (open ones with their totals so far).
func shiftsReport(db dbmanager.Executor, companyID string, header Header, o options) (any, int, error) {
	from, to := o.Filter.From, o.Filter.To
	shifts, err := invoicecashregister.SelectShifts(db, companyID, invoicecashregister.ShiftFilter{
		RegisterID: o.Filter.RegisterID, UserID: o.Filter.UserID, From: &from, To: &to, Limit: MaxShifts,
	})
	if err != nil {
		return nil, 0, err
	}
	limited := len(shifts) >= MaxShifts
	rows := []ShiftRow{}
	// The list comes newest first; the report shows them oldest first.
	for i := len(shifts) - 1; i >= 0; i-- {
		shift := shifts[i]
		if o.Filter.BranchCode != "" && shift.BranchCode != o.Filter.BranchCode {
			continue
		}
		var summary *blinvoicecashregister.ShiftSummary
		if shift.Status == invoicecashregister.ShiftOpen {
			view, err := blinvoicecashregister.BGetShift(companyID, blinvoicecashregister.Requester{Role: "OWNER"}, shift.ShiftID)
			if err != nil {
				return nil, 0, err
			}
			summary = view.LiveSummary
		} else if summary, err = closedSummary(shift.ClosingSummary); err != nil {
			return nil, 0, fmt.Errorf("failed to read the summary of shift %d: %w", shift.ShiftID, err)
		}
		rows = append(rows, shiftRow(shift, summary))
	}
	result, err := buildShifts(header, rows, limited)
	if err != nil {
		return nil, 0, err
	}
	return result, result.Count, nil
}

// UserOption is a user for the filter "Issued by".
type UserOption struct {
	UserID string `json:"userId"`
	Label  string `json:"label"` // "" = unknown (removed) user
	Active bool   `json:"active"`
}

// BranchOption is a branch for the filter.
type BranchOption struct {
	BranchCode string `json:"branchCode"`
	Name       string `json:"name"`
	Status     string `json:"status"`
}

// RegisterOption is a cash register for the filter.
type RegisterOption struct {
	RegisterID   int64  `json:"registerId"`
	Name         string `json:"name"`
	BranchCode   string `json:"branchCode"`
	TerminalCode string `json:"terminalCode"`
	Status       string `json:"status"`
}

// OptionsView is the answer of GET .../invoicing/reports/options.
type OptionsView struct {
	Reports         []string         `json:"reports"`
	Country         string           `json:"country"`
	LocalCurrency   string           `json:"localCurrency"`
	HaciendaEnabled bool             `json:"haciendaEnabled"`
	FullAccess      bool             `json:"fullAccess"` // can see the user permissions report
	MaxDays         int              `json:"maxDays"`
	MaxDocuments    int              `json:"maxDocuments"`
	Users           []UserOption     `json:"users"`
	Branches        []BranchOption   `json:"branches"`
	Registers       []RegisterOption `json:"registers"`
	Systems         []string         `json:"systems"` // other systems that sent documents, for the Origin filter (#43)
	// #44: the brands of the company for the Brand filter (MultiBrand = the
	// company uses brands now; old brands are listed too).
	MultiBrand bool          `json:"multiBrand"`
	Brands     []BrandOption `json:"brands"`
}

// BrandOption is one brand of the Brand filter (#44).
type BrandOption struct {
	BrandID int64  `json:"brandId"`
	Name    string `json:"name"`
	Active  bool   `json:"active"`
}

// BGetReportOptions returns what the filters of the reports offer.
func BGetReportOptions(companyID, role string) (*OptionsView, error) {
	companyID = strings.TrimSpace(companyID)
	c, err := loadCompany(companyID)
	if err != nil {
		return nil, err
	}
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return nil, fmt.Errorf("database connection error: %w", err)
	}
	view := &OptionsView{
		Reports: Reports, Country: c.country, LocalCurrency: localCurrency(c.country), HaciendaEnabled: c.haciendaEnabled,
		FullAccess: blinvoicecompanyuser.IsFullAccessRole(role), MaxDays: MaxDays, MaxDocuments: MaxDocuments,
		Users: []UserOption{}, Branches: []BranchOption{}, Registers: []RegisterOption{}, Systems: []string{},
		Brands: []BrandOption{},
	}
	users, err := invoicereport.SelectUserLabels(db, companyID)
	if err != nil {
		return nil, err
	}
	for _, u := range users {
		view.Users = append(view.Users, UserOption{UserID: u.UserID, Label: u.Label, Active: u.Active})
	}
	sortUsers(view.Users)
	branches, err := invoicecashregister.SelectBranches(db, companyID)
	if err != nil {
		return nil, err
	}
	for _, b := range branches {
		view.Branches = append(view.Branches, BranchOption{BranchCode: b.BranchCode, Name: b.Name, Status: b.Status})
	}
	registers, err := invoicecashregister.SelectRegisters(db, companyID)
	if err != nil {
		return nil, err
	}
	for _, r := range registers {
		view.Registers = append(view.Registers, RegisterOption{RegisterID: r.CashRegisterID, Name: r.Name,
			BranchCode: r.BranchCode, TerminalCode: r.TerminalCode, Status: r.Status})
	}
	if view.Systems, err = invoiceissued.SelectSystems(companyID); err != nil { // #43
		return nil, err
	}
	if view.MultiBrand, err = invoicebrand.SelectMultiBrand(db, companyID); err != nil { // #44
		return nil, err
	}
	brands, err := invoicebrand.SelectBrands(db, companyID)
	if err != nil {
		return nil, err
	}
	for _, b := range brands {
		view.Brands = append(view.Brands, BrandOption{BrandID: b.BrandID, Name: b.Name, Active: b.Active})
	}
	return view, nil
}

// sortUsers: active users first, then by label (unknown last) (pure, tested).
func sortUsers(users []UserOption) {
	less := func(a, b UserOption) bool {
		if a.Active != b.Active {
			return a.Active
		}
		if (a.Label == "") != (b.Label == "") {
			return a.Label != ""
		}
		if la, lb := strings.ToLower(a.Label), strings.ToLower(b.Label); la != lb {
			return la < lb
		}
		return a.UserID < b.UserID
	}
	sort.Slice(users, func(i, j int) bool { return less(users[i], users[j]) })
}

// balanceReport reads the three parts of the balance (invsys #53): the sales
// (categories SALE / EXPORT), the received documents and the purchase
// invoices (category PURCHASE), each with its filter.
func balanceReport(db dbmanager.Executor, companyID string, header Header, o options, conv converter) (any, int, error) {
	salesFilter := invoicereport.ReportFilter{From: o.Filter.From, To: o.Filter.To, Categories: []string{"SALE", "EXPORT"},
		HaciendaIn: issuedStatuses[o.Sales]}
	sales, err := invoicereport.SelectDocumentRows(db, companyID, salesFilter, MaxDocuments)
	if err != nil {
		return nil, 0, err
	}
	purchaseFilter := invoicereport.ReportFilter{From: o.Filter.From, To: o.Filter.To, Categories: []string{"PURCHASE"},
		HaciendaIn: issuedStatuses[o.Purchases]}
	purchases, err := invoicereport.SelectDocumentRows(db, companyID, purchaseFilter, MaxDocuments)
	if err != nil {
		return nil, 0, err
	}
	received, err := invoicereport.SelectReceivedRows(db, companyID, o.Filter.From, o.Filter.To, receivedStatuses[o.Received], MaxDocuments)
	if err != nil {
		return nil, 0, err
	}
	if len(sales) > MaxDocuments || len(purchases) > MaxDocuments || len(received) > MaxDocuments {
		return nil, 0, ErrTooManyDocuments
	}
	result, err := buildBalance(header, o, sales, purchases, received, conv)
	if err != nil {
		return nil, 0, err
	}
	return result, result.Count, nil
}
