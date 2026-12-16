-- =====================================================================
-- invsys — several open shifts per cashier (2026-12-07, invsys #35).
-- Run in the INVSYS database AFTER 20, connected as invsys_app. Safe to run
-- twice. Run it as a script (DBeaver: Alt+X, or psql -v ON_ERROR_STOP=1 -f).
--
--   tbl_inv_company.cash_register_multi_shift   TRUE = a cashier can keep
--       open shifts on several registers at the same time (one per
--       register); FALSE (default) = one open shift per cashier, as before.
--   ux_inv_cash_shift_open_user (one open shift per cashier) is replaced by
--       a plain index: invsys checks the rule itself when a shift is opened
--       (with a lock per cashier, so two clicks at the same moment can not
--       open two shifts when the switch is off).
--   ux_inv_cash_shift_open_register stays: one open shift per register.
--
-- invsys checks at startup that the column exists: run this script BEFORE
-- starting the new invsys version.
--
-- UNDO (only if needed; it fails while a cashier has two open shifts —
-- close them first):
--   DROP INDEX IF EXISTS public.ix_inv_cash_shift_open_user;
--   CREATE UNIQUE INDEX IF NOT EXISTS ux_inv_cash_shift_open_user
--       ON public.tbl_inv_cash_shift (company_id, user_id) WHERE status = 'OPEN';
--   ALTER TABLE public.tbl_inv_company DROP COLUMN IF EXISTS cash_register_multi_shift;
-- =====================================================================

ALTER TABLE public.tbl_inv_company
    ADD COLUMN IF NOT EXISTS cash_register_multi_shift BOOLEAN NOT NULL DEFAULT FALSE;

DROP INDEX IF EXISTS public.ux_inv_cash_shift_open_user;

CREATE INDEX IF NOT EXISTS ix_inv_cash_shift_open_user
    ON public.tbl_inv_cash_shift (company_id, user_id) WHERE status = 'OPEN';

-- Check (optional): the new column and the indexes of the open shifts.
-- SELECT column_name FROM information_schema.columns
--  WHERE table_name = 'tbl_inv_company' AND column_name = 'cash_register_multi_shift';
-- SELECT indexname FROM pg_indexes
--  WHERE tablename = 'tbl_inv_cash_shift' AND indexname LIKE '%open%';
