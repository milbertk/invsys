-- =====================================================================
-- invsys — products and services catalog (2026-11-26, invsys #10).
-- Run in the INVSYS database (as invsys_app) AFTER 01 to 05.
-- Safe to run twice. Run it as a script (DBeaver: Alt+X, or psql -v ON_ERROR_STOP=1 -f).
--
--   tbl_inv_product   the local products and services of each company.
--
-- What depends on the company's billing mode (checked by the backend):
--   * Electronic invoice (Hacienda): CABYS code (13 digits) required, unit of
--     measure from Hacienda's v4.4 list (UnidadMedidaType), VAT from the v4.4
--     codes (CodigoTarifaIVA 01..11; the % comes from the code), tariff code
--     (partida arancelaria, 12 digits) optional for export invoices of goods,
--     commercial unit required only when the unit is "Otros".
--   * Without electronic invoice: the tax is a % typed by the user, the unit is
--     free text, CABYS / tariff code optional.
-- Invoices will keep their own copy of each line, so deleting a product never
-- changes an invoice that was already issued.
--
-- invsys checks at startup that this table exists: run this script BEFORE
-- starting the new invsys version.
--
-- The last lines give the table to invsys_app (needed if you run the script as
-- postgres; harmless when you run it as invsys_app).
--
-- UNDO (only if needed, deletes every product):
--   DROP TABLE IF EXISTS public.tbl_inv_product;
-- =====================================================================

CREATE TABLE IF NOT EXISTS public.tbl_inv_product (
    product_id          BIGSERIAL     PRIMARY KEY,
    company_id          VARCHAR(100)  NOT NULL
                        REFERENCES public.tbl_inv_company (company_id) ON DELETE CASCADE,
    code                VARCHAR(20)   NOT NULL,                  -- seller's code (CodigoComercial tipo 01), unique per company
    description         VARCHAR(200)  NOT NULL,                  -- Detalle: 3 to 200 characters
    product_type        VARCHAR(10)   NOT NULL DEFAULT 'GOOD',   -- GOOD | SERVICE
    category            VARCHAR(60),                             -- local grouping (free text)
    unit_of_measure     VARCHAR(20)   NOT NULL DEFAULT 'Unid',   -- Hacienda: UnidadMedidaType code; simple: free text
    commercial_unit     VARCHAR(20),                             -- UnidadMedidaComercial (required with unit "Otros")
    cabys_code          CHAR(13),                                -- required in Hacienda mode
    tariff_code         CHAR(12),                                -- partida arancelaria (export of goods)
    currency            CHAR(3)       NOT NULL DEFAULT 'CRC',    -- CRC | USD
    sale_price          NUMERIC(18,5) NOT NULL DEFAULT 0,        -- price as typed
    price_includes_tax  BOOLEAN       NOT NULL DEFAULT FALSE,
    unit_price          NUMERIC(18,5) NOT NULL DEFAULT 0,        -- price WITHOUT tax (PrecioUnitario)
    tax_code            VARCHAR(2),                              -- Hacienda: 01 = IVA (only IVA for now)
    iva_rate_code       VARCHAR(2),                              -- Hacienda: CodigoTarifaIVA 01..11
    tax_rate            NUMERIC(7,4)  NOT NULL DEFAULT 0,        -- tax % (Hacienda: from the code; simple: typed)
    status              VARCHAR(10)   NOT NULL DEFAULT 'ACTIVE', -- ACTIVE | INACTIVE (hidden in new invoices)
    created_by          VARCHAR(150),
    updated_by          VARCHAR(150),
    created_at          TIMESTAMPTZ   NOT NULL DEFAULT now(),
    updated_at          TIMESTAMPTZ   NOT NULL DEFAULT now(),
    CONSTRAINT ck_inv_product_code        CHECK (btrim(code) <> ''),
    CONSTRAINT ck_inv_product_description CHECK (char_length(btrim(description)) BETWEEN 3 AND 200),
    CONSTRAINT ck_inv_product_type        CHECK (product_type IN ('GOOD', 'SERVICE')),
    CONSTRAINT ck_inv_product_unit        CHECK (btrim(unit_of_measure) <> ''),
    CONSTRAINT ck_inv_product_cabys       CHECK (cabys_code IS NULL OR cabys_code ~ '^[0-9]{13}$'),
    CONSTRAINT ck_inv_product_tariff      CHECK (tariff_code IS NULL OR tariff_code ~ '^[0-9]{12}$'),
    CONSTRAINT ck_inv_product_currency    CHECK (currency IN ('CRC', 'USD')),
    CONSTRAINT ck_inv_product_prices      CHECK (sale_price >= 0 AND unit_price >= 0),
    CONSTRAINT ck_inv_product_tax_code    CHECK (tax_code IS NULL OR tax_code = '01'),
    CONSTRAINT ck_inv_product_iva_code    CHECK (iva_rate_code IS NULL OR iva_rate_code IN
                                              ('01','02','03','04','05','06','07','08','09','10','11')),
    CONSTRAINT ck_inv_product_tax_rate    CHECK (tax_rate >= 0 AND tax_rate <= 100),
    CONSTRAINT ck_inv_product_status      CHECK (status IN ('ACTIVE', 'INACTIVE'))
);

-- One code per company (not case sensitive: "A-1" and "a-1" are the same code).
CREATE UNIQUE INDEX IF NOT EXISTS ux_inv_product_code
    ON public.tbl_inv_product (company_id, lower(code));
CREATE INDEX IF NOT EXISTS ix_inv_product_company
    ON public.tbl_inv_product (company_id, status, description);

-- The table (and its id sequence) belongs to the invsys user.
ALTER TABLE public.tbl_inv_product OWNER TO invsys_app;

-- Check:
--   SELECT tablename, tableowner FROM pg_tables WHERE tablename = 'tbl_inv_product';
