package invoiceproductininvsys

import (
	"log"
	"net/http"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoiceproduct"
)

// HUpdateProduct saves a product of the company (same body as create).
//
//	PUT /companies/{companyId}/invoicing/products/{productId}
func HUpdateProduct(w http.ResponseWriter, r *http.Request) {
	companyID, user, ok := requesterFromRequest(w, r)
	if !ok {
		return
	}
	productID, ok := productIDFromPath(w, r)
	if !ok {
		return
	}
	var body blinvoiceproduct.ProductInput
	if err := decodeBody(r, &body); err != nil {
		writeResponse(w, http.StatusBadRequest, err.Error(), nil)
		return
	}

	result, err := blinvoiceproduct.BUpdateProduct(companyID, productID, user, body)
	if err != nil {
		status := writeError(w, err, "An internal error occurred while saving the product")
		log.Printf("[HUpdateProduct] Failed: status=%d productId=%d error=%v", status, productID, err)
		handlertracking.Record(r, "UpdateInvoicingProductFailed", handlertracking.Details{
			"productId": productID,
			"code":      body.Code,
			"status":    status,
		})
		return
	}
	p := result.Product
	handlertracking.Record(r, "UpdateInvoicingProduct", handlertracking.Details{
		"productId":   p.ProductID,
		"code":        p.Code,
		"billingMode": result.BillingMode,
		"cabysCode":   textOf(p.CabysCode),
		"ivaRateCode": textOf(p.IvaRateCode),
		"taxRate":     p.TaxRate,
		"status":      p.Status,
		"posQuick":    p.PosQuick, // invsys #28
	})
	writeResponse(w, http.StatusOK, "Product updated.", result)
}
