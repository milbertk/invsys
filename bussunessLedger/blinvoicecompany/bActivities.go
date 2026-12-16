package blinvoicecompany

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"

	dbmanager "github.com/milbertk/invsys/dataBasesLedger/dbManager"
	"github.com/milbertk/invsys/dataBasesLedger/invoicebrand"
	"github.com/milbertk/invsys/dataBasesLedger/invoicecompany"
)

// Economic activities of a company (invsys #3, 2026-11-16).
// A company can have several activities registered in Hacienda (the list is
// edited in Company configuration since invsys #47). Each invoice
// (v4.4 CodigoActividadEmisor) uses one; the default is used when the invoice
// does not choose one. Costa Rica only.

// ActivityInput is one activity sent by the setup screen.
type ActivityInput struct {
	Code        string  `json:"code"`
	Description *string `json:"description"`
	IsDefault   bool    `json:"isDefault"`
}

// MaxActivities protects the screen and the database from huge lists.
const MaxActivities = 30

// ValidateActivities normalizes and checks the full list (pure, tested):
// at least one, at most MaxActivities, no repeated codes, exactly one
// default (when there is only one activity, it becomes the default).
func ValidateActivities(list []ActivityInput) ([]invoicecompany.EconomicActivityS, error) {
	if len(list) == 0 {
		return nil, errors.New("activities is required: at least one economic activity")
	}
	if len(list) > MaxActivities {
		return nil, fmt.Errorf("invalid activities: maximum %d", MaxActivities)
	}

	seen := map[string]bool{}
	defaults := 0
	result := make([]invoicecompany.EconomicActivityS, 0, len(list))
	for i, item := range list {
		code := strings.TrimSpace(item.Code)
		if code == "" {
			return nil, fmt.Errorf("invalid activity %d: code is required", i+1)
		}
		if !activityPattern.MatchString(code) {
			return nil, fmt.Errorf("invalid activity code %q: use the code registered in Hacienda (digits)", code)
		}
		if seen[code] {
			return nil, fmt.Errorf("invalid activities: code %s is repeated", code)
		}
		seen[code] = true

		description := cleanOptional(item.Description)
		if description != nil && runeCount(*description) > 160 {
			return nil, fmt.Errorf("invalid activity %s: description maximum 160 characters", code)
		}
		if item.IsDefault {
			defaults++
		}
		result = append(result, invoicecompany.EconomicActivityS{
			ActivityCode: code,
			Description:  description,
			IsDefault:    item.IsDefault,
			Active:       true,
		})
	}

	switch {
	case len(result) == 1:
		result[0].IsDefault = true // the only activity is the default
	case defaults == 0:
		return nil, errors.New("invalid activities: mark one activity as the default")
	case defaults > 1:
		return nil, errors.New("invalid activities: only one activity can be the default")
	}
	return result, nil
}

// BSaveActivities replaces the active activities of a Costa Rica company.
// Activities not in the list are kept as inactive (history), never deleted.
func BSaveActivities(companyID string, list []ActivityInput) (*SetupView, error) {
	companyID = strings.TrimSpace(companyID)
	activities, err := ValidateActivities(list)
	if err != nil {
		return nil, err
	}
	if _, err := requireCountry(companyID, CountryCostaRica); err != nil {
		return nil, err
	}

	err = dbmanager.WithTx(func(tx *sql.Tx) error {
		// invsys #46: an activity used by an active brand stays.
		if err := keepBrandActivities(tx, companyID, activities); err != nil {
			return err
		}
		return invoicecompany.ReplaceActivities(tx, companyID, activities)
	})
	if err != nil {
		return nil, err
	}
	return BGetSetupStatus(companyID)
}

// keepBrandActivities (invsys #46, #47): the new list of activities must keep
// every activity an active brand uses. Both saves call it: this route and
// Company configuration (PUT .../setup/company, the one the screen uses).
func keepBrandActivities(tx *sql.Tx, companyID string, activities []invoicecompany.EconomicActivityS) error {
	inUse, err := invoicebrand.SelectActiveBrandActivities(tx, companyID)
	if err != nil {
		return err
	}
	return activitiesInUse(activities, inUse)
}

// activitiesInUse (invsys #46, pure, tested): every activity an active brand
// uses must stay in the list.
func activitiesInUse(activities []invoicecompany.EconomicActivityS, brands []invoicebrand.BrandActivityS) error {
	kept := map[string]bool{}
	for _, a := range activities {
		kept[strings.TrimSpace(a.ActivityCode)] = true
	}
	for _, b := range brands {
		if !kept[b.ActivityCode] {
			return fmt.Errorf("invalid activities: the activity %s is used by the brand %q; choose another activity for that brand first (Settings > Brands)", b.ActivityCode, b.Name)
		}
	}
	return nil
}

// activitiesMissing: Costa Rica needs at least one active default activity (pure, tested).
func activitiesMissing(activities []invoicecompany.EconomicActivityS) []string {
	for _, a := range activities {
		if a.Active && a.IsDefault {
			return nil
		}
	}
	return []string{MissingEconomicActivity}
}
