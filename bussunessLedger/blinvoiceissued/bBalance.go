package blinvoiceissued

import (
	"strings"
	"time"

	dbmanager "github.com/milbertk/invsys/dataBasesLedger/dbManager"
	"github.com/milbertk/invsys/dataBasesLedger/invoiceissued"
)

// Balance of a document (invsys #23, 2026-12-03): what is left of it after
// its notes.
//
//	available = total + active debit notes - active credit notes
//
// A note is active while it is not cancelled itself and not rejected by
// Hacienda. A debit note that cancels a credit note does not add to the
// balance of that credit note.
//
// Rules (checked again inside the save, with the document locked):
//   - a credit note cannot credit more than what is left (0.01 of margin for
//     the rounding of the parts);
//   - a line of a credit note linked to a line of the document ("Choose
//     items") cannot credit more quantity than what is left of that line, and
//     a linked other charge with a fixed amount not more than its amount;
//   - a cancelled document, or one rejected by Hacienda, gets no more notes.

// balanceMargin: 0.01 of the currency (rounding of the parts of a document).
const balanceMargin = int64(1000)

// unitsOf converts a stored decimal to exact units.
func unitsOf(value invoiceissued.Decimal, decimals int) (int64, error) {
	if strings.TrimSpace(string(value)) == "" {
		return 0, nil
	}
	return Number(string(value)).units(decimals)
}

// lineCredit: what the active credit notes credit of one line.
type lineCredit struct {
	Quantity int64 // 0.001
	Discount int64 // 0.00001
	Amount   int64 // line total, 0.00001
}

// balanceData is the balance of one document.
type balanceData struct {
	Document *invoiceissued.IssuedDocumentS
	Total    int64
	Credited int64
	Debited  int64
	Notes    []invoiceissued.IssuedDocumentS
	Lines    map[int]lineCredit // line number -> credited
	Charges  map[int]int64      // charge number -> credited amount
}

func (b *balanceData) available() int64 { return b.Total + b.Debited - b.Credited }

// loadBalance reads the notes of a document and what they credit.
func loadBalance(exec dbmanager.Executor, companyID string, doc *invoiceissued.IssuedDocumentS) (*balanceData, error) {
	b := &balanceData{Document: doc, Lines: map[int]lineCredit{}, Charges: map[int]int64{}}
	var err error
	if b.Total, err = unitsOf(doc.Total, moneyDecimals); err != nil {
		return nil, err
	}
	if b.Notes, err = invoiceissued.SelectNotesOf(exec, companyID, doc.IssuedID); err != nil {
		return nil, err
	}
	for _, note := range b.Notes {
		if !invoiceissued.NoteIsActive(note) {
			continue
		}
		total, err := unitsOf(note.Total, moneyDecimals)
		if err != nil {
			return nil, err
		}
		switch {
		case note.DocumentType == TypeCreditNote:
			b.Credited += total
		case note.DocumentType == TypeDebitNote && note.Purpose != invoiceissued.PurposeAnnulment:
			b.Debited += total
		}
	}
	lines, err := invoiceissued.SelectCreditedLines(exec, doc.IssuedID)
	if err != nil {
		return nil, err
	}
	for number, c := range lines {
		var credit lineCredit
		if credit.Quantity, err = unitsOf(c.Quantity, quantityDecimals); err != nil {
			return nil, err
		}
		if credit.Discount, err = unitsOf(c.Discount, moneyDecimals); err != nil {
			return nil, err
		}
		if credit.Amount, err = unitsOf(c.Amount, moneyDecimals); err != nil {
			return nil, err
		}
		b.Lines[number] = credit
	}
	charges, err := invoiceissued.SelectCreditedCharges(exec, doc.IssuedID)
	if err != nil {
		return nil, err
	}
	for number, c := range charges {
		if b.Charges[number], err = unitsOf(c.Amount, moneyDecimals); err != nil {
			return nil, err
		}
	}
	return b, nil
}

// lineFromIssued: a stored line as a line to calculate again (same product,
// CABYS, price, discount and VAT).
func lineFromIssued(l invoiceissued.IssuedLineS) (lineData, error) {
	line := lineData{
		ProductID: l.ProductID, Code: trimPtr(l.Code), Cabys: trimPtr(l.CabysCode), Tariff: trimPtr(l.TariffCode),
		Description: l.Description, Unit: l.UnitOfMeasure, CommercialUnit: trimPtr(l.CommercialUnit),
		IsService: l.IsService, RateCode: l.IvaRateCode,
	}
	if e := l.Exoneration; e != nil { // #41: a credit note keeps the exoneration of the line
		rate, err := unitsOf(e.Rate, rateDecimals)
		if err != nil {
			return line, err
		}
		line.Exo = &exonerationData{
			DocumentType: e.DocumentType, DocumentTypeOther: trimPtr(e.DocumentTypeOther), Number: e.DocumentNumber,
			Article: e.Article, Clause: e.Clause, Institution: e.Institution, InstitutionOther: trimPtr(e.InstitutionOther),
			IssuedAt: e.IssuedAt, Rate: rate,
		}
	}
	var err error
	if line.Quantity, err = unitsOf(l.Quantity, quantityDecimals); err != nil {
		return line, err
	}
	if line.UnitPrice, err = unitsOf(l.UnitPrice, moneyDecimals); err != nil {
		return line, err
	}
	if line.Discount, err = unitsOf(l.Discount, moneyDecimals); err != nil {
		return line, err
	}
	return line, nil
}

// chargeFromIssued: a stored other charge as a charge to calculate again.
func chargeFromIssued(c invoiceissued.IssuedChargeS) (chargeData, error) {
	charge := chargeData{
		ChargeID: c.ChargeID, Type: c.ChargeType, TypeName: trimPtr(c.OtherTypeName), ThirdIDType: trimPtr(c.ThirdPartyIDType),
		ThirdID: trimPtr(c.ThirdPartyID), ThirdName: trimPtr(c.ThirdPartyName), Description: c.Description,
	}
	if c.Percentage != nil {
		percent, err := unitsOf(*c.Percentage, percentDecimals)
		if err != nil {
			return charge, err
		}
		charge.Percent = &percent
		return charge, nil
	}
	amount, err := unitsOf(c.Amount, moneyDecimals)
	charge.Amount = amount
	return charge, err
}

// partOfLine: the discount of a part of a line (quantity of the part). When
// the part is all that is left of the line, it takes the rest of the
// discount, so the parts always add up to the line.
func partOfLine(line lineData, quantity int64, credited lineCredit) lineData {
	whole := line.Quantity
	switch {
	case quantity+credited.Quantity == whole:
		line.Discount -= credited.Discount
	case whole > 0:
		line.Discount = mulDiv(line.Discount, quantity, whole)
	}
	line.Quantity = quantity
	amount := mulDiv(quantity, line.UnitPrice, quantityScale)
	if line.Discount > amount {
		line.Discount = amount
	}
	if line.Discount < 0 {
		line.Discount = 0
	}
	return line
}

// loadSource reads the lines, charges and balance of the referenced document
// (once), for the lines and charges of a credit note linked to it.
func (p *prepared) loadSource() error {
	if p.sourceBalance != nil {
		return nil
	}
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return err
	}
	lines, err := invoiceissued.SelectLines(db, p.Referenced.IssuedID)
	if err != nil {
		return err
	}
	charges, err := invoiceissued.SelectCharges(db, p.Referenced.IssuedID)
	if err != nil {
		return err
	}
	balance, err := loadBalance(db, p.CompanyID, p.Referenced)
	if err != nil {
		return err
	}
	p.sourceLines = map[int]invoiceissued.IssuedLineS{}
	for _, l := range lines {
		p.sourceLines[l.LineNumber] = l
	}
	p.sourceCharges = map[int]invoiceissued.IssuedChargeS{}
	for _, c := range charges {
		p.sourceCharges[c.ChargeNumber] = c
	}
	p.sourceBalance = balance
	return nil
}

// canLink: only a credit note that points to a document of invsys links its
// lines and charges to the lines and charges of that document.
func (p *prepared) canLink() bool {
	return p.Type == TypeCreditNote && p.Referenced != nil
}

// lineFromSource: a line of a credit note that credits a quantity of a line
// of the referenced document (everything else comes from that line).
func (p *prepared) lineFromSource(label string, number int, quantity Number) (lineData, error) {
	if !p.canLink() {
		return lineData{}, invalid("%s: only a credit note that points to a document of invsys can credit its lines", label)
	}
	if err := p.loadSource(); err != nil {
		return lineData{}, err
	}
	original, ok := p.sourceLines[number]
	if !ok {
		return lineData{}, invalid("%s: line %d of the referenced document does not exist", label, number)
	}
	line, err := lineFromIssued(original)
	if err != nil {
		return lineData{}, err
	}
	qty, err := quantity.units(quantityDecimals)
	if err != nil || qty <= 0 {
		return lineData{}, invalid("%s: the quantity must be more than 0 (up to 3 decimals)", label)
	}
	line = partOfLine(line, qty, p.sourceBalance.Lines[number])
	n := number
	line.SourceLine = &n
	return line, nil
}

// chargeFromSource: an other charge of a credit note that credits an other
// charge of the referenced document (a percentage keeps its percentage; a
// fixed amount credits the amount typed).
func (p *prepared) chargeFromSource(label string, number int, amount Number) (chargeData, error) {
	if !p.canLink() {
		return chargeData{}, invalid("%s: only a credit note that points to a document of invsys can credit its other charges", label)
	}
	if err := p.loadSource(); err != nil {
		return chargeData{}, err
	}
	original, ok := p.sourceCharges[number]
	if !ok {
		return chargeData{}, invalid("%s: other charge %d of the referenced document does not exist", label, number)
	}
	charge, err := chargeFromIssued(original)
	if err != nil {
		return chargeData{}, err
	}
	if charge.Percent == nil {
		value, err := amount.units(moneyDecimals)
		if err != nil || value <= 0 {
			return chargeData{}, invalid("%s: write the amount to credit", label)
		}
		charge.Amount = value
	}
	n := number
	charge.SourceCharge = &n
	return charge, nil
}

// checkNoteBalance runs inside the save, with the referenced document locked
// (two notes of the same document never pass the balance at the same time).
func (p *prepared) checkNoteBalance(exec dbmanager.Executor, original *invoiceissued.IssuedDocumentS, lines []calcLine, charges []chargeData, total int64) error {
	if p.Type != TypeCreditNote && p.Type != TypeDebitNote {
		return nil
	}
	name := documentName(original.DocumentType, original.Electronic) + " " + original.Consecutive
	if original.HaciendaStatus == invoiceissued.HaciendaRejected {
		return invalid("%s was rejected by Hacienda: it has no legal effect and cannot get notes (replace it with code 16)", name)
	}
	if p.Purpose != invoiceissued.PurposeAnnulment && original.CancelledByID != nil {
		return invalid("%s is cancelled: it cannot get more notes", name)
	}
	if p.Type != TypeCreditNote {
		return nil
	}
	b, err := loadBalance(exec, p.CompanyID, original)
	if err != nil {
		return err
	}
	if left := b.available(); total > left+balanceMargin {
		if left < 0 {
			left = 0
		}
		return invalid("the credit note (%s %s) is more than what is left of %s (%s %s)",
			original.Currency, money(total), name, original.Currency, money(left))
	}

	originalLines, err := invoiceissued.SelectLines(exec, original.IssuedID)
	if err != nil {
		return err
	}
	byLine := map[int]invoiceissued.IssuedLineS{}
	for _, l := range originalLines {
		byLine[l.LineNumber] = l
	}
	asked := map[int]int64{}
	for _, l := range lines {
		if l.SourceLine != nil {
			asked[*l.SourceLine] += l.Quantity
		}
	}
	for number, quantity := range asked {
		line, ok := byLine[number]
		if !ok {
			return invalid("line %d of the referenced document does not exist", number)
		}
		whole, err := unitsOf(line.Quantity, quantityDecimals)
		if err != nil {
			return err
		}
		left := whole - b.Lines[number].Quantity
		if quantity > left {
			if left < 0 {
				left = 0
			}
			return invalid("line %d of %s (%s): only %s left to credit", number, name, line.Description, trimZeros(quantityText(left)))
		}
	}

	originalCharges, err := invoiceissued.SelectCharges(exec, original.IssuedID)
	if err != nil {
		return err
	}
	byCharge := map[int]invoiceissued.IssuedChargeS{}
	for _, c := range originalCharges {
		byCharge[c.ChargeNumber] = c
	}
	askedCharges := map[int]int64{}
	for _, c := range charges {
		if c.SourceCharge != nil && c.Percent == nil {
			askedCharges[*c.SourceCharge] += c.Amount
		}
	}
	for number, amount := range askedCharges {
		charge, ok := byCharge[number]
		if !ok {
			return invalid("other charge %d of the referenced document does not exist", number)
		}
		whole, err := unitsOf(charge.Amount, moneyDecimals)
		if err != nil {
			return err
		}
		if left := whole - b.Charges[number]; amount > left {
			if left < 0 {
				left = 0
			}
			return invalid("other charge %d of %s (%s): only %s %s left to credit", number, name, charge.Description, original.Currency, money(left))
		}
	}
	return nil
}

// ---- views ------------------------------------------------------------------

// NoteView is a note that points to the document.
type NoteView struct {
	*LinkView
	ReferenceCode   *string `json:"referenceCode"`
	ReferenceReason *string `json:"referenceReason"`
	Active          bool    `json:"active"` // counts in the balance
}

// BalanceLineView is a line of the document with what is left of it.
type BalanceLineView struct {
	invoiceissued.IssuedLineS
	CreditedQuantity  invoiceissued.Decimal `json:"creditedQuantity"`
	AvailableQuantity invoiceissued.Decimal `json:"availableQuantity"`
	CreditedAmount    invoiceissued.Decimal `json:"creditedAmount"`
}

// BalanceChargeView is an other charge of the document with what is left of it.
type BalanceChargeView struct {
	invoiceissued.IssuedChargeS
	CreditedAmount  invoiceissued.Decimal `json:"creditedAmount"`
	AvailableAmount invoiceissued.Decimal `json:"availableAmount"`
}

// BalanceView is the balance of a document (GET .../{issuedId}/balance; the
// detail has it without lines).
type BalanceView struct {
	IssuedID     int64                 `json:"issuedId"`
	DocumentType string                `json:"documentType"`
	DocumentName string                `json:"documentName"`
	Electronic   bool                  `json:"electronic"`
	Category     string                `json:"category"`
	Consecutive  string                `json:"consecutive"`
	Key          *string               `json:"key"`
	IssuedAt     time.Time             `json:"issuedAt"`
	CustomerID   *int64                `json:"customerId"`
	ReceiverName *string               `json:"receiverName"`
	ReceiverID   *string               `json:"receiverIdentification"`
	Currency     string                `json:"currency"`
	ExchangeRate invoiceissued.Decimal `json:"exchangeRate"`
	Total        invoiceissued.Decimal `json:"total"`
	Credited     invoiceissued.Decimal `json:"credited"`
	Debited      invoiceissued.Decimal `json:"debited"`
	Available    invoiceissued.Decimal `json:"available"`
	Cancelled    bool                  `json:"cancelled"`
	Rejected     bool                  `json:"rejected"`
	CanCredit    bool                  `json:"canCredit"` // a credit note can point to it
	CanDebit     bool                  `json:"canDebit"`  // a debit note can point to it
	CanCancel    bool                  `json:"canCancel"` // Cancellations can cancel it
	Notes        []NoteView            `json:"notes"`
	Lines        []BalanceLineView     `json:"lines,omitempty"`
	OtherCharges []BalanceChargeView   `json:"otherCharges,omitempty"`
}

// balanceView builds the view of a balance (lines = with the lines and charges).
func balanceView(exec dbmanager.Executor, b *balanceData, withLines bool) (*BalanceView, error) {
	d := b.Document
	view := &BalanceView{
		IssuedID: d.IssuedID, DocumentType: d.DocumentType, DocumentName: documentName(d.DocumentType, d.Electronic),
		Electronic: d.Electronic, Category: d.Category, Consecutive: d.Consecutive, Key: d.DocumentKey,
		IssuedAt: d.IssuedAt, CustomerID: d.CustomerID,
		ReceiverName: d.ReceiverName, ReceiverID: d.ReceiverID, Currency: d.Currency, ExchangeRate: d.ExchangeRate,
		Total:     invoiceissued.Decimal(money(b.Total)),
		Credited:  invoiceissued.Decimal(money(b.Credited)),
		Debited:   invoiceissued.Decimal(money(b.Debited)),
		Available: invoiceissued.Decimal(money(b.available())),
		Cancelled: d.CancelledByID != nil,
		Rejected:  d.HaciendaStatus == invoiceissued.HaciendaRejected,
		Notes:     []NoteView{},
	}
	open := !view.Cancelled && !view.Rejected
	view.CanCredit = open && d.DocumentType != TypeCreditNote && b.available() > 0
	view.CanDebit = open && d.DocumentType != TypeDebitNote
	view.CanCancel = open && listHas(cancellableTypes, d.DocumentType) && (d.DocumentType == TypeCreditNote || b.available() > 0)
	for _, note := range b.Notes {
		view.Notes = append(view.Notes, NoteView{
			LinkView: linkOf(note), ReferenceCode: note.ReferenceCode, ReferenceReason: note.ReferenceReason,
			Active: invoiceissued.NoteIsActive(note),
		})
	}
	if !withLines {
		return view, nil
	}

	lines, err := invoiceissued.SelectLines(exec, d.IssuedID)
	if err != nil {
		return nil, err
	}
	view.Lines = make([]BalanceLineView, 0, len(lines))
	for _, l := range lines {
		whole, err := unitsOf(l.Quantity, quantityDecimals)
		if err != nil {
			return nil, err
		}
		credit := b.Lines[l.LineNumber]
		left := whole - credit.Quantity
		if left < 0 {
			left = 0
		}
		view.Lines = append(view.Lines, BalanceLineView{
			IssuedLineS:       l,
			CreditedQuantity:  invoiceissued.Decimal(quantityText(credit.Quantity)),
			AvailableQuantity: invoiceissued.Decimal(quantityText(left)),
			CreditedAmount:    invoiceissued.Decimal(money(credit.Amount)),
		})
	}
	charges, err := invoiceissued.SelectCharges(exec, d.IssuedID)
	if err != nil {
		return nil, err
	}
	view.OtherCharges = make([]BalanceChargeView, 0, len(charges))
	for _, c := range charges {
		whole, err := unitsOf(c.Amount, moneyDecimals)
		if err != nil {
			return nil, err
		}
		credited := b.Charges[c.ChargeNumber]
		left := whole - credited
		if left < 0 {
			left = 0
		}
		view.OtherCharges = append(view.OtherCharges, BalanceChargeView{
			IssuedChargeS:   c,
			CreditedAmount:  invoiceissued.Decimal(money(credited)),
			AvailableAmount: invoiceissued.Decimal(money(left)),
		})
	}
	return view, nil
}

// BGetIssuedBalance returns the balance of a document of the company with
// what is left of each line and other charge ("Choose items", Cancellations).
func BGetIssuedBalance(companyID string, issuedID int64) (*BalanceView, error) {
	companyID = strings.TrimSpace(companyID)
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return nil, err
	}
	doc, err := invoiceissued.SelectDocument(db, companyID, issuedID, false)
	if err != nil {
		return nil, err
	}
	if doc == nil {
		return nil, ErrNotFound
	}
	b, err := loadBalance(db, companyID, doc)
	if err != nil {
		return nil, err
	}
	return balanceView(db, b, true)
}
