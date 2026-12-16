package blinvoicebrand

import (
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"net/mail"
	"regexp"
	"strings"

	"github.com/milbertk/invsys/bussunessLedger/blinvoicecompany"
	dbmanager "github.com/milbertk/invsys/dataBasesLedger/dbManager"
	"github.com/milbertk/invsys/dataBasesLedger/invoicebrand"
	"github.com/milbertk/invsys/dataBasesLedger/invoicecompany"
)

// Brands of one company (invsys #44, 2026-12-09).
//
// One legal identification number invoices from ONE company of Aleph
// Invoicing. Its other brands (trade names) are kept here: each brand has its
// name (NombreComercial of the XML, the PDF, the ticket and the e-mail), an
// optional e-mail (the answers of the customers go there) and phone, and its
// own logo. The Hacienda configuration, the key, the consecutive numbers, the
// plan and the reports stay the company's.
//
// "Multi-brand" (off by default) turns them on: the document form shows
// "Brand", every branch can have a default brand (the point of sale and the
// registers of the branch use it) and other systems can send brandId. Without
// a brand a document is of the company itself, as before. Any member reads
// the brands (the form offers them); OWNER / MANAGER change them.

var (
	// ErrBrandNotFound: the brand does not exist in the company.
	ErrBrandNotFound = errors.New("brand not found")
	// ErrLogoNotFound: the logo does not exist in the company.
	ErrLogoNotFound = errors.New("brand logo not found")
	// ErrNoInvoicing: the company has no Aleph Invoicing setup yet.
	ErrNoInvoicing = errors.New("complete the Company configuration first")
	// ErrDuplicateName: another brand of the company has the same name.
	ErrDuplicateName = errors.New("invalid name: the company already has a brand with this name")
	// ErrMultiBrandOff: a brand was chosen but the company does not use brands.
	ErrMultiBrandOff = errors.New("invalid brandId: turn on Multi-brand in Brands first")
	// ErrBrandInactive: the brand chosen is turned off.
	ErrBrandInactive = errors.New("invalid brandId: the brand is turned off (Brands)")
	// ErrBrandActivityInactive (invsys #46): the activity of the brand is no
	// longer an active activity of the company (nothing is issued).
	ErrBrandActivityInactive = errors.New("invalid brand: its economic activity is no longer active in Company configuration; choose another one in Brands")
)

const (
	maxNameLength  = 80 // Hacienda NombreComercial
	minNameLength  = 3
	maxEmailLength = 160
	// MaxLogoBytes: the same limit as the company logo (300 KB).
	MaxLogoBytes = blinvoicecompany.MaxLogoBytes
)

var phonePattern = regexp.MustCompile(`^[0-9]{8,20}$`)

func invalid(format string, args ...any) error {
	return fmt.Errorf("invalid "+format, args...)
}

// BrandInput is the body of POST / PUT .../invoicing/brands[/{brandId}].
type BrandInput struct {
	Name   string `json:"name"`
	Email  string `json:"email"`  // "" = the company's
	Phone  string `json:"phone"`  // digits ("" = the company's)
	Active *bool  `json:"active"` // nil = true
	// invsys #46: one of the active economic activities of the company
	// ("" = the default activity of the company).
	ActivityCode string `json:"activityCode"`
}

// SettingsInput is the body of PUT .../invoicing/brands/settings.
type SettingsInput struct {
	MultiBrand *bool `json:"multiBrand"`
}

// BranchBrandInput is one branch of PUT .../invoicing/brands/branches.
type BranchBrandInput struct {
	BranchID int64  `json:"branchId"`
	BrandID  *int64 `json:"brandId"` // null = the company itself
}

// BranchBrandsInput is the body of PUT .../invoicing/brands/branches.
type BranchBrandsInput struct {
	Branches []BranchBrandInput `json:"branches"`
}

// LogoUpload is the image sent for a brand.
type LogoUpload struct {
	FileName string
	Data     []byte
}

// BrandsView is the answer of GET .../invoicing/brands.
type BrandsView struct {
	MultiBrand bool                        `json:"multiBrand"`
	Company    string                      `json:"company"` // the company's own trade name (no brand)
	Brands     []invoicebrand.BrandS       `json:"brands"`
	Branches   []invoicebrand.BranchBrandS `json:"branches"`
	// invsys #46: the active economic activities of the company (the brand
	// form chooses one; empty for a company without electronic invoice).
	Activities []ActivityOption `json:"activities"`
}

// ActivityOption is one economic activity a brand can use (invsys #46).
type ActivityOption struct {
	Code        string `json:"code"`
	Description string `json:"description"`
	IsDefault   bool   `json:"isDefault"`
}

// activityPattern: the same rule as Company configuration and the database.
var activityPattern = regexp.MustCompile(`^[0-9][0-9.]{3,9}$`)

// companyActivities returns the active economic activities of the company.
func companyActivities(companyID string) ([]ActivityOption, error) {
	rows, err := invoicecompany.SelectActivities(strings.TrimSpace(companyID), false)
	if err != nil {
		return nil, err
	}
	list := []ActivityOption{}
	for _, a := range rows {
		option := ActivityOption{Code: strings.TrimSpace(a.ActivityCode), IsDefault: a.IsDefault}
		if a.Description != nil {
			option.Description = strings.TrimSpace(*a.Description)
		}
		list = append(list, option)
	}
	return list, nil
}

// checkBrandActivity: the activity of a brand must be an active activity of
// the company (invsys #46).
func checkBrandActivity(companyID string, b *invoicebrand.BrandS) error {
	if b.ActivityCode == nil {
		return nil
	}
	activities, err := companyActivities(companyID)
	if err != nil {
		return err
	}
	for _, a := range activities {
		if a.Code == *b.ActivityCode {
			return nil
		}
	}
	return invalid("activityCode: %s is not an active economic activity of the company (Company configuration)", *b.ActivityCode)
}

func cleanText(value string) string {
	return strings.Join(strings.Fields(value), " ")
}

func hasControlChars(value string) bool {
	for _, r := range value {
		if r < 32 || r == 127 {
			return true
		}
	}
	return false
}

// NormalizeBrand checks the input and returns the row to save (pure, tested).
func NormalizeBrand(input BrandInput) (*invoicebrand.BrandS, error) {
	b := &invoicebrand.BrandS{Active: true}
	b.Name = cleanText(input.Name)
	n := len([]rune(b.Name))
	if n < minNameLength || n > maxNameLength || hasControlChars(b.Name) {
		return nil, invalid("name: the trade name has %d to %d characters", minNameLength, maxNameLength)
	}
	if email := strings.TrimSpace(input.Email); email != "" {
		address, err := mail.ParseAddress(email)
		if err != nil || address.Address != email || len(email) > maxEmailLength {
			return nil, invalid("email: write one e-mail address (maximum %d characters)", maxEmailLength)
		}
		b.Email = &email
	}
	if phone := strings.Join(strings.Fields(input.Phone), ""); phone != "" {
		phone = strings.NewReplacer("-", "", "(", "", ")", "", "+", "").Replace(phone)
		if !phonePattern.MatchString(phone) {
			return nil, invalid("phone: only digits, 8 to 20")
		}
		b.Phone = &phone
	}
	if input.Active != nil {
		b.Active = *input.Active
	}
	if code := strings.TrimSpace(input.ActivityCode); code != "" { // invsys #46
		if !activityPattern.MatchString(code) {
			return nil, invalid("activityCode: use the code of one of the economic activities of the company")
		}
		b.ActivityCode = &code
	}
	return b, nil
}

// ValidateLogo returns the content type of the image (PNG or JPEG, max 300
// KB; pure, tested).
func ValidateLogo(upload *LogoUpload) (string, error) {
	if upload == nil || len(upload.Data) == 0 {
		return "", invalid("logo: send a PNG or JPEG image")
	}
	if len(upload.Data) > MaxLogoBytes {
		return "", invalid("logo: the image is too big (max 300 KB)")
	}
	switch contentType := http.DetectContentType(upload.Data); contentType {
	case "image/png", "image/jpeg":
		return contentType, nil
	default:
		return "", invalid("logo: use a PNG or JPEG image")
	}
}

func companyName(companyID string) string {
	config := invoicecompany.HaciendaConfigS{CompanyID: companyID}
	if err := config.Select(); err == nil {
		if config.CommercialName != nil && strings.TrimSpace(*config.CommercialName) != "" {
			return strings.TrimSpace(*config.CommercialName)
		}
		return strings.TrimSpace(config.LegalName)
	}
	company := &invoicecompany.InvCompanyS{CompanyID: companyID}
	if err := company.Select(); err == nil {
		return strings.TrimSpace(company.CompanyName)
	}
	return ""
}

// BGetBrands returns the switch, the brands and the default brand of each
// branch.
func BGetBrands(companyID string) (*BrandsView, error) {
	companyID = strings.TrimSpace(companyID)
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return nil, fmt.Errorf("database connection error: %w", err)
	}
	multi, err := invoicebrand.SelectMultiBrand(db, companyID)
	if err != nil {
		return nil, err
	}
	brands, err := invoicebrand.SelectBrands(db, companyID)
	if err != nil {
		return nil, err
	}
	branches, err := invoicebrand.SelectBranchBrands(db, companyID)
	if err != nil {
		return nil, err
	}
	activities, err := companyActivities(companyID)
	if err != nil {
		return nil, err
	}
	return &BrandsView{MultiBrand: multi, Company: companyName(companyID), Brands: brands, Branches: branches,
		Activities: activities}, nil
}

// BSaveSettings turns Multi-brand on or off (the brands are kept).
func BSaveSettings(companyID string, input SettingsInput) (*BrandsView, error) {
	if input.MultiBrand == nil {
		return nil, invalid("settings: multiBrand is required (true or false)")
	}
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return nil, fmt.Errorf("database connection error: %w", err)
	}
	found, err := invoicebrand.UpdateMultiBrand(db, companyID, *input.MultiBrand)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, ErrNoInvoicing
	}
	return BGetBrands(companyID)
}

func requireCompany(companyID string) error {
	company := &invoicecompany.InvCompanyS{CompanyID: strings.TrimSpace(companyID)}
	if err := company.Select(); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNoInvoicing
		}
		return err
	}
	return nil
}

// BCreateBrand adds a brand to the company.
func BCreateBrand(companyID string, input BrandInput) (*invoicebrand.BrandS, error) {
	b, err := NormalizeBrand(input)
	if err != nil {
		return nil, err
	}
	if err := requireCompany(companyID); err != nil {
		return nil, err
	}
	if err := checkBrandActivity(companyID, b); err != nil {
		return nil, err
	}
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return nil, fmt.Errorf("database connection error: %w", err)
	}
	b.CompanyID = strings.TrimSpace(companyID)
	if err := b.Insert(db); err != nil {
		if errors.Is(err, invoicebrand.ErrDuplicateName) {
			return nil, ErrDuplicateName
		}
		return nil, err
	}
	return b, nil
}

// BUpdateBrand saves name, e-mail, phone, active and (#46) the economic
// activity of a brand.
func BUpdateBrand(companyID string, brandID int64, input BrandInput) (*invoicebrand.BrandS, error) {
	b, err := NormalizeBrand(input)
	if err != nil {
		return nil, err
	}
	if err := checkBrandActivity(companyID, b); err != nil {
		return nil, err
	}
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return nil, fmt.Errorf("database connection error: %w", err)
	}
	b.BrandID, b.CompanyID = brandID, strings.TrimSpace(companyID)
	if err := b.Update(db); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrBrandNotFound
		}
		if errors.Is(err, invoicebrand.ErrDuplicateName) {
			return nil, ErrDuplicateName
		}
		return nil, err
	}
	return b, nil
}

// BSaveLogo saves a new logo for the brand (the documents issued before keep
// their logo), or removes it with remove = true (the company logo is used).
func BSaveLogo(companyID string, brandID int64, upload *LogoUpload, remove bool) (*invoicebrand.BrandS, error) {
	companyID = strings.TrimSpace(companyID)
	contentType := ""
	if !remove {
		var err error
		if contentType, err = ValidateLogo(upload); err != nil {
			return nil, err
		}
	}
	brand := &invoicebrand.BrandS{BrandID: brandID, CompanyID: companyID}
	err := dbmanager.WithTx(func(tx *sql.Tx) error {
		if err := brand.Select(tx); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrBrandNotFound
			}
			return err
		}
		if remove {
			return invoicebrand.ClearLogo(tx, companyID, brandID)
		}
		var fileName *string
		if name := cleanText(upload.FileName); name != "" {
			if len([]rune(name)) > 200 {
				name = string([]rune(name)[:200])
			}
			fileName = &name
		}
		logo := &invoicebrand.LogoS{CompanyID: companyID, BrandID: brandID, ContentType: contentType, FileName: fileName, Data: upload.Data}
		return logo.InsertLogo(tx)
	})
	if err != nil {
		return nil, err
	}
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return nil, fmt.Errorf("database connection error: %w", err)
	}
	if err := brand.Select(db); err != nil {
		return nil, err
	}
	return brand, nil
}

// BGetLogo returns one logo of the company (also an old one: a document
// prints the logo it was issued with).
func BGetLogo(companyID string, logoID int64) (*invoicebrand.LogoS, error) {
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return nil, fmt.Errorf("database connection error: %w", err)
	}
	logo, err := invoicebrand.SelectLogo(db, companyID, logoID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrLogoNotFound
		}
		return nil, err
	}
	return logo, nil
}

// BSaveBranchBrands sets the default brand of the branches sent (null = the
// company itself). Only brands of the company; a turned off brand can not be
// chosen.
func BSaveBranchBrands(companyID string, input BranchBrandsInput) (*BrandsView, error) {
	companyID = strings.TrimSpace(companyID)
	if len(input.Branches) == 0 || len(input.Branches) > 1000 {
		return nil, invalid("branches: send 1 to 1000 branches")
	}
	err := dbmanager.WithTx(func(tx *sql.Tx) error {
		brands, err := invoicebrand.SelectBrands(tx, companyID)
		if err != nil {
			return err
		}
		active := map[int64]bool{}
		for _, b := range brands {
			active[b.BrandID] = b.Active
		}
		for _, branch := range input.Branches {
			if branch.BrandID != nil {
				isActive, ok := active[*branch.BrandID]
				if !ok {
					return ErrBrandNotFound
				}
				if !isActive {
					return ErrBrandInactive
				}
			}
			found, err := invoicebrand.UpdateBranchBrand(tx, companyID, branch.BranchID, branch.BrandID)
			if err != nil {
				return err
			}
			if !found {
				return invalid("branchId: branch %d is not of the company", branch.BranchID)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return BGetBrands(companyID)
}

// Snapshot is the brand of a document as it was when the document was made
// (saved in the column parties: the PDF, the ticket and the e-mail use it
// later, even if the brand changes).
type Snapshot struct {
	BrandID int64  `json:"brandId"`
	Name    string `json:"name"`
	Email   string `json:"email,omitempty"`
	Phone   string `json:"phone,omitempty"`
	LogoID  *int64 `json:"logoId,omitempty"`
	// invsys #46: the economic activity of the brand ("" = the default of
	// the company). Notes and cancellations keep it with the brand.
	ActivityCode string `json:"activityCode,omitempty"`
}

// SnapshotOf returns the snapshot of a brand row (pure).
func SnapshotOf(b invoicebrand.BrandS) *Snapshot {
	s := &Snapshot{BrandID: b.BrandID, Name: b.Name, LogoID: b.LogoID}
	if b.Email != nil {
		s.Email = *b.Email
	}
	if b.Phone != nil {
		s.Phone = *b.Phone
	}
	if b.ActivityCode != nil {
		s.ActivityCode = strings.TrimSpace(*b.ActivityCode)
	}
	return s
}

// activeSnapshot (invsys #46): the snapshot of a brand chosen for a new
// document; its activity must still be an active activity of the company.
func activeSnapshot(companyID string, b invoicebrand.BrandS) (*Snapshot, error) {
	if err := checkBrandActivity(companyID, &b); err != nil {
		if strings.HasPrefix(err.Error(), "invalid") {
			// No brand name: the reason of a failed issue goes to the tracking.
			return nil, fmt.Errorf("%w (activity %s)", ErrBrandActivityInactive, *b.ActivityCode)
		}
		return nil, err
	}
	return SnapshotOf(b), nil
}

// ResolveForDocument chooses the brand of a new document (nil = the company
// itself):
//   - brandId sent: the company must use brands and the brand must be on;
//   - otherwise, with Multi-brand on: the default brand of the branch of the
//     cash register (when it is on);
//   - otherwise none.
func ResolveForDocument(companyID string, requested *int64, registerID *int64) (*Snapshot, error) {
	companyID = strings.TrimSpace(companyID)
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return nil, fmt.Errorf("database connection error: %w", err)
	}
	multi, err := invoicebrand.SelectMultiBrand(db, companyID)
	if err != nil {
		return nil, err
	}
	if requested != nil && *requested > 0 {
		if !multi {
			return nil, ErrMultiBrandOff
		}
		brand := &invoicebrand.BrandS{BrandID: *requested, CompanyID: companyID}
		if err := brand.Select(db); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil, invalid("brandId: the brand does not exist in the company (Brands)")
			}
			return nil, err
		}
		if !brand.Active {
			return nil, ErrBrandInactive
		}
		return activeSnapshot(companyID, *brand)
	}
	if !multi || registerID == nil {
		return nil, nil
	}
	brandID, err := invoicebrand.DefaultBrandOfRegister(db, companyID, *registerID)
	if err != nil || brandID == nil {
		return nil, err
	}
	brand := &invoicebrand.BrandS{BrandID: *brandID, CompanyID: companyID}
	if err := brand.Select(db); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	if !brand.Active {
		return nil, nil
	}
	return activeSnapshot(companyID, *brand)
}
