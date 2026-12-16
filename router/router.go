package router

import (
	"encoding/json"
	"net/http"

	"github.com/gorilla/mux"
	"github.com/milbertk/security"

	"github.com/milbertk/invsys/HandlerLedgers/healthininvsys"
	"github.com/milbertk/invsys/HandlerLedgers/invoicebrandininvsys"
	"github.com/milbertk/invsys/HandlerLedgers/invoicecashregisterininvsys"
	"github.com/milbertk/invsys/HandlerLedgers/invoicecompanyininvsys"
	"github.com/milbertk/invsys/HandlerLedgers/invoicecompanyuserininvsys"
	"github.com/milbertk/invsys/HandlerLedgers/invoicecustomerininvsys"
	"github.com/milbertk/invsys/HandlerLedgers/invoiceissuedininvsys"
	"github.com/milbertk/invsys/HandlerLedgers/invoicekeystatusininvsys"
	"github.com/milbertk/invsys/HandlerLedgers/invoiceotherchargeininvsys"
	"github.com/milbertk/invsys/HandlerLedgers/invoiceplanininvsys"
	"github.com/milbertk/invsys/HandlerLedgers/invoiceproductininvsys"
	"github.com/milbertk/invsys/HandlerLedgers/invoicereceivedininvsys"
	"github.com/milbertk/invsys/HandlerLedgers/invoicereportininvsys"
	"github.com/milbertk/invsys/HandlerLedgers/invoicevoiceininvsys"
	"github.com/milbertk/invsys/middlewares"
)

// Keep this list restricted to frontend origins that you trust.
// Used only when APP_ENV is NOT "production" (see cors_config.go, copied from shao).
var allowedOrigins = map[string]bool{
	"http://localhost:3000":       true,
	"http://localhost:3001":       true,
	"http://localhost:3002":       true,
	"http://localhost:3003":       true, // invsys-web (future invoicing frontend)
	"http://127.0.0.1:3000":       true,
	"http://192.168.100.110:3000": true,
	"http://192.168.100.110:3001": true,
	"http://127.0.0.1:3002":       true, // invsys frontend (PORT=3002 in its .env) (invsys #7)
	"http://192.168.100.110:3002": true, // invsys frontend from the LAN address (invsys #7)
	"http://192.168.100.110:3003": true,
	"http://192.168.100.110":      true,
}

const (
	allowedMethods = "GET, POST, PUT, PATCH, DELETE, OPTIONS"
	allowedHeaders = "Accept, Authorization, Content-Type, X-Requested-With, X-Company-ID"
	maxAgeSeconds  = "3600"
)

func init() {
	allowedOrigins = loadCORSOrigins(allowedOrigins)
}

func isOriginAllowed(origin string) bool {
	if origin == "" {
		return false
	}
	if corsAllowAnyOrigin() {
		return true
	}
	return allowedOrigins[origin] || originAllowedByDomain(origin)
}

func writeCORS(w http.ResponseWriter, r *http.Request) {
	origin := r.Header.Get("Origin")
	if !isOriginAllowed(origin) {
		return
	}

	header := w.Header()
	header.Set("Access-Control-Allow-Origin", origin)
	header.Add("Vary", "Origin")
	header.Set("Access-Control-Allow-Credentials", "true")
	header.Set("Access-Control-Allow-Methods", allowedMethods)
	header.Set("Access-Control-Allow-Headers", allowedHeaders)
	header.Set("Access-Control-Max-Age", maxAgeSeconds)
}

func corsHandler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeCORS(w, r)
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func NewRouter() http.Handler {
	r := mux.NewRouter()

	// One log line per API call + request id + panic -> clean 500 (from shao).
	r.Use(middlewares.RequestLog)

	r.HandleFunc("/", HomeHandler).Methods(http.MethodGet)
	r.HandleFunc("/health", HealthHandler).Methods(http.MethodGet)
	// Databases + secrets ready? Public, only ok/fail (invsys #4).
	r.HandleFunc("/health/ready", healthininvsys.HReady).Methods(http.MethodGet)

	// PERMISSIONS (invsys #1): reading the setup = any active member of the
	// company; changing it = OWNER / MANAGER only (security library, usersAK).
	// Invoicing permissions per user (issue / view invoices) and the invoicing
	// plan check come in step 2.

	// =================================================================
	//  INVOICING SETUP (company copy, country, Hacienda CR, US).
	// =================================================================
	r.Handle(
		"/companies/{companyId}/invoicing/setup",
		security.RequireActiveCompanyMember(
			http.HandlerFunc(invoicecompanyininvsys.HGetSetupStatus),
		),
	).Methods(http.MethodGet)

	r.Handle(
		"/companies/{companyId}/invoicing/pos-settings",
		security.RequireActiveCompanyMember( // any member: the point of sale reads it (invsys #28)
			http.HandlerFunc(invoicecompanyininvsys.HGetPosSettings),
		),
	).Methods(http.MethodGet)

	r.Handle(
		"/companies/{companyId}/invoicing/pos-settings",
		security.RequireActiveCompanyUser( // OWNER / MANAGER (invsys #28)
			http.HandlerFunc(invoicecompanyininvsys.HSavePosSettings),
		),
	).Methods(http.MethodPut)

	r.Handle(
		"/companies/{companyId}/invoicing/fiscal-settings",
		security.RequireActiveCompanyMember( // any member: the answer form reads it (invsys #40)
			http.HandlerFunc(invoicecompanyininvsys.HGetFiscalSettings),
		),
	).Methods(http.MethodGet)

	r.Handle(
		"/companies/{companyId}/invoicing/fiscal-settings",
		security.RequireActiveCompanyUser( // OWNER / MANAGER (invsys #40)
			http.HandlerFunc(invoicecompanyininvsys.HSaveFiscalSettings),
		),
	).Methods(http.MethodPut)

	r.Handle(
		"/companies/{companyId}/invoicing/setup/country",
		security.RequireActiveCompanyUser( // OWNER / MANAGER
			http.HandlerFunc(invoicecompanyininvsys.HSaveCountry),
		),
	).Methods(http.MethodPut)

	r.Handle(
		"/companies/{companyId}/invoicing/setup/hacienda",
		security.RequireActiveCompanyUser( // OWNER / MANAGER
			http.HandlerFunc(invoicecompanyininvsys.HSaveHaciendaConfig),
		),
	).Methods(http.MethodPut)

	r.Handle(
		"/companies/{companyId}/invoicing/setup/hacienda/activities",
		security.RequireActiveCompanyUser( // OWNER / MANAGER (invsys #3)
			http.HandlerFunc(invoicecompanyininvsys.HSaveActivities),
		),
	).Methods(http.MethodPut)

	// invsys #5: the whole company configuration in one call, and the P12
	// key managed later (it is not needed the first time).
	r.Handle(
		"/companies/{companyId}/invoicing/setup/company",
		security.RequireActiveCompanyUser( // OWNER / MANAGER
			http.HandlerFunc(invoicecompanyininvsys.HSaveCompanyConfig),
		),
	).Methods(http.MethodPut)

	r.Handle(
		"/companies/{companyId}/invoicing/setup/hacienda/p12",
		security.RequireActiveCompanyUser( // OWNER / MANAGER
			http.HandlerFunc(invoicecompanyininvsys.HSaveP12),
		),
	).Methods(http.MethodPut)

	// invsys #48: "Test connection" of the ATV user and password (not saved).
	r.Handle(
		"/companies/{companyId}/invoicing/setup/hacienda/test-login",
		security.RequireActiveCompanyUser( // OWNER / MANAGER
			http.HandlerFunc(invoicecompanyininvsys.HTestHaciendaLogin),
		),
	).Methods(http.MethodPost)

	r.Handle(
		"/companies/{companyId}/invoicing/setup/hacienda/p12",
		security.RequireActiveCompanyUser( // OWNER / MANAGER
			http.HandlerFunc(invoicecompanyininvsys.HDeleteP12),
		),
	).Methods(http.MethodDelete)

	r.Handle(
		"/companies/{companyId}/invoicing/setup/logo",
		security.RequireActiveCompanyMember( // any member (the logo is printed on invoices)
			http.HandlerFunc(invoicecompanyininvsys.HGetCompanyLogo),
		),
	).Methods(http.MethodGet)

	// =================================================================
	//  BRANDS (invsys #44): trade names of the company with their own logo
	//  (one identification number invoices from one company). Reading +
	//  logos = any member (the forms and prints use them); changing =
	//  OWNER / MANAGER.
	// =================================================================
	r.Handle(
		"/companies/{companyId}/invoicing/brands",
		security.RequireActiveCompanyMember(
			http.HandlerFunc(invoicebrandininvsys.HGetBrands),
		),
	).Methods(http.MethodGet)

	r.Handle(
		"/companies/{companyId}/invoicing/brands",
		security.RequireActiveCompanyUser( // OWNER / MANAGER
			http.HandlerFunc(invoicebrandininvsys.HCreateBrand),
		),
	).Methods(http.MethodPost)

	r.Handle(
		"/companies/{companyId}/invoicing/brands/settings",
		security.RequireActiveCompanyUser( // OWNER / MANAGER
			http.HandlerFunc(invoicebrandininvsys.HSaveBrandSettings),
		),
	).Methods(http.MethodPut)

	r.Handle(
		"/companies/{companyId}/invoicing/brands/branches",
		security.RequireActiveCompanyUser( // OWNER / MANAGER
			http.HandlerFunc(invoicebrandininvsys.HSaveBranchBrands),
		),
	).Methods(http.MethodPut)

	r.Handle(
		"/companies/{companyId}/invoicing/brands/logos/{logoId:[0-9]+}",
		security.RequireActiveCompanyMember( // any member (printed on the documents)
			http.HandlerFunc(invoicebrandininvsys.HGetBrandLogo),
		),
	).Methods(http.MethodGet)

	r.Handle(
		"/companies/{companyId}/invoicing/brands/{brandId:[0-9]+}",
		security.RequireActiveCompanyUser( // OWNER / MANAGER
			http.HandlerFunc(invoicebrandininvsys.HUpdateBrand),
		),
	).Methods(http.MethodPut)

	r.Handle(
		"/companies/{companyId}/invoicing/brands/{brandId:[0-9]+}/logo",
		security.RequireActiveCompanyUser( // OWNER / MANAGER
			http.HandlerFunc(invoicebrandininvsys.HSaveBrandLogo),
		),
	).Methods(http.MethodPut)

	r.Handle(
		"/companies/{companyId}/invoicing/brands/{brandId:[0-9]+}/logo",
		security.RequireActiveCompanyUser( // OWNER / MANAGER
			http.HandlerFunc(invoicebrandininvsys.HDeleteBrandLogo),
		),
	).Methods(http.MethodDelete)

	r.Handle(
		"/companies/{companyId}/invoicing/setup/us",
		security.RequireActiveCompanyUser( // OWNER / MANAGER
			http.HandlerFunc(invoicecompanyininvsys.HSaveUSConfig),
		),
	).Methods(http.MethodPut)

	// =================================================================
	//  INVOICING PLANS (invsys #8): a chosen plan stays PENDING until it is
	//  activated with sql/05_activate_plan.sql; sales and the customer get
	//  an email. Reading = any member; requesting = OWNER / MANAGER.
	// =================================================================
	r.Handle(
		"/companies/{companyId}/invoicing/plan",
		security.RequireActiveCompanyMember(
			http.HandlerFunc(invoiceplanininvsys.HGetCompanyPlan),
		),
	).Methods(http.MethodGet)

	r.Handle(
		"/companies/{companyId}/invoicing/plan/request",
		security.RequireActiveCompanyUser( // OWNER / MANAGER
			http.HandlerFunc(invoiceplanininvsys.HRequestPlan),
		),
	).Methods(http.MethodPost)

	r.Handle(
		"/companies/{companyId}/invoicing/api-request",
		security.RequireActiveCompanyUser( // OWNER / MANAGER
			http.HandlerFunc(invoiceplanininvsys.HRequestApiAccess),
		),
	).Methods(http.MethodPost)

	// =================================================================
	//  PRODUCTS AND SERVICES (invsys #10): rules by billing mode (HACIENDA:
	//  CABYS + Hacienda units + VAT codes; NO_ELECTRONIC: typed tax %).
	//  Reading + CABYS search = any member; changing = OWNER / MANAGER.
	// =================================================================
	r.Handle(
		"/companies/{companyId}/invoicing/products",
		security.RequireActiveCompanyMember(
			http.HandlerFunc(invoiceproductininvsys.HGetProducts),
		),
	).Methods(http.MethodGet)

	r.Handle(
		"/companies/{companyId}/invoicing/products",
		security.RequireActiveCompanyUser( // OWNER / MANAGER
			http.HandlerFunc(invoiceproductininvsys.HCreateProduct),
		),
	).Methods(http.MethodPost)

	r.Handle(
		"/companies/{companyId}/invoicing/products/{productId:[0-9]+}",
		security.RequireActiveCompanyUser( // OWNER / MANAGER
			http.HandlerFunc(invoiceproductininvsys.HUpdateProduct),
		),
	).Methods(http.MethodPut)

	r.Handle(
		"/companies/{companyId}/invoicing/products/{productId:[0-9]+}",
		security.RequireActiveCompanyUser( // OWNER / MANAGER
			http.HandlerFunc(invoiceproductininvsys.HDeleteProduct),
		),
	).Methods(http.MethodDelete)

	r.Handle(
		"/companies/{companyId}/invoicing/cabys",
		security.RequireActiveCompanyMember( // Hacienda's CABYS catalog (cached 1 h)
			http.HandlerFunc(invoiceproductininvsys.HSearchCabys),
		),
	).Methods(http.MethodGet)

	// =================================================================
	//  CUSTOMERS (invsys #11): receivers with Hacienda v4.4 rules when the
	//  company uses electronic invoice. Reading, creating and editing = any
	//  member (the cashier registers new customers); deleting = OWNER / MANAGER.
	// =================================================================
	r.Handle(
		"/companies/{companyId}/invoicing/customers",
		security.RequireActiveCompanyMember(
			http.HandlerFunc(invoicecustomerininvsys.HGetCustomers),
		),
	).Methods(http.MethodGet)

	r.Handle(
		"/companies/{companyId}/invoicing/customers",
		security.RequireActiveCompanyMember( // any member
			http.HandlerFunc(invoicecustomerininvsys.HCreateCustomer),
		),
	).Methods(http.MethodPost)

	r.Handle(
		"/companies/{companyId}/invoicing/customers/{customerId:[0-9]+}",
		security.RequireActiveCompanyMember( // any member
			http.HandlerFunc(invoicecustomerininvsys.HUpdateCustomer),
		),
	).Methods(http.MethodPut)

	r.Handle(
		"/companies/{companyId}/invoicing/customers/{customerId:[0-9]+}",
		security.RequireActiveCompanyUser( // OWNER / MANAGER
			http.HandlerFunc(invoicecustomerininvsys.HDeleteCustomer),
		),
	).Methods(http.MethodDelete)

	// Exoneration documents of a customer (invsys #41): any member lists them
	// (the invoice offers them); OWNER / MANAGER save them (they change the tax).
	r.Handle(
		"/companies/{companyId}/invoicing/customers/{customerId:[0-9]+}/exonerations",
		security.RequireActiveCompanyMember(
			http.HandlerFunc(invoicecustomerininvsys.HGetExonerations),
		),
	).Methods(http.MethodGet)

	r.Handle(
		"/companies/{companyId}/invoicing/customers/{customerId:[0-9]+}/exonerations",
		security.RequireActiveCompanyUser( // OWNER / MANAGER
			http.HandlerFunc(invoicecustomerininvsys.HSaveExoneration),
		),
	).Methods(http.MethodPost)

	r.Handle(
		"/companies/{companyId}/invoicing/customers/{customerId:[0-9]+}/exonerations/{exonerationId:[0-9]+}",
		security.RequireActiveCompanyUser( // OWNER / MANAGER
			http.HandlerFunc(invoicecustomerininvsys.HSaveExoneration),
		),
	).Methods(http.MethodPut)

	r.Handle(
		"/companies/{companyId}/invoicing/taxpayers/{identification}",
		security.RequireActiveCompanyMember( // Hacienda's taxpayer search (cached 1 h, HACIENDA mode)
			http.HandlerFunc(invoicecustomerininvsys.HLookupTaxpayer),
		),
	).Methods(http.MethodGet)

	// =================================================================
	//  OTHER CHARGES (invsys #11): catalog of OtrosCargos (10% service,
	//  stamps, delivery...). Reading = any member; changing = OWNER / MANAGER.
	// =================================================================
	r.Handle(
		"/companies/{companyId}/invoicing/other-charges",
		security.RequireActiveCompanyMember(
			http.HandlerFunc(invoiceotherchargeininvsys.HGetOtherCharges),
		),
	).Methods(http.MethodGet)

	r.Handle(
		"/companies/{companyId}/invoicing/other-charge-types",
		security.RequireActiveCompanyMember( // types from tbl_inv_other_charge_type (invsys #12, SQL only, cached 5 min)
			http.HandlerFunc(invoiceotherchargeininvsys.HGetOtherChargeTypes),
		),
	).Methods(http.MethodGet)

	// Users and permissions (invsys #14): OWNER / MANAGER have every option;
	// other members need the options given on the Permissions screen.
	r.Handle(
		"/companies/{companyId}/invoicing/my-access",
		security.RequireActiveCompanyMember( // any member: his own access (+ local sync)
			http.HandlerFunc(invoicecompanyuserininvsys.HGetMyAccess),
		),
	).Methods(http.MethodGet)

	r.Handle(
		"/companies/{companyId}/invoicing/users-access",
		security.RequireActiveCompanyUser( // OWNER / MANAGER
			http.HandlerFunc(invoicecompanyuserininvsys.HGetUsersAccess),
		),
	).Methods(http.MethodGet)

	r.Handle(
		"/companies/{companyId}/invoicing/users/{userId}/permissions",
		security.RequireActiveCompanyUser( // OWNER / MANAGER
			http.HandlerFunc(invoicecompanyuserininvsys.HReplaceUserPermissions),
		),
	).Methods(http.MethodPut)

	// Receiver messages (invsys #15): the mailbox of the company and the
	// documents received from suppliers. "option" = INV_RECEIVER_MESSAGES_ACCESS,
	// checked in the handler (OWNER / MANAGER always have it).
	r.Handle(
		"/companies/{companyId}/invoicing/mailbox",
		security.RequireActiveCompanyMember( // option
			http.HandlerFunc(invoicereceivedininvsys.HGetMailbox),
		),
	).Methods(http.MethodGet)

	r.Handle(
		"/companies/{companyId}/invoicing/mailbox",
		security.RequireActiveCompanyUser( // OWNER / MANAGER (holds a password)
			http.HandlerFunc(invoicereceivedininvsys.HSaveMailbox),
		),
	).Methods(http.MethodPut)

	r.Handle(
		"/companies/{companyId}/invoicing/mailbox/test",
		security.RequireActiveCompanyUser( // OWNER / MANAGER
			http.HandlerFunc(invoicereceivedininvsys.HTestMailbox),
		),
	).Methods(http.MethodPost)

	r.Handle(
		"/companies/{companyId}/invoicing/mailbox/check",
		security.RequireActiveCompanyMember( // option
			http.HandlerFunc(invoicereceivedininvsys.HCheckMailbox),
		),
	).Methods(http.MethodPost)

	r.Handle(
		"/companies/{companyId}/invoicing/received-documents",
		security.RequireActiveCompanyMember( // option
			http.HandlerFunc(invoicereceivedininvsys.HGetReceivedDocuments),
		),
	).Methods(http.MethodGet)

	r.Handle(
		"/companies/{companyId}/invoicing/received-documents/issuers",
		security.RequireActiveCompanyMember( // option (autocomplete of the filter, invsys #17)
			http.HandlerFunc(invoicereceivedininvsys.HGetReceivedIssuers),
		),
	).Methods(http.MethodGet)

	r.Handle(
		"/companies/{companyId}/invoicing/received-documents/{receivedId:[0-9]+}/files/{fileId:[0-9]+}",
		security.RequireActiveCompanyMember( // option
			http.HandlerFunc(invoicereceivedininvsys.HGetReceivedFile),
		),
	).Methods(http.MethodGet)

	r.Handle(
		"/companies/{companyId}/invoicing/received-documents/{receivedId:[0-9]+}/lines",
		security.RequireActiveCompanyMember( // option (items for a partial acceptance, invsys #20)
			http.HandlerFunc(invoicereceivedininvsys.HGetReceivedDocumentLines),
		),
	).Methods(http.MethodGet)

	r.Handle(
		"/companies/{companyId}/invoicing/received-documents/{receivedId:[0-9]+}/answer",
		security.RequireActiveCompanyMember( // option
			http.HandlerFunc(invoicereceivedininvsys.HSaveReceivedAnswer),
		),
	).Methods(http.MethodPost)

	// invsys #39: the answer sent to Hacienda (MensajeReceptor).
	r.Handle(
		"/companies/{companyId}/invoicing/received-documents/{receivedId:[0-9]+}",
		security.RequireActiveCompanyMember( // option (one document + history)
			http.HandlerFunc(invoicereceivedininvsys.HGetReceivedDocument),
		),
	).Methods(http.MethodGet)

	r.Handle(
		"/companies/{companyId}/invoicing/received-documents/{receivedId:[0-9]+}/answer/send",
		security.RequireActiveCompanyMember( // option (Send to Hacienda / Send now)
			http.HandlerFunc(invoicereceivedininvsys.HSendReceivedAnswer),
		),
	).Methods(http.MethodPost)

	r.Handle(
		"/companies/{companyId}/invoicing/received-documents/{receivedId:[0-9]+}/answer/check",
		security.RequireActiveCompanyMember( // option (Check now)
			http.HandlerFunc(invoicereceivedininvsys.HCheckReceivedAnswer),
		),
	).Methods(http.MethodPost)

	// Issued documents (invsys #21): invoices, tickets, notes, purchase and
	// export invoices, cancellations. "option" = the option of each document
	// type, checked in the handler (OWNER / MANAGER always have it).
	r.Handle(
		"/companies/{companyId}/invoicing/issued-documents",
		security.RequireActiveCompanyMember( // option of the document type
			http.HandlerFunc(invoiceissuedininvsys.HIssueDocument),
		),
	).Methods(http.MethodPost)

	r.Handle(
		"/companies/{companyId}/invoicing/issued-documents",
		security.RequireActiveCompanyMember( // INV_ISSUED_DOCUMENTS_ACCESS (invsys #22)
			http.HandlerFunc(invoiceissuedininvsys.HGetIssuedDocuments),
		),
	).Methods(http.MethodGet)

	r.Handle(
		"/companies/{companyId}/invoicing/issued-documents/receivers",
		security.RequireActiveCompanyMember( // INV_ISSUED_DOCUMENTS_ACCESS (invsys #22)
			http.HandlerFunc(invoiceissuedininvsys.HGetIssuedReceivers),
		),
	).Methods(http.MethodGet)

	r.Handle(
		"/companies/{companyId}/invoicing/issued-documents/references",
		security.RequireActiveCompanyMember( // any issuing option (notes, cancellations, replacements)
			http.HandlerFunc(invoiceissuedininvsys.HGetIssuedReferences),
		),
	).Methods(http.MethodGet)

	// Import invoices from Excel / CSV (invsys #30): the template and the
	// check of the file (nothing is saved; the screen then issues each row with
	// POST .../issued-documents).
	r.Handle(
		"/companies/{companyId}/invoicing/issued-documents/import/template",
		security.RequireActiveCompanyMember( // INV_IMPORT_DOCUMENTS_ACCESS
			http.HandlerFunc(invoiceissuedininvsys.HGetImportTemplate),
		),
	).Methods(http.MethodGet)

	r.Handle(
		"/companies/{companyId}/invoicing/issued-documents/import/check",
		security.RequireActiveCompanyMember( // INV_IMPORT_DOCUMENTS_ACCESS (+ the option of each document type)
			http.HandlerFunc(invoiceissuedininvsys.HCheckImport),
		),
	).Methods(http.MethodPost)

	r.Handle(
		"/companies/{companyId}/invoicing/issued-documents/{issuedId:[0-9]+}",
		security.RequireActiveCompanyMember( // any issuing option or INV_ISSUED_DOCUMENTS_ACCESS
			http.HandlerFunc(invoiceissuedininvsys.HGetIssuedDocument),
		),
	).Methods(http.MethodGet)

	r.Handle(
		"/companies/{companyId}/invoicing/issued-documents/{issuedId:[0-9]+}/files/{kind:(?:xml|pdf|hacienda)}",
		security.RequireActiveCompanyMember( // any issuing option or INV_ISSUED_DOCUMENTS_ACCESS
			http.HandlerFunc(invoiceissuedininvsys.HGetIssuedFile),
		),
	).Methods(http.MethodGet)

	// Balance of a document: what is left of it and of each line (invsys #23).
	r.Handle(
		"/companies/{companyId}/invoicing/issued-documents/{issuedId:[0-9]+}/balance",
		security.RequireActiveCompanyMember( // any issuing option or INV_ISSUED_DOCUMENTS_ACCESS
			http.HandlerFunc(invoiceissuedininvsys.HGetIssuedBalance),
		),
	).Methods(http.MethodGet)

	r.Handle(
		"/companies/{companyId}/invoicing/issued-documents/{issuedId:[0-9]+}/cancel",
		security.RequireActiveCompanyMember( // INV_CANCELLATIONS_ACCESS
			http.HandlerFunc(invoiceissuedininvsys.HCancelIssuedDocument),
		),
	).Methods(http.MethodPost)

	// Sending to Hacienda and e-mail to the customer (invsys #24): the buttons
	// of Issued documents -> View (the sending itself is automatic).
	r.Handle(
		"/companies/{companyId}/invoicing/issued-documents/{issuedId:[0-9]+}/send",
		security.RequireActiveCompanyMember( // any issuing option or INV_ISSUED_DOCUMENTS_ACCESS
			http.HandlerFunc(invoiceissuedininvsys.HSendIssuedDocument),
		),
	).Methods(http.MethodPost)

	r.Handle(
		"/companies/{companyId}/invoicing/issued-documents/{issuedId:[0-9]+}/check",
		security.RequireActiveCompanyMember( // any issuing option or INV_ISSUED_DOCUMENTS_ACCESS
			http.HandlerFunc(invoiceissuedininvsys.HCheckIssuedDocument),
		),
	).Methods(http.MethodPost)

	r.Handle(
		"/companies/{companyId}/invoicing/issued-documents/{issuedId:[0-9]+}/email",
		security.RequireActiveCompanyMember( // any issuing option or INV_ISSUED_DOCUMENTS_ACCESS
			http.HandlerFunc(invoiceissuedininvsys.HEmailIssuedDocument),
		),
	).Methods(http.MethodPost)

	// Check a key (invsys #18): the status at Hacienda of any electronic
	// document by its key. "option" = INV_KEY_STATUS_ACCESS, checked in the
	// handler (OWNER / MANAGER always have it).
	r.Handle(
		"/companies/{companyId}/invoicing/key-status",
		security.RequireActiveCompanyMember( // option
			http.HandlerFunc(invoicekeystatusininvsys.HGetKeyStatus),
		),
	).Methods(http.MethodGet)

	r.Handle(
		"/companies/{companyId}/invoicing/other-charges",
		security.RequireActiveCompanyUser( // OWNER / MANAGER
			http.HandlerFunc(invoiceotherchargeininvsys.HCreateOtherCharge),
		),
	).Methods(http.MethodPost)

	r.Handle(
		"/companies/{companyId}/invoicing/other-charges/{chargeId:[0-9]+}",
		security.RequireActiveCompanyUser( // OWNER / MANAGER
			http.HandlerFunc(invoiceotherchargeininvsys.HUpdateOtherCharge),
		),
	).Methods(http.MethodPut)

	r.Handle(
		"/companies/{companyId}/invoicing/other-charges/{chargeId:[0-9]+}",
		security.RequireActiveCompanyUser( // OWNER / MANAGER
			http.HandlerFunc(invoiceotherchargeininvsys.HDeleteOtherCharge),
		),
	).Methods(http.MethodDelete)

	// =================================================================
	//  BRANCHES, CASH REGISTERS AND SHIFTS (invsys #26): the register
	//  chosen when a document is issued gives the branch and terminal of
	//  its consecutive. Maintenance = OWNER / MANAGER; "mine" = any member
	//  (the document forms); shifts = INV_CASH_REGISTERS_ACCESS (checked in
	//  the handlers; a cashier sees and closes only his own shifts).
	// =================================================================
	r.Handle(
		"/companies/{companyId}/invoicing/branches",
		security.RequireActiveCompanyUser( // OWNER / MANAGER
			http.HandlerFunc(invoicecashregisterininvsys.HGetBranches),
		),
	).Methods(http.MethodGet)

	r.Handle(
		"/companies/{companyId}/invoicing/branches",
		security.RequireActiveCompanyUser( // OWNER / MANAGER
			http.HandlerFunc(invoicecashregisterininvsys.HCreateBranch),
		),
	).Methods(http.MethodPost)

	r.Handle(
		"/companies/{companyId}/invoicing/branches/{branchId:[0-9]+}",
		security.RequireActiveCompanyUser( // OWNER / MANAGER
			http.HandlerFunc(invoicecashregisterininvsys.HUpdateBranch),
		),
	).Methods(http.MethodPut)

	r.Handle(
		"/companies/{companyId}/invoicing/branches/{branchId:[0-9]+}",
		security.RequireActiveCompanyUser( // OWNER / MANAGER
			http.HandlerFunc(invoicecashregisterininvsys.HDeleteBranch),
		),
	).Methods(http.MethodDelete)

	// invsys #33: "only assigned users" (before {registerId}: not a number anyway).
	r.Handle(
		"/companies/{companyId}/invoicing/cash-registers/settings",
		security.RequireActiveCompanyUser( // OWNER / MANAGER
			http.HandlerFunc(invoicecashregisterininvsys.HGetCashRegisterSettings),
		),
	).Methods(http.MethodGet)

	r.Handle(
		"/companies/{companyId}/invoicing/cash-registers/settings",
		security.RequireActiveCompanyUser( // OWNER / MANAGER
			http.HandlerFunc(invoicecashregisterininvsys.HSaveCashRegisterSettings),
		),
	).Methods(http.MethodPut)

	r.Handle(
		"/companies/{companyId}/invoicing/cash-registers/mine",
		security.RequireActiveCompanyMember( // any member: the registers he can issue on
			http.HandlerFunc(invoicecashregisterininvsys.HGetMyCashRegisters),
		),
	).Methods(http.MethodGet)

	r.Handle(
		"/companies/{companyId}/invoicing/cash-registers",
		security.RequireActiveCompanyUser( // OWNER / MANAGER
			http.HandlerFunc(invoicecashregisterininvsys.HGetCashRegisters),
		),
	).Methods(http.MethodGet)

	r.Handle(
		"/companies/{companyId}/invoicing/cash-registers",
		security.RequireActiveCompanyUser( // OWNER / MANAGER
			http.HandlerFunc(invoicecashregisterininvsys.HCreateCashRegister),
		),
	).Methods(http.MethodPost)

	r.Handle(
		"/companies/{companyId}/invoicing/cash-registers/{registerId:[0-9]+}",
		security.RequireActiveCompanyUser( // OWNER / MANAGER
			http.HandlerFunc(invoicecashregisterininvsys.HUpdateCashRegister),
		),
	).Methods(http.MethodPut)

	r.Handle(
		"/companies/{companyId}/invoicing/cash-registers/{registerId:[0-9]+}",
		security.RequireActiveCompanyUser( // OWNER / MANAGER
			http.HandlerFunc(invoicecashregisterininvsys.HDeleteCashRegister),
		),
	).Methods(http.MethodDelete)

	r.Handle(
		"/companies/{companyId}/invoicing/cash-registers/{registerId:[0-9]+}/users",
		security.RequireActiveCompanyUser( // OWNER / MANAGER
			http.HandlerFunc(invoicecashregisterininvsys.HReplaceCashRegisterUsers),
		),
	).Methods(http.MethodPut)

	r.Handle(
		"/companies/{companyId}/invoicing/cash-registers/{registerId:[0-9]+}/shifts",
		security.RequireActiveCompanyMember( // INV_CASH_REGISTERS_ACCESS (handler)
			http.HandlerFunc(invoicecashregisterininvsys.HOpenShift),
		),
	).Methods(http.MethodPost)

	r.Handle(
		"/companies/{companyId}/invoicing/shifts",
		security.RequireActiveCompanyMember( // INV_CASH_REGISTERS_ACCESS (handler); a cashier only his own
			http.HandlerFunc(invoicecashregisterininvsys.HGetShifts),
		),
	).Methods(http.MethodGet)

	r.Handle(
		"/companies/{companyId}/invoicing/shifts/{shiftId:[0-9]+}",
		security.RequireActiveCompanyMember( // INV_CASH_REGISTERS_ACCESS (handler); his own or OWNER / MANAGER
			http.HandlerFunc(invoicecashregisterininvsys.HGetShift),
		),
	).Methods(http.MethodGet)

	r.Handle(
		"/companies/{companyId}/invoicing/shifts/{shiftId:[0-9]+}/close",
		security.RequireActiveCompanyMember( // INV_CASH_REGISTERS_ACCESS (handler); his own or OWNER / MANAGER
			http.HandlerFunc(invoicecashregisterininvsys.HCloseShift),
		),
	).Methods(http.MethodPost)

	// =================================================================
	//  CASH CLOSING (invsys #33): cash pickups (to the safe) and cash
	//  added on an open shift; options Cash registers, Point of sale or
	//  Cash closing (checked in the handlers); cancel = OWNER / MANAGER.
	// =================================================================
	r.Handle(
		"/companies/{companyId}/invoicing/shifts/{shiftId:[0-9]+}/movements",
		security.RequireActiveCompanyMember( // option (handler); his shift or OWNER / MANAGER
			http.HandlerFunc(invoicecashregisterininvsys.HAddCashMovement),
		),
	).Methods(http.MethodPost)

	r.Handle(
		"/companies/{companyId}/invoicing/cash-movements",
		security.RequireActiveCompanyMember( // option (handler); a cashier only his shifts
			http.HandlerFunc(invoicecashregisterininvsys.HGetCashMovements),
		),
	).Methods(http.MethodGet)

	r.Handle(
		"/companies/{companyId}/invoicing/cash-movements/{movementId:[0-9]+}/cancel",
		security.RequireActiveCompanyMember( // option (handler) + OWNER / MANAGER (business)
			http.HandlerFunc(invoicecashregisterininvsys.HCancelCashMovement),
		),
	).Methods(http.MethodPost)

	// =================================================================
	//  REPORTS (invsys #34): option INV_REPORTS_ACCESS (checked in the
	//  handlers; OWNER / MANAGER always). "options" is registered before
	//  {report} so it is not taken as a report.
	// =================================================================
	r.Handle(
		"/companies/{companyId}/invoicing/reports/options",
		security.RequireActiveCompanyMember( // option (handler)
			http.HandlerFunc(invoicereportininvsys.HGetReportOptions),
		),
	).Methods(http.MethodGet)

	r.Handle(
		"/companies/{companyId}/invoicing/reports/{report:[A-Za-z_]+}",
		security.RequireActiveCompanyMember( // option (handler)
			http.HandlerFunc(invoicereportininvsys.HGetReport),
		),
	).Methods(http.MethodGet)

	// =================================================================
	//  INVOICE BY VOICE (invsys #36): the daily limit of the plan. The
	//  sentences go to Aleph (usersAppAK POST /aichat/voice-invoice);
	//  here only the counter. Option INV_INVOICES_ACCESS (checked in the
	//  handlers; OWNER / MANAGER always).
	// =================================================================
	r.Handle(
		"/companies/{companyId}/invoicing/voice/usage",
		security.RequireActiveCompanyMember( // option (handler)
			http.HandlerFunc(invoicevoiceininvsys.HGetVoiceUsage),
		),
	).Methods(http.MethodGet)

	r.Handle(
		"/companies/{companyId}/invoicing/voice/usage",
		security.RequireActiveCompanyMember( // option (handler)
			http.HandlerFunc(invoicevoiceininvsys.HTakeVoiceSentence),
		),
	).Methods(http.MethodPost)

	// invsys #38: the panel gives a sentence back when Aleph could not answer.
	r.Handle(
		"/companies/{companyId}/invoicing/voice/usage/return",
		security.RequireActiveCompanyMember( // option (handler)
			http.HandlerFunc(invoicevoiceininvsys.HGiveBackVoiceSentence),
		),
	).Methods(http.MethodPost)

	return corsHandler(r)
}

func HomeHandler(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{
		"message": "invsys (invoicing) backend running correctly",
	})
}

func HealthHandler(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{
		"status": "ok",
	})
}

func writeJSON(w http.ResponseWriter, statusCode int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(statusCode)
	if err := json.NewEncoder(w).Encode(data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}
