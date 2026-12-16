package blinvoicereceived

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	dbmanager "github.com/milbertk/invsys/dataBasesLedger/dbManager"
	"github.com/milbertk/invsys/dataBasesLedger/invoicereceived"
)

// Saving one e-mail: every e-mail is saved once (tbl_inv_received_email)
// with its result, and its documents and files in the SAME transaction (all
// or nothing). Documents are grouped by key: the supplier XML, the Hacienda
// answer and the PDF of the same document join the same row, also when they
// arrive in different e-mails.
//
// Which company receives a document: ALWAYS by the receiver identification
// inside the XML (cédula física, jurídica, DIMEX, NITE...; digits compared,
// leading zeros ignored) (invsys #16):
//   - own mailbox (OWN): only when the receiver is the Hacienda
//     identification of the company of the mailbox.
//   - shared AlephK mailbox: the companies (mode ALEPHK) whose Hacienda
//     identification is the receiver.
// Any other document (another receiver, no receiver such as a tiquete) is
// ignored: nothing is kept, only the e-mail line (UNMATCHED) with the reason.

// processOutcome is the result of one e-mail.
type processOutcome struct {
	Status  string
	Added   map[string]int // new documents per company
	Updated int            // documents completed (Hacienda answer / PDF / XML arrived later)
}

var errAlreadyRead = errors.New("e-mail already read")

type documentGroup struct {
	Key     string
	Doc     *haciendaXML
	DocFile *emailFile
	Hac     *haciendaXML
	HacFile *emailFile
	PDF     *emailFile
}

// processMessage saves one e-mail of the mailbox. owner is the company of an
// own mailbox ("" for the shared AlephK mailbox). It returns an error only
// for database problems (the e-mail is read again next time).
func processMessage(mailboxKey, owner string, msg fetchedMessage, s Settings) (processOutcome, error) {
	outcome := processOutcome{Added: map[string]int{}}
	email := invoicereceived.ReceivedEmailS{MailboxKey: mailboxKey, MessageUID: msg.UID, CompanyID: optional(owner)}

	if msg.Skip != "" {
		email.Status = invoicereceived.EmailSkipped
		email.Note = optional(msg.Skip)
		return saveEmailOnly(email, outcome)
	}

	parsed, err := parseEmail(msg.Raw, s)
	if err != nil {
		email.Status = invoicereceived.EmailError
		email.Note = optional(err.Error())
		return saveEmailOnly(email, outcome)
	}
	email.Subject = optional(parsed.Subject)
	email.FromAddress = optional(parsed.From)
	email.MessageID = optional(parsed.MessageID)
	email.EmailDate = parsed.Date
	notes := append([]string{}, parsed.Notes...)

	groups, pdfs, xmlNotes := groupFiles(parsed.Files)
	notes = append(notes, xmlNotes...)
	if len(groups) == 0 {
		email.Status = invoicereceived.EmailNoFiles
		if len(pdfs) > 0 {
			notes = append(notes, "a PDF without its XML (the document can not be identified)")
		} else {
			notes = append(notes, "no Hacienda XML in this e-mail")
		}
		email.Note = optional(strings.Join(notes, "; "))
		return saveEmailOnly(email, outcome)
	}

	// Companies of each group: ALWAYS by the receiver identification of the
	// XML (cédula física, jurídica, DIMEX, NITE...), in both modes.
	ownerID := ""
	if owner != "" {
		ownerID, err = invoicereceived.SelectCompanyIdentification(owner)
		if err != nil {
			return outcome, err
		}
	}
	targets := map[string][]string{}
	unmatched := 0
	for _, g := range groups {
		receiver := g.receiverID()
		if receiver == "" {
			unmatched++
			notes = append(notes, "a document without receiver identification (for example a tiquete) was ignored")
			continue
		}
		if owner != "" {
			// Own mailbox: only the documents addressed to this company.
			if ownerID == "" {
				unmatched++
				notes = append(notes, "the company has no Hacienda identification; documents ignored")
				continue
			}
			if !sameIdentification(receiver, ownerID) {
				unmatched++
				notes = append(notes, "receiver "+receiver+" is not this company; ignored")
				continue
			}
			targets[g.Key] = []string{owner}
			continue
		}
		ids, err := invoicereceived.SelectAlephKCompaniesByID(receiver)
		if err != nil {
			return outcome, err
		}
		if len(ids) == 0 {
			unmatched++
			notes = append(notes, "no company uses the AlephK mailbox with receiver "+receiver)
			continue
		}
		targets[g.Key] = ids
	}

	identities := map[string]string{}
	email.Status = invoicereceived.EmailProcessed // final status set at the end
	err = dbmanager.WithTx(func(tx *sql.Tx) error {
		inserted, err := email.Insert(tx)
		if err != nil {
			return err
		}
		if !inserted {
			return errAlreadyRead
		}
		firstCompany := owner
		duplicates := 0
		for _, g := range groups {
			for _, companyID := range targets[g.Key] {
				if firstCompany == "" {
					firstCompany = companyID
				}
				identity, ok := identities[companyID]
				if !ok {
					identity, err = invoicereceived.SelectCompanyIdentification(companyID)
					if err != nil {
						return err
					}
					identities[companyID] = identity
				}
				added, updated, err := saveGroup(tx, companyID, identity, g, email)
				if err != nil {
					return err
				}
				switch {
				case added:
					outcome.Added[companyID]++
				case updated:
					outcome.Updated++
				default:
					duplicates++
				}
			}
		}
		total := 0
		for _, n := range outcome.Added {
			total += n
		}
		status := invoicereceived.EmailProcessed
		if total == 0 && outcome.Updated == 0 && duplicates == 0 && unmatched > 0 {
			status = invoicereceived.EmailUnmatched
		}
		if duplicates > 0 {
			notes = append(notes, "already received before")
		}
		outcome.Status = status
		return invoicereceived.UpdateEmailResult(tx, email.EmailID, status, optional(strings.Join(notes, "; ")), total, optional(firstCompany))
	})
	if errors.Is(err, errAlreadyRead) {
		return processOutcome{Status: "ALREADY", Added: map[string]int{}}, nil
	}
	if err != nil {
		return processOutcome{Added: map[string]int{}}, err
	}
	return outcome, nil
}

func saveEmailOnly(email invoicereceived.ReceivedEmailS, outcome processOutcome) (processOutcome, error) {
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return outcome, fmt.Errorf("database connection error: %w", err)
	}
	if _, err := email.Insert(db); err != nil {
		return outcome, err
	}
	outcome.Status = email.Status
	return outcome, nil
}

// groupFiles reads the XML files and groups them (and the PDFs) by key.
func groupFiles(files []emailFile) ([]*documentGroup, []emailFile, []string) {
	byKey := map[string]*documentGroup{}
	order := []string{}
	pdfs := []emailFile{}
	notes := []string{}
	for i := range files {
		file := &files[i]
		if file.Type == filePDF {
			pdfs = append(pdfs, *file)
			continue
		}
		x, err := parseHaciendaXML(file.Data)
		if err != nil {
			notes = append(notes, file.Name+": "+err.Error())
			continue
		}
		if x.Kind == xmlOther {
			continue
		}
		g := byKey[x.Key]
		if g == nil {
			g = &documentGroup{Key: x.Key}
			byKey[x.Key] = g
			order = append(order, x.Key)
		}
		if x.Kind == xmlDocument && g.Doc == nil {
			g.Doc, g.DocFile = x, file
		}
		if x.Kind == xmlHacienda && g.Hac == nil {
			g.Hac, g.HacFile = x, file
		}
	}

	groups := make([]*documentGroup, 0, len(order))
	for _, key := range order {
		groups = append(groups, byKey[key])
	}
	// PDF: the only document of the e-mail, or the one whose key or
	// consecutive is in the file name.
	for i := range pdfs {
		pdf := &pdfs[i]
		if len(groups) == 1 {
			if groups[0].PDF == nil {
				groups[0].PDF = pdf
			}
			continue
		}
		for _, g := range groups {
			consecutive := ""
			if g.Doc != nil {
				consecutive = g.Doc.Consecutive
			}
			name := digits(pdf.Name)
			if g.PDF == nil && (strings.Contains(name, g.Key) || (consecutive != "" && strings.Contains(name, consecutive))) {
				g.PDF = pdf
				break
			}
		}
	}
	return groups, pdfs, notes
}

func (g *documentGroup) receiverID() string {
	if g.Doc != nil && g.Doc.Receiver != nil && g.Doc.Receiver.ID != "" {
		return g.Doc.Receiver.ID
	}
	if g.Hac != nil && g.Hac.Receiver != nil {
		return g.Hac.Receiver.ID
	}
	return ""
}

// saveGroup saves (or completes) the document of a company and its files.
func saveGroup(tx *sql.Tx, companyID, identity string, g *documentGroup, email invoicereceived.ReceivedEmailS) (added, updated bool, err error) {
	doc, err := invoicereceived.SelectDocumentByKey(tx, companyID, g.Key, true)
	if err != nil {
		return false, false, err
	}
	if doc == nil {
		doc = &invoicereceived.ReceivedDocumentS{
			CompanyID:      companyID,
			DocumentKey:    g.Key,
			HaciendaStatus: invoicereceived.HaciendaNone,
			FirstEmailID:   &email.EmailID,
			Subject:        email.Subject,
			FromAddress:    email.FromAddress,
		}
		source := g.Doc
		if source == nil {
			source = g.Hac
		}
		fillDocument(doc, source, identity)
		doc.HasDocumentXML = g.Doc != nil
		if g.Hac != nil {
			doc.HaciendaStatus = g.Hac.HaciendaStatus
			doc.HaciendaDetail = optional(g.Hac.HaciendaDetail)
		}
		added, err = doc.Insert(tx)
		if err != nil {
			return false, false, err
		}
	} else {
		if g.Doc != nil && !doc.HasDocumentXML {
			fillDocument(doc, g.Doc, identity)
			if err := doc.UpdateFromDocumentXML(tx); err != nil {
				return false, false, err
			}
			updated = true
		}
		if g.Hac != nil && doc.HaciendaStatus != g.Hac.HaciendaStatus {
			if err := invoicereceived.UpdateHaciendaStatus(tx, doc.ReceivedID, g.Hac.HaciendaStatus, optional(g.Hac.HaciendaDetail)); err != nil {
				return false, false, err
			}
			updated = true
		}
	}

	for kind, file := range map[string]*emailFile{
		invoicereceived.FileDocumentXML: g.DocFile,
		invoicereceived.FileHaciendaXML: g.HacFile,
		invoicereceived.FilePDF:         g.PDF,
	} {
		if file == nil {
			continue
		}
		sum := sha256.Sum256(file.Data)
		row := invoicereceived.ReceivedFileS{
			ReceivedID:  doc.ReceivedID,
			EmailID:     &email.EmailID,
			Kind:        kind,
			FileName:    file.Name,
			ContentType: file.ContentType,
			SHA256:      hex.EncodeToString(sum[:]),
			Content:     file.Data,
		}
		inserted, err := row.Insert(tx)
		if err != nil {
			return false, false, err
		}
		if inserted && !added {
			updated = true
		}
	}
	return added, updated, nil
}

// fillDocument copies the data of an XML into the document row.
func fillDocument(doc *invoicereceived.ReceivedDocumentS, x *haciendaXML, identity string) {
	doc.DocumentType = optional(x.DocumentType)
	doc.Consecutive = optional(x.Consecutive)
	if doc.Consecutive == nil && len(x.Key) == 50 {
		doc.Consecutive = optional(x.Key[21:41])
	}
	doc.IssueDate = x.IssueDate
	doc.IssuerIDType = optional(x.Issuer.IDType)
	doc.IssuerID = optional(x.Issuer.ID)
	doc.IssuerName = optional(x.Issuer.Name)
	doc.IssuerEmail = optional(x.Issuer.Email)
	doc.ReceiverIDType, doc.ReceiverID, doc.ReceiverName, doc.ReceiverMatches = nil, nil, nil, nil
	if x.Receiver != nil {
		doc.ReceiverIDType = optional(x.Receiver.IDType)
		doc.ReceiverID = optional(x.Receiver.ID)
		doc.ReceiverName = optional(x.Receiver.Name)
		if x.Receiver.ID != "" && identity != "" {
			matches := sameIdentification(x.Receiver.ID, identity)
			doc.ReceiverMatches = &matches
		}
	}
	doc.Currency = optional(x.Currency)
	doc.ExchangeRate = x.ExchangeRate
	doc.TotalTax = x.TotalTax
	doc.Total = x.Total
}

func optional(value string) *string {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	return &value
}
