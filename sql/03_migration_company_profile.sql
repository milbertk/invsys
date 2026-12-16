-- =====================================================================
-- invsys — company configuration: legal representative + logo (2026-11-19, invsys #5).
-- Run in the INVSYS database (as invsys_app) AFTER 01 and 02.
-- Safe to run twice. Run it as a script (DBeaver: Alt+X, or psql -v ON_ERROR_STOP=1 -f).
--
--   1) tbl_inv_company.legal_representative   (new column, optional)
--   2) tbl_inv_company_logo                   (one logo per company, PNG or JPEG, max 300 KB)
--
-- The billing mode does NOT need a new column: a Costa Rica company with
-- hacienda_enabled = TRUE uses electronic invoices (HACIENDA); with FALSE it
-- uses invoices without Hacienda (NO_ELECTRONIC).
--
-- invsys checks at startup that tbl_inv_company_logo exists: run this script
-- BEFORE starting the new invsys version.
--
-- UNDO (only if needed):
--   DROP TABLE IF EXISTS public.tbl_inv_company_logo;
--   ALTER TABLE public.tbl_inv_company DROP COLUMN IF EXISTS legal_representative;
-- =====================================================================

-- 1) Legal representative of the company (shown on the invoice / setup screen).
ALTER TABLE public.tbl_inv_company
    ADD COLUMN IF NOT EXISTS legal_representative VARCHAR(150);

-- 2) Company logo (printed invoices, PDF, emails). The image is kept in the
--    database so backups keep it too.
CREATE TABLE IF NOT EXISTS public.tbl_inv_company_logo (
    company_id    VARCHAR(100) PRIMARY KEY
                  REFERENCES public.tbl_inv_company (company_id) ON DELETE CASCADE,
    content_type  VARCHAR(20)  NOT NULL,              -- image/png | image/jpeg
    file_name     VARCHAR(200),
    logo_data     BYTEA        NOT NULL,
    size_bytes    INTEGER      NOT NULL,
    created_at    TIMESTAMPTZ  NOT NULL DEFAULT now(),
    updated_at    TIMESTAMPTZ  NOT NULL DEFAULT now(),
    CONSTRAINT ck_inv_logo_type CHECK (content_type IN ('image/png', 'image/jpeg')),
    CONSTRAINT ck_inv_logo_size CHECK (size_bytes > 0 AND size_bytes <= 307200 AND octet_length(logo_data) = size_bytes)
);
