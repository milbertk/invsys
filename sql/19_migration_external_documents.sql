-- =====================================================================
-- invsys — documents from other systems and the CABYS check (2026-12-06,
-- invsys #29). Run in the INVSYS database (as invsys_app) AFTER 18. Safe to
-- run twice. Run it as a script (DBeaver: Alt+X, or psql -v ON_ERROR_STOP=1 -f).
--
--   tbl_inv_issued_document.source_system  where the document came from:
--       INVSYS (the screens and the point of sale) or another system that
--       sends it (API, SERVICE_HUB, ALEPHTELOS ...)
--   tbl_inv_issued_document.external_id    the ID of the sale in that system:
--       the same sale is never invoiced twice (unique per company + system)
--   tbl_inv_cabys_code                     CABYS codes already checked with
--       Hacienda's catalog (one copy for every company), so a document does
--       not ask Hacienda again for a code it already knows
--
-- The documents keep their own copy of the customer and of every line, so a
-- document does not need a customer or a product saved in invsys.
--
-- invsys checks at startup that these columns and the table exist: run this
-- script BEFORE starting the new invsys version.
--
-- UNDO (only if needed):
--   DROP TABLE IF EXISTS public.tbl_inv_cabys_code;
--   DROP INDEX IF EXISTS public.ux_inv_issued_external;
--   ALTER TABLE public.tbl_inv_issued_document DROP CONSTRAINT IF EXISTS ck_inv_issued_external_id;
--   ALTER TABLE public.tbl_inv_issued_document DROP CONSTRAINT IF EXISTS ck_inv_issued_source_system;
--   ALTER TABLE public.tbl_inv_issued_document DROP COLUMN IF EXISTS external_id;
--   ALTER TABLE public.tbl_inv_issued_document DROP COLUMN IF EXISTS source_system;
-- =====================================================================

ALTER TABLE public.tbl_inv_issued_document
    ADD COLUMN IF NOT EXISTS source_system VARCHAR(30) NOT NULL DEFAULT 'INVSYS',
    ADD COLUMN IF NOT EXISTS external_id   VARCHAR(100);

DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'ck_inv_issued_source_system') THEN
        ALTER TABLE public.tbl_inv_issued_document
            ADD CONSTRAINT ck_inv_issued_source_system CHECK (source_system ~ '^[A-Z][A-Z0-9_]{1,29}$');
    END IF;
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'ck_inv_issued_external_id') THEN
        ALTER TABLE public.tbl_inv_issued_document
            ADD CONSTRAINT ck_inv_issued_external_id CHECK (
                external_id IS NULL
                OR (length(btrim(external_id)) BETWEEN 1 AND 100 AND source_system <> 'INVSYS'));
    END IF;
END $$;

-- The same sale of another system is invoiced only once.
CREATE UNIQUE INDEX IF NOT EXISTS ux_inv_issued_external
    ON public.tbl_inv_issued_document (company_id, source_system, external_id)
    WHERE external_id IS NOT NULL;

CREATE TABLE IF NOT EXISTS public.tbl_inv_cabys_code (
    cabys_code   VARCHAR(13)   PRIMARY KEY,
    found        BOOLEAN       NOT NULL,             -- FALSE: Hacienda's catalog does not have it
    description  VARCHAR(500),
    tax_rate     NUMERIC(6,2),                       -- VAT % that the catalog gives the code
    checked_at   TIMESTAMPTZ   NOT NULL DEFAULT now(),
    CONSTRAINT ck_inv_cabys_code CHECK (cabys_code ~ '^[0-9]{13}$'),
    CONSTRAINT ck_inv_cabys_rate CHECK (tax_rate IS NULL OR (tax_rate >= 0 AND tax_rate <= 100))
);

ALTER TABLE public.tbl_inv_cabys_code OWNER TO invsys_app;

-- Check:
--   SELECT source_system, count(*) FROM public.tbl_inv_issued_document GROUP BY source_system;
--   SELECT cabys_code, found, tax_rate, checked_at FROM public.tbl_inv_cabys_code ORDER BY checked_at DESC LIMIT 20;
