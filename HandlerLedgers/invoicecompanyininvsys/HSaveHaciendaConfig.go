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

// maxHaciendaForm: the JSON data + one P12 file (a few KB) + multipart overhead.
const maxHaciendaForm = blinvoicecompany.MaxP12Bytes + 64*1024

// HSaveHaciendaConfig saves the Costa Rica (Hacienda) configuration.
//
//	PUT /companies/{companyId}/invoicing/setup/hacienda
//	multipart/form-data:
//	  data = JSON { environment, identificationType, identificationNumber, legalName,
//	                commercialName?, branchCode?, terminalCode?,
//	                provinceCode, cantonCode, districtCode, otherAddress, email, phone?,
//	                atvUsername?, atvPassword?, p12Pin? }
//	  p12  = the .p12 file (optional on an update)
//
// Empty atvPassword / no p12 = keep the saved ones. p12Pin alone = change the PIN.
func HSaveHaciendaConfig(w http.ResponseWriter, r *http.Request) {
	if !methodAllowed(w, r, http.MethodPut) {
		return
	}
	companyID := companyFromRequest(w, r)
	if companyID == "" {
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxHaciendaForm)
	if err := r.ParseMultipartForm(maxHaciendaForm); err != nil {
		writeResponse(w, http.StatusBadRequest, "invalid form: send multipart/form-data with 'data' (JSON) and optional 'p12' (max 64 KB)", nil)
		return
	}
	defer func() {
		if r.MultipartForm != nil {
			_ = r.MultipartForm.RemoveAll()
		}
	}()

	var input blinvoicecompany.HaciendaInput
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

	result, err := blinvoicecompany.BSaveHaciendaConfig(companyID, input, upload)
	if err != nil {
		status := writeError(w, err, "An internal error occurred while saving the Hacienda configuration")
		log.Printf("[HSaveHaciendaConfig] Failed: status=%d error=%v", status, err)
		return
	}
	// Tracking: what changed, NEVER the secrets.
	handlertracking.Record(r, "SaveHaciendaConfig", handlertracking.Details{
		"environment": result.Environment,
		"p12Replaced": result.P12Replaced,
		"pinChanged":  result.PinChanged,
		"passwordSet": result.PasswordSet,
		"ready":       result.Setup != nil && result.Setup.Ready,
		"p12Status":   p12StatusOf(result.Setup), // invsys #9
	})
	writeResponse(w, http.StatusOK, "Hacienda configuration saved.", result)
}

// readP12Upload returns the optional "p12" file of the form.
func readP12Upload(r *http.Request) (*blinvoicecompany.P12Upload, error) {
	file, header, err := r.FormFile("p12")
	if err != nil {
		if errors.Is(err, http.ErrMissingFile) {
			return nil, nil
		}
		return nil, errors.New("invalid p12 file")
	}
	defer file.Close()

	data, err := io.ReadAll(io.LimitReader(file, blinvoicecompany.MaxP12Bytes+1))
	if err != nil {
		return nil, errors.New("invalid p12 file")
	}
	if len(data) == 0 {
		return nil, nil
	}
	if len(data) > blinvoicecompany.MaxP12Bytes {
		return nil, errors.New("invalid P12: the file is too big (max 64 KB)")
	}
	return &blinvoicecompany.P12Upload{FileName: header.Filename, Data: data}, nil
}
