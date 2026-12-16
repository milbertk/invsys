-- =====================================================================
-- invsys — credit notes by items, cancellations of what is left, tariff
-- code of each line (2026-12-03, invsys #23). Run in the INVSYS database
-- (as invsys_app) AFTER 13. Safe to run twice. Run it as a script
-- (DBeaver: Alt+X, or psql -v ON_ERROR_STOP=1 -f).
--
-- A credit note can now be made from the items of the document it points to
-- (window "Choose items"): each line of the note remembers the line of the
-- original document it credits, so invsys knows how much of every line is
-- left (no line is credited twice) and a cancellation credits only what is
-- left. The same for the other charges.
--
--   tbl_inv_issued_line.source_line_number     line of the referenced document
--                                              that this line credits (NULL =
--                                              free line)
--   tbl_inv_issued_line.tariff_code            PartidaArancelaria (12 digits,
--                                              export invoices and their notes)
--   tbl_inv_issued_charge.source_charge_number other charge of the referenced
--                                              document that this charge credits
--
-- Documents saved before this script keep NULL (free lines): they still
-- count in the balance of their document (total), not in the balance of each
-- line.
--
-- invsys checks at startup that these columns exist: run this script BEFORE
-- starting the new invsys version.
--
-- UNDO (only if needed; the links between notes and lines are lost):
--   DROP INDEX IF EXISTS public.ix_inv_issued_line_source;
--   ALTER TABLE public.tbl_inv_issued_line
--       DROP CONSTRAINT IF EXISTS ck_inv_issued_line_source,
--       DROP CONSTRAINT IF EXISTS ck_inv_issued_line_tariff,
--       DROP COLUMN IF EXISTS source_line_number,
--       DROP COLUMN IF EXISTS tariff_code;
--   ALTER TABLE public.tbl_inv_issued_charge
--       DROP CONSTRAINT IF EXISTS ck_inv_issued_charge_source,
--       DROP COLUMN IF EXISTS source_charge_number;
-- =====================================================================

ALTER TABLE public.tbl_inv_issued_line
    ADD COLUMN IF NOT EXISTS source_line_number INTEGER,      -- line of the referenced document (credit notes)
    ADD COLUMN IF NOT EXISTS tariff_code        VARCHAR(12);  -- PartidaArancelaria

ALTER TABLE public.tbl_inv_issued_line DROP CONSTRAINT IF EXISTS ck_inv_issued_line_source;
ALTER TABLE public.tbl_inv_issued_line ADD CONSTRAINT ck_inv_issued_line_source CHECK (
    source_line_number IS NULL OR source_line_number BETWEEN 1 AND 1000);

ALTER TABLE public.tbl_inv_issued_line DROP CONSTRAINT IF EXISTS ck_inv_issued_line_tariff;
ALTER TABLE public.tbl_inv_issued_line ADD CONSTRAINT ck_inv_issued_line_tariff CHECK (
    tariff_code IS NULL OR tariff_code ~ '^[0-9]{12}$');

ALTER TABLE public.tbl_inv_issued_charge
    ADD COLUMN IF NOT EXISTS source_charge_number INTEGER;    -- other charge of the referenced document

ALTER TABLE public.tbl_inv_issued_charge DROP CONSTRAINT IF EXISTS ck_inv_issued_charge_source;
ALTER TABLE public.tbl_inv_issued_charge ADD CONSTRAINT ck_inv_issued_charge_source CHECK (
    source_charge_number IS NULL OR source_charge_number BETWEEN 1 AND 15);

-- The lines that credit a line of another document (balance of each line).
CREATE INDEX IF NOT EXISTS ix_inv_issued_line_source
    ON public.tbl_inv_issued_line (issued_id, source_line_number) WHERE source_line_number IS NOT NULL;

-- Check:
--   SELECT d.consecutive, d.document_type, d.purpose, l.line_number, l.source_line_number,
--          l.tariff_code, l.quantity, l.line_total
--   FROM public.tbl_inv_issued_line l
--   JOIN public.tbl_inv_issued_document d ON d.issued_id = l.issued_id
--   WHERE l.source_line_number IS NOT NULL OR l.tariff_code IS NOT NULL
--   ORDER BY d.issued_id DESC, l.line_number LIMIT 50;
