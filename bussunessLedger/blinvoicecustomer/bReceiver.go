package blinvoicecustomer

import (
	"errors"
	"strings"

	dbmanager "github.com/milbertk/invsys/dataBasesLedger/dbManager"
	"github.com/milbertk/invsys/dataBasesLedger/invoicecustomer"
)

// The customer sent inside a document (invsys #29, 2026-12-06): a document
// from another system (API, Service Hub, a restaurant) brings its customer
// with it ("receiver") instead of a customer saved in invsys. The document
// keeps its own copy; with "saveCustomer" the customer is also saved in
// Customers, in the same transaction as the document.

// SaveReceiver saves the receiver of a document (already checked by
// NormalizeCustomer) and returns its customerId:
//   - a new ID type + number creates the customer (ACTIVE);
//   - an ID already saved updates only the data that came (name, commercial
//     name, e-mails, phone, address, economic activity) and keeps the rest
//     (status, usual sale condition and credit days);
//   - supplier (a purchase invoice) also marks it "Also a supplier".
//
// ErrDuplicateIdentification when another save created the same ID at the
// same moment.
func SaveReceiver(exec dbmanager.Executor, companyID string, user Requester, receiver invoicecustomer.CustomerS, supplier bool) (int64, bool, error) {
	companyID = strings.TrimSpace(companyID)
	if receiver.IdentificationType == nil || receiver.IdentificationNumber == nil {
		return 0, false, invalid("saving the customer needs its ID")
	}
	existing, err := invoicecustomer.SelectByIdentification(exec, companyID,
		*receiver.IdentificationType, *receiver.IdentificationNumber, true)
	if err != nil {
		return 0, false, err
	}

	if existing == nil {
		receiver.CompanyID = companyID
		receiver.CustomerID = 0
		receiver.IsSupplier = receiver.IsSupplier || supplier
		receiver.Status = invoicecustomer.StatusActive
		if receiver.DefaultSaleCondition == "" {
			receiver.DefaultSaleCondition = "01"
		}
		receiver.CreatedBy = userLabel(user)
		if err := receiver.InsertWith(exec); err != nil {
			if errors.Is(err, invoicecustomer.ErrDuplicateIdentification) {
				return 0, false, ErrDuplicateIdentification
			}
			return 0, false, err
		}
		return receiver.CustomerID, true, nil
	}

	mergeReceiver(existing, receiver)
	existing.IsSupplier = existing.IsSupplier || supplier
	existing.UpdatedBy = userLabel(user)
	if err := existing.UpdateWith(exec); err != nil {
		if errors.Is(err, invoicecustomer.ErrDuplicateIdentification) {
			return 0, false, ErrDuplicateIdentification
		}
		return 0, false, err
	}
	return existing.CustomerID, false, nil
}

// mergeReceiver copies into the saved customer the data that came with the
// document (pure, tested).
func mergeReceiver(saved *invoicecustomer.CustomerS, receiver invoicecustomer.CustomerS) {
	saved.Name = receiver.Name
	if receiver.CommercialName != nil {
		saved.CommercialName = receiver.CommercialName
	}
	if receiver.Email != nil {
		saved.Email = receiver.Email
	}
	if receiver.CopyEmail != nil {
		saved.CopyEmail = receiver.CopyEmail
	}
	if receiver.Phone != nil {
		saved.PhoneCountryCode, saved.Phone = receiver.PhoneCountryCode, receiver.Phone
	}
	if receiver.ProvinceCode != nil {
		saved.ProvinceCode, saved.CantonCode, saved.DistrictCode = receiver.ProvinceCode, receiver.CantonCode, receiver.DistrictCode
		saved.Neighborhood, saved.OtherAddress = receiver.Neighborhood, receiver.OtherAddress
		saved.ForeignAddress = nil
	}
	if receiver.ForeignAddress != nil {
		saved.ForeignAddress = receiver.ForeignAddress
		saved.ProvinceCode, saved.CantonCode, saved.DistrictCode, saved.Neighborhood, saved.OtherAddress = nil, nil, nil, nil, nil
	}
	if receiver.EconomicActivityCode != nil {
		saved.EconomicActivityCode = receiver.EconomicActivityCode
	}
}
