package blinvoicecompany

import (
	"database/sql"
	"errors"
	"fmt"
	"net/mail"
	"regexp"
	"strings"
	"time"

	"github.com/milbertk/invsys/bussunessLedger/blcrlocation"
	dbmanager "github.com/milbertk/invsys/dataBasesLedger/dbManager"
	"github.com/milbertk/invsys/dataBasesLedger/invoicecashregister"
	"github.com/milbertk/invsys/dataBasesLedger/invoicecompany"
	emailnotifier "github.com/milbertk/invsys/shared"
)

// HaciendaInput is what the Costa Rica step of the wizard sends (the "data"
// part of the multipart form). The economic activities have their own
// endpoint (invsys #3, bActivities.go). Secrets are optional (invsys #5: also on
// the first save): empty = keep the saved one, or none yet.
type HaciendaInput struct {
	Environment          string  `json:"environment"`        // SANDBOX | PRODUCTION
	IdentificationType   string  `json:"identificationType"` // 01 física, 02 jurídica, 03 DIMEX, 04 NITE
	IdentificationNumber string  `json:"identificationNumber"`
	LegalName            string  `json:"legalName"`
	CommercialName       *string `json:"commercialName"`
	BranchCode           string  `json:"branchCode"`   // default 001
	TerminalCode         string  `json:"terminalCode"` // default 00001
	ProvinceCode         string  `json:"provinceCode"`
	CantonCode           string  `json:"cantonCode"`
	DistrictCode         string  `json:"districtCode"`
	OtherAddress         string  `json:"otherAddress"`
	Email                string  `json:"email"`
	Phone                *string `json:"phone"`
	AtvUsername          *string `json:"atvUsername"`
	AtvPassword          string  `json:"atvPassword"` // empty = keep
	P12Pin               string  `json:"p12Pin"`      // required with a new P12 file; alone = change the PIN
}

// P12Upload is the .p12 file sent with the form (nil = keep the saved one).
type P12Upload struct {
	FileName string
	Data     []byte
}

// MaxP12Bytes: a Hacienda P12 is a few KB; this limit protects the server.
const MaxP12Bytes = 64 * 1024

var (
	digitsOnly       = regexp.MustCompile(`^[0-9]+$`)
	activityPattern  = regexp.MustCompile(`^[0-9][0-9.]{3,9}$`)
	branchPattern    = regexp.MustCompile(`^[0-9]{3}$`)
	terminalPattern  = regexp.MustCompile(`^[0-9]{5}$`)
	provincePattern  = regexp.MustCompile(`^[1-7]$`)
	twoDigitsPattern = regexp.MustCompile(`^[0-9]{2}$`)
	phonePattern     = regexp.MustCompile(`^[0-9]{8,20}$`)
)

// identificationLengths: digits allowed for each Hacienda identification type.
var identificationLengths = map[string][]int{
	"01": {9},      // cédula física
	"02": {10},     // cédula jurídica
	"03": {11, 12}, // DIMEX
	"04": {10},     // NITE
}

func cleanText(value string) string {
	return strings.Join(strings.Fields(value), " ")
}

func cleanOptional(value *string) *string {
	if value == nil {
		return nil
	}
	v := cleanText(*value)
	if v == "" {
		return nil
	}
	return &v
}

func runeCount(value string) int { return len([]rune(value)) }

// padCode turns "1" into "01" for canton / district codes typed without zero.
func padCode(value string, size int) string {
	value = strings.TrimSpace(value)
	if value != "" && digitsOnly.MatchString(value) && len(value) < size {
		value = strings.Repeat("0", size-len(value)) + value
	}
	return value
}

// ValidateHaciendaInput normalizes and checks the Costa Rica data (pure, tested).
func ValidateHaciendaInput(input *HaciendaInput) error {
	input.Environment = strings.ToUpper(strings.TrimSpace(input.Environment))
	if input.Environment == "" {
		input.Environment = "SANDBOX"
	}
	if input.Environment != "SANDBOX" && input.Environment != "PRODUCTION" {
		return errors.New("invalid environment: use SANDBOX or PRODUCTION")
	}

	input.IdentificationType = padCode(input.IdentificationType, 2)
	lengths, ok := identificationLengths[input.IdentificationType]
	if !ok {
		return errors.New("invalid identificationType: use 01 (física), 02 (jurídica), 03 (DIMEX) or 04 (NITE)")
	}
	input.IdentificationNumber = strings.NewReplacer("-", "", " ", "").Replace(strings.TrimSpace(input.IdentificationNumber))
	if !digitsOnly.MatchString(input.IdentificationNumber) {
		return errors.New("invalid identificationNumber: digits only, without dashes")
	}
	validLength := false
	for _, n := range lengths {
		if len(input.IdentificationNumber) == n {
			validLength = true
		}
	}
	if !validLength {
		return fmt.Errorf("invalid identificationNumber: type %s needs %v digits", input.IdentificationType, lengths)
	}

	input.LegalName = cleanText(input.LegalName)
	if input.LegalName == "" {
		return errors.New("legalName is required")
	}
	if runeCount(input.LegalName) > 100 {
		return errors.New("invalid legalName: maximum 100 characters")
	}
	input.CommercialName = cleanOptional(input.CommercialName)
	if input.CommercialName != nil && runeCount(*input.CommercialName) > 80 {
		return errors.New("invalid commercialName: maximum 80 characters")
	}

	input.BranchCode = strings.TrimSpace(input.BranchCode)
	if input.BranchCode == "" {
		input.BranchCode = "001"
	}
	input.BranchCode = padCode(input.BranchCode, 3)
	if !branchPattern.MatchString(input.BranchCode) {
		return errors.New("invalid branchCode: 3 digits, e.g. 001")
	}
	input.TerminalCode = strings.TrimSpace(input.TerminalCode)
	if input.TerminalCode == "" {
		input.TerminalCode = "00001"
	}
	input.TerminalCode = padCode(input.TerminalCode, 5)
	if !terminalPattern.MatchString(input.TerminalCode) {
		return errors.New("invalid terminalCode: 5 digits, e.g. 00001")
	}

	input.ProvinceCode = strings.TrimSpace(input.ProvinceCode)
	if !provincePattern.MatchString(input.ProvinceCode) {
		return errors.New("invalid provinceCode: 1 to 7")
	}
	input.CantonCode = padCode(input.CantonCode, 2)
	if !twoDigitsPattern.MatchString(input.CantonCode) || input.CantonCode == "00" {
		return errors.New("invalid cantonCode: 2 digits, e.g. 01")
	}
	input.DistrictCode = padCode(input.DistrictCode, 2)
	if !twoDigitsPattern.MatchString(input.DistrictCode) || input.DistrictCode == "00" {
		return errors.New("invalid districtCode: 2 digits, e.g. 01")
	}
	// The combination must exist in Hacienda's location table (invsys #6).
	if err := blcrlocation.Validate(input.ProvinceCode, input.CantonCode, input.DistrictCode); err != nil {
		return err
	}
	input.OtherAddress = cleanText(input.OtherAddress)
	if input.OtherAddress == "" {
		return errors.New("otherAddress is required (exact address: otras señas)")
	}
	if runeCount(input.OtherAddress) > 250 {
		return errors.New("invalid otherAddress: maximum 250 characters")
	}

	input.Email = strings.ToLower(strings.TrimSpace(input.Email))
	if input.Email == "" {
		return errors.New("email is required")
	}
	if addr, err := mail.ParseAddress(input.Email); err != nil || addr.Address != input.Email || len(input.Email) > 160 {
		return errors.New("invalid email")
	}
	if input.Phone != nil {
		phone := strings.NewReplacer("-", "", " ", "", "+", "").Replace(*input.Phone)
		if phone == "" {
			input.Phone = nil
		} else if !phonePattern.MatchString(phone) {
			return errors.New("invalid phone: 8 to 20 digits")
		} else {
			input.Phone = &phone
		}
	}

	input.AtvUsername = cleanOptional(input.AtvUsername)
	if input.AtvUsername != nil && (strings.Contains(*input.AtvUsername, " ") || runeCount(*input.AtvUsername) > 120) {
		return errors.New("invalid atvUsername: no spaces, maximum 120 characters")
	}
	if len(input.AtvPassword) > 200 {
		return errors.New("invalid atvPassword: too long")
	}
	if len(input.P12Pin) > 100 {
		return errors.New("invalid p12Pin: too long")
	}
	return nil
}

// HaciendaSaveResult is the answer of the save (no secrets).
type HaciendaSaveResult struct {
	Setup       *SetupView `json:"setup"`
	P12Replaced bool       `json:"p12Replaced"`
	PinChanged  bool       `json:"pinChanged"`
	PasswordSet bool       `json:"passwordSet"`
	Environment string     `json:"environment"`
}

// BSaveHaciendaConfig saves the Costa Rica data. The P12 is checked with its
// PIN BEFORE saving (subject and expiry are read from it); secrets are
// stored only encrypted. The P12, its PIN and the ATV password are OPTIONAL:
// the company data can be saved first and the key added later
// (PUT .../hacienda/p12, invsys #5); GET setup then lists what is missing.
func BSaveHaciendaConfig(companyID string, input HaciendaInput, upload *P12Upload) (*HaciendaSaveResult, error) {
	companyID = strings.TrimSpace(companyID)
	if err := ValidateHaciendaInput(&input); err != nil {
		return nil, err
	}
	if _, err := requireCountry(companyID, CountryCostaRica); err != nil {
		return nil, err
	}
	if err := identificationFree(companyID, input.IdentificationNumber, true); err != nil { // #44
		return nil, err
	}
	if err := emailnotifier.EncryptionKeyReady(); err != nil {
		return nil, fmt.Errorf("server configuration error: %w", err)
	}

	config, result, err := prepareHaciendaConfig(companyID, input, upload)
	if err != nil {
		return nil, err
	}

	err = dbmanager.WithTx(func(tx *sql.Tx) error {
		if _, err := copyCompany(tx, companyID); err != nil { // refresh the copy
			return err
		}
		return config.Upsert(tx)
	})
	if err != nil {
		return nil, err
	}

	setup, err := BGetSetupStatus(companyID)
	if err != nil {
		return nil, err
	}
	result.Setup = setup
	return result, nil
}

// loadHaciendaConfig returns the saved row (exists=false when never saved).
func loadHaciendaConfig(companyID string) (invoicecompany.HaciendaConfigS, bool, error) {
	current := invoicecompany.HaciendaConfigS{CompanyID: companyID}
	if err := current.Select(); err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			return current, false, err
		}
		return invoicecompany.HaciendaConfigS{CompanyID: companyID}, false, nil
	}
	return current, true, nil
}

// prepareHaciendaConfig builds the row to save from a VALIDATED input: the
// saved secrets are kept when the screen does not send new ones (invsys #5:
// shared by the Hacienda save and the company configuration save). Nothing
// is written here.
// identificationFree refuses an identification number that another company
// of Aleph Invoicing already uses to invoice (invsys #44): two companies with
// the same number would repeat consecutive numbers and keys in Hacienda and
// split the VAT reports. electronic = this company sends to Hacienda.
func identificationFree(companyID, identification string, electronic bool) error {
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return fmt.Errorf("database connection error: %w", err)
	}
	used, err := invoicecompany.OtherCompanyUsesIdentification(db, companyID, identification, electronic)
	if err != nil {
		return err
	}
	if used {
		return ErrIdentificationInUse
	}
	return nil
}

func prepareHaciendaConfig(companyID string, input HaciendaInput, upload *P12Upload) (invoicecompany.HaciendaConfigS, *HaciendaSaveResult, error) {
	current, exists, err := loadHaciendaConfig(companyID)
	if err != nil {
		return current, nil, err
	}

	config := current
	config.CompanyID = companyID
	config.Environment = input.Environment
	config.IdentificationType = input.IdentificationType
	config.IdentificationNumber = input.IdentificationNumber
	config.LegalName = input.LegalName
	config.CommercialName = input.CommercialName
	config.BranchCode = input.BranchCode
	config.TerminalCode = input.TerminalCode
	// invsys #26: the branch and terminal belong to the default cash register
	// (Cash registers screen); the configuration keeps a copy of them.
	if code, terminal, ok, err := defaultRegisterCodes(companyID); err != nil {
		return current, nil, err
	} else if ok {
		config.BranchCode, config.TerminalCode = code, terminal
	}
	config.ProvinceCode = input.ProvinceCode
	config.CantonCode = input.CantonCode
	config.DistrictCode = input.DistrictCode
	config.OtherAddress = input.OtherAddress
	config.Email = input.Email
	config.Phone = input.Phone
	config.AtvUsername = input.AtvUsername

	result := &HaciendaSaveResult{Environment: input.Environment}

	// ATV API password: empty = keep.
	if input.AtvPassword != "" {
		enc, err := emailnotifier.EncryptSecret(input.AtvPassword)
		if err != nil {
			return config, nil, fmt.Errorf("failed to protect the ATV password: %w", err)
		}
		config.AtvPasswordEnc = &enc
		result.PasswordSet = true
	}

	if err := applyP12(&config, exists, input.P12Pin, upload, result); err != nil {
		return config, nil, err
	}
	return config, result, nil
}

// applyP12 puts a new P12 file (with its PIN) or a new PIN for the saved file
// into config. Nothing sent = keep the saved key. The file is opened with the
// PIN and an expired certificate is refused, BEFORE anything is saved.
func applyP12(config *invoicecompany.HaciendaConfigS, exists bool, pin string, upload *P12Upload, result *HaciendaSaveResult) error {
	var p12Data []byte
	switch {
	case upload != nil && len(upload.Data) > 0:
		if pin == "" {
			return errors.New("p12Pin is required with a new P12 file")
		}
		if len(upload.Data) > MaxP12Bytes {
			return errors.New("invalid P12: the file is too big")
		}
		p12Data = upload.Data
		name := cleanText(upload.FileName)
		if runeCount(name) > 200 {
			name = string([]rune(name)[:200])
		}
		if name == "" {
			name = "certificate.p12"
		}
		config.P12FileName = &name
		result.P12Replaced = true
	case pin != "":
		if !exists || config.P12FileEnc == nil || *config.P12FileEnc == "" {
			return errors.New("invalid P12: upload the P12 file together with its PIN")
		}
		data, err := emailnotifier.DecryptBytes(*config.P12FileEnc)
		if err != nil {
			return fmt.Errorf("failed to read the saved P12: %w", err)
		}
		p12Data = data
		result.PinChanged = true
	}

	if p12Data == nil {
		return nil // keep the saved key (or none yet)
	}
	info, err := ReadP12(p12Data, pin)
	if err != nil {
		return err
	}
	if !info.ValidUntil.After(time.Now()) {
		// invsys #9: typed error, so the screen gets the code and the date.
		return &P12ExpiredError{ValidUntil: info.ValidUntil}
	}
	fileEnc, err := emailnotifier.EncryptBytes(p12Data)
	if err != nil {
		return fmt.Errorf("failed to protect the P12 file: %w", err)
	}
	pinEnc, err := emailnotifier.EncryptSecret(pin)
	if err != nil {
		return fmt.Errorf("failed to protect the P12 PIN: %w", err)
	}
	now := time.Now()
	validUntil := info.ValidUntil
	subject := info.Subject
	config.P12FileEnc = &fileEnc
	config.P12PinEnc = &pinEnc
	config.P12Subject = &subject
	config.P12ValidUntil = &validUntil
	if result.P12Replaced {
		config.P12UploadedAt = &now
	}
	return nil
}

// defaultRegisterCodes returns the branch and terminal of the default cash
// register (invsys #26); ok=false when the company has none yet (the first
// register is then made from the configuration codes).
func defaultRegisterCodes(companyID string) (branchCode, terminalCode string, ok bool, err error) {
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return "", "", false, fmt.Errorf("database connection error: %w", err)
	}
	register, err := invoicecashregister.SelectDefaultRegister(db, companyID)
	if err != nil || register == nil {
		return "", "", false, err
	}
	return register.BranchCode, register.TerminalCode, true, nil
}
