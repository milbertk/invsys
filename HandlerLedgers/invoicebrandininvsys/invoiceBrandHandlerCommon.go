package invoicebrandininvsys

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/gorilla/mux"
	"github.com/milbertk/security"

	"github.com/milbertk/invsys/bussunessLedger/blinvoicebrand"
)

// Brands of one company (invsys #44, 2026-12-09).
//
//	GET    /companies/{companyId}/invoicing/brands                      switch, brands, default brand per branch   (any member)
//	PUT    /companies/{companyId}/invoicing/brands/settings             { "multiBrand": true }                     (OWNER / MANAGER)
//	POST   /companies/{companyId}/invoicing/brands                      { name, email?, phone?, active? }          (OWNER / MANAGER)
//	PUT    /companies/{companyId}/invoicing/brands/{brandId}            { name, email?, phone?, active? }          (OWNER / MANAGER)
//	PUT    /companies/{companyId}/invoicing/brands/{brandId}/logo       multipart: logo (PNG / JPEG, max 300 KB)   (OWNER / MANAGER)
//	DELETE /companies/{companyId}/invoicing/brands/{brandId}/logo       the brand uses the company logo again       (OWNER / MANAGER)
//	PUT    /companies/{companyId}/invoicing/brands/branches             { branches: [ {branchId, brandId|null} ] } (OWNER / MANAGER)
//	GET    /companies/{companyId}/invoicing/brands/logos/{logoId}       the image of a logo (also an old one)       (any member)
//
// The tracking has ids, switches and counts only: never the names, e-mails
// or phones of the brands.

// BrandResponse is the standard JSON envelope of these handlers (same as shao).
type BrandResponse struct {
	Status  string      `json:"status"`
	Message string      `json:"message"`
	Result  interface{} `json:"result,omitempty"`
}

func writeResponse(w http.ResponseWriter, status int, message string, result interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(BrandResponse{Status: http.StatusText(status), Message: message, Result: result})
}

// errorStatus maps a business error to an HTTP status code.
func errorStatus(err error) int {
	switch {
	case err == nil:
		return http.StatusOK
	case errors.Is(err, blinvoicebrand.ErrBrandNotFound), errors.Is(err, blinvoicebrand.ErrLogoNotFound):
		return http.StatusNotFound
	case errors.Is(err, blinvoicebrand.ErrNoInvoicing), errors.Is(err, blinvoicebrand.ErrDuplicateName):
		return http.StatusConflict
	case errors.Is(err, blinvoicebrand.ErrLogoDownload): // invsys #45
		return http.StatusBadGateway
	}
	m := strings.ToLower(err.Error())
	switch {
	case strings.HasPrefix(m, "invalid"), strings.Contains(m, "is required"):
		return http.StatusBadRequest
	default:
		return http.StatusInternalServerError
	}
}

// writeError answers a failed business operation (internal details hidden).
func writeError(w http.ResponseWriter, err error, internalMessage string) int {
	status := errorStatus(err)
	message := err.Error()
	switch status {
	case http.StatusInternalServerError:
		message = internalMessage
	case http.StatusBadGateway: // invsys #45: never the details of the download
		message = blinvoicebrand.ErrLogoDownload.Error()
	}
	writeResponse(w, status, message, nil)
	return status
}

// companyFromRequest returns the validated company of the request (never the
// body), or answers 401/403 and returns "".
func companyFromRequest(w http.ResponseWriter, r *http.Request) string {
	claims, ok := security.GetClaims(r)
	if !ok || claims == nil || strings.TrimSpace(claims.UID) == "" {
		writeResponse(w, http.StatusUnauthorized, "Missing user claims", nil)
		return ""
	}
	companyID, ok := security.GetActiveCompanyID(r)
	companyID = strings.TrimSpace(companyID)
	if !ok || companyID == "" {
		writeResponse(w, http.StatusForbidden, "Missing validated company context", nil)
		return ""
	}
	return companyID
}

// idFromPath reads a positive number of the path ({brandId}, {logoId}).
func idFromPath(r *http.Request, name string) (int64, error) {
	id, err := strconv.ParseInt(strings.TrimSpace(mux.Vars(r)[name]), 10, 64)
	if err != nil || id <= 0 {
		return 0, fmt.Errorf("invalid %s", name)
	}
	return id, nil
}

// decodeBody decodes exactly one JSON object (unknown fields refused).
func decodeBody(r *http.Request, target interface{}) error {
	if r.Body == nil {
		return errors.New("request body is required")
	}
	decoder := json.NewDecoder(io.LimitReader(r.Body, 64*1024))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("invalid JSON body: %w", err)
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		return errors.New("body must contain a single JSON object")
	}
	return nil
}
