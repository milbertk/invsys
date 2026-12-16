package invoiceissuedininvsys

import (
	"errors"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoiceimport"
)

// maxImportForm: the file (2 MB) and the other fields of the form.
const maxImportForm = blinvoiceimport.MaxFileBytes + 64<<10

// HCheckImport reads an Excel / CSV file of invoices (one row = one invoice)
// and checks every row with the rules of a save, WITHOUT saving anything
// (invsys #30). The screen then issues the READY rows one by one with
// POST .../issued-documents (the "document" of each row).
//
//	POST /companies/{companyId}/invoicing/issued-documents/import/check   (multipart/form-data)
//	  file          = the .xlsx or .csv file (max 2 MB, 500 invoices)
//	  saveCustomers = "true": the new customers of the file are also saved in Customers
//	  cashRegisterId = the register (branch + terminal) of every document (2026-12-13; empty = the suggested one)
//
// Option INV_IMPORT_DOCUMENTS_ACCESS (OWNER / MANAGER always); each row also
// needs the option of its document type. The tracking has the counts only,
// never the customers of the file.
func HCheckImport(w http.ResponseWriter, r *http.Request) {
	user, ok := requesterFromRequest(w, r)
	if !ok || !requireAnyOption(w, r, user, "CheckImport", blinvoiceimport.ImportOption) {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxImportForm)
	if err := r.ParseMultipartForm(maxImportForm); err != nil {
		writeResponse(w, http.StatusBadRequest, "invalid form: send multipart/form-data with 'file' (.xlsx or .csv, max 2 MB)", nil)
		handlertracking.Record(r, "CheckImportFailed", handlertracking.Details{"status": http.StatusBadRequest, "reason": "invalid form"})
		return
	}
	defer func() {
		if r.MultipartForm != nil {
			_ = r.MultipartForm.RemoveAll()
		}
	}()

	fileName, data, err := readImportFile(r)
	if err != nil {
		writeResponse(w, http.StatusBadRequest, err.Error(), nil)
		handlertracking.Record(r, "CheckImportFailed", handlertracking.Details{"status": http.StatusBadRequest, "reason": err.Error()})
		return
	}
	options := blinvoiceimport.ImportOptions{
		SaveCustomers:      strings.EqualFold(strings.TrimSpace(r.FormValue("saveCustomers")), "true"),
		ConfirmSecondShift: strings.EqualFold(strings.TrimSpace(r.FormValue("confirmSecondShift")), "true"), // #52
	}
	if value := strings.TrimSpace(r.FormValue("cashRegisterId")); value != "" { // 2026-12-13
		id, err := strconv.ParseInt(value, 10, 64)
		if err != nil || id <= 0 {
			writeResponse(w, http.StatusBadRequest, "cashRegisterId must be a positive number", nil)
			handlertracking.Record(r, "CheckImportFailed", handlertracking.Details{"status": http.StatusBadRequest, "reason": "invalid cashRegisterId"})
			return
		}
		options.CashRegisterID = &id
	}

	view, err := blinvoiceimport.BCheckImport(user.CompanyID, user.issuer(), fileName, data, options)
	if err != nil {
		status := writeError(w, err, "An internal error occurred while checking the file")
		details := handlertracking.Details{"status": status, "sizeBytes": len(data), "saveCustomers": options.SaveCustomers, "cashRegisterId": options.CashRegisterID}
		if status == http.StatusInternalServerError {
			log.Printf("[HCheckImport] Failed: status=%d companyId=%s error=%v", status, user.CompanyID, err)
		} else {
			details["reason"] = err.Error()
		}
		handlertracking.Record(r, "CheckImportFailed", details)
		return
	}
	handlertracking.Record(r, "CheckImport", handlertracking.Details{
		"format": view.Format, "sizeBytes": len(data), "rows": view.Count, "ready": view.Ready,
		"withErrors": view.WithErrors, "alreadyInvoiced": view.AlreadyInvoiced, "newCustomers": view.NewCustomers,
		"saveCustomers": options.SaveCustomers, "unknownColumns": len(view.UnknownColumns), "documentsLeft": view.DocumentsLeft,
		"cashRegisterId": options.CashRegisterID, "autoReferences": view.AutoReferences,
		"confirmSecondShift": options.ConfirmSecondShift,
	})
	message := "File checked: nothing was saved yet."
	writeResponse(w, http.StatusOK, message, view)
}

// readImportFile returns the "file" of the form.
func readImportFile(r *http.Request) (string, []byte, error) {
	file, header, err := r.FormFile("file")
	if err != nil {
		if errors.Is(err, http.ErrMissingFile) {
			return "", nil, errors.New("choose the file (.xlsx or .csv)")
		}
		return "", nil, errors.New("invalid file")
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, blinvoiceimport.MaxFileBytes+1))
	if err != nil {
		return "", nil, errors.New("invalid file")
	}
	if len(data) == 0 {
		return "", nil, errors.New("the file is empty")
	}
	if len(data) > blinvoiceimport.MaxFileBytes {
		return "", nil, errors.New("the file is too big (maximum 2 MB)")
	}
	return header.Filename, data, nil
}
