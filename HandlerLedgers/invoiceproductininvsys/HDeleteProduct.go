package invoiceproductininvsys

import (
	"errors"
	"log"
	"net/http"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoiceproduct"
)

// HDeleteProduct deletes a product of the company. Issued invoices keep their
// own copy of the lines, so they are not affected. invsys #25: a product used
// in issued documents answers 409 (set it as Inactive instead).
//
//	DELETE /companies/{companyId}/invoicing/products/{productId}
func HDeleteProduct(w http.ResponseWriter, r *http.Request) {
	companyID, _, ok := requesterFromRequest(w, r)
	if !ok {
		return
	}
	productID, ok := productIDFromPath(w, r)
	if !ok {
		return
	}

	deleted, err := blinvoiceproduct.BDeleteProduct(companyID, productID)
	if err != nil {
		status := writeError(w, err, "An internal error occurred while deleting the product")
		log.Printf("[HDeleteProduct] Failed: status=%d productId=%d error=%v", status, productID, err)
		details := handlertracking.Details{
			"productId": productID,
			"status":    status,
		}
		var inUse *blinvoiceproduct.ProductInUseError
		if errors.As(err, &inUse) {
			details["usedInDocuments"] = inUse.Documents // invsys #25
		}
		handlertracking.Record(r, "DeleteInvoicingProductFailed", details)
		return
	}
	handlertracking.Record(r, "DeleteInvoicingProduct", handlertracking.Details{
		"productId":   deleted.ProductID,
		"code":        deleted.Code,
		"description": deleted.Description,
	})
	writeResponse(w, http.StatusOK, "Product deleted.", map[string]interface{}{
		"productId": deleted.ProductID,
		"code":      deleted.Code,
	})
}
