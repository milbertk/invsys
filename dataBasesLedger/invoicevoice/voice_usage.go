package invoicevoice

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"

	dbmanager "github.com/milbertk/invsys/dataBasesLedger/dbManager"
)

// Invoice by voice (invsys #36, 2026-12-07): sentences sent to the AI
// assistant per company and day. Table in sql/22_migration_voice.sql. Only
// the counter is kept, never the words that were said.

// UsedOn returns the sentences of the company on that day ("2006-01-02").
func UsedOn(exec dbmanager.Executor, companyID, day string) (int, error) {
	companyID = strings.TrimSpace(companyID)
	if companyID == "" {
		return 0, fmt.Errorf("companyId is required")
	}
	var used int
	err := exec.QueryRow(`
		SELECT requests
		FROM public.tbl_inv_voice_usage
		WHERE company_id = $1
		  AND usage_day = $2::date
	`, companyID, day).Scan(&used)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("failed to read the voice usage: %w", err)
	}
	return used, nil
}

// TakeOne adds one sentence to the day of the company and returns the new
// count. limit nil = no limit. With a limit, the count only grows while it
// is below the limit, in ONE statement (two sentences at the same moment can
// not pass it): taken = false means the limit was already reached. A limit
// of 0 is checked by the business layer before calling this.
func TakeOne(exec dbmanager.Executor, companyID, day string, limit *int) (used int, taken bool, err error) {
	companyID = strings.TrimSpace(companyID)
	if companyID == "" {
		return 0, false, fmt.Errorf("companyId is required")
	}
	max := -1 // no limit
	if limit != nil {
		max = *limit
	}
	err = exec.QueryRow(`
		INSERT INTO public.tbl_inv_voice_usage AS u (company_id, usage_day, requests, updated_at)
		SELECT $1, $2::date, 1, now()
		WHERE $3::int < 0 OR $3::int >= 1
		ON CONFLICT (company_id, usage_day) DO UPDATE
		   SET requests = u.requests + 1,
		       updated_at = now()
		 WHERE $3::int < 0 OR u.requests < $3::int
		RETURNING requests
	`, companyID, day, max).Scan(&used)
	if errors.Is(err, sql.ErrNoRows) {
		current, readErr := UsedOn(exec, companyID, day)
		if readErr != nil {
			return 0, false, readErr
		}
		return current, false, nil
	}
	if err != nil {
		return 0, false, fmt.Errorf("failed to count the voice sentence: %w", err)
	}
	return used, true, nil
}

// GiveBackOne takes one sentence back from the day of the company (invsys
// #38): the browser counted it, but Aleph could not answer (no connection,
// an error of usersAppAK). Never below 0, in ONE statement. Returns the new
// count (0 when there was nothing to give back).
func GiveBackOne(exec dbmanager.Executor, companyID, day string) (int, error) {
	companyID = strings.TrimSpace(companyID)
	if companyID == "" {
		return 0, fmt.Errorf("companyId is required")
	}
	var used int
	err := exec.QueryRow(`
		UPDATE public.tbl_inv_voice_usage
		   SET requests = requests - 1,
		       updated_at = now()
		 WHERE company_id = $1
		   AND usage_day = $2::date
		   AND requests > 0
		RETURNING requests
	`, companyID, day).Scan(&used)
	if errors.Is(err, sql.ErrNoRows) {
		return UsedOn(exec, companyID, day)
	}
	if err != nil {
		return 0, fmt.Errorf("failed to give back the voice sentence: %w", err)
	}
	return used, nil
}
