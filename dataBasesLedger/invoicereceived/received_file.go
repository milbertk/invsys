package invoicereceived

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	dbmanager "github.com/milbertk/invsys/dataBasesLedger/dbManager"
)

// Kinds of received files (tbl_inv_received_file.kind).
const (
	FileDocumentXML = "DOCUMENT_XML" // the supplier document (FacturaElectronica, NotaCredito...)
	FileHaciendaXML = "HACIENDA_XML" // the answer of Hacienda (MensajeHacienda)
	FilePDF         = "PDF"          // the printed version sent by the supplier
	// invsys #39 (sql/24): the answer of the company sent to Hacienda.
	FileAnswerXML         = "ANSWER_XML"          // the signed MensajeReceptor
	FileAnswerHaciendaXML = "ANSWER_HACIENDA_XML" // the answer of Hacienda to it (MensajeHacienda)
)

// ReceivedFileS represents one row of public.tbl_inv_received_file.
type ReceivedFileS struct {
	FileID      int64      `json:"fileId"`
	ReceivedID  int64      `json:"-"`
	EmailID     *int64     `json:"-"`
	Kind        string     `json:"kind"`
	FileName    string     `json:"fileName"`
	ContentType string     `json:"contentType"`
	SizeBytes   int        `json:"sizeBytes"`
	SHA256      string     `json:"-"`
	Content     []byte     `json:"-"`
	Available   bool       `json:"available"` // false once the content was removed
	RemovedAt   *time.Time `json:"removedAt"`
	CreatedAt   time.Time  `json:"createdAt"`
}

// Insert saves the file. inserted = false when the document already has a
// file of that kind (the first one received is kept).
func (f *ReceivedFileS) Insert(exec dbmanager.Executor) (inserted bool, err error) {
	f.FileName = cut(f.FileName, 255)
	if f.FileName == "" {
		f.FileName = strings.ToLower(f.Kind)
	}
	err = exec.QueryRow(`
		INSERT INTO public.tbl_inv_received_file (
			received_id, email_id, kind, file_name, content_type, size_bytes, sha256, content
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		ON CONFLICT (received_id, kind) DO NOTHING
		RETURNING file_id, created_at
	`, f.ReceivedID, f.EmailID, f.Kind, f.FileName, cut(f.ContentType, 100), len(f.Content), f.SHA256, f.Content,
	).Scan(&f.FileID, &f.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("failed to save received file: %w", err)
	}
	f.SizeBytes = len(f.Content)
	f.Available = true
	return true, nil
}

// SelectFilesOfCompany returns the files (without content) of the received
// documents of the company, by received document.
func SelectFilesOfCompany(companyID string, receivedIDs []int64) (map[int64][]ReceivedFileS, error) {
	files := map[int64][]ReceivedFileS{}
	if len(receivedIDs) == 0 {
		return files, nil
	}
	ids := make([]string, len(receivedIDs))
	for i, id := range receivedIDs {
		ids[i] = fmt.Sprint(id)
	}
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return nil, fmt.Errorf("database connection error: %w", err)
	}
	rows, err := db.Query(`
		SELECT f.file_id, f.received_id, f.kind, f.file_name, f.content_type, f.size_bytes,
		       f.content IS NOT NULL, f.removed_at, f.created_at
		FROM public.tbl_inv_received_file f
		JOIN public.tbl_inv_received_document d ON d.received_id = f.received_id
		WHERE d.company_id = $1 AND f.received_id = ANY(string_to_array($2, ',')::bigint[])
		ORDER BY f.received_id, CASE f.kind WHEN 'DOCUMENT_XML' THEN 1 WHEN 'HACIENDA_XML' THEN 2 WHEN 'PDF' THEN 3
		                             WHEN 'ANSWER_XML' THEN 4 ELSE 5 END
	`, strings.TrimSpace(companyID), strings.Join(ids, ","))
	if err != nil {
		return nil, fmt.Errorf("failed to select received files: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var f ReceivedFileS
		if err := rows.Scan(&f.FileID, &f.ReceivedID, &f.Kind, &f.FileName, &f.ContentType, &f.SizeBytes,
			&f.Available, &f.RemovedAt, &f.CreatedAt); err != nil {
			return nil, fmt.Errorf("failed to read received file: %w", err)
		}
		files[f.ReceivedID] = append(files[f.ReceivedID], f)
	}
	return files, rows.Err()
}

// SelectFile returns one file of a received document of the company, with
// its content (nil when removed), or (nil, nil).
func SelectFile(companyID string, receivedID, fileID int64) (*ReceivedFileS, error) {
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return nil, fmt.Errorf("database connection error: %w", err)
	}
	f := &ReceivedFileS{}
	err = db.QueryRow(`
		SELECT f.file_id, f.received_id, f.kind, f.file_name, f.content_type, f.size_bytes, f.content,
		       f.removed_at, f.created_at
		FROM public.tbl_inv_received_file f
		JOIN public.tbl_inv_received_document d ON d.received_id = f.received_id
		WHERE d.company_id = $1 AND f.received_id = $2 AND f.file_id = $3
	`, strings.TrimSpace(companyID), receivedID, fileID).Scan(
		&f.FileID, &f.ReceivedID, &f.Kind, &f.FileName, &f.ContentType, &f.SizeBytes, &f.Content,
		&f.RemovedAt, &f.CreatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to select received file: %w", err)
	}
	f.Available = f.Content != nil
	return f, nil
}

// SelectDocumentXMLContent returns the content of the supplier document XML
// of a received document of the company, or nil (invsys #20: its items).
func SelectDocumentXMLContent(companyID string, receivedID int64) ([]byte, error) {
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return nil, fmt.Errorf("database connection error: %w", err)
	}
	var content []byte
	err = db.QueryRow(`
		SELECT f.content
		FROM public.tbl_inv_received_file f
		JOIN public.tbl_inv_received_document d ON d.received_id = f.received_id
		WHERE d.company_id = $1 AND f.received_id = $2 AND f.kind = $3
	`, strings.TrimSpace(companyID), receivedID, FileDocumentXML).Scan(&content)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to select the document XML: %w", err)
	}
	return content, nil
}

// RemoveOldPDFContent removes the content of the PDFs received more than
// days ago (the row stays, so the screen can say it was removed).
func RemoveOldPDFContent(days int) (int64, error) {
	if days <= 0 {
		return 0, nil
	}
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return 0, fmt.Errorf("database connection error: %w", err)
	}
	result, err := db.Exec(`
		UPDATE public.tbl_inv_received_file
		SET content = NULL, removed_at = now()
		WHERE kind = 'PDF' AND content IS NOT NULL
		  AND created_at < now() - make_interval(days => $1)
	`, days)
	if err != nil {
		return 0, fmt.Errorf("failed to remove old PDF files: %w", err)
	}
	return result.RowsAffected()
}
