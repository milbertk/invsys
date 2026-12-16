package invoicecompanyininvsys

import (
	"errors"
	"io"
	"log"
	"net/http"
	"strings"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoicecompany"
)

// maxCompanyConfigForm: the JSON data + one P12 (64 KB) + one logo (300 KB) + multipart overhead.
const maxCompanyConfigForm = blinvoicecompany.MaxP12Bytes + blinvoicecompany.MaxLogoBytes + 64*1024

// HSaveCompanyConfig saves the whole company configuration of a Costa Rica
// company in one call (invsys #5): billing mode, legal representative,
// company data, optional secrets, activities and logo. The first time it
// also turns on invoicing (company copy) with country CR.
//
//	PUT /companies/{companyId}/invoicing/setup/company
//	multipart/form-data:
//	  data = JSON { billingMode: "HACIENDA" | "NO_ELECTRONIC", legalRepresentative?,
//	                environment?, identificationType, identificationNumber, legalName,
//	                commercialName?, branchCode?, terminalCode?,
//	                provinceCode, cantonCode, districtCode, otherAddress, email, phone?,
//	                atvUsername?, atvPassword?, p12Pin?,
//	                activities?: [ {code, description?, isDefault} ], removeLogo? }
//	  p12  = the .p12 file (optional, also the first time)
//	  logo = PNG or JPEG, max 300 KB (optional)
func HSaveCompanyConfig(w http.ResponseWriter, r *http.Request) {
	if !methodAllowed(w, r, http.MethodPut) {
		return
	}
	companyID := companyFromRequest(w, r)
	if companyID == "" {
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxCompanyConfigForm)
	if err := r.ParseMultipartForm(maxCompanyConfigForm); err != nil {
		writeResponse(w, http.StatusBadRequest, "invalid form: send multipart/form-data with 'data' (JSON), optional 'p12' (max 64 KB) and optional 'logo' (max 300 KB)", nil)
		return
	}
	defer func() {
		if r.MultipartForm != nil {
			_ = r.MultipartForm.RemoveAll()
		}
	}()

	var input blinvoicecompany.CompanyConfigInput
	data := r.FormValue("data")
	if strings.TrimSpace(data) == "" {
		writeResponse(w, http.StatusBadRequest, "data is required (JSON)", nil)
		return
	}
	if err := decodeJSON(strings.NewReader(data), &input); err != nil {
		writeResponse(w, http.StatusBadRequest, err.Error(), nil)
		return
	}

	upload, err := readP12Upload(r)
	if err != nil {
		writeResponse(w, http.StatusBadRequest, err.Error(), nil)
		return
	}
	logo, err := readLogoUpload(r)
	if err != nil {
		writeResponse(w, http.StatusBadRequest, err.Error(), nil)
		return
	}

	result, err := blinvoicecompany.BSaveCompanyConfig(companyID, input, upload, logo)
	if err != nil {
		status := writeError(w, err, "An internal error occurred while saving the company configuration")
		log.Printf("[HSaveCompanyConfig] Failed: status=%d error=%v", status, err)
		// invsys #47: status only, NEVER the message (it can name a brand) or the secrets.
		handlertracking.Record(r, "SaveCompanyConfigFailed", handlertracking.Details{"status": status, "activitiesSent": len(input.Activities)})
		return
	}
	// Tracking: what changed, NEVER the secrets.
	details := handlertracking.Details{
		"billingMode":     result.BillingMode,
		"environment":     result.Environment,
		"p12Replaced":     result.P12Replaced,
		"pinChanged":      result.PinChanged,
		"passwordSet":     result.PasswordSet,
		"activitiesSaved": result.ActivitiesSaved,
		"logoSaved":       result.LogoSaved,
		"logoRemoved":     result.LogoRemoved,
	}
	if result.Setup != nil {
		details["ready"] = result.Setup.Ready
		details["missing"] = result.Setup.Missing
		details["p12Status"] = p12StatusOf(result.Setup) // invsys #9
	}
	handlertracking.Record(r, "SaveCompanyConfig", details)
	writeResponse(w, http.StatusOK, "Company configuration saved.", result)
}

// readLogoUpload returns the optional "logo" image of the form.
func readLogoUpload(r *http.Request) (*blinvoicecompany.LogoUpload, error) {
	file, header, err := r.FormFile("logo")
	if err != nil {
		if errors.Is(err, http.ErrMissingFile) {
			return nil, nil
		}
		return nil, errors.New("invalid logo file")
	}
	defer file.Close()

	data, err := io.ReadAll(io.LimitReader(file, blinvoicecompany.MaxLogoBytes+1))
	if err != nil {
		return nil, errors.New("invalid logo file")
	}
	if len(data) == 0 {
		return nil, nil
	}
	if len(data) > blinvoicecompany.MaxLogoBytes {
		return nil, errors.New("invalid logo: the image is too big (max 300 KB)")
	}
	return &blinvoicecompany.LogoUpload{FileName: header.Filename, Data: data}, nil
}
