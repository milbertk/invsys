package blinvoiceissued

import (
	"database/sql"
	"errors"
	"log"
	"os"
	"regexp"
	"strings"
	"sync"

	"github.com/milbertk/invsys/dataBasesLedger/invoicecompany"
	"github.com/milbertk/invsys/dataBasesLedger/invoicecustomer"
)

// The company and the customer / supplier of a document (invsys #21).

// companyData is what a document needs from the Company configuration.
type companyData struct {
	Party       party
	Branch      string
	Terminal    string
	Environment string // SANDBOX | PRODUCTION (electronic)
}

// providerIDPattern: ProveedorSistemas is an identification (digits, up to 20).
var providerIDPattern = regexp.MustCompile(`^[0-9]{9,20}$`)

var providerWarning sync.Once

// providerID returns ProveedorSistemas: the identification of the provider
// of the system (Milbert), from INVSYS_PROVIDER_ID. Without it, the company
// identification is used (correct only when the company made the system
// itself) and a warning is logged once.
func providerID(companyID string) string {
	value := strings.TrimSpace(os.Getenv("INVSYS_PROVIDER_ID"))
	if providerIDPattern.MatchString(value) {
		return value
	}
	providerWarning.Do(func() {
		log.Printf("[invsys] INVSYS_PROVIDER_ID is empty or not valid (9 to 20 digits): ProveedorSistemas uses the identification of each company. Set it in the .env before production.")
	})
	return companyID
}

// loadCompany loads the issuer data. Electronic documents need the Hacienda
// configuration and a default economic activity of 6 characters (CIIU 4
// form, e.g. 6209.0).
func loadCompany(companyID string, electronic bool) (*companyData, error) {
	company := &invoicecompany.InvCompanyS{CompanyID: companyID}
	if err := company.Select(); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, setupMissing("the company has no invoicing setup")
		}
		return nil, err
	}
	data := &companyData{Branch: "001", Terminal: "00001"}

	config := &invoicecompany.HaciendaConfigS{CompanyID: companyID}
	err := config.Select()
	hasConfig := err == nil
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	if electronic && !hasConfig {
		return nil, setupMissing("save the Hacienda data (identification, address, branch and terminal)")
	}

	if hasConfig {
		data.Branch = strings.TrimSpace(config.BranchCode)
		data.Terminal = strings.TrimSpace(config.TerminalCode)
		data.Environment = strings.TrimSpace(config.Environment)
		data.Party = party{
			Name:           strings.TrimSpace(config.LegalName),
			IDType:         strings.TrimSpace(config.IdentificationType),
			ID:             strings.TrimSpace(config.IdentificationNumber),
			CommercialName: trimPtr(config.CommercialName),
			Province:       strings.TrimSpace(config.ProvinceCode),
			Canton:         strings.TrimSpace(config.CantonCode),
			District:       strings.TrimSpace(config.DistrictCode),
			OtherAddress:   strings.TrimSpace(config.OtherAddress),
			Emails:         emails(config.Email),
		}
		data.Party.PhoneCountry, data.Party.Phone = splitPhone("506", trimPtr(config.Phone))
	} else {
		name := trimPtr(company.LegalName)
		if name == "" {
			name = strings.TrimSpace(company.CompanyName)
		}
		data.Party = party{
			Name:   name,
			IDType: trimPtr(company.IdentificationType),
			ID:     trimPtr(company.IdentificationNumber),
			Emails: emails(trimPtr(company.Email)),
		}
		data.Party.PhoneCountry, data.Party.Phone = splitPhone("506", trimPtr(company.Phone))
	}

	activities, err := invoicecompany.SelectActivities(companyID, false)
	if err != nil {
		return nil, err
	}
	for _, a := range activities {
		if a.IsDefault {
			data.Party.Activity = strings.TrimSpace(a.ActivityCode)
			break
		}
	}
	if electronic {
		switch {
		case data.Party.Activity == "":
			return nil, setupMissing("add the economic activity of the company (Company configuration)")
		case len(data.Party.Activity) != 6:
			return nil, setupMissing("the economic activity %s must have 6 characters, as Hacienda writes it (for example 6209.0)", data.Party.Activity)
		case len([]rune(data.Party.Name)) < 5 || len([]rune(data.Party.Name)) > 100:
			return nil, setupMissing("the legal name must have 5 to 100 characters")
		case !data.Party.hasAddress():
			return nil, setupMissing("complete the address of the company (province, canton, district and other signs)")
		case len(data.Party.Emails) == 0:
			return nil, setupMissing("add the e-mail of the company")
		}
	}
	if len([]rune(data.Party.CommercialName)) < 3 {
		data.Party.CommercialName = ""
	}
	return data, nil
}

// loadCustomer loads a customer (or supplier) of the company as a party.
func loadCustomer(companyID string, customerID int64) (*invoicecustomer.CustomerS, *party, error) {
	c := &invoicecustomer.CustomerS{CustomerID: customerID, CompanyID: companyID}
	if err := c.Select(); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil, invalid("the customer %d does not exist", customerID)
		}
		return nil, nil, err
	}
	if c.Status != invoicecustomer.StatusActive {
		return nil, nil, invalid("the customer %s is inactive", c.Name)
	}
	return c, partyFromCustomer(c), nil
}

// partyFromCustomer makes the party of a document from a customer row: a
// saved customer, or the receiver sent with the document (#29).
func partyFromCustomer(c *invoicecustomer.CustomerS) *party {
	p := &party{
		Name:           strings.TrimSpace(c.Name),
		IDType:         trimPtr(c.IdentificationType),
		ID:             trimPtr(c.IdentificationNumber),
		CommercialName: trimPtr(c.CommercialName),
		Province:       trimPtr(c.ProvinceCode),
		Canton:         trimPtr(c.CantonCode),
		District:       trimPtr(c.DistrictCode),
		Neighborhood:   trimPtr(c.Neighborhood),
		OtherAddress:   trimPtr(c.OtherAddress),
		ForeignAddress: trimPtr(c.ForeignAddress),
		Emails:         emails(trimPtr(c.Email)),
		Activity:       trimPtr(c.EconomicActivityCode),
	}
	if len([]rune(p.CommercialName)) < 3 {
		p.CommercialName = ""
	}
	if n := len([]rune(p.ForeignAddress)); n < 5 || n > 300 {
		p.ForeignAddress = ""
	}
	if len(p.Activity) != 6 {
		p.Activity = ""
	}
	if !p.hasAddress() {
		p.Province, p.Canton, p.District, p.Neighborhood, p.OtherAddress = "", "", "", "", ""
	}
	country := trimPtr(c.PhoneCountryCode)
	if country == "" {
		country = "506"
	}
	p.PhoneCountry, p.Phone = splitPhone(country, trimPtr(c.Phone))
	return p
}

// splitPhone returns the country code and the number (digits only) for
// Telefono; ("", "") when it is not usable.
func splitPhone(country, phone string) (string, string) {
	digits := func(value string) string {
		return strings.Map(func(r rune) rune {
			if r >= '0' && r <= '9' {
				return r
			}
			return -1
		}, value)
	}
	country, phone = digits(country), digits(phone)
	if country == "" || len(country) > 3 {
		return "", ""
	}
	if strings.HasPrefix(phone, country) && len(phone) > 8 {
		phone = phone[len(country):]
	}
	phone = strings.TrimLeft(phone, "0")
	if len(phone) < 3 || len(phone) > 20 {
		return "", ""
	}
	return country, phone
}

func emails(value string) []string {
	value = strings.TrimSpace(value)
	if value == "" || len(value) > 160 {
		return nil
	}
	return []string{value}
}

func trimPtr(value *string) string {
	if value == nil {
		return ""
	}
	return strings.TrimSpace(*value)
}
