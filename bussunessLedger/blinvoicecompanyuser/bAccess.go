package blinvoicecompanyuser

import (
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"

	dbmanager "github.com/milbertk/invsys/dataBasesLedger/dbManager"
	"github.com/milbertk/invsys/dataBasesLedger/invoicecompany"
	"github.com/milbertk/invsys/dataBasesLedger/invoicecompanyuser"
)

// invsys users and permissions (invsys #14, 2026-11-30). Pattern: AlephTelos
// (shao usersByCompany). Rules:
//   * OWNER / MANAGER (role of AlephK) have every option; when they enter the
//     company they are added to the local table, or only checked.
//   * Other users need options, given by an owner or a manager on the
//     Permissions screen (saving adds them to the local table).
//   * The role, name and e-mail are refreshed from AlephK when invsys reads
//     them; a member removed in AlephK becomes inactive.
//   * The local table follows the invsys company: before invoicing is
//     activated (country chosen) nothing is saved.

// Sync results of my-access (also tracked).
const (
	SyncAdded        = "added"         // owner / manager added to the local table
	SyncUpdated      = "updated"       // role, name, e-mail or active refreshed
	SyncChecked      = "checked"       // already there, nothing changed
	SyncNotInInvsys  = "not-in-invsys" // a user without options (not added)
	SyncNotActivated = "not-activated" // invoicing not activated yet
)

// MyAccessResult is the access of the current user in the company.
type MyAccessResult struct {
	Role        string   `json:"role"`
	FullAccess  bool     `json:"fullAccess"`
	Permissions []string `json:"permissions"`
	InInvsys    bool     `json:"inInvsys"`
	Sync        string   `json:"sync"`
}

// UserAccessView is one row of the Permissions screen.
type UserAccessView struct {
	UserID      string   `json:"userId"`
	Name        string   `json:"name"`
	Email       string   `json:"email"`
	Role        string   `json:"role"`
	FullAccess  bool     `json:"fullAccess"`
	InInvsys    bool     `json:"inInvsys"`
	Permissions []string `json:"permissions"`
	// Active (invsys #42): the AlephK user can log in and, when he has a
	// local row, it is active. Only active users are offered on the cash registers.
	Active bool `json:"active"`
}

// UsersAccessResult is the answer of GET .../invoicing/users-access.
type UsersAccessResult struct {
	Activated bool             `json:"activated"`
	Count     int              `json:"count"`
	Users     []UserAccessView `json:"users"`
	Updated   int              `json:"-"` // local users refreshed (tracking)
	Removed   int              `json:"-"` // local users marked inactive (tracking)
}

// ReplaceResult is the answer of PUT .../users/{userId}/permissions.
type ReplaceResult struct {
	User  UserAccessView `json:"user"`
	Added bool           `json:"added"`
}

// Data access used by this package (replaced in the tests).
var (
	loadMembers          = invoicecompanyuser.SelectAlephKMembers
	isInvoicingActivated = invoicingActivated
)

func invoicingActivated(companyID string) (bool, error) {
	company := &invoicecompany.InvCompanyS{CompanyID: companyID}
	if err := company.Select(); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

func findMember(members []invoicecompanyuser.AlephKMemberS, userID string) *invoicecompanyuser.AlephKMemberS {
	for i := range members {
		if members[i].UserID == userID {
			return &members[i]
		}
	}
	return nil
}

// BGetMyAccess returns the access of the user in the company and keeps the
// local table in sync (see the rules above). role and email come from the
// validated session, never from the request.
func BGetMyAccess(companyID, userID, email, role string) (*MyAccessResult, error) {
	companyID, userID = strings.TrimSpace(companyID), strings.TrimSpace(userID)
	if companyID == "" || userID == "" {
		return nil, errors.New("companyId and user are required")
	}
	role = NormalizeRole(role)
	result := &MyAccessResult{Role: role, FullAccess: IsFullAccessRole(role), Permissions: []string{}}

	activated, err := isInvoicingActivated(companyID)
	if err != nil {
		return nil, err
	}
	if !activated {
		result.Sync = SyncNotActivated
		return result, nil
	}

	members, err := loadMembers(companyID)
	if err != nil {
		return nil, err
	}
	member := findMember(members, userID)
	if member == nil {
		// The session says he is a member; use its data.
		member = &invoicecompanyuser.AlephKMemberS{UserID: userID, Email: strings.TrimSpace(email), Role: role}
	}
	member.Role = role // the session role decides the access

	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return nil, fmt.Errorf("database connection error: %w", err)
	}
	local, err := invoicecompanyuser.SelectCompanyUser(db, companyID, userID)
	if err != nil {
		return nil, err
	}

	if local == nil {
		if !result.FullAccess {
			result.Sync = SyncNotInInvsys // a user must be added on the Permissions screen
			return result, nil
		}
		row := &invoicecompanyuser.InvCompanyUserS{
			CompanyID:   companyID,
			UserID:      userID,
			Email:       ptr(member.Email),
			DisplayName: ptr(member.DisplayName),
			Role:        role,
		}
		if err := row.Insert(db); err != nil {
			return nil, err
		}
		result.InInvsys, result.Sync = true, SyncAdded
		return result, nil
	}

	action, next := planSync(*local, member)
	if action == syncUpdate {
		if err := next.UpdateSync(db); err != nil {
			return nil, err
		}
		result.Sync = SyncUpdated
	} else {
		if err := invoicecompanyuser.TouchSync(db, local.CompanyUserID); err != nil {
			return nil, err
		}
		result.Sync = SyncChecked
	}
	result.InInvsys = true
	if !result.FullAccess {
		codes, err := invoicecompanyuser.SelectPermissionCodes(local.CompanyUserID)
		if err != nil {
			return nil, err
		}
		result.Permissions = knownCodes(codes)
	}
	return result, nil
}

// BGetUsersAccess returns every active AlephK member of the company with his
// invsys options (for the Permissions screen) and refreshes the local copy:
// changed role / name / e-mail is saved, removed members become inactive.
func BGetUsersAccess(companyID string) (*UsersAccessResult, error) {
	companyID = strings.TrimSpace(companyID)
	if companyID == "" {
		return nil, errors.New("companyId is required")
	}
	members, err := loadMembers(companyID)
	if err != nil {
		return nil, err
	}
	activated, err := isInvoicingActivated(companyID)
	if err != nil {
		return nil, err
	}
	result := &UsersAccessResult{Activated: activated, Users: []UserAccessView{}}

	locals := map[string]invoicecompanyuser.InvCompanyUserS{}
	permissions := map[int64][]string{}
	if activated {
		rows, err := invoicecompanyuser.SelectCompanyUsers(companyID)
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			locals[row.UserID] = row
		}
		if permissions, err = invoicecompanyuser.SelectCompanyPermissions(companyID); err != nil {
			return nil, err
		}
	}
	db, err := dbmanager.GetPostgresDB()
	if err != nil && activated {
		return nil, fmt.Errorf("database connection error: %w", err)
	}

	for i := range members {
		member := members[i]
		view := UserAccessView{
			UserID:      member.UserID,
			Name:        member.DisplayName,
			Email:       member.Email,
			Role:        member.Role,
			FullAccess:  IsFullAccessRole(member.Role),
			Permissions: []string{},
			Active:      member.Active,
		}
		if local, ok := locals[member.UserID]; ok {
			if action, next := planSync(local, &member); action == syncUpdate {
				if err := next.UpdateSync(db); err != nil {
					return nil, err
				}
				result.Updated++
			}
			view.InInvsys = true
			if !view.FullAccess {
				view.Permissions = knownCodes(permissions[local.CompanyUserID])
			}
			delete(locals, member.UserID)
		}
		result.Users = append(result.Users, view)
	}

	// Local users that are no longer members in AlephK: inactive.
	for _, local := range locals {
		if !local.Active {
			continue
		}
		if action, next := planSync(local, nil); action == syncUpdate {
			if err := next.UpdateSync(db); err != nil {
				return nil, err
			}
			result.Removed++
		}
	}

	sortUsers(result.Users)
	result.Count = len(result.Users)
	return result, nil
}

// sortUsers: owners first, then managers, then the others; by name / e-mail.
func sortUsers(users []UserAccessView) {
	rank := func(role string) int {
		switch NormalizeRole(role) {
		case "OWNER":
			return 0
		case "MANAGER":
			return 1
		}
		return 2
	}
	label := func(u UserAccessView) string {
		if strings.TrimSpace(u.Name) != "" {
			return strings.ToLower(u.Name)
		}
		return strings.ToLower(u.Email)
	}
	sort.SliceStable(users, func(i, j int) bool {
		if rank(users[i].Role) != rank(users[j].Role) {
			return rank(users[i].Role) < rank(users[j].Role)
		}
		return label(users[i]) < label(users[j])
	})
}

// BReplaceUserPermissions saves the options of a user (the whole list) and
// adds him to the local table when he is not there yet. Only for members of
// the company in AlephK that are not OWNER / MANAGER.
func BReplaceUserPermissions(companyID, actorUserID, targetUserID string, codes []string) (*ReplaceResult, error) {
	companyID, targetUserID = strings.TrimSpace(companyID), strings.TrimSpace(targetUserID)
	if companyID == "" {
		return nil, errors.New("companyId is required")
	}
	if targetUserID == "" {
		return nil, invalid("userId is required")
	}
	normalized, err := NormalizePermissionCodes(codes)
	if err != nil {
		return nil, err
	}
	activated, err := isInvoicingActivated(companyID)
	if err != nil {
		return nil, err
	}
	if !activated {
		return nil, ErrNotActivated
	}
	members, err := loadMembers(companyID)
	if err != nil {
		return nil, err
	}
	member := findMember(members, targetUserID)
	if member == nil {
		return nil, ErrNotMember
	}
	if IsFullAccessRole(member.Role) {
		return nil, ErrFullAccessRole
	}

	result := &ReplaceResult{User: UserAccessView{
		UserID:      member.UserID,
		Name:        member.DisplayName,
		Email:       member.Email,
		Role:        member.Role,
		InInvsys:    true,
		Permissions: normalized,
	}}
	err = dbmanager.WithTx(func(tx *sql.Tx) error {
		local, err := invoicecompanyuser.SelectCompanyUser(tx, companyID, targetUserID)
		if err != nil {
			return err
		}
		if local == nil {
			local = &invoicecompanyuser.InvCompanyUserS{
				CompanyID:       companyID,
				UserID:          targetUserID,
				Email:           ptr(member.Email),
				DisplayName:     ptr(member.DisplayName),
				Role:            member.Role,
				CreatedByUserID: ptr(actorUserID),
			}
			if err := local.Insert(tx); err != nil {
				return err
			}
			result.Added = true
		} else if action, next := planSync(*local, member); action == syncUpdate {
			if err := next.UpdateSync(tx); err != nil {
				return err
			}
			*local = next
		}
		return invoicecompanyuser.ReplacePermissions(tx, local.CompanyUserID, normalized, actorUserID)
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}
