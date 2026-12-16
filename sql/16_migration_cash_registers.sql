-- =====================================================================
-- invsys — branches, cash registers, cashiers and shifts (2026-12-05,
-- invsys #26). Run in the INVSYS database (as invsys_app) AFTER 15. Safe to
-- run twice. Run it as a script (DBeaver: Alt+X, or psql -v ON_ERROR_STOP=1 -f).
--
-- Hacienda numbers every document with the branch (sucursal, 3 digits) and the
-- terminal / point of sale (5 digits). The consecutive counters already exist
-- per company, document type, branch and terminal (tbl_inv_document_sequence),
-- so several cash registers only need these tables:
--
--   tbl_inv_branch               branches of the company (code 001..999)
--   tbl_inv_cash_register        cash registers of a branch (code 00001..99999);
--                                exactly one is the company's default
--   tbl_inv_cash_register_user   users who can sell on a register (none = only
--                                owners, managers and users without registers
--                                through the default register)
--   tbl_inv_cash_shift           shifts: opened with starting cash, closed with
--                                a cash count (expected, counted, difference)
--
-- Issued documents get cash_register_id and shift_id (empty in old documents).
--
-- Each company that already has invoicing gets its first branch and register
-- from its current branch and terminal (Company configuration, or 001 / 00001
-- without Hacienda data), so its consecutive numbers continue.
--
-- invsys checks at startup that these tables and columns exist: run this
-- script BEFORE starting the new invsys version.
--
-- UNDO (only if needed; branches, registers and shifts are lost, the
-- documents stay):
--   ALTER TABLE public.tbl_inv_issued_document
--       DROP COLUMN IF EXISTS shift_id,
--       DROP COLUMN IF EXISTS cash_register_id;
--   DROP TABLE IF EXISTS public.tbl_inv_cash_shift;
--   DROP TABLE IF EXISTS public.tbl_inv_cash_register_user;
--   DROP TABLE IF EXISTS public.tbl_inv_cash_register;
--   DROP TABLE IF EXISTS public.tbl_inv_branch;
-- =====================================================================

CREATE TABLE IF NOT EXISTS public.tbl_inv_branch (
    branch_id     BIGSERIAL     PRIMARY KEY,
    company_id    VARCHAR(100)  NOT NULL
                  REFERENCES public.tbl_inv_company (company_id) ON DELETE CASCADE,
    branch_code   VARCHAR(3)    NOT NULL,           -- sucursal, 3 digits (new ones 001..999)
    name          VARCHAR(100)  NOT NULL,
    address       VARCHAR(250),
    status        VARCHAR(10)   NOT NULL DEFAULT 'ACTIVE',
    created_by    VARCHAR(150),
    updated_by    VARCHAR(150),
    created_at    TIMESTAMPTZ   NOT NULL DEFAULT now(),
    updated_at    TIMESTAMPTZ   NOT NULL DEFAULT now(),
    CONSTRAINT ck_inv_branch_code   CHECK (branch_code ~ '^[0-9]{3}$'),
    CONSTRAINT ck_inv_branch_status CHECK (status IN ('ACTIVE', 'INACTIVE')),
    CONSTRAINT ux_inv_branch_code   UNIQUE (company_id, branch_code)
);

CREATE TABLE IF NOT EXISTS public.tbl_inv_cash_register (
    cash_register_id BIGSERIAL    PRIMARY KEY,
    company_id       VARCHAR(100) NOT NULL
                     REFERENCES public.tbl_inv_company (company_id) ON DELETE CASCADE,
    branch_id        BIGINT       NOT NULL
                     REFERENCES public.tbl_inv_branch (branch_id) ON DELETE RESTRICT,
    terminal_code    VARCHAR(5)   NOT NULL,            -- terminal / punto de venta, 5 digits (new ones 00001..99999)
    name             VARCHAR(100) NOT NULL,
    is_default       BOOLEAN      NOT NULL DEFAULT FALSE,
    status           VARCHAR(10)  NOT NULL DEFAULT 'ACTIVE',
    created_by       VARCHAR(150),
    updated_by       VARCHAR(150),
    created_at       TIMESTAMPTZ  NOT NULL DEFAULT now(),
    updated_at       TIMESTAMPTZ  NOT NULL DEFAULT now(),
    CONSTRAINT ck_inv_cash_register_code    CHECK (terminal_code ~ '^[0-9]{5}$'),
    CONSTRAINT ck_inv_cash_register_status  CHECK (status IN ('ACTIVE', 'INACTIVE')),
    CONSTRAINT ck_inv_cash_register_default CHECK (NOT is_default OR status = 'ACTIVE'),
    CONSTRAINT ux_inv_cash_register_code    UNIQUE (branch_id, terminal_code)
);

-- Exactly one default register per company (the code makes sure of "one").
CREATE UNIQUE INDEX IF NOT EXISTS ux_inv_cash_register_default
    ON public.tbl_inv_cash_register (company_id) WHERE is_default;

CREATE INDEX IF NOT EXISTS ix_inv_cash_register_company
    ON public.tbl_inv_cash_register (company_id, status);

CREATE TABLE IF NOT EXISTS public.tbl_inv_cash_register_user (
    cash_register_id BIGINT       NOT NULL
                     REFERENCES public.tbl_inv_cash_register (cash_register_id) ON DELETE CASCADE,
    user_id          VARCHAR(128) NOT NULL,           -- AlephK user (tbl_inv_company_user.user_id)
    created_by       VARCHAR(150),
    created_at       TIMESTAMPTZ  NOT NULL DEFAULT now(),
    PRIMARY KEY (cash_register_id, user_id)
);

CREATE INDEX IF NOT EXISTS ix_inv_cash_register_user
    ON public.tbl_inv_cash_register_user (user_id);

CREATE TABLE IF NOT EXISTS public.tbl_inv_cash_shift (
    shift_id         BIGSERIAL     PRIMARY KEY,
    company_id       VARCHAR(100)  NOT NULL
                     REFERENCES public.tbl_inv_company (company_id) ON DELETE CASCADE,
    cash_register_id BIGINT        NOT NULL
                     REFERENCES public.tbl_inv_cash_register (cash_register_id) ON DELETE RESTRICT,
    user_id          VARCHAR(128)  NOT NULL,           -- the cashier
    user_label       VARCHAR(150),                     -- e-mail or name shown in the reports
    status           VARCHAR(10)   NOT NULL DEFAULT 'OPEN',
    opened_at        TIMESTAMPTZ   NOT NULL DEFAULT now(),
    opening_cash     NUMERIC(18,5) NOT NULL DEFAULT 0, -- colones in the drawer at the start
    opening_notes    VARCHAR(500),
    closed_at        TIMESTAMPTZ,
    closed_by        VARCHAR(150),
    expected_cash    NUMERIC(18,5),                    -- colones the drawer should have
    counted_cash     NUMERIC(18,5),                    -- colones counted at the close
    cash_difference  NUMERIC(18,5),                    -- counted - expected
    closing_notes    VARCHAR(500),
    closing_summary  JSONB,                            -- totals of the shift at the close
    CONSTRAINT ck_inv_cash_shift_status  CHECK (status IN ('OPEN', 'CLOSED')),
    CONSTRAINT ck_inv_cash_shift_opening CHECK (opening_cash >= 0),
    CONSTRAINT ck_inv_cash_shift_closed  CHECK (
        (status = 'OPEN' AND closed_at IS NULL) OR
        (status = 'CLOSED' AND closed_at IS NOT NULL AND counted_cash IS NOT NULL AND counted_cash >= 0))
);

-- One open shift per register and one per cashier in a company.
CREATE UNIQUE INDEX IF NOT EXISTS ux_inv_cash_shift_open_register
    ON public.tbl_inv_cash_shift (cash_register_id) WHERE status = 'OPEN';
CREATE UNIQUE INDEX IF NOT EXISTS ux_inv_cash_shift_open_user
    ON public.tbl_inv_cash_shift (company_id, user_id) WHERE status = 'OPEN';
CREATE INDEX IF NOT EXISTS ix_inv_cash_shift_company
    ON public.tbl_inv_cash_shift (company_id, opened_at DESC);

ALTER TABLE public.tbl_inv_issued_document
    ADD COLUMN IF NOT EXISTS cash_register_id BIGINT
        REFERENCES public.tbl_inv_cash_register (cash_register_id) ON DELETE RESTRICT,
    ADD COLUMN IF NOT EXISTS shift_id BIGINT
        REFERENCES public.tbl_inv_cash_shift (shift_id) ON DELETE RESTRICT;

CREATE INDEX IF NOT EXISTS ix_inv_issued_shift
    ON public.tbl_inv_issued_document (shift_id) WHERE shift_id IS NOT NULL;

-- First branch and register of every company that has invoicing: its current
-- branch and terminal (or 001 / 00001), so its consecutive numbers continue.
INSERT INTO public.tbl_inv_branch (company_id, branch_code, name, created_by)
SELECT c.company_id, COALESCE(h.branch_code, '001'), 'Principal', 'sql/16'
FROM public.tbl_inv_company c
LEFT JOIN public.tbl_inv_hacienda_config h ON h.company_id = c.company_id
WHERE NOT EXISTS (SELECT 1 FROM public.tbl_inv_branch b WHERE b.company_id = c.company_id)
ON CONFLICT (company_id, branch_code) DO NOTHING;

INSERT INTO public.tbl_inv_cash_register (company_id, branch_id, terminal_code, name, is_default, created_by)
SELECT b.company_id, b.branch_id, COALESCE(h.terminal_code, '00001'), 'Caja 1', TRUE, 'sql/16'
FROM public.tbl_inv_branch b
LEFT JOIN public.tbl_inv_hacienda_config h ON h.company_id = b.company_id
WHERE b.branch_code = COALESCE(h.branch_code, '001')
  AND NOT EXISTS (SELECT 1 FROM public.tbl_inv_cash_register r WHERE r.company_id = b.company_id)
ON CONFLICT (branch_id, terminal_code) DO NOTHING;

-- Check:
--   SELECT b.company_id, b.branch_code, b.name AS branch, r.terminal_code, r.name AS register,
--          r.is_default, r.status
--   FROM public.tbl_inv_cash_register r JOIN public.tbl_inv_branch b ON b.branch_id = r.branch_id
--   ORDER BY b.company_id, b.branch_code, r.terminal_code;
