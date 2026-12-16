-- =====================================================================
-- invsys — shift control per cash register (invsys #51, 2026-12-13).
-- Run in the INVSYS database AS invsys_app, AFTER 01 to 30. Safe to run
-- twice. Run it as a script (DBeaver: Alt+X, or psql -v ON_ERROR_STOP=1 -f).
--
-- shift_control (Cash registers -> "Control shifts on this register"):
--   FALSE (default) = as before: documents are issued on the register with or
--                     without an open shift.
--   TRUE            = the first document a user saves on the register opens a
--                     shift for him automatically (opening cash 0); the register
--                     is then only his until the shift is closed (by him, an
--                     owner or a manager).
-- auto_opened: the shift was opened by a document, not with "Open shift".
--
-- invsys checks at startup that these columns exist: run this script BEFORE
-- starting the new invsys version.
--
-- UNDO (only if needed; the shifts stay as they are):
--   ALTER TABLE public.tbl_inv_cash_shift DROP COLUMN IF EXISTS auto_opened;
--   ALTER TABLE public.tbl_inv_cash_register DROP COLUMN IF EXISTS shift_control;
-- =====================================================================

ALTER TABLE public.tbl_inv_cash_register
    ADD COLUMN IF NOT EXISTS shift_control BOOLEAN NOT NULL DEFAULT FALSE;

ALTER TABLE public.tbl_inv_cash_shift
    ADD COLUMN IF NOT EXISTS auto_opened BOOLEAN NOT NULL DEFAULT FALSE;

COMMENT ON COLUMN public.tbl_inv_cash_register.shift_control IS
    'invsys #51: TRUE = a sale opens the shift of the user automatically and the register is only his until it is closed';
COMMENT ON COLUMN public.tbl_inv_cash_shift.auto_opened IS
    'invsys #51: the shift was opened automatically by a document (register with shift_control)';

-- Check (optional): the registers and their shift control.
-- SELECT r.cash_register_id, b.branch_code, r.terminal_code, r.name, r.shift_control
-- FROM public.tbl_inv_cash_register r JOIN public.tbl_inv_branch b ON b.branch_id = r.branch_id
-- ORDER BY r.company_id, b.branch_code, r.terminal_code;
