-- =====================================================================
-- invsys — exonerations (invsys #41, 2026-12-07). Run in the INVSYS
-- database (as invsys_app) AFTER 01 to 25. Safe to run twice. Run it as a
-- script (DBeaver: Alt+X, or psql -v ON_ERROR_STOP=1 -f).
--
-- A customer with an exoneration document (a Hacienda authorization, a
-- diplomat, a free-trade zone, a special law...) does not pay all or part of
-- the VAT. The document is saved once in Customers and chosen on the
-- invoice; every taxed line then carries the Exoneracion of Hacienda v4.4:
--
--   tbl_inv_customer_exoneration   the exoneration documents of each customer
--                                  (TipoDocumentoEX1, NumeroDocumento,
--                                  Articulo, Inciso, NombreInstitucion,
--                                  FechaEmisionEX, TarifaExonerada, expiry).
--   tbl_inv_issued_document        + exoneration_id: the document chosen.
--   tbl_inv_issued_line            + the exoneration of the line as it was
--                                  when the invoice was made (a credit note
--                                  of that line keeps it) and MontoExoneracion.
--
-- invsys checks at startup that these columns and the table exist: run this
-- script BEFORE starting the new invsys version.
--
-- UNDO (only if needed; documents already sent keep their exoneration at Hacienda):
--   ALTER TABLE public.tbl_inv_issued_line
--       DROP CONSTRAINT IF EXISTS ck_inv_issued_line_exoneration,
--       DROP COLUMN IF EXISTS exo_document_type, DROP COLUMN IF EXISTS exo_document_type_other,
--       DROP COLUMN IF EXISTS exo_document_number, DROP COLUMN IF EXISTS exo_article,
--       DROP COLUMN IF EXISTS exo_clause, DROP COLUMN IF EXISTS exo_institution,
--       DROP COLUMN IF EXISTS exo_institution_other, DROP COLUMN IF EXISTS exo_issued_at,
--       DROP COLUMN IF EXISTS exo_rate, DROP COLUMN IF EXISTS exo_amount;
--   ALTER TABLE public.tbl_inv_issued_document DROP COLUMN IF EXISTS exoneration_id;
--   DROP TABLE IF EXISTS public.tbl_inv_customer_exoneration;
-- =====================================================================


-- 1. The exoneration documents of the customers --------------------------
CREATE TABLE IF NOT EXISTS public.tbl_inv_customer_exoneration (
    exoneration_id        BIGSERIAL     PRIMARY KEY,
    company_id            VARCHAR(100)  NOT NULL
                          REFERENCES public.tbl_inv_company (company_id) ON DELETE CASCADE,
    customer_id           BIGINT        NOT NULL
                          REFERENCES public.tbl_inv_customer (customer_id) ON DELETE CASCADE,
    document_type         VARCHAR(2)    NOT NULL,     -- TipoDocumentoEX1 (01..11, 99)
    document_type_other   VARCHAR(100),               -- TipoDocumentoOTRO (99)
    document_number       VARCHAR(40)   NOT NULL,     -- NumeroDocumento
    article               INTEGER,                    -- Articulo
    clause                INTEGER,                    -- Inciso
    institution           VARCHAR(2)    NOT NULL,     -- NombreInstitucion (01..12, 99)
    institution_other     VARCHAR(160),               -- NombreInstitucionOtros (99)
    issued_at             TIMESTAMPTZ   NOT NULL,     -- FechaEmisionEX
    expires_on            DATE,                       -- not offered after this day (NULL = no expiry)
    exonerated_rate       NUMERIC(4,2)  NOT NULL,     -- TarifaExonerada (percentage points, e.g. 13)
    status                VARCHAR(10)   NOT NULL DEFAULT 'ACTIVE',  -- ACTIVE | INACTIVE
    created_by            VARCHAR(150),
    updated_by            VARCHAR(150),
    created_at            TIMESTAMPTZ   NOT NULL DEFAULT now(),
    updated_at            TIMESTAMPTZ   NOT NULL DEFAULT now(),
    CONSTRAINT ck_inv_exoneration_type   CHECK (document_type ~ '^(0[1-9]|1[01]|99)$'),
    CONSTRAINT ck_inv_exoneration_other  CHECK (document_type <> '99' OR length(btrim(COALESCE(document_type_other, ''))) >= 5),
    CONSTRAINT ck_inv_exoneration_number CHECK (length(btrim(document_number)) BETWEEN 3 AND 40),
    CONSTRAINT ck_inv_exoneration_art    CHECK ((article IS NULL OR article BETWEEN 0 AND 999999) AND (clause IS NULL OR clause BETWEEN 0 AND 999999)),
    CONSTRAINT ck_inv_exoneration_inst   CHECK (institution ~ '^(0[1-9]|1[0-2]|99)$'),
    CONSTRAINT ck_inv_exoneration_inst99 CHECK (institution <> '99' OR length(btrim(COALESCE(institution_other, ''))) >= 5),
    CONSTRAINT ck_inv_exoneration_rate   CHECK (exonerated_rate > 0 AND exonerated_rate <= 13),
    CONSTRAINT ck_inv_exoneration_status CHECK (status IN ('ACTIVE', 'INACTIVE'))
);

CREATE UNIQUE INDEX IF NOT EXISTS ux_inv_customer_exoneration_number
    ON public.tbl_inv_customer_exoneration (company_id, customer_id, upper(document_number));

CREATE INDEX IF NOT EXISTS ix_inv_customer_exoneration_customer
    ON public.tbl_inv_customer_exoneration (customer_id, status);

ALTER TABLE public.tbl_inv_customer_exoneration OWNER TO invsys_app;   -- also moves the BIGSERIAL sequence


-- 2. The exoneration chosen on a document ---------------------------------
ALTER TABLE public.tbl_inv_issued_document
    ADD COLUMN IF NOT EXISTS exoneration_id BIGINT;   -- tbl_inv_customer_exoneration (kept even if it is removed later)


-- 3. The exoneration of each line (as it was when the document was made) --
ALTER TABLE public.tbl_inv_issued_line
    ADD COLUMN IF NOT EXISTS exo_document_type       VARCHAR(2),
    ADD COLUMN IF NOT EXISTS exo_document_type_other VARCHAR(100),
    ADD COLUMN IF NOT EXISTS exo_document_number     VARCHAR(40),
    ADD COLUMN IF NOT EXISTS exo_article             INTEGER,
    ADD COLUMN IF NOT EXISTS exo_clause              INTEGER,
    ADD COLUMN IF NOT EXISTS exo_institution         VARCHAR(2),
    ADD COLUMN IF NOT EXISTS exo_institution_other   VARCHAR(160),
    ADD COLUMN IF NOT EXISTS exo_issued_at           TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS exo_rate                NUMERIC(4,2),     -- TarifaExonerada of the line
    ADD COLUMN IF NOT EXISTS exo_amount              NUMERIC(18,5);    -- MontoExoneracion

ALTER TABLE public.tbl_inv_issued_line DROP CONSTRAINT IF EXISTS ck_inv_issued_line_exoneration;
ALTER TABLE public.tbl_inv_issued_line ADD CONSTRAINT ck_inv_issued_line_exoneration CHECK (
    exo_rate IS NULL OR (exo_document_type IS NOT NULL AND exo_document_number IS NOT NULL AND exo_institution IS NOT NULL
                         AND exo_issued_at IS NOT NULL AND exo_amount IS NOT NULL AND exo_rate > 0 AND exo_amount >= 0
                         AND exo_amount <= tax_amount));

-- Check:
--   SELECT c.name, e.document_number, e.exonerated_rate, e.expires_on, e.status
--   FROM public.tbl_inv_customer_exoneration e JOIN public.tbl_inv_customer c ON c.customer_id = e.customer_id;
--   SELECT issued_id, line_number, tax_amount, exo_rate, exo_amount, net_tax FROM public.tbl_inv_issued_line WHERE exo_rate IS NOT NULL;
