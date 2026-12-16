-- =====================================================================
-- invsys — initial tables: company copy + invoicing setup (2026-11-16, invsys #1).
-- Run in the INVSYS database (as invsys_app) BEFORE starting invsys.
-- Safe to run twice (IF NOT EXISTS everywhere). Run it as a script
-- (DBeaver: Alt+X, or psql -v ON_ERROR_STOP=1 -f).
--
--   1) tbl_inv_company            copy of the usersAK company + country
--   2) tbl_inv_hacienda_config    Costa Rica: Hacienda data (secrets ENCRYPTED)
--   3) tbl_inv_us_config          United States: simple tax + prefix
--   4) tbl_inv_document_sequence  consecutive numbers (prepared for step 2)
--
-- Secrets (P12 file, PIN, ATV password) are stored ONLY encrypted by invsys
-- with INVSYS_ENCRYPTION_KEY ("v1:..." text). Never insert them by hand.
-- =====================================================================

-- ---------------------------------------------------------------------
-- 1) Company copy. company_id = public.companies.company_id of usersAK.
--    Copied the first time the company turns on invoicing; the name and
--    identification are refreshed on every setup save.
CREATE TABLE IF NOT EXISTS public.tbl_inv_company (
    company_id             VARCHAR(100) PRIMARY KEY,
    company_name           VARCHAR(200) NOT NULL,
    legal_name             VARCHAR(200),
    identification_type    VARCHAR(40),
    identification_number  VARCHAR(40),
    email                  VARCHAR(200),
    phone                  VARCHAR(40),
    country_code           VARCHAR(10),            -- country of the company in usersAK
    invoicing_country      VARCHAR(2),             -- CR | US (NULL = not chosen yet)
    hacienda_enabled       BOOLEAN      NOT NULL DEFAULT FALSE,
    active                 BOOLEAN      NOT NULL DEFAULT TRUE,
    copied_at              TIMESTAMPTZ  NOT NULL DEFAULT now(),
    created_at             TIMESTAMPTZ  NOT NULL DEFAULT now(),
    updated_at             TIMESTAMPTZ  NOT NULL DEFAULT now(),
    CONSTRAINT ck_inv_company_name    CHECK (btrim(company_name) <> ''),
    CONSTRAINT ck_inv_company_country CHECK (invoicing_country IS NULL OR invoicing_country IN ('CR', 'US')),
    CONSTRAINT ck_inv_company_hacienda CHECK (NOT hacienda_enabled OR invoicing_country = 'CR')
);

-- ---------------------------------------------------------------------
-- 2) Costa Rica — Hacienda configuration (one row per company).
CREATE TABLE IF NOT EXISTS public.tbl_inv_hacienda_config (
    company_id              VARCHAR(100) PRIMARY KEY
                            REFERENCES public.tbl_inv_company (company_id) ON DELETE CASCADE,
    environment             VARCHAR(20)  NOT NULL DEFAULT 'SANDBOX',   -- SANDBOX | PRODUCTION
    identification_type     VARCHAR(2)   NOT NULL,                     -- 01 física, 02 jurídica, 03 DIMEX, 04 NITE
    identification_number   VARCHAR(12)  NOT NULL,
    legal_name              VARCHAR(100) NOT NULL,                     -- Emisor/Nombre
    commercial_name         VARCHAR(80),                               -- Emisor/NombreComercial
    economic_activity_code  VARCHAR(10)  NOT NULL,
    branch_code             VARCHAR(3)   NOT NULL DEFAULT '001',       -- sucursal
    terminal_code           VARCHAR(5)   NOT NULL DEFAULT '00001',     -- terminal / punto de venta
    province_code           VARCHAR(1)   NOT NULL,                     -- Ubicacion/Provincia
    canton_code             VARCHAR(2)   NOT NULL,                     -- Ubicacion/Canton
    district_code           VARCHAR(2)   NOT NULL,                     -- Ubicacion/Distrito
    other_address           VARCHAR(250) NOT NULL,                     -- Ubicacion/OtrasSenas
    email                   VARCHAR(160) NOT NULL,                     -- Emisor/CorreoElectronico
    phone                   VARCHAR(20),
    atv_username            VARCHAR(120),                              -- API user (ATV)
    atv_password_enc        TEXT,                                      -- ENCRYPTED
    p12_file_enc            TEXT,                                      -- ENCRYPTED (whole .p12 file)
    p12_pin_enc             TEXT,                                      -- ENCRYPTED
    p12_file_name           VARCHAR(200),
    p12_subject             VARCHAR(300),                              -- certificate owner (read from the file)
    p12_valid_until         TIMESTAMPTZ,                               -- certificate expiry
    p12_uploaded_at         TIMESTAMPTZ,
    created_at              TIMESTAMPTZ  NOT NULL DEFAULT now(),
    updated_at              TIMESTAMPTZ  NOT NULL DEFAULT now(),
    CONSTRAINT ck_inv_hacienda_env      CHECK (environment IN ('SANDBOX', 'PRODUCTION')),
    CONSTRAINT ck_inv_hacienda_id_type  CHECK (identification_type IN ('01', '02', '03', '04')),
    CONSTRAINT ck_inv_hacienda_id       CHECK (identification_number ~ '^[0-9]{9,12}$'),
    CONSTRAINT ck_inv_hacienda_branch   CHECK (branch_code ~ '^[0-9]{3}$'),
    CONSTRAINT ck_inv_hacienda_terminal CHECK (terminal_code ~ '^[0-9]{5}$'),
    CONSTRAINT ck_inv_hacienda_province CHECK (province_code ~ '^[1-7]$'),
    CONSTRAINT ck_inv_hacienda_canton   CHECK (canton_code ~ '^[0-9]{2}$'),
    CONSTRAINT ck_inv_hacienda_district CHECK (district_code ~ '^[0-9]{2}$')
);

-- ---------------------------------------------------------------------
-- 3) United States — simple invoices, no tax authority.
CREATE TABLE IF NOT EXISTS public.tbl_inv_us_config (
    company_id      VARCHAR(100) PRIMARY KEY
                    REFERENCES public.tbl_inv_company (company_id) ON DELETE CASCADE,
    tax_name        VARCHAR(40)  NOT NULL DEFAULT 'Sales tax',
    tax_rate        NUMERIC(6,3) NOT NULL DEFAULT 0,       -- percent, e.g. 7.250
    invoice_prefix  VARCHAR(10)  NOT NULL DEFAULT 'INV-',
    created_at      TIMESTAMPTZ  NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ  NOT NULL DEFAULT now(),
    CONSTRAINT ck_inv_us_tax_rate CHECK (tax_rate >= 0 AND tax_rate <= 100),
    CONSTRAINT ck_inv_us_tax_name CHECK (btrim(tax_name) <> '')
);

-- ---------------------------------------------------------------------
-- 4) Consecutive numbers per company, document type, branch and terminal
--    (Hacienda: 20-digit consecutive). Prepared now, used in step 2.
CREATE TABLE IF NOT EXISTS public.tbl_inv_document_sequence (
    company_id     VARCHAR(100) NOT NULL
                   REFERENCES public.tbl_inv_company (company_id) ON DELETE CASCADE,
    document_type  VARCHAR(10)  NOT NULL,                  -- CR: 01 factura, 03 NC, 04 tiquete...; US: INV
    branch_code    VARCHAR(3)   NOT NULL DEFAULT '001',
    terminal_code  VARCHAR(5)   NOT NULL DEFAULT '00001',
    next_number    BIGINT       NOT NULL DEFAULT 1,
    updated_at     TIMESTAMPTZ  NOT NULL DEFAULT now(),
    PRIMARY KEY (company_id, document_type, branch_code, terminal_code),
    CONSTRAINT ck_inv_sequence_next CHECK (next_number >= 1)
);
