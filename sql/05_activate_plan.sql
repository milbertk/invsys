-- =====================================================================
-- invsys — activate or reject a plan request (2026-11-24, invsys #8).
-- Run in the INVSYS database (as invsys_app). Not a migration: run it every
-- time sales confirms a customer (there is no AlephK admin platform yet).
--
-- STEP 1 — see the pending requests (copy the company_plan_id you need):
--
--   SELECT cp.company_plan_id, cp.company_id, c.company_name, cp.plan_code,
--          p.invoice_type, cp.requested_by_email, cp.requested_at,
--          r.request_code, r.contact_name, r.contact_email, r.contact_phone
--   FROM public.tbl_inv_company_plan cp
--   JOIN public.tbl_inv_company c ON c.company_id = cp.company_id
--   JOIN public.tbl_inv_plan p    ON p.plan_code  = cp.plan_code
--   LEFT JOIN public.tbl_inv_plan_request r ON r.company_plan_id = cp.company_plan_id
--   WHERE cp.status = 'PENDING'
--   ORDER BY cp.requested_at;
--
-- STEP 2 — edit the 4 values in the DECLARE block below and run the DO block.
--   v_action = 'ACTIVATE'  -> the plan becomes ACTIVE from today. The company's
--                             previous ACTIVE plan (if any) becomes CANCELLED.
--                             Trial plans end after their trial_days; other plans
--                             have no end date unless you write v_ends_at.
--   v_action = 'REJECT'    -> the request becomes REJECTED (the company can ask again).
--
-- API access requests (request_type = 'API') have no plan: sales answers them
-- directly. See them with:
--   SELECT request_code, company_id, contact_name, contact_email, contact_phone, message, created_at
--   FROM public.tbl_inv_plan_request WHERE request_type = 'API' ORDER BY created_at DESC;
-- =====================================================================

DO $$
DECLARE
    v_company_plan_id BIGINT  := 0;            -- <== the company_plan_id from STEP 1
    v_action          TEXT    := 'ACTIVATE';   -- <== ACTIVATE | REJECT
    v_by              TEXT    := 'Milbert';    -- <== who approves (stored in activated_by)
    v_note            TEXT    := NULL;         -- <== optional: contract number, reason...
    v_ends_at         DATE    := NULL;         -- optional end date (NULL = automatic: trial days or no end)

    v_row   public.tbl_inv_company_plan%ROWTYPE;
    v_plan  public.tbl_inv_plan%ROWTYPE;
BEGIN
    SELECT * INTO v_row FROM public.tbl_inv_company_plan
    WHERE company_plan_id = v_company_plan_id FOR UPDATE;
    IF NOT FOUND THEN
        RAISE EXCEPTION 'company_plan_id % not found (edit v_company_plan_id)', v_company_plan_id;
    END IF;
    IF v_row.status <> 'PENDING' THEN
        RAISE EXCEPTION 'company_plan_id % is % (only PENDING requests can be changed)', v_company_plan_id, v_row.status;
    END IF;

    IF upper(v_action) = 'REJECT' THEN
        UPDATE public.tbl_inv_company_plan
        SET status = 'REJECTED', status_note = v_note, activated_by = v_by, updated_at = now()
        WHERE company_plan_id = v_company_plan_id;
        RAISE NOTICE 'Rejected: company % plan %', v_row.company_id, v_row.plan_code;
        RETURN;
    END IF;

    IF upper(v_action) <> 'ACTIVATE' THEN
        RAISE EXCEPTION 'v_action must be ACTIVATE or REJECT';
    END IF;

    SELECT * INTO v_plan FROM public.tbl_inv_plan WHERE plan_code = v_row.plan_code;
    IF v_ends_at IS NULL AND v_plan.is_trial THEN
        v_ends_at := current_date + v_plan.trial_days;
    END IF;

    -- The previous active plan ends today.
    UPDATE public.tbl_inv_company_plan
    SET status = 'CANCELLED',
        ends_at = GREATEST(COALESCE(starts_at, current_date), current_date),
        status_note = COALESCE(status_note || ' | ', '') || 'replaced by ' || v_row.plan_code,
        updated_at = now()
    WHERE company_id = v_row.company_id AND status = 'ACTIVE';

    UPDATE public.tbl_inv_company_plan
    SET status = 'ACTIVE', starts_at = current_date, ends_at = v_ends_at,
        activated_at = now(), activated_by = v_by, status_note = v_note, updated_at = now()
    WHERE company_plan_id = v_company_plan_id;

    RAISE NOTICE 'Activated: company % plan % from % to %',
        v_row.company_id, v_row.plan_code, current_date, COALESCE(v_ends_at::text, 'no end');
END $$;

-- Optional — mark the active plans that already ended as EXPIRED (invsys already
-- treats them as ended, this only tidies the table):
--   UPDATE public.tbl_inv_company_plan SET status = 'EXPIRED', updated_at = now()
--   WHERE status = 'ACTIVE' AND ends_at IS NOT NULL AND ends_at < current_date;
