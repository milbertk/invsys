package invoicecompanyuser

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	dbmanager "github.com/milbertk/invsys/dataBasesLedger/dbManager"
)

// Local company users of invsys (invsys #14, 2026-11-30):
// public.tbl_inv_company_user (sql/09_migration_company_users.sql). The
// members and their role come from AlephK (usersAK); this table is the local
// copy used to control who uses invoicing and with which options.

// InvCompanyUserS represents one row of public.tbl_inv_company_user.
type InvCompanyUserS struct {
	CompanyUserID   int64     `json:"companyUserId"`
	CompanyID       string    `json:"companyId"`
	UserID          string    `json:"userId"`
	Email           *string   `json:"email"`
	DisplayName     *string   `json:"displayName"`
	Role            string    `json:"role"`
	Active          bool      `json:"active"`
	CreatedByUserID *string   `json:"-"`
	LastSyncedAt    time.Time `json:"lastSyncedAt"`
	CreatedAt       time.Time `json:"createdAt"`
	UpdatedAt       time.Time `json:"updatedAt"`
}

const companyUserColumns = `
	company_user_id, company_id, user_id, email, display_name, role, active,
	created_by_user_id, last_synced_at, created_at, updated_at`

type rowScanner interface {
	Scan(dest ...any) error
}

func scanCompanyUser(row rowScanner, u *InvCompanyUserS) error {
	return row.Scan(
		&u.CompanyUserID, &u.CompanyID, &u.UserID, &u.Email, &u.DisplayName, &u.Role, &u.Active,
		&u.CreatedByUserID, &u.LastSyncedAt, &u.CreatedAt, &u.UpdatedAt,
	)
}

// SelectCompanyUsers returns every local user of the company (active and
// inactive), ordered by e-mail.
func SelectCompanyUsers(companyID string) ([]InvCompanyUserS, error) {
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return nil, fmt.Errorf("database connection error: %w", err)
	}
	rows, err := db.Query(`
		SELECT `+companyUserColumns+`
		FROM public.tbl_inv_company_user
		WHERE company_id = $1
		ORDER BY lower(COALESCE(email, '')), user_id
	`, strings.TrimSpace(companyID))
	if err != nil {
		return nil, fmt.Errorf("failed to select company users: %w", err)
	}
	defer rows.Close()

	users := []InvCompanyUserS{}
	for rows.Next() {
		var u InvCompanyUserS
		if err := scanCompanyUser(rows, &u); err != nil {
			return nil, fmt.Errorf("failed to read company user: %w", err)
		}
		users = append(users, u)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to read company users: %w", err)
	}
	return users, nil
}

// SelectCompanyUser returns the local user of the company, or (nil, nil)
// when he is not in the table.
func SelectCompanyUser(exec dbmanager.Executor, companyID, userID string) (*InvCompanyUserS, error) {
	u := &InvCompanyUserS{}
	err := scanCompanyUser(exec.QueryRow(`
		SELECT `+companyUserColumns+`
		FROM public.tbl_inv_company_user
		WHERE company_id = $1 AND user_id = $2
	`, strings.TrimSpace(companyID), strings.TrimSpace(userID)), u)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to select company user: %w", err)
	}
	return u, nil
}

// Insert adds the user (active). If he was added at the same moment by
// another request, the existing row is read instead (no duplicate).
func (u *InvCompanyUserS) Insert(exec dbmanager.Executor) error {
	err := scanCompanyUser(exec.QueryRow(`
		INSERT INTO public.tbl_inv_company_user (
			company_id, user_id, email, display_name, role, active, created_by_user_id
		)
		VALUES ($1, $2, $3, $4, $5, TRUE, $6)
		ON CONFLICT (company_id, user_id) DO NOTHING
		RETURNING `+companyUserColumns,
		u.CompanyID, u.UserID, u.Email, u.DisplayName, u.Role, u.CreatedByUserID,
	), u)
	if errors.Is(err, sql.ErrNoRows) {
		existing, selectErr := SelectCompanyUser(exec, u.CompanyID, u.UserID)
		if selectErr != nil {
			return selectErr
		}
		if existing == nil {
			return fmt.Errorf("failed to insert company user: conflict without row")
		}
		*u = *existing
		return nil
	}
	if err != nil {
		return fmt.Errorf("failed to insert company user: %w", err)
	}
	return nil
}

// UpdateSync saves the AlephK data (e-mail, name, role) and the active flag
// of the user, and the time of the check.
func (u *InvCompanyUserS) UpdateSync(exec dbmanager.Executor) error {
	err := scanCompanyUser(exec.QueryRow(`
		UPDATE public.tbl_inv_company_user
		SET email = $2,
		    display_name = $3,
		    role = $4,
		    active = $5,
		    last_synced_at = now(),
		    updated_at = now()
		WHERE company_user_id = $1
		RETURNING `+companyUserColumns,
		u.CompanyUserID, u.Email, u.DisplayName, u.Role, u.Active,
	), u)
	if err != nil {
		return fmt.Errorf("failed to update company user: %w", err)
	}
	return nil
}

// TouchSync only saves the time of the check (nothing changed in AlephK).
func TouchSync(exec dbmanager.Executor, companyUserID int64) error {
	if _, err := exec.Exec(`
		UPDATE public.tbl_inv_company_user SET last_synced_at = now() WHERE company_user_id = $1
	`, companyUserID); err != nil {
		return fmt.Errorf("failed to update company user check time: %w", err)
	}
	return nil
}
