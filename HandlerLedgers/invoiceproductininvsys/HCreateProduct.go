package invoiceproductininvsys

import (
	"log"
	"net/http"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoiceproduct"
)

// HCreateProduct creates a product with the rules of the company's billing mode.
//
//	POST /companies/{companyId}/invoicing/products
//	body: { code, description, productType?, category?, unitOfMeasure, commercialUnit?, cabysCode?,
//	        tariffCode?, currency?, salePrice, priceIncludesTax?, ivaRateCode? (HACIENDA),
//	        taxRate? (NO_ELECTRONIC), status?, posQuick? (invsys #28) }
func HCreateProduct(w http.ResponseWriter, r *http.Request) {
	companyID, user, ok := requesterFromRequest(w, r)
	if !ok {
		return
	}
	var body blinvoiceproduct.ProductInput
	if err := decodeBody(r, &body); err != nil {
		writeResponse(w, http.StatusBadRequest, err.Error(), nil)
		return
	}

	result, err := blinvoiceproduct.BCreateProduct(companyID, user, body)
	if err != nil {
		status := writeError(w, err, "An internal error occurred while saving the product")
		log.Printf("[HCreateProduct] Failed: status=%d error=%v", status, err)
		handlertracking.Record(r, "CreateInvoicingProductFailed", handlertracking.Details{
			"code":   body.Code,
			"status": status,
		})
		return
	}
	p := result.Product
	handlertracking.Record(r, "CreateInvoicingProduct", handlertracking.Details{
		"productId":   p.ProductID,
		"code":        p.Code,
		"billingMode": result.BillingMode,
		"cabysCode":   textOf(p.CabysCode),
		"ivaRateCode": textOf(p.IvaRateCode),
		"taxRate":     p.TaxRate,
		"status":      p.Status,
		"posQuick":    p.PosQuick, // invsys #28
	})
	writeResponse(w, http.StatusCreated, "Product created.", result)
}
