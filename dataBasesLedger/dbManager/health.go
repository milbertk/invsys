package dbmanager

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"
)

// Connection checks (invsys #4, 2026-11-16): used at startup (fail fast) and
// by GET /health/ready. They never print passwords.

// RequiredInvsysTables must exist in the invsys database (sql/01 to 04, 06 to 10, 12, 13, 16, 17, 19;
// sql/11, sql/14, sql/15, sql/16, sql/18 and sql/19 add columns, see RequiredInvsysColumns).
var RequiredInvsysTables = []string{
	"public.tbl_inv_company",
	"public.tbl_inv_hacienda_config",
	"public.tbl_inv_us_config",
	"public.tbl_inv_document_sequence",
	"public.tbl_inv_economic_activity",
	"public.tbl_inv_company_logo",            // sql/03 (invsys #5)
	"public.tbl_inv_plan",                    // sql/04 (invsys #8)
	"public.tbl_inv_company_plan",            // sql/04 (invsys #8)
	"public.tbl_inv_plan_request",            // sql/04 (invsys #8)
	"public.tbl_inv_product",                 // sql/06 (invsys #10)
	"public.tbl_inv_customer",                // sql/07 (invsys #11)
	"public.tbl_inv_other_charge",            // sql/07 (invsys #11)
	"public.tbl_inv_other_charge_type",       // sql/08 (invsys #12)
	"public.tbl_inv_company_user",            // sql/09 (invsys #14)
	"public.tbl_inv_company_user_permission", // sql/09 (invsys #14)
	"public.tbl_inv_mailbox_config",          // sql/10 (invsys #15)
	"public.tbl_inv_mailbox_state",           // sql/10 (invsys #15)
	"public.tbl_inv_received_email",          // sql/10 (invsys #15)
	"public.tbl_inv_received_document",       // sql/10 (invsys #15)
	"public.tbl_inv_received_file",           // sql/10 (invsys #15)
	"public.tbl_inv_received_answer_line",    // sql/12 (invsys #20)
	"public.tbl_inv_issued_document",         // sql/13 (invsys #21)
	"public.tbl_inv_issued_line",             // sql/13 (invsys #21)
	"public.tbl_inv_issued_charge",           // sql/13 (invsys #21)
	"public.tbl_inv_issued_file",             // sql/13 (invsys #21)
	"public.tbl_inv_issued_event",            // sql/13 (invsys #21)
	"public.tbl_inv_branch",                  // sql/16 (invsys #26)
	"public.tbl_inv_cash_register",           // sql/16 (invsys #26)
	"public.tbl_inv_cash_register_user",      // sql/16 (invsys #26)
	"public.tbl_inv_cash_shift",              // sql/16 (invsys #26)
	"public.tbl_inv_issued_payment",          // sql/17 (invsys #27)
	"public.tbl_inv_cabys_code",              // sql/19 (invsys #29)
	"public.tbl_inv_cash_movement",           // sql/20 (invsys #33)
	"public.tbl_inv_voice_usage",             // sql/22 (invsys #36)
	"public.tbl_inv_received_event",          // sql/24 (invsys #39)
	"public.tbl_inv_customer_exoneration",    // sql/26 (invsys #41)
	"public.tbl_inv_brand",                   // sql/28 (invsys #44)
	"public.tbl_inv_brand_logo",              // sql/28 (invsys #44)
}

// RequiredInvsysColumns are columns added to existing tables by later
// scripts ("table.column"); invsys does not start without them.
var RequiredInvsysColumns = []string{
	"public.tbl_inv_received_document.answer_accepted_total",  // sql/11 (invsys #19)
	"public.tbl_inv_issued_line.source_line_number",           // sql/14 (invsys #23)
	"public.tbl_inv_issued_line.tariff_code",                  // sql/14 (invsys #23)
	"public.tbl_inv_issued_charge.source_charge_number",       // sql/14 (invsys #23)
	"public.tbl_inv_issued_document.send_attempts",            // sql/15 (invsys #24)
	"public.tbl_inv_issued_document.next_attempt_at",          // sql/15 (invsys #24)
	"public.tbl_inv_issued_document.last_error",               // sql/15 (invsys #24)
	"public.tbl_inv_issued_document.email_sent_to",            // sql/15 (invsys #24)
	"public.tbl_inv_issued_document.email_sent_at",            // sql/15 (invsys #24)
	"public.tbl_inv_issued_document.email_attempts",           // sql/15 (invsys #24)
	"public.tbl_inv_issued_document.email_error",              // sql/15 (invsys #24)
	"public.tbl_inv_issued_document.cash_register_id",         // sql/16 (invsys #26)
	"public.tbl_inv_issued_document.shift_id",                 // sql/16 (invsys #26)
	"public.tbl_inv_company.pos_ticket_output",                // sql/18 (invsys #28)
	"public.tbl_inv_product.pos_quick",                        // sql/18 (invsys #28)
	"public.tbl_inv_issued_document.source_system",            // sql/19 (invsys #29)
	"public.tbl_inv_issued_document.external_id",              // sql/19 (invsys #29)
	"public.tbl_inv_company.cash_register_only_assigned",      // sql/20 (invsys #33)
	"public.tbl_inv_company.cash_register_multi_shift",        // sql/21 (invsys #35)
	"public.tbl_inv_plan.voice_daily_limit",                   // sql/22 (invsys #36)
	"public.tbl_inv_received_document.answer_hacienda_status", // sql/24 (invsys #39)
	"public.tbl_inv_received_document.answer_credit_tax",      // sql/24 (invsys #39)
	"public.tbl_inv_company.vat_proportionality_percent",      // sql/25 (invsys #40)
	"public.tbl_inv_issued_line.exo_amount",                   // sql/26 (invsys #41)
	"public.tbl_inv_issued_document.exoneration_id",           // sql/26 (invsys #41)
	"public.tbl_inv_issued_document.channel",                  // sql/27 (invsys #43)
	"public.tbl_inv_company.multi_brand",                      // sql/28 (invsys #44)
	"public.tbl_inv_branch.brand_id",                          // sql/28 (invsys #44)
	"public.tbl_inv_issued_document.brand_id",                 // sql/28 (invsys #44)
	"public.tbl_inv_brand_logo.storage_path",                  // sql/29 (invsys #45)
	"public.tbl_inv_brand_logo.logo_url",                      // sql/29 (invsys #45)
	"public.tbl_inv_brand.activity_code",                      // sql/30 (invsys #46)
	"public.tbl_inv_cash_register.shift_control",              // sql/31 (invsys #51)
	"public.tbl_inv_cash_shift.auto_opened",                   // sql/31 (invsys #51)
}

// RequiredUsersTables must exist in the usersAK database (security, tracking,
// company copy).
var RequiredUsersTables = []string{
	"public.companies",
	"public.company_users",
	"public.usfirebasedata",
	"public.logintracking",
}

const checkTimeout = 5 * time.Second

// CheckInvsysDB opens (if needed) and pings the invsys database and checks its tables.
func CheckInvsysDB() error {
	db, err := GetPostgresDB()
	if err != nil {
		return err
	}
	if err := checkDB(db, RequiredInvsysTables); err != nil {
		return err
	}
	return checkColumns(db, RequiredInvsysColumns)
}

// CheckUsersDB opens (if needed) and pings the usersAK database and checks its tables.
func CheckUsersDB() error {
	db, err := GetUsersDB()
	if err != nil {
		return err
	}
	return checkDB(db, RequiredUsersTables)
}

func checkDB(db *sql.DB, tables []string) error {
	ctx, cancel := context.WithTimeout(context.Background(), checkTimeout)
	defer cancel()

	if err := db.PingContext(ctx); err != nil {
		return fmt.Errorf("ping failed: %w", err)
	}
	missing := []string{}
	for _, table := range tables {
		var found sql.NullString
		if err := db.QueryRowContext(ctx, `SELECT to_regclass($1)::text`, table).Scan(&found); err != nil {
			return fmt.Errorf("could not check table %s: %w", table, err)
		}
		if !found.Valid {
			missing = append(missing, table)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("missing tables %v (run the sql/ scripts in number order)", missing)
	}
	return nil
}

// checkColumns checks columns added by later scripts ("schema.table.column").
func checkColumns(db *sql.DB, columns []string) error {
	ctx, cancel := context.WithTimeout(context.Background(), checkTimeout)
	defer cancel()

	missing := []string{}
	for _, column := range columns {
		cut := strings.LastIndex(column, ".")
		if cut <= 0 {
			return fmt.Errorf("invalid required column %q", column)
		}
		var found sql.NullString
		err := db.QueryRowContext(ctx, `
			SELECT a.attname::text
			FROM pg_attribute a
			WHERE a.attrelid = to_regclass($1) AND a.attname = $2 AND a.attnum > 0 AND NOT a.attisdropped`,
			column[:cut], column[cut+1:]).Scan(&found)
		if err != nil && err != sql.ErrNoRows {
			return fmt.Errorf("could not check column %s: %w", column, err)
		}
		if !found.Valid {
			missing = append(missing, column)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("missing tables or columns %v (run the sql/ scripts in number order)", missing) // same hint as missing tables
	}
	return nil
}

// InvsysTablesWithoutRights lists the required invsys tables that the user of
// connection.json can not read, insert or update (invsys #32). to_regclass only
// says that a table exists: a script run as another user (postgres) creates
// tables that invsys_app can not use, and every request on them fails with
// "permission denied". Used at startup to warn; it never stops invsys.
func InvsysTablesWithoutRights() ([]string, error) {
	db, err := GetPostgresDB()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), checkTimeout)
	defer cancel()

	problems := []string{}
	for _, table := range RequiredInvsysTables {
		var owner sql.NullString
		var canSelect, canInsert, canUpdate sql.NullBool
		// has_table_privilege with a list is true if ANY right is held, so
		// each right is checked alone.
		err := db.QueryRowContext(ctx, `
			SELECT (SELECT tableowner FROM pg_tables WHERE schemaname || '.' || tablename = $1),
			       has_table_privilege($1, 'SELECT'),
			       has_table_privilege($1, 'INSERT'),
			       has_table_privilege($1, 'UPDATE')
		`, table).Scan(&owner, &canSelect, &canInsert, &canUpdate)
		if err != nil {
			return nil, fmt.Errorf("could not check the rights on %s: %w", table, err)
		}
		missing := []string{}
		if !canSelect.Bool {
			missing = append(missing, "SELECT")
		}
		if !canInsert.Bool {
			missing = append(missing, "INSERT")
		}
		if !canUpdate.Bool {
			missing = append(missing, "UPDATE")
		}
		if len(missing) > 0 {
			problems = append(problems, fmt.Sprintf("%s (owner %s, missing %s)", table, owner.String, strings.Join(missing, ", ")))
		}
	}
	return problems, nil
}
