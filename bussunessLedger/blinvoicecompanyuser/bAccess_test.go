package blinvoicecompanyuser

import (
	"strings"
	"testing"

	"github.com/milbertk/invsys/dataBasesLedger/invoicecompanyuser"
)

// invsys #14 (2026-11-30): users and permissions.

func TestFullAccessRoles(t *testing.T) {
	for role, want := range map[string]bool{"OWNER": true, " manager ": true, "USER": false, "operator": false, "": false} {
		if got := IsFullAccessRole(role); got != want {
			t.Errorf("IsFullAccessRole(%q) = %v", role, got)
		}
	}
}

func TestNormalizePermissionCodes(t *testing.T) {
	codes, err := NormalizePermissionCodes([]string{" inv_customers_access", "INV_INVOICES_ACCESS", "INV_CUSTOMERS_ACCESS", ""})
	if err != nil || strings.Join(codes, ",") != "INV_CUSTOMERS_ACCESS,INV_INVOICES_ACCESS" {
		t.Fatalf("normalize: %v %v", codes, err)
	}
	if codes, err := NormalizePermissionCodes(nil); err != nil || len(codes) != 0 {
		t.Fatalf("empty list = no options: %v %v", codes, err)
	}
	if _, err := NormalizePermissionCodes([]string{"INV_PERMISSIONS_ACCESS"}); err == nil || !strings.Contains(err.Error(), "only for owners and managers") {
		t.Fatalf("Permissions must never be given (decision A): %v", err)
	}
	if _, err := NormalizePermissionCodes([]string{"NAV_ORDERS"}); err == nil || !strings.HasPrefix(err.Error(), "invalid") {
		t.Fatalf("unknown code: %v", err)
	}
	if _, err := NormalizePermissionCodes([]string{"INV_HOME_ACCESS"}); err == nil {
		t.Fatal("Home is open to everyone, not an option")
	}
}

func TestKnownCodesDropsOldOnes(t *testing.T) {
	got := knownCodes([]string{"INV_INVOICES_ACCESS", "INV_PERMISSIONS_ACCESS", "INV_OLD_SCREEN"})
	if strings.Join(got, ",") != "INV_INVOICES_ACCESS" {
		t.Fatalf("knownCodes: %v", got)
	}
}

func s(text string) *string { return &text }

func TestPlanSync(t *testing.T) {
	local := invoicecompanyuser.InvCompanyUserS{CompanyUserID: 7, UserID: "u1", Email: s("ana@x.cr"), DisplayName: s("Ana"), Role: "USER", Active: true}

	// Same data: nothing to save.
	if action, _ := planSync(local, &invoicecompanyuser.AlephKMemberS{UserID: "u1", Email: "ana@x.cr", DisplayName: "Ana", Role: "user"}); action != syncNothing {
		t.Fatal("same data must not be saved")
	}
	// Role changed in AlephK (USER -> MANAGER).
	action, next := planSync(local, &invoicecompanyuser.AlephKMemberS{UserID: "u1", Email: "ana@x.cr", DisplayName: "Ana", Role: "MANAGER"})
	if action != syncUpdate || next.Role != "MANAGER" || !next.Active {
		t.Fatalf("role change: %v %+v", action, next)
	}
	// Removed from the company in AlephK: inactive, data kept.
	action, next = planSync(local, nil)
	if action != syncUpdate || next.Active || value(next.Email) != "ana@x.cr" || next.Role != "USER" {
		t.Fatalf("removed member: %v %+v", action, next)
	}
	// Back in the company: active again.
	inactive := local
	inactive.Active = false
	if action, next := planSync(inactive, &invoicecompanyuser.AlephKMemberS{UserID: "u1", Email: "ana@x.cr", DisplayName: "Ana", Role: "USER"}); action != syncUpdate || !next.Active {
		t.Fatalf("re-added member: %v %+v", action, next)
	}
	// AlephK without name: the saved name stays.
	if action, next := planSync(local, &invoicecompanyuser.AlephKMemberS{UserID: "u1", Email: "ana@x.cr", Role: "USER"}); action != syncNothing || value(next.DisplayName) != "Ana" {
		t.Fatalf("empty name in AlephK: %v %+v", action, next)
	}
}

func TestSortUsers(t *testing.T) {
	users := []UserAccessView{
		{Name: "Zoe", Role: "USER"}, {Name: "Bob", Role: "MANAGER"}, {Email: "amy@x.cr", Role: "USER"}, {Name: "Olga", Role: "OWNER"},
	}
	sortUsers(users)
	got := []string{users[0].Name, users[1].Name, users[2].Email, users[3].Name}
	if strings.Join(got, ",") != "Olga,Bob,amy@x.cr,Zoe" {
		t.Fatalf("order: %v", got)
	}
}

func TestReplaceRules(t *testing.T) {
	members := []invoicecompanyuser.AlephKMemberS{
		{UserID: "own", Role: "OWNER"}, {UserID: "mgr", Role: "MANAGER"}, {UserID: "ana", Role: "USER"},
	}
	loadMembers = func(string) ([]invoicecompanyuser.AlephKMemberS, error) { return members, nil }
	activated := false
	isInvoicingActivated = func(string) (bool, error) { return activated, nil }
	defer func() { loadMembers, isInvoicingActivated = invoicecompanyuser.SelectAlephKMembers, invoicingActivated }()

	if _, err := BReplaceUserPermissions("C1", "own", "ana", []string{"INV_INVOICES_ACCESS"}); err != ErrNotActivated {
		t.Fatalf("not activated: %v", err)
	}
	activated = true
	if _, err := BReplaceUserPermissions("C1", "own", "mgr", nil); err != ErrFullAccessRole {
		t.Fatalf("manager: %v", err)
	}
	if _, err := BReplaceUserPermissions("C1", "own", "ghost", nil); err != ErrNotMember {
		t.Fatalf("not a member: %v", err)
	}
	if _, err := BReplaceUserPermissions("C1", "own", "", nil); err == nil || !strings.HasPrefix(err.Error(), "invalid") {
		t.Fatalf("empty user: %v", err)
	}
	if _, err := BReplaceUserPermissions("C1", "own", "ana", []string{"INV_PERMISSIONS_ACCESS"}); err == nil {
		t.Fatal("Permissions option must be refused")
	}
	// Not activated: owners/managers still have full access, nothing saved.
	activated = false
	r, err := BGetMyAccess("C1", "own", "o@x.cr", "owner")
	if err != nil || !r.FullAccess || r.Sync != SyncNotActivated || r.InInvsys {
		t.Fatalf("my-access before activation: %+v %v", r, err)
	}
	r, err = BGetMyAccess("C1", "ana", "a@x.cr", "USER")
	if err != nil || r.FullAccess || len(r.Permissions) != 0 {
		t.Fatalf("user before activation: %+v %v", r, err)
	}
	list, err := BGetUsersAccess("C1")
	if err != nil || list.Activated || list.Count != 3 || list.Users[0].UserID != "own" || list.Users[2].FullAccess || list.Users[2].InInvsys {
		t.Fatalf("list before activation: %+v %v", list, err)
	}
}
