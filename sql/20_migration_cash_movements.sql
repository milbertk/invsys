-- =====================================================================
-- invsys — cash pickups, cash added and "only assigned users" (2026-12-07,
-- invsys #33). Run in the INVSYS database AFTER 19, connected as
-- invsys_app (the table must belong to invsys_app: see SETUP_README §2,
-- "Rights check"). Safe to run twice. Run it as a script (DBeaver: Alt+X,
-- or psql -v ON_ERROR_STOP=1 -f).
--
--   tbl_inv_cash_movement   money that leaves or enters the drawer during a
--       shift without a document:
--         PICKUP  cash taken to the safe / main cash (a "cash pickup",
--                 "retiro parcial"): the expected cash goes down
--         ADD     cash added to the drawer (coins for change): it goes up
--       A movement is never deleted: an owner or a manager cancels it with a
--       reason while the shift is open.
--   tbl_inv_company.cash_register_only_assigned   TRUE = a user without
--       registers assigned can not use any register (FALSE = he uses the
--       default one, as before). Owners and managers use every register.
--
-- invsys checks at startup that the table and the column exist: run this
-- script BEFORE starting the new invsys version.
--
-- UNDO (only if needed; the movements are lost):
--   DROP TABLE IF EXISTS public.tbl_inv_cash_movement;
--   ALTER TABLE public.tbl_inv_company DROP COLUMN IF EXISTS cash_register_only_assigned;
-- =====================================================================

CREATE TABLE IF NOT EXISTS public.tbl_inv_cash_movement (
    movement_id      BIGSERIAL     PRIMARY KEY,
    company_id       VARCHAR(100)  NOT NULL
                     REFERENCES public.tbl_inv_company (company_id) ON DELETE CASCADE,
    shift_id         BIGINT        NOT NULL
                     REFERENCES public.tbl_inv_cash_shift (shift_id) ON DELETE RESTRICT,
    cash_register_id BIGINT        NOT NULL
                     REFERENCES public.tbl_inv_cash_register (cash_register_id) ON DELETE RESTRICT,
    movement_type    VARCHAR(10)   NOT NULL,           -- PICKUP | ADD
    currency         VARCHAR(3)    NOT NULL DEFAULT 'CRC',
    amount           NUMERIC(18,5) NOT NULL,
    handed_to        VARCHAR(150),                     -- PICKUP: who took it; ADD: who brought it
    notes            VARCHAR(500),
    status           VARCHAR(10)   NOT NULL DEFAULT 'ACTIVE',
    created_by       VARCHAR(150),                     -- e-mail or name of who saved it
    created_by_id    VARCHAR(128)  NOT NULL,           -- user id of who saved it
    created_at       TIMESTAMPTZ   NOT NULL DEFAULT now(),
    cancelled_by     VARCHAR(150),
    cancelled_at     TIMESTAMPTZ,
    cancel_reason    VARCHAR(500),
    CONSTRAINT ck_inv_cash_movement_type     CHECK (movement_type IN ('PICKUP', 'ADD')),
    CONSTRAINT ck_inv_cash_movement_currency CHECK (currency IN ('CRC', 'USD')),
    CONSTRAINT ck_inv_cash_movement_amount   CHECK (amount > 0),
    CONSTRAINT ck_inv_cash_movement_status   CHECK (
        (status = 'ACTIVE' AND cancelled_at IS NULL) OR
        (status = 'CANCELLED' AND cancelled_at IS NOT NULL AND cancel_reason IS NOT NULL))
);

ALTER TABLE public.tbl_inv_cash_movement OWNER TO invsys_app;

CREATE INDEX IF NOT EXISTS ix_inv_cash_movement_shift
    ON public.tbl_inv_cash_movement (shift_id);
CREATE INDEX IF NOT EXISTS ix_inv_cash_movement_day
    ON public.tbl_inv_cash_movement (company_id, created_at);

ALTER TABLE public.tbl_inv_company
    ADD COLUMN IF NOT EXISTS cash_register_only_assigned BOOLEAN NOT NULL DEFAULT FALSE;

-- Check:
--   SELECT company_id, cash_register_only_assigned FROM public.tbl_inv_company;
--   SELECT tableowner FROM pg_tables WHERE tablename = 'tbl_inv_cash_movement';   -- invsys_app
--   SELECT movement_id, shift_id, movement_type, currency, amount, status, created_at
--   FROM public.tbl_inv_cash_movement ORDER BY movement_id DESC LIMIT 20;
