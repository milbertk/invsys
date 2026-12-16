-- =====================================================================
-- invsys — invoice by voice: daily limit per plan (2026-12-07, invsys #36).
-- Run in the INVSYS database AFTER 21, connected as invsys_app (the table
-- must belong to invsys_app: see SETUP_README §2, "Rights check"). Safe to
-- run twice. Run it as a script (DBeaver: Alt+X, or psql -v ON_ERROR_STOP=1 -f).
--
--   tbl_inv_plan.voice_daily_limit   sentences a company of that plan can
--       send to the AI assistant (Aleph) per day, Costa Rica date, in the
--       "Invoice by voice" panel:
--         NULL  no daily limit
--         0     the plan does not include invoice by voice
--         N     N sentences per day
--       Short answers ("yes", "the first one", "undo") are handled by the
--       browser and do not count. The first run fills the plans of sql/04;
--       a second run does not touch the values you changed.
--   tbl_inv_voice_usage   sentences used per company and day (only the
--       counter: never the words that were said).
--
-- To change a limit later, for example:
--   UPDATE public.tbl_inv_plan SET voice_daily_limit = 60, updated_at = now()
--    WHERE plan_code = 'ELE_BASIC';
--
-- invsys checks at startup that the table and the column exist: run this
-- script BEFORE starting the new invsys version.
--
-- UNDO (only if needed; the counters are lost):
--   DROP TABLE IF EXISTS public.tbl_inv_voice_usage;
--   ALTER TABLE public.tbl_inv_plan DROP COLUMN IF EXISTS voice_daily_limit;
-- =====================================================================

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1
        FROM information_schema.columns
        WHERE table_schema = 'public'
          AND table_name = 'tbl_inv_plan'
          AND column_name = 'voice_daily_limit'
    ) THEN
        ALTER TABLE public.tbl_inv_plan
            ADD COLUMN voice_daily_limit INTEGER NULL
            CONSTRAINT ck_inv_plan_voice_daily_limit CHECK (voice_daily_limit IS NULL OR voice_daily_limit >= 0);

        -- First run only: a limit for each plan of sql/04 (change them freely).
        UPDATE public.tbl_inv_plan
           SET voice_daily_limit = CASE
                   WHEN plan_code LIKE '%\_TRIAL'    THEN 20
                   WHEN plan_code LIKE '%\_BASIC'    THEN 40
                   WHEN plan_code LIKE '%\_STANDARD' THEN 80
                   WHEN plan_code LIKE '%\_BUSINESS' THEN 150
                   WHEN plan_code LIKE '%\_POSTPAID' THEN 300
                   ELSE 20
               END,
               updated_at = now();
    END IF;
END
$$;

COMMENT ON COLUMN public.tbl_inv_plan.voice_daily_limit IS
    'Invoice by voice: sentences per day (Costa Rica date). NULL = no limit, 0 = not included (invsys #36).';

CREATE TABLE IF NOT EXISTS public.tbl_inv_voice_usage (
    company_id  VARCHAR(100) NOT NULL
                REFERENCES public.tbl_inv_company (company_id) ON DELETE CASCADE,
    usage_day   DATE         NOT NULL,             -- Costa Rica date
    requests    INTEGER      NOT NULL DEFAULT 0,   -- sentences sent to the AI that day
    updated_at  TIMESTAMPTZ  NOT NULL DEFAULT now(),
    PRIMARY KEY (company_id, usage_day),
    CONSTRAINT ck_inv_voice_usage_requests CHECK (requests >= 0)
);

ALTER TABLE public.tbl_inv_voice_usage OWNER TO invsys_app;
