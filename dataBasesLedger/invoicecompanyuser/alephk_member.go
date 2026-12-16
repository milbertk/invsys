package invoicecompanyuser

import (
	"fmt"
	"strings"

	dbmanager "github.com/milbertk/invsys/dataBasesLedger/dbManager"
)

// AlephK members of a company (invsys #14), read from the usersAK database
// (read only): public.company_users (active rows, with the role),
// public.usfirebasedata (name, e-mail) and public.companies.owner_firebase_uid
// (the registered owner counts as OWNER even without a company_users row,
// same rule as usersAppAK UserHasManagementAccess).
//
// invsys #42: Active tells if the user can log in to AlephK, the same rule as
// the security library (DValidateStatus): usfirebasedata.localstatus =
// 'ACTIVE', active = 'true' and disabled = 'false'.

// AlephKMemberS is one active member of the company in AlephK.
type AlephKMemberS struct {
	UserID      string
	DisplayName string
	Email       string
	Role        string // upper case: OWNER, MANAGER, USER, ...
	Active      bool   // the AlephK user can log in (invsys #42)
}

// SelectAlephKMembers returns the active members of the company in AlephK,
// one row per user (the registered owner wins: OWNER).
func SelectAlephKMembers(companyID string) ([]AlephKMemberS, error) {
	db, err := dbmanager.GetUsersDB()
	if err != nil {
		return nil, fmt.Errorf("users database connection error: %w", err)
	}
	rows, err := db.Query(`
		SELECT DISTINCT ON (m.user_id)
			m.user_id,
			COALESCE(ufd.displayname, ''),
			COALESCE(ufd.email, ''),
			m.role,
			(COALESCE(ufd.localstatus::text, '') = 'ACTIVE' AND COALESCE(ufd.active::text, '') = 'true'
			 AND COALESCE(ufd.disabled::text, '') = 'false') AS user_active
		FROM (
			SELECT c.owner_firebase_uid::text AS user_id, 'OWNER'::text AS role, 1 AS priority
			FROM public.companies c
			WHERE c.company_id::text = $1
			  AND c.deleted_at IS NULL
			  AND COALESCE(btrim(c.owner_firebase_uid::text), '') <> ''

			UNION ALL

			SELECT cu.user_id::text, upper(btrim(cu.role::text)), 2 AS priority
			FROM public.company_users cu
			JOIN public.companies c ON c.company_id = cu.company_id AND c.deleted_at IS NULL
			WHERE cu.company_id::text = $1
			  AND cu.active = true
		) m
		LEFT JOIN public.usfirebasedata ufd ON ufd.uid::text = m.user_id
		ORDER BY m.user_id, m.priority
	`, strings.TrimSpace(companyID))
	if err != nil {
		return nil, fmt.Errorf("failed to read company members from usersAK: %w", err)
	}
	defer rows.Close()

	members := []AlephKMemberS{}
	for rows.Next() {
		var m AlephKMemberS
		if err := rows.Scan(&m.UserID, &m.DisplayName, &m.Email, &m.Role, &m.Active); err != nil {
			return nil, fmt.Errorf("failed to read company member: %w", err)
		}
		m.UserID = strings.TrimSpace(m.UserID)
		m.DisplayName = strings.TrimSpace(m.DisplayName)
		m.Email = strings.TrimSpace(m.Email)
		m.Role = strings.ToUpper(strings.TrimSpace(m.Role))
		if m.UserID != "" {
			members = append(members, m)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to read company members: %w", err)
	}
	return members, nil
}
