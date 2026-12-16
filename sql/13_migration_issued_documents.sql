-- =====================================================================
-- invsys — issued documents (2026-12-02, invsys #21). Run in the INVSYS
-- database (as invsys_app) AFTER 12. Safe to run twice. Run it as a script
-- (DBeaver: Alt+X, or psql -v ON_ERROR_STOP=1 -f).
--
-- The documents the company issues: Factura electrónica (01), Nota de débito
-- (02), Nota de crédito (03), Tiquete (04), Factura de compra (08), Factura
-- de exportación (09) — and the internal invoice (IN) of the companies
-- without electronic invoice. invsys calculates the amounts, gives the
-- consecutive number and the 50-character key, and keeps the v4.4 XML.
-- Sending to Hacienda (signing, answer) comes in a later change (#23):
-- until then hacienda_status = NOT_SENT ("Not sent yet").
--
--   tbl_inv_issued_document   one row per document (header, totals, receiver
--                             copy, reference to another document)
--   tbl_inv_issued_line       the lines (LineaDetalle)
--   tbl_inv_issued_charge     the other charges (OtrosCargos)
--   tbl_inv_issued_file       the XML (later also the signed XML and the
--                             Hacienda answer). The PDF is made when asked.
--   tbl_inv_issued_event      history: created, cancelled, replaced...
--
-- Consecutive numbers use tbl_inv_document_sequence (sql/01); the internal
-- number of the company (1, 2, 3... for every type) uses the same table with
-- document_type = 'INTERNAL'.
--
-- invsys checks at startup that these tables exist: run this script BEFORE
-- starting the new invsys version.
--
-- UNDO (only if needed; deletes every issued document):
--   DROP TABLE IF EXISTS public.tbl_inv_issued_event;
--   DROP TABLE IF EXISTS public.tbl_inv_issued_file;
--   DROP TABLE IF EXISTS public.tbl_inv_issued_charge;
--   DROP TABLE IF EXISTS public.tbl_inv_issued_line;
--   DROP TABLE IF EXISTS public.tbl_inv_issued_document;
--   DELETE FROM public.tbl_inv_document_sequence;  -- the numbers start again at 1
-- =====================================================================


-- 1. Documents -----------------------------------------------------------
CREATE TABLE IF NOT EXISTS public.tbl_inv_issued_document (
    issued_id              BIGSERIAL     PRIMARY KEY,
    company_id             VARCHAR(100)  NOT NULL
                           REFERENCES public.tbl_inv_company (company_id) ON DELETE CASCADE,
    internal_number        BIGINT        NOT NULL,          -- 1, 2, 3... per company (every type)
    document_type          VARCHAR(2)    NOT NULL,          -- 01 02 03 04 08 09 | IN (internal invoice)
    electronic             BOOLEAN       NOT NULL,          -- TRUE = Hacienda document (has a key)
    category               VARCHAR(10)   NOT NULL,          -- SALE | EXPORT | PURCHASE (notes: of their document)
    purpose                VARCHAR(12)   NOT NULL DEFAULT 'NORMAL', -- NORMAL | ANNULMENT | REPLACEMENT
    branch_code            VARCHAR(3)    NOT NULL,
    terminal_code          VARCHAR(5)    NOT NULL,
    consecutive            VARCHAR(20)   NOT NULL,          -- branch + terminal + type + 10 digits
    document_key           VARCHAR(50),                     -- Clave (NULL for internal documents)
    environment            VARCHAR(12),                     -- SANDBOX | PRODUCTION (electronic)
    issued_at              TIMESTAMPTZ   NOT NULL,          -- FechaEmision
    activity_code          VARCHAR(6),                      -- CodigoActividadEmisor (FEC: receptor)
    receiver_activity_code VARCHAR(6),                      -- CodigoActividadReceptor
    customer_id            BIGINT
                           REFERENCES public.tbl_inv_customer (customer_id) ON DELETE SET NULL,
    receiver_id_type       VARCHAR(2),                      -- copy of the customer (FEC: the supplier)
    receiver_id            VARCHAR(20),
    receiver_name          VARCHAR(100),
    receiver_email         VARCHAR(160),
    parties                JSONB         NOT NULL DEFAULT '{}'::jsonb, -- issuer + receiver as written in the XML
    sale_condition         VARCHAR(2)    NOT NULL,
    sale_condition_other   VARCHAR(100),
    credit_days            INTEGER,
    payment_method         VARCHAR(2),
    payment_method_other   VARCHAR(100),
    currency               VARCHAR(3)    NOT NULL,
    exchange_rate          NUMERIC(18,5) NOT NULL DEFAULT 1,
    total_sale             NUMERIC(18,5) NOT NULL,          -- TotalVenta
    total_discount         NUMERIC(18,5) NOT NULL DEFAULT 0,
    total_net              NUMERIC(18,5) NOT NULL,          -- TotalVentaNeta
    total_tax              NUMERIC(18,5) NOT NULL DEFAULT 0,
    total_other_charges    NUMERIC(18,5) NOT NULL DEFAULT 0,
    total                  NUMERIC(18,5) NOT NULL,          -- TotalComprobante
    summary                JSONB         NOT NULL DEFAULT '{}'::jsonb, -- ResumenFactura (all its totals)
    reference_issued_id    BIGINT
                           REFERENCES public.tbl_inv_issued_document (issued_id) ON DELETE SET NULL,
    reference_type         VARCHAR(2),                      -- TipoDocIR
    reference_type_other   VARCHAR(100),                    -- TipoDocRefOTRO (99)
    reference_number       VARCHAR(50),                     -- key or consecutive of that document
    reference_date         TIMESTAMPTZ,                     -- FechaEmisionIR
    reference_code         VARCHAR(2),                      -- Codigo (01 annuls, 13 material error, 15, 16...)
    reference_code_other   VARCHAR(100),                    -- CodigoReferenciaOTRO (99)
    reference_reason       VARCHAR(180),                    -- Razon
    notes                  VARCHAR(500),
    hacienda_status        VARCHAR(12)   NOT NULL,          -- NOT_SENT | SENT | PROCESSING | ACCEPTED | REJECTED | ERROR | NA
    hacienda_detail        TEXT,                            -- reasons of a rejection / error (#23)
    sent_at                TIMESTAMPTZ,
    answered_at            TIMESTAMPTZ,
    cancelled_by_id        BIGINT
                           REFERENCES public.tbl_inv_issued_document (issued_id) ON DELETE SET NULL,
    replaced_by_id         BIGINT
                           REFERENCES public.tbl_inv_issued_document (issued_id) ON DELETE SET NULL,
    created_by             VARCHAR(128)  NOT NULL,
    created_at             TIMESTAMPTZ   NOT NULL DEFAULT now(),
    updated_at             TIMESTAMPTZ   NOT NULL DEFAULT now(),
    CONSTRAINT ux_inv_issued_internal_number UNIQUE (company_id, internal_number),
    CONSTRAINT ux_inv_issued_consecutive UNIQUE (company_id, electronic, consecutive),
    CONSTRAINT ck_inv_issued_type CHECK (document_type IN ('01', '02', '03', '04', '08', '09', 'IN')),
    CONSTRAINT ck_inv_issued_category CHECK (category IN ('SALE', 'EXPORT', 'PURCHASE')),
    CONSTRAINT ck_inv_issued_purpose CHECK (purpose IN ('NORMAL', 'ANNULMENT', 'REPLACEMENT')),
    CONSTRAINT ck_inv_issued_consecutive CHECK (consecutive ~ '^[0-9]{20}$'),
    CONSTRAINT ck_inv_issued_key CHECK (
        (electronic AND document_key ~ '^[0-9A-Za-z]{50}$') OR (NOT electronic AND document_key IS NULL)),
    CONSTRAINT ck_inv_issued_hacienda_status CHECK (
        hacienda_status IN ('NOT_SENT', 'SENT', 'PROCESSING', 'ACCEPTED', 'REJECTED', 'ERROR', 'NA')),
    CONSTRAINT ck_inv_issued_totals CHECK (
        total_sale >= 0 AND total_discount >= 0 AND total_net >= 0 AND total_tax >= 0
        AND total_other_charges >= 0 AND total >= 0 AND exchange_rate > 0)
);

CREATE UNIQUE INDEX IF NOT EXISTS ux_inv_issued_key
    ON public.tbl_inv_issued_document (document_key) WHERE document_key IS NOT NULL;
CREATE INDEX IF NOT EXISTS ix_inv_issued_company_date
    ON public.tbl_inv_issued_document (company_id, issued_at DESC, issued_id DESC);
CREATE INDEX IF NOT EXISTS ix_inv_issued_company_receiver
    ON public.tbl_inv_issued_document (company_id, receiver_id);
CREATE INDEX IF NOT EXISTS ix_inv_issued_reference
    ON public.tbl_inv_issued_document (reference_issued_id) WHERE reference_issued_id IS NOT NULL;

ALTER TABLE public.tbl_inv_issued_document OWNER TO invsys_app;


-- 2. Lines (LineaDetalle) -----------------------------------------------
CREATE TABLE IF NOT EXISTS public.tbl_inv_issued_line (
    issued_id        BIGINT        NOT NULL
                     REFERENCES public.tbl_inv_issued_document (issued_id) ON DELETE CASCADE,
    line_number      INTEGER       NOT NULL,                -- NumeroLinea
    product_id       BIGINT,                                -- product of the catalog (NULL = free line)
    code             VARCHAR(20),                           -- CodigoComercial (04 = internal code)
    cabys_code       VARCHAR(13),
    description      VARCHAR(200)  NOT NULL,                -- Detalle
    quantity         NUMERIC(16,3) NOT NULL,
    unit_of_measure  VARCHAR(15)   NOT NULL,
    commercial_unit  VARCHAR(20),
    is_service       BOOLEAN       NOT NULL,                -- services / goods totals of the summary
    unit_price       NUMERIC(18,5) NOT NULL,                -- PrecioUnitario (without tax)
    amount           NUMERIC(18,5) NOT NULL,                -- MontoTotal = quantity x price
    discount         NUMERIC(18,5) NOT NULL DEFAULT 0,      -- MontoDescuento
    discount_code    VARCHAR(2),                            -- CodigoDescuento
    subtotal         NUMERIC(18,5) NOT NULL,                -- SubTotal = amount - discount
    tax_base         NUMERIC(18,5) NOT NULL,                -- BaseImponible
    tax_code         VARCHAR(2)    NOT NULL DEFAULT '01',   -- 01 = IVA
    iva_rate_code    VARCHAR(2)    NOT NULL,                -- CodigoTarifaIVA
    tax_rate         NUMERIC(6,2)  NOT NULL,                -- Tarifa (13, 4, 2, 1, 0.5, 0)
    tax_amount       NUMERIC(18,5) NOT NULL,                -- Impuesto/Monto
    net_tax          NUMERIC(18,5) NOT NULL,                -- ImpuestoNeto
    line_total       NUMERIC(18,5) NOT NULL,                -- MontoTotalLinea
    CONSTRAINT pk_inv_issued_line PRIMARY KEY (issued_id, line_number),
    CONSTRAINT ck_inv_issued_line_number CHECK (line_number BETWEEN 1 AND 1000),
    CONSTRAINT ck_inv_issued_line_amounts CHECK (
        quantity > 0 AND unit_price >= 0 AND amount >= 0 AND discount >= 0 AND discount <= amount
        AND subtotal >= 0 AND tax_base >= 0 AND tax_amount >= 0 AND net_tax >= 0 AND line_total >= 0)
);

ALTER TABLE public.tbl_inv_issued_line OWNER TO invsys_app;


-- 3. Other charges (OtrosCargos) ------------------------------------------
CREATE TABLE IF NOT EXISTS public.tbl_inv_issued_charge (
    issued_id            BIGINT        NOT NULL
                         REFERENCES public.tbl_inv_issued_document (issued_id) ON DELETE CASCADE,
    charge_number        INTEGER       NOT NULL,            -- 1, 2... in order
    charge_id            BIGINT,                            -- charge of the catalog (NULL = free)
    charge_type          VARCHAR(2)    NOT NULL,            -- TipoDocumentoOC
    other_type_name      VARCHAR(100),                      -- TipoDocumentoOTROS (99)
    third_party_id_type  VARCHAR(2),
    third_party_id       VARCHAR(20),
    third_party_name     VARCHAR(100),
    description          VARCHAR(160)  NOT NULL,            -- Detalle
    percentage           NUMERIC(9,5),                      -- PorcentajeOC (NULL = fixed amount)
    amount               NUMERIC(18,5) NOT NULL,            -- MontoCargo
    CONSTRAINT pk_inv_issued_charge PRIMARY KEY (issued_id, charge_number),
    CONSTRAINT ck_inv_issued_charge_number CHECK (charge_number BETWEEN 1 AND 15),
    CONSTRAINT ck_inv_issued_charge_amount CHECK (amount >= 0 AND (percentage IS NULL OR percentage >= 0))
);

ALTER TABLE public.tbl_inv_issued_charge OWNER TO invsys_app;


-- 4. Files -----------------------------------------------------------------
CREATE TABLE IF NOT EXISTS public.tbl_inv_issued_file (
    file_id      BIGSERIAL     PRIMARY KEY,
    issued_id    BIGINT        NOT NULL
                 REFERENCES public.tbl_inv_issued_document (issued_id) ON DELETE CASCADE,
    kind         VARCHAR(20)   NOT NULL,                    -- XML | SIGNED_XML | HACIENDA_XML
    file_name    VARCHAR(120)  NOT NULL,
    content      BYTEA         NOT NULL,
    size_bytes   INTEGER       NOT NULL,
    created_at   TIMESTAMPTZ   NOT NULL DEFAULT now(),
    CONSTRAINT ux_inv_issued_file_kind UNIQUE (issued_id, kind),
    CONSTRAINT ck_inv_issued_file_kind CHECK (kind IN ('XML', 'SIGNED_XML', 'HACIENDA_XML'))
);

ALTER TABLE public.tbl_inv_issued_file OWNER TO invsys_app;


-- 5. History -----------------------------------------------------------------
CREATE TABLE IF NOT EXISTS public.tbl_inv_issued_event (
    event_id           BIGSERIAL     PRIMARY KEY,
    issued_id          BIGINT        NOT NULL
                       REFERENCES public.tbl_inv_issued_document (issued_id) ON DELETE CASCADE,
    event_type         VARCHAR(30)   NOT NULL,              -- CREATED | CANCELLED | REPLACED | NOTE_ADDED ...
    detail             VARCHAR(500),
    related_issued_id  BIGINT,                              -- the other document of the event
    user_id            VARCHAR(128),
    created_at         TIMESTAMPTZ   NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS ix_inv_issued_event_document
    ON public.tbl_inv_issued_event (issued_id, created_at, event_id);

ALTER TABLE public.tbl_inv_issued_event OWNER TO invsys_app;

-- Check:
--   SELECT internal_number, document_type, purpose, consecutive, document_key, receiver_name,
--          currency, total, hacienda_status, reference_code, reference_reason, created_at
--   FROM public.tbl_inv_issued_document
--   ORDER BY issued_id DESC LIMIT 20;
