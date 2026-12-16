package blinvoicebrand

import (
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"strings"
	"time"

	dbmanager "github.com/milbertk/invsys/dataBasesLedger/dbManager"
	"github.com/milbertk/invsys/dataBasesLedger/invoicebrand"
)

// Brand logos in Firebase Storage (invsys #45, 2026-12-09).
//
// The Brands screen uploads the logo to the same Firebase Storage as
// AlephTelos, in companies/{companyId}/invoicing-brands/{brandId}/..., and
// sends its download URL. Like shao (security S13) invsys does not trust the
// URL: it must be an https Firebase Storage download URL of YOUR bucket
// (FIREBASE_STORAGE_BUCKET; when it is not set any Firebase bucket is
// accepted, but the folder is still required), inside the folder of that
// company and brand. invsys downloads the image ONCE (PNG / JPEG, max
// 300 KB, checked by its bytes) and keeps a COPY with the URL: the PDF, the
// ticket and the e-mail of a document never depend on Firebase later.

// FirebaseLogo is the body of PUT .../brands/{brandId}/logo in JSON.
type FirebaseLogo struct {
	LogoURL     string `json:"logoUrl"`
	StoragePath string `json:"storagePath"`
}

// ErrLogoDownload: the image could not be read from Firebase Storage (the
// handler answers 502; nothing is saved).
var ErrLogoDownload = errors.New("the logo could not be read from Firebase Storage: try again")

const firebaseDownloadHost = "firebasestorage.googleapis.com"

// FirebaseBucket returns the configured bucket ("" = any Firebase bucket).
func FirebaseBucket() string {
	return strings.TrimSpace(os.Getenv("FIREBASE_STORAGE_BUCKET"))
}

// BrandLogoFolder is the folder of the logos of one brand.
func BrandLogoFolder(companyID string, brandID int64) string {
	return fmt.Sprintf("companies/%s/invoicing-brands/%d/", strings.TrimSpace(companyID), brandID)
}

// ValidateFirebaseLogo checks the URL and the path the screen sent and
// returns the object name (pure, tested).
func ValidateFirebaseLogo(companyID string, brandID int64, logo FirebaseLogo, bucket string) (string, error) {
	logoURL := strings.TrimSpace(logo.LogoURL)
	if logoURL == "" {
		return "", invalid("logoUrl is required: upload the image to Firebase Storage first")
	}
	if len(logoURL) > 2000 {
		return "", invalid("logoUrl: too long")
	}
	objectName, ok := firebaseObjectName(logoURL, strings.TrimSpace(bucket))
	if !ok {
		return "", invalid("logoUrl must be a Firebase Storage download URL of this application")
	}
	folder := BrandLogoFolder(companyID, brandID)
	if !strings.HasPrefix(objectName, folder) || len(objectName) == len(folder) ||
		strings.Contains(objectName, "..") || strings.Contains(objectName, "\\") {
		return "", invalid("logoUrl must point to the logo folder of this brand (%s)", folder)
	}
	if p := strings.TrimSpace(logo.StoragePath); p != "" && p != objectName {
		return "", invalid("logoUrl and storagePath do not match")
	}
	if len(objectName) > 500 {
		return "", invalid("storagePath: too long")
	}
	return objectName, nil
}

// firebaseObjectName reads the object of a download URL like
// https://firebasestorage.googleapis.com/v0/b/<bucket>/o/<escaped path>?alt=media&token=...
// (the same rule as shao). With bucket not empty the URL must use it.
func firebaseObjectName(fileURL, bucket string) (string, bool) {
	parsed, err := url.Parse(fileURL)
	if err != nil || parsed.Scheme != "https" || !strings.EqualFold(parsed.Host, firebaseDownloadHost) || parsed.User != nil {
		return "", false
	}
	if parsed.Query().Get("alt") != "media" {
		return "", false
	}
	const prefix = "/v0/b/"
	escaped := parsed.EscapedPath()
	if !strings.HasPrefix(escaped, prefix) {
		return "", false
	}
	parts := strings.SplitN(strings.TrimPrefix(escaped, prefix), "/o/", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" || strings.Contains(parts[1], "/") {
		return "", false
	}
	urlBucket, err := url.PathUnescape(parts[0])
	if err != nil || (bucket != "" && urlBucket != bucket) {
		return "", false
	}
	object, err := url.PathUnescape(parts[1])
	if err != nil || object == "" {
		return "", false
	}
	return object, true
}

// fetchLogo downloads the image (a variable so the tests do not need the
// internet). No redirects: only the checked Firebase address is read.
var fetchLogo = func(logoURL string) ([]byte, error) {
	client := &http.Client{
		Timeout: 15 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	response, err := client.Get(logoURL)
	if err != nil {
		return nil, fmt.Errorf("%w (%v)", ErrLogoDownload, err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%w (status %d)", ErrLogoDownload, response.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, MaxLogoBytes+1))
	if err != nil {
		return nil, fmt.Errorf("%w (%v)", ErrLogoDownload, err)
	}
	return data, nil
}

// BSaveFirebaseLogo checks the uploaded logo, downloads it once and saves it
// as the new logo of the brand with its URL (the documents issued before
// keep their logo).
func BSaveFirebaseLogo(companyID string, brandID int64, logo FirebaseLogo) (*invoicebrand.BrandS, error) {
	companyID = strings.TrimSpace(companyID)
	objectName, err := ValidateFirebaseLogo(companyID, brandID, logo, FirebaseBucket())
	if err != nil {
		return nil, err
	}
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return nil, fmt.Errorf("database connection error: %w", err)
	}
	// The brand first: nothing is downloaded for a brand of another company.
	if err := (&invoicebrand.BrandS{BrandID: brandID, CompanyID: companyID}).Select(db); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrBrandNotFound
		}
		return nil, err
	}
	data, err := fetchLogo(strings.TrimSpace(logo.LogoURL))
	if err != nil {
		return nil, err
	}
	upload := &LogoUpload{FileName: path.Base(objectName), Data: data}
	contentType, err := ValidateLogo(upload)
	if err != nil {
		return nil, err
	}
	logoURL := strings.TrimSpace(logo.LogoURL)
	brand := &invoicebrand.BrandS{BrandID: brandID, CompanyID: companyID}
	err = dbmanager.WithTx(func(tx *sql.Tx) error {
		if err := brand.Select(tx); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrBrandNotFound
			}
			return err
		}
		fileName := logoFileName(upload.FileName)
		row := &invoicebrand.LogoS{CompanyID: companyID, BrandID: brandID, ContentType: contentType,
			FileName: fileName, Data: data, StoragePath: &objectName, LogoURL: &logoURL}
		if err := row.InsertLogo(tx); err != nil {
			return err
		}
		return brand.Select(tx)
	})
	if err != nil {
		return nil, err
	}
	return brand, nil
}

// logoFileName: the name of the file without the unique prefix the screen
// adds ("<uuid>-logo.png" -> "logo.png"), at most 200 characters.
func logoFileName(name string) *string {
	name = cleanText(name)
	if len(name) > 37 && name[36] == '-' && uuidLike(name[:36]) {
		name = name[37:]
	}
	if name == "" {
		return nil
	}
	if len([]rune(name)) > 200 {
		name = string([]rune(name)[:200])
	}
	return &name
}

// uuidLike: 8-4-4-4-12 hexadecimal characters.
func uuidLike(value string) bool {
	if len(value) != 36 {
		return false
	}
	for i, r := range value {
		switch i {
		case 8, 13, 18, 23:
			if r != '-' {
				return false
			}
		default:
			if !strings.ContainsRune("0123456789abcdefABCDEF", r) {
				return false
			}
		}
	}
	return true
}
