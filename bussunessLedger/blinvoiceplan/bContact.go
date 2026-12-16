package blinvoiceplan

import (
	"errors"
	"net/mail"
	"regexp"
	"strings"
	"unicode/utf8"
)

// ContactInput is the form of "Choose this plan" and "Request API access".
type ContactInput struct {
	PlanCode         string `json:"planCode"`         // required for a plan request, ignored for API
	ContactName      string `json:"contactName"`      // required
	ContactEmail     string `json:"contactEmail"`     // required: the confirmation goes here
	ContactPhone     string `json:"contactPhone"`     // optional, 8-20 digits
	PreferredContact string `json:"preferredContact"` // email | phone | whatsapp (default email)
	Message          string `json:"message"`          // optional, max 1000
	Language         string `json:"language"`         // en | es (default es)
}

var (
	spaces       = regexp.MustCompile(`\s+`)
	phoneAllowed = regexp.MustCompile(`^[0-9+()\-. ]+$`)
	planCodeRe   = regexp.MustCompile(`^[A-Z0-9_]{2,40}$`)
)

// NormalizeContact checks and cleans the form (pure, tested). requirePlan =
// true for a plan request.
func NormalizeContact(in ContactInput, requirePlan bool) (ContactInput, error) {
	out := ContactInput{
		PlanCode:         strings.ToUpper(strings.TrimSpace(in.PlanCode)),
		ContactName:      spaces.ReplaceAllString(strings.TrimSpace(in.ContactName), " "),
		ContactEmail:     strings.ToLower(strings.TrimSpace(in.ContactEmail)),
		ContactPhone:     strings.TrimSpace(in.ContactPhone),
		PreferredContact: strings.ToLower(strings.TrimSpace(in.PreferredContact)),
		Message:          strings.TrimSpace(in.Message),
		Language:         strings.ToLower(strings.TrimSpace(in.Language)),
	}

	if requirePlan {
		if out.PlanCode == "" {
			return out, errors.New("planCode is required")
		}
		if !planCodeRe.MatchString(out.PlanCode) {
			return out, errors.New("invalid planCode")
		}
	} else {
		out.PlanCode = ""
	}

	if out.ContactName == "" {
		return out, errors.New("contactName is required")
	}
	if utf8.RuneCountInString(out.ContactName) > 150 {
		return out, errors.New("invalid contactName: maximum 150 characters")
	}

	if out.ContactEmail == "" {
		return out, errors.New("contactEmail is required")
	}
	if utf8.RuneCountInString(out.ContactEmail) > 150 || strings.ContainsAny(out.ContactEmail, " \r\n<>,;") {
		return out, errors.New("invalid contactEmail")
	}
	if addr, err := mail.ParseAddress(out.ContactEmail); err != nil || addr.Address != out.ContactEmail || !strings.Contains(out.ContactEmail[strings.LastIndex(out.ContactEmail, "@"):], ".") {
		return out, errors.New("invalid contactEmail")
	}

	if out.ContactPhone != "" {
		digits := 0
		for _, r := range out.ContactPhone {
			if r >= '0' && r <= '9' {
				digits++
			}
		}
		if !phoneAllowed.MatchString(out.ContactPhone) || digits < 8 || digits > 20 || utf8.RuneCountInString(out.ContactPhone) > 30 {
			return out, errors.New("invalid contactPhone: 8 to 20 digits")
		}
	}

	switch out.PreferredContact {
	case "":
		out.PreferredContact = "email"
	case "email", "phone", "whatsapp":
	default:
		return out, errors.New("invalid preferredContact: use email, phone or whatsapp")
	}
	if (out.PreferredContact == "phone" || out.PreferredContact == "whatsapp") && out.ContactPhone == "" {
		return out, errors.New("contactPhone is required when the preferred contact is phone or whatsapp")
	}

	if utf8.RuneCountInString(out.Message) > 1000 {
		return out, errors.New("invalid message: maximum 1000 characters")
	}

	if strings.HasPrefix(out.Language, "en") {
		out.Language = "en"
	} else {
		out.Language = "es"
	}
	return out, nil
}
