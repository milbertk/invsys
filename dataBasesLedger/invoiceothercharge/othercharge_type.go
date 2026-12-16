package invoiceothercharge

import (
	"fmt"
	"strings"
	"time"

	dbmanager "github.com/milbertk/invsys/dataBasesLedger/dbManager"
)

// Types of other charges (Hacienda v4.4 TipoDocumentoOC) (invsys #12,
// 2026-11-28). Before, the 11 codes were written in the code; now they live
// in public.tbl_inv_other_charge_type (sql/08_migration_other_charge_types.sql)
// and are changed with SQL only (no maintenance screen).

// OtherChargeTypeS represents one row of public.tbl_inv_other_charge_type.
type OtherChargeTypeS struct {
	TypeCode        string    `json:"code"`
	NameEs          string    `json:"nameEs"`
	NameEn          string    `json:"nameEn"`
	FixedRate       *float64  `json:"fixedRate"`       // fixed % (06 = 10), nil = free
	NeedsTypeName   bool      `json:"needsTypeName"`   // 99: TipoDocumentoOTROS required
	NeedsThirdParty bool      `json:"needsThirdParty"` // 04: third party ID + name required
	SortOrder       int       `json:"sortOrder"`
	Status          string    `json:"status"` // ACTIVE | INACTIVE
	CreatedAt       time.Time `json:"-"`
	UpdatedAt       time.Time `json:"updatedAt"`
}

// SelectChargeTypes returns every type (ACTIVE and INACTIVE), ordered by
// sort_order and code.
func SelectChargeTypes() ([]OtherChargeTypeS, error) {
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return nil, fmt.Errorf("database connection error: %w", err)
	}

	rows, err := db.Query(`
		SELECT type_code, name_es, name_en, fixed_rate::float8, needs_type_name, needs_third_party,
		       sort_order, status, created_at, updated_at
		FROM public.tbl_inv_other_charge_type
		ORDER BY sort_order, type_code
	`)
	if err != nil {
		return nil, fmt.Errorf("failed to select charge types: %w", err)
	}
	defer rows.Close()

	types := []OtherChargeTypeS{}
	for rows.Next() {
		var t OtherChargeTypeS
		if err := rows.Scan(
			&t.TypeCode, &t.NameEs, &t.NameEn, &t.FixedRate, &t.NeedsTypeName, &t.NeedsThirdParty,
			&t.SortOrder, &t.Status, &t.CreatedAt, &t.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("failed to read charge type: %w", err)
		}
		t.TypeCode = strings.TrimSpace(t.TypeCode)
		t.Status = strings.ToUpper(strings.TrimSpace(t.Status))
		types = append(types, t)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to read charge types: %w", err)
	}
	return types, nil
}
