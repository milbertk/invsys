-- =====================================================================
-- invsys — the origin of each issued document (invsys #43, 2026-12-08).
-- Run in the INVSYS database (as invsys_app) AFTER 01 to 26. Safe to run
-- twice. Run it as a script (DBeaver: Alt+X, or psql -v ON_ERROR_STOP=1 -f).
--
-- Every document of the company passes through Aleph Invoicing, wherever it
-- was made. tbl_inv_issued_document already keeps source_system (INVSYS,
-- IMPORT or the code of the other system, #29); this adds where it was made:
--
--   channel   FORM      the Aleph Invoicing forms (invoices, notes,
--                       cancellations, purchase and export invoices)
--             POS       the Aleph Invoicing point of sale
--             VOICE     Invoice by voice
--             IMPORT    the import of invoices (Excel / CSV)
--             EXTERNAL  another system (source_system says which one,
--                       e.g. SERVICE_HUB or RESTAURANT)
--
-- Documents saved before this script: IMPORT and EXTERNAL come from
-- source_system; the rest stay FORM (the point of sale and voice documents
-- of before can not be told apart).
--
-- invsys checks at startup that the column exists: run this script BEFORE
-- starting the new invsys version.
--
-- UNDO (only if needed):
--   DROP INDEX IF EXISTS public.ix_inv_issued_origin;
--   ALTER TABLE public.tbl_inv_issued_document
--       DROP CONSTRAINT IF EXISTS ck_inv_issued_channel,
--       DROP COLUMN IF EXISTS channel;
-- =====================================================================

ALTER TABLE public.tbl_inv_issued_document
    ADD COLUMN IF NOT EXISTS channel VARCHAR(10) NOT NULL DEFAULT 'FORM';

UPDATE public.tbl_inv_issued_document
   SET channel = 'IMPORT'
 WHERE source_system = 'IMPORT' AND channel <> 'IMPORT';

UPDATE public.tbl_inv_issued_document
   SET channel = 'EXTERNAL'
 WHERE source_system NOT IN ('INVSYS', 'IMPORT') AND channel <> 'EXTERNAL';

DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'ck_inv_issued_channel') THEN
        -- The channel and the system always agree: IMPORT only for the import,
        -- EXTERNAL only (and always) for another system.
        ALTER TABLE public.tbl_inv_issued_document
            ADD CONSTRAINT ck_inv_issued_channel CHECK (
                channel IN ('FORM', 'POS', 'VOICE', 'IMPORT', 'EXTERNAL')
                AND (channel = 'IMPORT') = (source_system = 'IMPORT')
                AND (channel = 'EXTERNAL') = (source_system NOT IN ('INVSYS', 'IMPORT')));
    END IF;
END $$;

-- The Origin filter of Issued documents and Reports, and the list of the
-- other systems of the company.
CREATE INDEX IF NOT EXISTS ix_inv_issued_origin
    ON public.tbl_inv_issued_document (company_id, channel, source_system);
