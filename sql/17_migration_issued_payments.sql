-- =====================================================================
-- invsys — more than one payment method per document (2026-12-05,
-- invsys #27). Run in the INVSYS database (as invsys_app) AFTER 16. Safe to
-- run twice. Run it as a script (DBeaver: Alt+X, or psql -v ON_ERROR_STOP=1 -f).
--
-- Hacienda v4.4 allows up to 4 MedioPago per document, each with its
-- TipoMedioPago (01 cash, 02 card, 03 check, 04 transfer, 05 collected by
-- third parties, 06 SINPE Móvil, 07 digital platform, 99 others + its text)
-- and its TotalMedioPago (required when there is more than one).
--
--   tbl_inv_issued_payment   the payments of each issued document (1 to 4);
--                            cash may keep what the customer gave and the change
--
-- tbl_inv_issued_document.payment_method stays: it is the FIRST payment (lists,
-- old screens). Every document that already has a payment method gets its one
-- payment for its whole total, so the shift totals see the old documents too.
--
-- invsys checks at startup that this table exists: run this script BEFORE
-- starting the new invsys version.
--
-- UNDO (only if needed; the documents keep their first payment method):
--   DROP TABLE IF EXISTS public.tbl_inv_issued_payment;
-- =====================================================================

CREATE TABLE IF NOT EXISTS public.tbl_inv_issued_payment (
    issued_id            BIGINT        NOT NULL
                         REFERENCES public.tbl_inv_issued_document (issued_id) ON DELETE CASCADE,
    payment_number       SMALLINT      NOT NULL,           -- 1 to 4, XML order
    payment_method       VARCHAR(2)    NOT NULL,           -- TipoMedioPago
    payment_method_other VARCHAR(100),                     -- MedioPagoOtros (99)
    amount               NUMERIC(18,5) NOT NULL,           -- TotalMedioPago (document currency)
    cash_received        NUMERIC(18,5),                    -- cash only: what the customer gave
    change_given         NUMERIC(18,5),                    -- cash only: cash_received - amount
    PRIMARY KEY (issued_id, payment_number),
    CONSTRAINT ck_inv_issued_payment_number CHECK (payment_number BETWEEN 1 AND 4),
    CONSTRAINT ck_inv_issued_payment_method CHECK (payment_method IN ('01', '02', '03', '04', '05', '06', '07', '99')),
    CONSTRAINT ck_inv_issued_payment_other  CHECK (payment_method <> '99' OR length(payment_method_other) BETWEEN 3 AND 100),
    CONSTRAINT ck_inv_issued_payment_amount CHECK (amount >= 0),
    CONSTRAINT ck_inv_issued_payment_cash   CHECK (
        (cash_received IS NULL AND change_given IS NULL) OR
        (payment_method = '01' AND cash_received >= amount AND change_given = cash_received - amount))
);

CREATE INDEX IF NOT EXISTS ix_inv_issued_payment_method
    ON public.tbl_inv_issued_payment (payment_method);

-- The documents issued before: one payment for the whole total.
INSERT INTO public.tbl_inv_issued_payment (issued_id, payment_number, payment_method, payment_method_other, amount)
SELECT d.issued_id, 1, d.payment_method,
       CASE WHEN d.payment_method = '99' THEN
            CASE WHEN length(btrim(d.payment_method_other)) BETWEEN 3 AND 100 THEN btrim(d.payment_method_other) ELSE 'Otros' END
       END,
       d.total
FROM public.tbl_inv_issued_document d
WHERE d.payment_method IN ('01', '02', '03', '04', '05', '06', '07', '99')
  AND NOT EXISTS (SELECT 1 FROM public.tbl_inv_issued_payment p WHERE p.issued_id = d.issued_id);

ALTER TABLE public.tbl_inv_issued_payment OWNER TO invsys_app;

-- Check:
--   SELECT d.consecutive, d.total, p.payment_number, p.payment_method, p.amount, p.cash_received, p.change_given
--   FROM public.tbl_inv_issued_document d JOIN public.tbl_inv_issued_payment p ON p.issued_id = d.issued_id
--   ORDER BY d.issued_id DESC, p.payment_number LIMIT 20;
