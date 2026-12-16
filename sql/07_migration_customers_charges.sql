-- =====================================================================
-- invsys — customers (receivers) and other charges (2026-11-27, invsys #11).
-- Run in the INVSYS database (as invsys_app) AFTER 01 to 06.
-- Safe to run twice. Run it as a script (DBeaver: Alt+X, or psql -v ON_ERROR_STOP=1 -f).
--
--   tbl_inv_customer      the customers (receptores) of each company; a row
--                         can also be a supplier (purchase invoices).
--   tbl_inv_other_charge  the catalog of other charges (OtrosCargos): 10%
--                         service, stamps, delivery...
--
-- What depends on the company's billing mode (checked by the backend):
--   * Electronic invoice (Hacienda v4.4):
--       customer: name 3..100 and an ID are required. ID types 01 Física (9
--       digits), 02 Jurídica (10), 03 DIMEX (11-12), 04 NITE (10),
--       05 Extranjero No Domiciliado and 06 No Contribuyente (up to 20
--       letters / digits). Address: province + canton + district (Hacienda
--       codes) + other signs 5..250; type 05 uses the foreign address
--       (OtrasSenasExtranjero 5..300). Email: Hacienda's pattern, up to 160
--       (optional, the screen warns when it is empty).
--       charge: type TipoDocumentoOC 01..10 / 99; 99 needs the type name
--       (TipoDocumentoOTROS 5..100); 04 needs the third party (ID + name);
--       06 (service) is always 10%.
--   * Without electronic invoice: customer = only the name is required (the
--     ID is optional, checked if typed); charge = name + % or amount (the
--     Hacienda type is not asked, saved as 99).
-- Invoices will keep their own copy of the receiver and of each charge, so
-- editing or deleting here never changes an invoice that was already issued.
--
-- invsys checks at startup that these tables exist: run this script BEFORE
-- starting the new invsys version.
--
-- The last lines give the tables to invsys_app (needed if you run the script
-- as postgres; harmless when you run it as invsys_app).
--
-- UNDO (only if needed, deletes every customer and charge):
--   DROP TABLE IF EXISTS public.tbl_inv_other_charge;
--   DROP TABLE IF EXISTS public.tbl_inv_customer;
-- =====================================================================

CREATE TABLE IF NOT EXISTS public.tbl_inv_customer (
    customer_id            BIGSERIAL     PRIMARY KEY,
    company_id             VARCHAR(100)  NOT NULL
                           REFERENCES public.tbl_inv_company (company_id) ON DELETE CASCADE,
    identification_type    VARCHAR(2),                              -- 01..06 (NULL = no ID, only without e-invoice)
    identification_number  VARCHAR(20),                             -- digits (01-04) / letters and digits (05-06)
    name                   VARCHAR(100)  NOT NULL,                  -- Nombre (Hacienda: 3..100)
    commercial_name        VARCHAR(80),                             -- NombreComercial
    email                  VARCHAR(160),                            -- CorreoElectronico (goes in the XML)
    copy_email             VARCHAR(160),                            -- copy of the invoice (not in the XML)
    phone_country_code     VARCHAR(3),                              -- Telefono/CodigoPais (506)
    phone                  VARCHAR(20),                             -- Telefono/NumTelefono
    province_code          CHAR(1),                                 -- Ubicacion/Provincia
    canton_code            CHAR(2),                                 -- Ubicacion/Canton
    district_code          CHAR(2),                                 -- Ubicacion/Distrito
    neighborhood           VARCHAR(50),                             -- Ubicacion/Barrio (text)
    other_address          VARCHAR(250),                            -- Ubicacion/OtrasSenas
    foreign_address        VARCHAR(300),                            -- OtrasSenasExtranjero (type 05)
    economic_activity_code VARCHAR(10),                             -- CodigoActividadReceptor
    default_sale_condition VARCHAR(2)    NOT NULL DEFAULT '01',     -- CondicionVenta suggested in documents
    default_credit_days    INTEGER,                                 -- with sale condition 02 (crédito)
    is_supplier            BOOLEAN       NOT NULL DEFAULT FALSE,    -- also offered in purchase invoices
    status                 VARCHAR(10)   NOT NULL DEFAULT 'ACTIVE', -- ACTIVE | INACTIVE (hidden in new documents)
    created_by             VARCHAR(150),
    updated_by             VARCHAR(150),
    created_at             TIMESTAMPTZ   NOT NULL DEFAULT now(),
    updated_at             TIMESTAMPTZ   NOT NULL DEFAULT now(),
    CONSTRAINT ck_inv_customer_id_type   CHECK (identification_type IS NULL OR identification_type IN
                                             ('01','02','03','04','05','06')),
    CONSTRAINT ck_inv_customer_id_pair   CHECK ((identification_type IS NULL) = (identification_number IS NULL)),
    CONSTRAINT ck_inv_customer_id_number CHECK (identification_number IS NULL OR identification_number ~ '^[A-Za-z0-9-]{1,20}$'),
    CONSTRAINT ck_inv_customer_name      CHECK (btrim(name) <> ''),
    CONSTRAINT ck_inv_customer_phone_cc  CHECK (phone_country_code IS NULL OR phone_country_code ~ '^[0-9]{1,3}$'),
    CONSTRAINT ck_inv_customer_phone     CHECK (phone IS NULL OR phone ~ '^[0-9]{1,20}$'),
    CONSTRAINT ck_inv_customer_province  CHECK (province_code IS NULL OR province_code ~ '^[1-7]$'),
    CONSTRAINT ck_inv_customer_canton    CHECK (canton_code IS NULL OR canton_code ~ '^[0-9]{2}$'),
    CONSTRAINT ck_inv_customer_district  CHECK (district_code IS NULL OR district_code ~ '^[0-9]{2}$'),
    CONSTRAINT ck_inv_customer_activity  CHECK (economic_activity_code IS NULL OR economic_activity_code ~ '^[0-9][0-9.]{3,9}$'),
    CONSTRAINT ck_inv_customer_sale_cond CHECK (default_sale_condition ~ '^(0[1-9]|1[0-5]|99)$'),
    CONSTRAINT ck_inv_customer_credit    CHECK (default_credit_days IS NULL OR default_credit_days BETWEEN 1 AND 999),
    CONSTRAINT ck_inv_customer_status    CHECK (status IN ('ACTIVE', 'INACTIVE'))
);

-- One customer per ID in each company (letters not case sensitive).
CREATE UNIQUE INDEX IF NOT EXISTS ux_inv_customer_identification
    ON public.tbl_inv_customer (company_id, identification_type, upper(identification_number))
    WHERE identification_number IS NOT NULL;
CREATE INDEX IF NOT EXISTS ix_inv_customer_company
    ON public.tbl_inv_customer (company_id, status, name);

CREATE TABLE IF NOT EXISTS public.tbl_inv_other_charge (
    charge_id                   BIGSERIAL     PRIMARY KEY,
    company_id                  VARCHAR(100)  NOT NULL
                                REFERENCES public.tbl_inv_company (company_id) ON DELETE CASCADE,
    charge_type                 VARCHAR(2)    NOT NULL DEFAULT '99', -- TipoDocumentoOC 01..10 / 99
    other_type_name             VARCHAR(100),                        -- TipoDocumentoOTROS (with 99)
    name                        VARCHAR(160)  NOT NULL,              -- Detalle; unique per company
    calculation                 VARCHAR(10)   NOT NULL DEFAULT 'PERCENTAGE', -- PERCENTAGE | AMOUNT
    percentage                  NUMERIC(9,5)  NOT NULL DEFAULT 0,    -- PorcentajeOC (of the sale total)
    amount                      NUMERIC(18,5) NOT NULL DEFAULT 0,    -- fixed MontoCargo
    currency                    CHAR(3)       NOT NULL DEFAULT 'CRC',-- currency of the fixed amount
    third_party_id_type         VARCHAR(2),                          -- IdentificacionTercero/Tipo (type 04)
    third_party_id_number       VARCHAR(20),                         -- IdentificacionTercero/Numero
    third_party_name            VARCHAR(100),                        -- NombreTercero
    apply_by_default            BOOLEAN       NOT NULL DEFAULT FALSE,-- added to every new document
    status                      VARCHAR(10)   NOT NULL DEFAULT 'ACTIVE',
    created_by                  VARCHAR(150),
    updated_by                  VARCHAR(150),
    created_at                  TIMESTAMPTZ   NOT NULL DEFAULT now(),
    updated_at                  TIMESTAMPTZ   NOT NULL DEFAULT now(),
    CONSTRAINT ck_inv_charge_type        CHECK (charge_type IN ('01','02','03','04','05','06','07','08','09','10','99')),
    CONSTRAINT ck_inv_charge_name        CHECK (btrim(name) <> ''),
    CONSTRAINT ck_inv_charge_calculation CHECK (calculation IN ('PERCENTAGE', 'AMOUNT')),
    CONSTRAINT ck_inv_charge_percentage  CHECK (percentage >= 0 AND percentage <= 100),
    CONSTRAINT ck_inv_charge_amount      CHECK (amount >= 0),
    CONSTRAINT ck_inv_charge_currency    CHECK (currency IN ('CRC', 'USD')),
    CONSTRAINT ck_inv_charge_third_type  CHECK (third_party_id_type IS NULL OR third_party_id_type IN
                                             ('01','02','03','04','05','06')),
    CONSTRAINT ck_inv_charge_status      CHECK (status IN ('ACTIVE', 'INACTIVE'))
);

-- One name per company (not case sensitive).
CREATE UNIQUE INDEX IF NOT EXISTS ux_inv_other_charge_name
    ON public.tbl_inv_other_charge (company_id, lower(name));

-- The tables (and their id sequences) belong to the invsys user.
ALTER TABLE public.tbl_inv_customer OWNER TO invsys_app;
ALTER TABLE public.tbl_inv_other_charge OWNER TO invsys_app;

-- Check:
--   SELECT tablename, tableowner FROM pg_tables
--   WHERE tablename IN ('tbl_inv_customer', 'tbl_inv_other_charge');
