package invoicebrandininvsys

import (
	"errors"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoicebrand"
)

// maxLogoForm: one logo (300 KB) + multipart overhead.
const maxLogoForm = blinvoicebrand.MaxLogoBytes + 64*1024

// HSaveBrandLogo saves a new logo for the brand (OWNER / MANAGER). The
// documents issued before keep their logo.
//
//	PUT /companies/{companyId}/invoicing/brands/{brandId}/logo
//	  JSON (invsys #45, the screen): {"logoUrl": "<Firebase download URL>", "storagePath": "companies/{companyId}/invoicing-brands/{brandId}/<file>"}
//	  multipart (#44, still accepted): logo (PNG / JPEG, max 300 KB)
func HSaveBrandLogo(w http.ResponseWriter, r *http.Request) {
	companyID := companyFromRequest(w, r)
	if companyID == "" {
		return
	}
	brandID, err := idFromPath(r, "brandId")
	if err != nil {
		writeResponse(w, http.StatusBadRequest, err.Error(), nil)
		handlertracking.Record(r, "SaveBrandLogoFailed", handlertracking.Details{"status": http.StatusBadRequest})
		return
	}
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Type"))), "application/json") {
		saveFirebaseLogo(w, r, companyID, brandID)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxLogoForm)
	upload, err := readLogo(r)
	if err != nil {
		writeResponse(w, http.StatusBadRequest, err.Error(), nil)
		handlertracking.Record(r, "SaveBrandLogoFailed", handlertracking.Details{"status": http.StatusBadRequest, "brandId": brandID})
		return
	}
	brand, err := blinvoicebrand.BSaveLogo(companyID, brandID, upload, false)
	if err != nil {
		status := writeError(w, err, "An internal error occurred while saving the logo")
		if status == http.StatusInternalServerError {
			log.Printf("[HSaveBrandLogo] Failed: status=%d error=%v", status, err)
		}
		handlertracking.Record(r, "SaveBrandLogoFailed", handlertracking.Details{"status": status, "brandId": brandID})
		return
	}
	handlertracking.Record(r, "SaveBrandLogo", handlertracking.Details{"brandId": brandID, "logoId": brand.LogoID, "sizeBytes": len(upload.Data), "source": "upload"})
	writeResponse(w, http.StatusOK, "Logo saved.", brand)
}

// saveFirebaseLogo (invsys #45): the logo the screen uploaded to Firebase
// Storage. invsys checks the URL, downloads the image once and keeps a copy.
// The URL is never tracked (it has a token).
func saveFirebaseLogo(w http.ResponseWriter, r *http.Request, companyID string, brandID int64) {
	var body blinvoicebrand.FirebaseLogo
	if err := decodeBody(r, &body); err != nil {
		writeResponse(w, http.StatusBadRequest, err.Error(), nil)
		handlertracking.Record(r, "SaveBrandLogoFailed", handlertracking.Details{"status": http.StatusBadRequest, "brandId": brandID, "source": "firebase"})
		return
	}
	brand, err := blinvoicebrand.BSaveFirebaseLogo(companyID, brandID, body)
	if err != nil {
		status := writeError(w, err, "An internal error occurred while saving the logo")
		if status == http.StatusInternalServerError || status == http.StatusBadGateway {
			log.Printf("[HSaveBrandLogo] Failed: status=%d error=%v", status, err)
		}
		handlertracking.Record(r, "SaveBrandLogoFailed", handlertracking.Details{"status": status, "brandId": brandID, "source": "firebase"})
		return
	}
	handlertracking.Record(r, "SaveBrandLogo", handlertracking.Details{"brandId": brandID, "logoId": brand.LogoID, "source": "firebase"})
	writeResponse(w, http.StatusOK, "Logo saved.", brand)
}

// HDeleteBrandLogo makes the brand use the company logo again (OWNER /
// MANAGER; the old logos stay for the documents that used them).
//
//	DELETE /companies/{companyId}/invoicing/brands/{brandId}/logo
func HDeleteBrandLogo(w http.ResponseWriter, r *http.Request) {
	companyID := companyFromRequest(w, r)
	if companyID == "" {
		return
	}
	brandID, err := idFromPath(r, "brandId")
	if err != nil {
		writeResponse(w, http.StatusBadRequest, err.Error(), nil)
		handlertracking.Record(r, "DeleteBrandLogoFailed", handlertracking.Details{"status": http.StatusBadRequest})
		return
	}
	brand, err := blinvoicebrand.BSaveLogo(companyID, brandID, nil, true)
	if err != nil {
		status := writeError(w, err, "An internal error occurred while removing the logo")
		if status == http.StatusInternalServerError {
			log.Printf("[HDeleteBrandLogo] Failed: status=%d error=%v", status, err)
		}
		handlertracking.Record(r, "DeleteBrandLogoFailed", handlertracking.Details{"status": status, "brandId": brandID})
		return
	}
	handlertracking.Record(r, "DeleteBrandLogo", handlertracking.Details{"brandId": brandID})
	writeResponse(w, http.StatusOK, "Logo removed: the brand uses the company logo.", brand)
}

// HGetBrandLogo returns the image of one logo of the company (any member:
// the screens print it on the documents). Also an old logo: a document
// prints the logo it was issued with.
//
//	GET /companies/{companyId}/invoicing/brands/logos/{logoId}   200 = the image, 404 = none
func HGetBrandLogo(w http.ResponseWriter, r *http.Request) {
	companyID := companyFromRequest(w, r)
	if companyID == "" {
		return
	}
	logoID, err := idFromPath(r, "logoId")
	if err != nil {
		writeResponse(w, http.StatusBadRequest, err.Error(), nil)
		handlertracking.Record(r, "GetBrandLogoFailed", handlertracking.Details{"status": http.StatusBadRequest})
		return
	}
	logo, err := blinvoicebrand.BGetLogo(companyID, logoID)
	if err != nil {
		status := writeError(w, err, "An internal error occurred while loading the logo")
		if status == http.StatusInternalServerError {
			log.Printf("[HGetBrandLogo] Failed: status=%d error=%v", status, err)
		}
		handlertracking.Record(r, "GetBrandLogoFailed", handlertracking.Details{"status": status, "logoId": logoID})
		return
	}
	handlertracking.Record(r, "GetBrandLogo", handlertracking.Details{"logoId": logoID, "sizeBytes": logo.SizeBytes})
	w.Header().Set("Content-Type", logo.ContentType)
	w.Header().Set("Content-Length", strconv.Itoa(len(logo.Data)))
	w.Header().Set("Cache-Control", "private, max-age=86400") // a logo id never changes its image
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(logo.Data)
}

// readLogo returns the "logo" image of the form.
func readLogo(r *http.Request) (*blinvoicebrand.LogoUpload, error) {
	if err := r.ParseMultipartForm(maxLogoForm); err != nil {
		return nil, errors.New("invalid form: send multipart/form-data with 'logo' (PNG or JPEG, max 300 KB)")
	}
	file, header, err := r.FormFile("logo")
	if err != nil {
		return nil, errors.New("invalid logo: send the image in 'logo'")
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, blinvoicebrand.MaxLogoBytes+1))
	if err != nil {
		return nil, errors.New("invalid logo file")
	}
	if len(data) > blinvoicebrand.MaxLogoBytes {
		return nil, errors.New("invalid logo: the image is too big (max 300 KB)")
	}
	return &blinvoicebrand.LogoUpload{FileName: header.Filename, Data: data}, nil
}
