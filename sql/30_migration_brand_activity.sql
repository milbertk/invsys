-- =====================================================================
-- invsys — the economic activity of each brand (invsys #46, 2026-12-10).
-- Run in the INVSYS database AS invsys_app, AFTER 01 to 29. Safe to run
-- twice. Run it as a script (DBeaver: Alt+X, or psql -v ON_ERROR_STOP=1 -f).
--
-- With Multi-brand on, a document issued with a brand uses the logo AND the
-- economic activity of that brand (v4.4 CodigoActividadEmisor). NULL = the
-- default activity of the company (Company configuration), as before.
-- The activity must be one of the active activities of the company; both
-- activities must be registered for the identification in Hacienda (ATV).
-- Notes and cancellations keep the brand and the activity of their document
-- (saved in the column parties of each document).
--
-- invsys checks at startup that this column exists: run this script BEFORE
-- starting the new invsys version.
--
-- UNDO (only if needed; the documents keep the activity they were issued with):
--   ALTER TABLE public.tbl_inv_brand DROP CONSTRAINT IF EXISTS ck_inv_brand_activity;
--   ALTER TABLE public.tbl_inv_brand DROP COLUMN IF EXISTS activity_code;
-- =====================================================================

ALTER TABLE public.tbl_inv_brand
    ADD COLUMN IF NOT EXISTS activity_code VARCHAR(10);

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint
        WHERE conname = 'ck_inv_brand_activity'
          AND conrelid = 'public.tbl_inv_brand'::regclass
    ) THEN
        ALTER TABLE public.tbl_inv_brand
            ADD CONSTRAINT ck_inv_brand_activity
            CHECK (activity_code IS NULL OR activity_code ~ '^[0-9][0-9.]{3,9}$');
    END IF;
END $$;

COMMENT ON COLUMN public.tbl_inv_brand.activity_code IS
    'invsys #46: economic activity of the brand (one of tbl_inv_economic_activity); NULL = the default activity of the company';

-- Check (optional): the brands and their activity.
-- SELECT b.name, b.activity_code, a.description, a.active
-- FROM public.tbl_inv_brand b
-- LEFT JOIN public.tbl_inv_economic_activity a
--        ON a.company_id = b.company_id AND a.activity_code = b.activity_code
-- ORDER BY b.company_id, b.name;
