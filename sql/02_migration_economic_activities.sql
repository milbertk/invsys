-- =====================================================================
-- invsys — several economic activities per company (2026-11-16, invsys #3).
-- Run in the INVSYS database (as invsys_app) AFTER 01_migration_invsys_initial.sql.
-- Safe to run twice. Run it as a script (DBeaver: Alt+X, or psql -v ON_ERROR_STOP=1 -f).
--
-- A company can have several activities registered in Hacienda; each invoice
-- (v4.4, CodigoActividadEmisor) uses one of them. One activity is the default
-- (used when the invoice does not choose one).
--
--   1) new table tbl_inv_economic_activity (one default per company, enforced by the DB)
--   2) the activity already saved in tbl_inv_hacienda_config is copied as the default
--   3) tbl_inv_hacienda_config.economic_activity_code is removed (now in the new table)
--
-- UNDO (only if needed, before any invoice exists):
--   ALTER TABLE public.tbl_inv_hacienda_config ADD COLUMN economic_activity_code VARCHAR(10);
--   UPDATE public.tbl_inv_hacienda_config h SET economic_activity_code = a.activity_code
--     FROM public.tbl_inv_economic_activity a WHERE a.company_id = h.company_id AND a.is_default;
--   DROP TABLE public.tbl_inv_economic_activity;
-- =====================================================================

-- 1) Activities of each company.
CREATE TABLE IF NOT EXISTS public.tbl_inv_economic_activity (
    company_id     VARCHAR(100) NOT NULL
                   REFERENCES public.tbl_inv_company (company_id) ON DELETE CASCADE,
    activity_code  VARCHAR(10)  NOT NULL,            -- code registered in Hacienda
    description    VARCHAR(160),                     -- e.g. "Restaurant", "Catering"
    is_default     BOOLEAN      NOT NULL DEFAULT FALSE,
    active         BOOLEAN      NOT NULL DEFAULT TRUE,
    created_at     TIMESTAMPTZ  NOT NULL DEFAULT now(),
    updated_at     TIMESTAMPTZ  NOT NULL DEFAULT now(),
    PRIMARY KEY (company_id, activity_code),
    CONSTRAINT ck_inv_activity_code    CHECK (activity_code ~ '^[0-9][0-9.]{3,9}$'),
    CONSTRAINT ck_inv_activity_default CHECK (NOT is_default OR active)   -- the default must be active
);

-- Only ONE default activity per company.
CREATE UNIQUE INDEX IF NOT EXISTS ux_inv_activity_one_default
    ON public.tbl_inv_economic_activity (company_id)
    WHERE is_default;

-- 2) + 3) Move the old single activity (only while the old column still exists).
DO $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM information_schema.columns
        WHERE table_schema = 'public'
          AND table_name   = 'tbl_inv_hacienda_config'
          AND column_name  = 'economic_activity_code'
    ) THEN
        EXECUTE $sql$
            INSERT INTO public.tbl_inv_economic_activity (company_id, activity_code, is_default, active)
            SELECT company_id, btrim(economic_activity_code), TRUE, TRUE
            FROM public.tbl_inv_hacienda_config
            WHERE btrim(COALESCE(economic_activity_code, '')) <> ''
            ON CONFLICT DO NOTHING
        $sql$;
        ALTER TABLE public.tbl_inv_hacienda_config DROP COLUMN economic_activity_code;
        RAISE NOTICE 'economic_activity_code moved to tbl_inv_economic_activity (as default).';
    ELSE
        RAISE NOTICE 'Nothing to move: economic_activity_code was already moved.';
    END IF;
END
$$;
