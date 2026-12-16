-- =====================================================================
-- invsys — invoicing plans (2026-11-24, invsys #8).
-- Run in the INVSYS database (as invsys_app) AFTER 01, 02 and 03.
-- Safe to run twice. Run it as a script (DBeaver: Alt+X, or psql -v ON_ERROR_STOP=1 -f).
--
--   1) tbl_inv_plan           the plan catalog (SIMPLE and ELECTRONIC plans, prices, limits)
--   2) tbl_inv_company_plan   CONTROL table: the plan of each company and its status
--                             PENDING -> ACTIVE | REJECTED | CANCELLED | EXPIRED
--   3) tbl_inv_plan_request   the "Choose this plan" / "Request API access" forms
--                             (contact data for sales + whether the emails were sent)
--   4) the plans (seed). ON CONFLICT DO NOTHING: running the script again never
--      overwrites the prices you changed. To change a plan use UPDATE (examples at the end).
--
-- A chosen plan is NOT active: it stays PENDING until you activate it with
-- sql/05_activate_plan.sql (there is no AlephK admin platform yet).
-- auto_activate = TRUE on a plan makes it ACTIVE at once (all plans start FALSE).
--
-- invsys checks at startup that these 3 tables exist: run this script BEFORE
-- starting the new invsys version.
--
-- UNDO (only if needed, deletes every plan request):
--   DROP TABLE IF EXISTS public.tbl_inv_plan_request;
--   DROP TABLE IF EXISTS public.tbl_inv_company_plan;
--   DROP TABLE IF EXISTS public.tbl_inv_plan;
-- =====================================================================

-- 1) Plan catalog ------------------------------------------------------
CREATE TABLE IF NOT EXISTS public.tbl_inv_plan (
    plan_code          VARCHAR(40)   PRIMARY KEY,
    invoice_type       VARCHAR(20)   NOT NULL,                 -- SIMPLE (no Hacienda) | ELECTRONIC (Hacienda)
    name_en            VARCHAR(100)  NOT NULL,
    name_es            VARCHAR(100)  NOT NULL,
    description_en     VARCHAR(500),
    description_es     VARCHAR(500),
    documents_limit    INTEGER,                                -- NULL = no limit
    limit_period       VARCHAR(10)   NOT NULL DEFAULT 'MONTH', -- MONTH | TOTAL (whole plan, e.g. the trial)
    is_trial           BOOLEAN       NOT NULL DEFAULT FALSE,
    trial_days         INTEGER,                                -- days of the trial (required when is_trial)
    billing_type       VARCHAR(10)   NOT NULL DEFAULT 'PREPAID', -- PREPAID (monthly price) | POSTPAID (price per document)
    price              NUMERIC(12,2) NOT NULL DEFAULT 0,       -- monthly price (PREPAID), without taxes
    unit_price         NUMERIC(12,4),                          -- price per document (POSTPAID), without taxes
    currency           CHAR(3)       NOT NULL DEFAULT 'USD',
    requires_contract  BOOLEAN       NOT NULL DEFAULT FALSE,
    includes_api       BOOLEAN       NOT NULL DEFAULT FALSE,
    auto_activate      BOOLEAN       NOT NULL DEFAULT FALSE,   -- TRUE = ACTIVE at once, no approval
    sort_order         INTEGER       NOT NULL DEFAULT 100,
    active             BOOLEAN       NOT NULL DEFAULT TRUE,    -- FALSE = hidden, can not be chosen
    created_at         TIMESTAMPTZ   NOT NULL DEFAULT now(),
    updated_at         TIMESTAMPTZ   NOT NULL DEFAULT now(),
    CONSTRAINT ck_inv_plan_code       CHECK (plan_code ~ '^[A-Z0-9_]{2,40}$'),
    CONSTRAINT ck_inv_plan_type       CHECK (invoice_type IN ('SIMPLE', 'ELECTRONIC')),
    CONSTRAINT ck_inv_plan_period     CHECK (limit_period IN ('MONTH', 'TOTAL')),
    CONSTRAINT ck_inv_plan_billing    CHECK (billing_type IN ('PREPAID', 'POSTPAID')),
    CONSTRAINT ck_inv_plan_limit      CHECK (documents_limit IS NULL OR documents_limit > 0),
    CONSTRAINT ck_inv_plan_trial      CHECK (NOT is_trial OR (trial_days IS NOT NULL AND trial_days > 0)),
    CONSTRAINT ck_inv_plan_price      CHECK (price >= 0 AND (unit_price IS NULL OR unit_price >= 0)),
    CONSTRAINT ck_inv_plan_postpaid   CHECK (billing_type <> 'POSTPAID' OR unit_price IS NOT NULL),
    CONSTRAINT ck_inv_plan_currency   CHECK (currency ~ '^[A-Z]{3}$'),
    CONSTRAINT ck_inv_plan_names      CHECK (btrim(name_en) <> '' AND btrim(name_es) <> '')
);

-- 2) Control table: plan of each company -------------------------------
CREATE TABLE IF NOT EXISTS public.tbl_inv_company_plan (
    company_plan_id     BIGSERIAL     PRIMARY KEY,
    company_id          VARCHAR(100)  NOT NULL
                        REFERENCES public.tbl_inv_company (company_id) ON DELETE CASCADE,
    plan_code           VARCHAR(40)   NOT NULL
                        REFERENCES public.tbl_inv_plan (plan_code),
    status              VARCHAR(12)   NOT NULL DEFAULT 'PENDING', -- PENDING | ACTIVE | REJECTED | CANCELLED | EXPIRED
    requested_by_uid    VARCHAR(128),
    requested_by_email  VARCHAR(150),
    requested_at        TIMESTAMPTZ   NOT NULL DEFAULT now(),
    starts_at           DATE,                                      -- set when it becomes ACTIVE
    ends_at             DATE,                                      -- NULL = no end (monthly until cancelled)
    activated_at        TIMESTAMPTZ,
    activated_by        VARCHAR(150),                              -- who activated it (your name / email / AUTO)
    status_note         VARCHAR(500),                              -- e.g. contract number, reason of a rejection
    created_at          TIMESTAMPTZ   NOT NULL DEFAULT now(),
    updated_at          TIMESTAMPTZ   NOT NULL DEFAULT now(),
    CONSTRAINT ck_inv_cplan_status CHECK (status IN ('PENDING', 'ACTIVE', 'REJECTED', 'CANCELLED', 'EXPIRED')),
    CONSTRAINT ck_inv_cplan_dates  CHECK (ends_at IS NULL OR starts_at IS NULL OR ends_at >= starts_at),
    CONSTRAINT ck_inv_cplan_active CHECK (status <> 'ACTIVE' OR starts_at IS NOT NULL)
);

-- One PENDING and one ACTIVE plan per company at most.
CREATE UNIQUE INDEX IF NOT EXISTS ux_inv_cplan_one_pending
    ON public.tbl_inv_company_plan (company_id) WHERE status = 'PENDING';
CREATE UNIQUE INDEX IF NOT EXISTS ux_inv_cplan_one_active
    ON public.tbl_inv_company_plan (company_id) WHERE status = 'ACTIVE';
CREATE INDEX IF NOT EXISTS ix_inv_cplan_company
    ON public.tbl_inv_company_plan (company_id, requested_at DESC);

-- 3) Requests (forms) -------------------------------------------------
CREATE TABLE IF NOT EXISTS public.tbl_inv_plan_request (
    request_id           BIGSERIAL     PRIMARY KEY,
    request_code         VARCHAR(30)   NOT NULL UNIQUE,            -- e.g. PLN-20261124-7F3A (shown in the emails)
    company_id           VARCHAR(100)  NOT NULL
                         REFERENCES public.tbl_inv_company (company_id) ON DELETE CASCADE,
    request_type         VARCHAR(10)   NOT NULL,                   -- PLAN | API
    plan_code            VARCHAR(40)   REFERENCES public.tbl_inv_plan (plan_code),
    company_plan_id      BIGINT        REFERENCES public.tbl_inv_company_plan (company_plan_id) ON DELETE SET NULL,
    contact_name         VARCHAR(150)  NOT NULL,
    contact_email        VARCHAR(150)  NOT NULL,
    contact_phone        VARCHAR(30),
    preferred_contact    VARCHAR(10)   NOT NULL DEFAULT 'email',   -- email | phone | whatsapp
    message              VARCHAR(1000),
    language             VARCHAR(5)    NOT NULL DEFAULT 'es',      -- language of the customer email (en | es)
    user_uid             VARCHAR(128),
    user_email           VARCHAR(150),
    sales_email_sent     BOOLEAN       NOT NULL DEFAULT FALSE,
    customer_email_sent  BOOLEAN       NOT NULL DEFAULT FALSE,
    created_at           TIMESTAMPTZ   NOT NULL DEFAULT now(),
    CONSTRAINT ck_inv_preq_type      CHECK (request_type IN ('PLAN', 'API')),
    CONSTRAINT ck_inv_preq_plan      CHECK (request_type <> 'PLAN' OR plan_code IS NOT NULL),
    CONSTRAINT ck_inv_preq_preferred CHECK (preferred_contact IN ('email', 'phone', 'whatsapp')),
    CONSTRAINT ck_inv_preq_language  CHECK (language IN ('en', 'es')),
    CONSTRAINT ck_inv_preq_name      CHECK (btrim(contact_name) <> ''),
    CONSTRAINT ck_inv_preq_email     CHECK (position('@' in contact_email) > 1)
);
CREATE INDEX IF NOT EXISTS ix_inv_preq_company
    ON public.tbl_inv_plan_request (company_id, created_at DESC);

-- 4) The plans (seed). Prices in USD without taxes: PLACEHOLDERS, change them.
--    SIMPLE = invoices without Hacienda; ELECTRONIC = Costa Rica electronic invoice.
INSERT INTO public.tbl_inv_plan
    (plan_code, invoice_type, name_en, name_es, description_en, description_es,
     documents_limit, limit_period, is_trial, trial_days, billing_type, price, unit_price,
     requires_contract, includes_api, auto_activate, sort_order)
VALUES
    -- ---------- SIMPLE (no Hacienda) ----------
    ('SIM_TRIAL', 'SIMPLE', 'Free trial', 'Prueba gratis',
     'Try the invoice system: 5 documents in total, free for 30 days.',
     'Pruebe el sistema de facturación: 5 documentos en total, gratis por 30 días.',
     5, 'TOTAL', TRUE, 30, 'PREPAID', 0, NULL, FALSE, FALSE, FALSE, 10),
    ('SIM_BASIC', 'SIMPLE', 'Basic', 'Básico',
     'For small businesses: up to 25 documents per month.',
     'Para negocios pequeños: hasta 25 documentos por mes.',
     25, 'MONTH', FALSE, NULL, 'PREPAID', 5, NULL, FALSE, FALSE, FALSE, 20),
    ('SIM_STANDARD', 'SIMPLE', 'Standard', 'Estándar',
     'Up to 50 documents per month.',
     'Hasta 50 documentos por mes.',
     50, 'MONTH', FALSE, NULL, 'PREPAID', 8, NULL, FALSE, FALSE, FALSE, 30),
    ('SIM_BUSINESS', 'SIMPLE', 'Business', 'Empresarial',
     'Up to 100 documents per month.',
     'Hasta 100 documentos por mes.',
     100, 'MONTH', FALSE, NULL, 'PREPAID', 12, NULL, FALSE, FALSE, FALSE, 40),
    ('SIM_POSTPAID', 'SIMPLE', 'Postpaid', 'Pospago',
     'Pay per document at the end of the month. Requires a contract.',
     'Pague por documento al final del mes. Requiere contrato.',
     NULL, 'MONTH', FALSE, NULL, 'POSTPAID', 0, 0.15, TRUE, FALSE, FALSE, 50),
    -- ---------- ELECTRONIC (Hacienda) ----------
    ('ELE_TRIAL', 'ELECTRONIC', 'Free trial', 'Prueba gratis',
     'Try the electronic invoice: 5 documents in total, free for 30 days.',
     'Pruebe la factura electrónica: 5 documentos en total, gratis por 30 días.',
     5, 'TOTAL', TRUE, 30, 'PREPAID', 0, NULL, FALSE, FALSE, FALSE, 10),
    ('ELE_BASIC', 'ELECTRONIC', 'Basic', 'Básico',
     'Electronic invoice for small businesses: up to 25 documents per month.',
     'Factura electrónica para negocios pequeños: hasta 25 documentos por mes.',
     25, 'MONTH', FALSE, NULL, 'PREPAID', 10, NULL, FALSE, FALSE, FALSE, 20),
    ('ELE_STANDARD', 'ELECTRONIC', 'Electronic', 'Electrónico',
     'Electronic invoice: up to 50 documents per month.',
     'Factura electrónica: hasta 50 documentos por mes.',
     50, 'MONTH', FALSE, NULL, 'PREPAID', 15, NULL, FALSE, FALSE, FALSE, 30),
    ('ELE_BUSINESS', 'ELECTRONIC', 'Business', 'Empresarial',
     'Electronic invoice: up to 100 documents per month.',
     'Factura electrónica: hasta 100 documentos por mes.',
     100, 'MONTH', FALSE, NULL, 'PREPAID', 25, NULL, FALSE, FALSE, FALSE, 40),
    ('ELE_POSTPAID', 'ELECTRONIC', 'Postpaid', 'Pospago',
     'Electronic invoice, pay per document at the end of the month. Requires a contract.',
     'Factura electrónica, pague por documento al final del mes. Requiere contrato.',
     NULL, 'MONTH', FALSE, NULL, 'POSTPAID', 0, 0.30, TRUE, FALSE, FALSE, 50)
ON CONFLICT (plan_code) DO NOTHING;

-- ---------------------------------------------------------------------
-- How to change the plans later (examples, run only what you need):
--
--   -- price of a plan
--   UPDATE public.tbl_inv_plan SET price = 12.00, updated_at = now() WHERE plan_code = 'ELE_BASIC';
--   -- price per document of a postpaid plan
--   UPDATE public.tbl_inv_plan SET unit_price = 0.25, updated_at = now() WHERE plan_code = 'ELE_POSTPAID';
--   -- the trial becomes active at once (no approval)
--   UPDATE public.tbl_inv_plan SET auto_activate = TRUE, updated_at = now() WHERE is_trial;
--   -- hide a plan (it can not be chosen any more)
--   UPDATE public.tbl_inv_plan SET active = FALSE, updated_at = now() WHERE plan_code = 'SIM_STANDARD';
--   -- a new plan: copy one of the INSERT lines above with a new plan_code
--
-- See the plans:
--   SELECT plan_code, invoice_type, name_en, documents_limit, limit_period, billing_type,
--          price, unit_price, auto_activate, active
--   FROM public.tbl_inv_plan ORDER BY invoice_type, sort_order;
-- ---------------------------------------------------------------------
