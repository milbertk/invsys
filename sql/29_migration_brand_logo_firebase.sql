-- =====================================================================
-- invsys — brand logos uploaded to Firebase Storage (invsys #45,
-- 2026-12-09).
-- Run in the INVSYS database AS invsys_app, AFTER 01 to 28. Safe to run
-- twice. Run it as a script (DBeaver: Alt+X, or psql -v ON_ERROR_STOP=1 -f).
--
-- The Brands screen now uploads the logo to the same Firebase Storage as
-- AlephTelos (companies/{companyId}/invoicing-brands/{brandId}/...) and
-- sends its download URL. invsys checks the URL (your bucket, the folder
-- of the company and of the brand), downloads the image once and keeps a
-- COPY in tbl_inv_brand_logo.logo_data: a document printed or sent again
-- later never depends on Firebase. Logos uploaded before keep working
-- (they have no URL).
--
--   tbl_inv_brand_logo.storage_path   companies/{companyId}/invoicing-brands/{brandId}/{file}
--   tbl_inv_brand_logo.logo_url       the Firebase download URL (NULL = uploaded to invsys directly)
--
-- IMPORTANT: connect as invsys_app. A script run as postgres leaves
-- tables / columns invsys can not use ("An internal error occurred while
-- reading the brands"). Fix for sql/28 run as postgres (connected as
-- postgres):
--   ALTER TABLE public.tbl_inv_brand      OWNER TO invsys_app;
--   ALTER TABLE public.tbl_inv_brand_logo OWNER TO invsys_app;
--
-- invsys checks at startup that these columns exist: run this script
-- BEFORE starting the new invsys version.
--
-- UNDO (only if needed; the copies of the logos stay, only the URLs go):
--   ALTER TABLE public.tbl_inv_brand_logo DROP COLUMN IF EXISTS logo_url;
--   ALTER TABLE public.tbl_inv_brand_logo DROP COLUMN IF EXISTS storage_path;
-- =====================================================================

ALTER TABLE public.tbl_inv_brand_logo
    ADD COLUMN IF NOT EXISTS storage_path VARCHAR(500);

ALTER TABLE public.tbl_inv_brand_logo
    ADD COLUMN IF NOT EXISTS logo_url TEXT;

COMMENT ON COLUMN public.tbl_inv_brand_logo.storage_path IS
    'invsys #45: Firebase Storage path (companies/{companyId}/invoicing-brands/{brandId}/...); NULL = uploaded to invsys directly';
COMMENT ON COLUMN public.tbl_inv_brand_logo.logo_url IS
    'invsys #45: Firebase download URL of the logo; logo_data keeps a copy for the documents';

-- Check (optional): every row must say t t t.
-- SELECT tablename, tableowner,
--        has_table_privilege('public.' || tablename, 'SELECT') AS can_select,
--        has_table_privilege('public.' || tablename, 'INSERT') AS can_insert,
--        has_table_privilege('public.' || tablename, 'UPDATE') AS can_update
-- FROM pg_tables WHERE schemaname = 'public' AND tablename LIKE 'tbl_inv_brand%';
