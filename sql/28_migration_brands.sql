-- =====================================================================
-- invsys — brands of one company (trade names with their own logo)
-- (invsys #44, 2026-12-09).
-- Run in the INVSYS database (as invsys_app) AFTER 01 to 27. Safe to run
-- twice. Run it as a script (DBeaver: Alt+X, or psql -v ON_ERROR_STOP=1 -f).
--
-- One legal identification number invoices from ONE company of Aleph
-- Invoicing (same Hacienda configuration, key, consecutive numbers, plan
-- and reports). Its other brands are trade names of that company:
--
--   tbl_inv_company.multi_brand   TRUE = the company uses brands (the
--       document form shows "Brand"); FALSE (default) = as before.
--   tbl_inv_brand                 the brands: trade name (Emisor /
--       NombreComercial in the XML, the PDF, the ticket and the e-mail),
--       optional e-mail (answers of the customers) and phone, current logo,
--       active. Brands are never deleted (old documents keep them): they
--       are turned off.
--   tbl_inv_brand_logo            the logos of the brands (PNG or JPEG up to
--       300 KB). A new logo is a new row: a document keeps the logo it was
--       issued with.
--   tbl_inv_branch.brand_id       default brand of the branch (the point of
--       sale and the cash registers of the branch use it).
--   tbl_inv_issued_document.brand_id  the brand of the document (NULL = the
--       company itself, as before). The name, e-mail, phone and logo used
--       are kept in the document (column parties).
--
-- invsys checks at startup that the tables and columns exist: run this
-- script BEFORE starting the new invsys version.
--
-- UNDO (only if needed; the brands are lost, the documents stay):
--   DROP INDEX IF EXISTS public.ix_inv_issued_brand;
--   ALTER TABLE public.tbl_inv_issued_document DROP COLUMN IF EXISTS brand_id;
--   ALTER TABLE public.tbl_inv_branch DROP COLUMN IF EXISTS brand_id;
--   DROP TABLE IF EXISTS public.tbl_inv_brand_logo;
--   DROP TABLE IF EXISTS public.tbl_inv_brand;
--   ALTER TABLE public.tbl_inv_company DROP COLUMN IF EXISTS multi_brand;
-- =====================================================================

ALTER TABLE public.tbl_inv_company
    ADD COLUMN IF NOT EXISTS multi_brand BOOLEAN NOT NULL DEFAULT FALSE;

CREATE TABLE IF NOT EXISTS public.tbl_inv_brand (
    brand_id     BIGSERIAL     PRIMARY KEY,
    company_id   VARCHAR(100)  NOT NULL
                 REFERENCES public.tbl_inv_company (company_id) ON DELETE CASCADE,
    name         VARCHAR(80)   NOT NULL,           -- trade name (Hacienda: NombreComercial, max 80)
    email        VARCHAR(160),                     -- answers of the customers (Reply-To); NULL = the company's
    phone        VARCHAR(20),                      -- printed on the PDF; NULL = the company's
    logo_id      BIGINT,                           -- current logo (tbl_inv_brand_logo); NULL = the company's
    active       BOOLEAN       NOT NULL DEFAULT TRUE,
    created_at   TIMESTAMPTZ   NOT NULL DEFAULT now(),
    updated_at   TIMESTAMPTZ   NOT NULL DEFAULT now(),
    CONSTRAINT ck_inv_brand_name  CHECK (btrim(name) <> ''),
    CONSTRAINT ck_inv_brand_phone CHECK (phone IS NULL OR phone ~ '^[0-9]{8,20}$')
);

-- One brand name per company (capitals and spaces at the ends ignored).
CREATE UNIQUE INDEX IF NOT EXISTS ux_inv_brand_name
    ON public.tbl_inv_brand (company_id, lower(btrim(name)));

CREATE TABLE IF NOT EXISTS public.tbl_inv_brand_logo (
    logo_id       BIGSERIAL     PRIMARY KEY,
    company_id    VARCHAR(100)  NOT NULL
                  REFERENCES public.tbl_inv_company (company_id) ON DELETE CASCADE,
    brand_id      BIGINT        NOT NULL
                  REFERENCES public.tbl_inv_brand (brand_id) ON DELETE CASCADE,
    content_type  VARCHAR(20)   NOT NULL,              -- image/png | image/jpeg
    file_name     VARCHAR(200),
    logo_data     BYTEA         NOT NULL,
    size_bytes    INTEGER       NOT NULL,
    created_at    TIMESTAMPTZ   NOT NULL DEFAULT now(),
    CONSTRAINT ck_inv_brand_logo_type CHECK (content_type IN ('image/png', 'image/jpeg')),
    CONSTRAINT ck_inv_brand_logo_size CHECK (size_bytes > 0 AND size_bytes <= 307200 AND octet_length(logo_data) = size_bytes)
);

CREATE INDEX IF NOT EXISTS ix_inv_brand_logo_brand
    ON public.tbl_inv_brand_logo (company_id, brand_id);

ALTER TABLE public.tbl_inv_branch
    ADD COLUMN IF NOT EXISTS brand_id BIGINT
        REFERENCES public.tbl_inv_brand (brand_id) ON DELETE SET NULL;

ALTER TABLE public.tbl_inv_issued_document
    ADD COLUMN IF NOT EXISTS brand_id BIGINT;

CREATE INDEX IF NOT EXISTS ix_inv_issued_brand
    ON public.tbl_inv_issued_document (company_id, brand_id);

-- Check (optional): one legal identification number should invoice from one
-- company only. This lists the numbers used by more than one company of
-- Aleph Invoicing (invsys refuses a new one from #44 on).
-- SELECT identification_number, count(*) FROM public.tbl_inv_hacienda_config
--  GROUP BY identification_number HAVING count(*) > 1;
