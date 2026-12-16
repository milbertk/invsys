-- =====================================================================
-- invsys — sending queue to Hacienda (2026-12-07, invsys #37). Run in the
-- INVSYS database AFTER 22, connected as invsys_app. Safe to run twice.
-- Run it as a script (DBeaver: Alt+X, or psql -v ON_ERROR_STOP=1 -f).
--
-- The saved electronic documents already wait in tbl_inv_issued_document
-- (next_attempt_at, sql/15): that is the queue. Since #37 the sender of
-- invsys takes them by turns per company (the first due document of every
-- company, then the second one...), so this index lets it find them fast,
-- also with thousands waiting.
--
-- No table or column changes; invsys works without the index (slower with
-- a big queue), so the startup check does not ask for it.
--
-- UNDO (only if needed):
--   DROP INDEX IF EXISTS public.ix_inv_issued_queue;
-- =====================================================================

CREATE INDEX IF NOT EXISTS ix_inv_issued_queue
    ON public.tbl_inv_issued_document (company_id, next_attempt_at, issued_id)
    WHERE electronic AND next_attempt_at IS NOT NULL;
