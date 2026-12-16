package blinvoicereceived

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"

	dbmanager "github.com/milbertk/invsys/dataBasesLedger/dbManager"
	"github.com/milbertk/invsys/dataBasesLedger/invoicereceived"
)

// Answer of Hacienda read outside the mailbox (invsys #18, 2026-12-02): the
// "Check a key" screen asks Hacienda for any key. When the key is a document
// the company already received, its Hacienda status and the Hacienda answer
// XML are saved here too, so Receiver messages shows the same answer.

// AnswerParty is the issuer or the receiver written in the Hacienda answer.
type AnswerParty struct {
	IDType string `json:"identificationType"`
	ID     string `json:"identification"`
	Name   string `json:"name"`
}

// HaciendaAnswer is what invsys reads of a MensajeHacienda.
type HaciendaAnswer struct {
	Key      string       `json:"key"`
	Status   string       `json:"status"` // ACCEPTED | REJECTED | NONE
	Detail   string       `json:"detail"`
	Issuer   AnswerParty  `json:"issuer"`
	Receiver *AnswerParty `json:"receiver"`
	TotalTax *float64     `json:"totalTax"`
	Total    *float64     `json:"total"`
}

// ReadHaciendaAnswer reads a MensajeHacienda XML (same parser as the mailbox).
func ReadHaciendaAnswer(data []byte) (*HaciendaAnswer, error) {
	x, err := parseHaciendaXML(data)
	if err != nil {
		return nil, err
	}
	if x.Kind != xmlHacienda {
		return nil, errors.New("the XML is not a Hacienda answer (MensajeHacienda)")
	}
	answer := &HaciendaAnswer{
		Key:      x.Key,
		Status:   x.HaciendaStatus,
		Detail:   x.HaciendaDetail,
		Issuer:   AnswerParty{IDType: x.Issuer.IDType, ID: x.Issuer.ID, Name: x.Issuer.Name},
		TotalTax: x.TotalTax,
		Total:    x.Total,
	}
	if x.Receiver != nil {
		answer.Receiver = &AnswerParty{IDType: x.Receiver.IDType, ID: x.Receiver.ID, Name: x.Receiver.Name}
	}
	return answer, nil
}

// BApplyHaciendaAnswer links a checked key to the received document of the
// company with that key, when there is one. A final status (ACCEPTED or
// REJECTED) that changed is saved, and the answer XML is kept when the
// document did not have it yet. receivedID is nil when the company never
// received that key.
func BApplyHaciendaAnswer(companyID, key, status, detail string, answerXML []byte) (receivedID *int64, updated bool, err error) {
	err = dbmanager.WithTx(func(tx *sql.Tx) error {
		doc, err := invoicereceived.SelectDocumentByKey(tx, companyID, key, true)
		if err != nil || doc == nil {
			return err
		}
		id := doc.ReceivedID
		receivedID = &id
		final := status == invoicereceived.HaciendaAccepted || status == invoicereceived.HaciendaRejected
		if final && doc.HaciendaStatus != status {
			if err := invoicereceived.UpdateHaciendaStatus(tx, doc.ReceivedID, status, optional(detail)); err != nil {
				return err
			}
			updated = true
		}
		if final && len(answerXML) > 0 {
			sum := sha256.Sum256(answerXML)
			file := invoicereceived.ReceivedFileS{
				ReceivedID:  doc.ReceivedID,
				Kind:        invoicereceived.FileHaciendaXML,
				FileName:    "MH-" + key + ".xml",
				ContentType: "application/xml",
				SHA256:      hex.EncodeToString(sum[:]),
				Content:     answerXML,
			}
			inserted, err := file.Insert(tx) // kept only when the document had no answer XML
			if err != nil {
				return err
			}
			updated = updated || inserted
		}
		return nil
	})
	if err != nil {
		return nil, false, err
	}
	return receivedID, updated, nil
}
