-- =====================================================================
-- invsys — receiver answers sent to Hacienda (invsys #39, 2026-12-07).
-- Run in the INVSYS database (as invsys_app) AFTER 01 to 23. Safe to run
-- twice. Run it as a script (DBeaver: Alt+X, or psql -v ON_ERROR_STOP=1 -f).
--
-- The answer of the company to a received invoice or note (05 accepted,
-- 06 partially accepted, 07 rejected) becomes a signed MensajeReceptor v4.4
-- with its own consecutive (branch + terminal + 05/06/07 + 10 digits), sent
-- to Hacienda and checked in the background, like the issued documents.
--
--   tbl_inv_received_document  + the VAT credit of the answer (condition,
--                              percent, VAT to credit, expense), the
--                              consecutive, the sending status, the retries.
--   tbl_inv_received_file      + kinds ANSWER_XML (the signed MensajeReceptor)
--                              and ANSWER_HACIENDA_XML (the answer of Hacienda);
--                              kind grows from 12 to 20 characters.
--   tbl_inv_received_event     the history of each received document
--                              (answer saved, sent, accepted, rejected...).
--
-- invsys checks at startup that these columns and the table exist: run this
-- script BEFORE starting the new invsys version.
--
-- UNDO (only if needed; the answers already sent stay sent at Hacienda):
--   DROP TABLE IF EXISTS public.tbl_inv_received_event;
--   DROP INDEX IF EXISTS public.ix_inv_received_answer_due;
--   DELETE FROM public.tbl_inv_received_file WHERE kind IN ('ANSWER_XML', 'ANSWER_HACIENDA_XML');
--   ALTER TABLE public.tbl_inv_received_file DROP CONSTRAINT IF EXISTS ck_inv_received_file_kind;
--   ALTER TABLE public.tbl_inv_received_file ADD CONSTRAINT ck_inv_received_file_kind
--       CHECK (kind IN ('DOCUMENT_XML', 'HACIENDA_XML', 'PDF'));
--   ALTER TABLE public.tbl_inv_received_file ALTER COLUMN kind TYPE VARCHAR(12);
--   ALTER TABLE public.tbl_inv_received_document
--       DROP CONSTRAINT IF EXISTS ck_inv_received_answer_status,
--       DROP CONSTRAINT IF EXISTS ck_inv_received_answer_consecutive,
--       DROP CONSTRAINT IF EXISTS ck_inv_received_credit_percent,
--       DROP CONSTRAINT IF EXISTS ck_inv_received_credit_amounts,
--       DROP COLUMN IF EXISTS answer_credit_percent, DROP COLUMN IF EXISTS answer_credit_tax,
--       DROP COLUMN IF EXISTS answer_expense, DROP COLUMN IF EXISTS answer_activity_code,
--       DROP COLUMN IF EXISTS answer_consecutive, DROP COLUMN IF EXISTS answer_issued_at,
--       DROP COLUMN IF EXISTS answer_environment, DROP COLUMN IF EXISTS answer_hacienda_status,
--       DROP COLUMN IF EXISTS answer_hacienda_detail, DROP COLUMN IF EXISTS answer_send_attempts,
--       DROP COLUMN IF EXISTS answer_next_attempt_at, DROP COLUMN IF EXISTS answer_last_error,
--       DROP COLUMN IF EXISTS answer_sent_at;
-- =====================================================================


-- 1. The answer and its sending ------------------------------------------
ALTER TABLE public.tbl_inv_received_document
    ADD COLUMN IF NOT EXISTS answer_credit_percent  NUMERIC(9,5),               -- % of the VAT credited (conditions 02 and 05)
    ADD COLUMN IF NOT EXISTS answer_credit_tax      NUMERIC(18,5),              -- MontoTotalImpuestoAcreditar
    ADD COLUMN IF NOT EXISTS answer_expense         NUMERIC(18,5),              -- MontoTotalDeGastoAplicable
    ADD COLUMN IF NOT EXISTS answer_activity_code   VARCHAR(6),                 -- CodigoActividad of the company
    ADD COLUMN IF NOT EXISTS answer_consecutive     VARCHAR(20),                -- NumeroConsecutivoReceptor
    ADD COLUMN IF NOT EXISTS answer_issued_at       TIMESTAMPTZ,                -- FechaEmisionDoc of the answer
    ADD COLUMN IF NOT EXISTS answer_environment     VARCHAR(12),                -- SANDBOX | PRODUCTION when it was sent
    ADD COLUMN IF NOT EXISTS answer_hacienda_status VARCHAR(12) NOT NULL DEFAULT 'NOT_SENT',
                                                                                -- NOT_SENT | SENT | PROCESSING | ACCEPTED | REJECTED | ERROR
    ADD COLUMN IF NOT EXISTS answer_hacienda_detail VARCHAR(1000),              -- DetalleMensaje of Hacienda
    ADD COLUMN IF NOT EXISTS answer_send_attempts   INTEGER     NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS answer_next_attempt_at TIMESTAMPTZ,                -- the background sender looks at it then
    ADD COLUMN IF NOT EXISTS answer_last_error      VARCHAR(500),
    ADD COLUMN IF NOT EXISTS answer_sent_at         TIMESTAMPTZ;

ALTER TABLE public.tbl_inv_received_document DROP CONSTRAINT IF EXISTS ck_inv_received_answer_status;
ALTER TABLE public.tbl_inv_received_document ADD CONSTRAINT ck_inv_received_answer_status CHECK (
    answer_hacienda_status IN ('NOT_SENT', 'SENT', 'PROCESSING', 'ACCEPTED', 'REJECTED', 'ERROR'));

ALTER TABLE public.tbl_inv_received_document DROP CONSTRAINT IF EXISTS ck_inv_received_answer_consecutive;
ALTER TABLE public.tbl_inv_received_document ADD CONSTRAINT ck_inv_received_answer_consecutive CHECK (
    answer_consecutive IS NULL OR answer_consecutive ~ '^[0-9]{20}$');

ALTER TABLE public.tbl_inv_received_document DROP CONSTRAINT IF EXISTS ck_inv_received_credit_percent;
ALTER TABLE public.tbl_inv_received_document ADD CONSTRAINT ck_inv_received_credit_percent CHECK (
    answer_credit_percent IS NULL OR (answer_credit_percent >= 0 AND answer_credit_percent <= 100));

ALTER TABLE public.tbl_inv_received_document DROP CONSTRAINT IF EXISTS ck_inv_received_credit_amounts;
ALTER TABLE public.tbl_inv_received_document ADD CONSTRAINT ck_inv_received_credit_amounts CHECK (
    (answer_credit_tax IS NULL OR answer_credit_tax >= 0) AND (answer_expense IS NULL OR answer_expense >= 0));

-- One consecutive belongs to one answer of the company.
CREATE UNIQUE INDEX IF NOT EXISTS ux_inv_received_answer_consecutive
    ON public.tbl_inv_received_document (company_id, answer_consecutive)
    WHERE answer_consecutive IS NOT NULL;

-- The background sender finds the answers to send or to check.
CREATE INDEX IF NOT EXISTS ix_inv_received_answer_due
    ON public.tbl_inv_received_document (answer_next_attempt_at)
    WHERE answer_next_attempt_at IS NOT NULL;


-- 2. The signed answer and the answer of Hacienda as files -----------------
-- (the kind was VARCHAR(12); ANSWER_HACIENDA_XML has 19 letters)
ALTER TABLE public.tbl_inv_received_file ALTER COLUMN kind TYPE VARCHAR(20);
ALTER TABLE public.tbl_inv_received_file DROP CONSTRAINT IF EXISTS ck_inv_received_file_kind;
ALTER TABLE public.tbl_inv_received_file ADD CONSTRAINT ck_inv_received_file_kind CHECK (
    kind IN ('DOCUMENT_XML', 'HACIENDA_XML', 'PDF', 'ANSWER_XML', 'ANSWER_HACIENDA_XML'));


-- 3. History of each received document -----------------------------------
CREATE TABLE IF NOT EXISTS public.tbl_inv_received_event (
    event_id           BIGSERIAL     PRIMARY KEY,
    received_id        BIGINT        NOT NULL
                       REFERENCES public.tbl_inv_received_document (received_id) ON DELETE CASCADE,
    event_type         VARCHAR(30)   NOT NULL,     -- ANSWER_SAVED | ANSWER_SUBMITTED | ANSWER_SENT | ANSWER_ACCEPTED ...
    detail             VARCHAR(1000),
    user_id            VARCHAR(128),               -- NULL = the background sender
    created_at         TIMESTAMPTZ   NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS ix_inv_received_event_document
    ON public.tbl_inv_received_event (received_id, event_id);


-- Every table belongs to the invsys user.
ALTER TABLE public.tbl_inv_received_event OWNER TO invsys_app;   -- also moves the BIGSERIAL sequence

-- Check:
--   SELECT document_key, answer_message_type, answer_tax_credit, answer_credit_tax, answer_expense,
--          answer_consecutive, answer_hacienda_status, answer_last_error, answer_next_attempt_at
--   FROM public.tbl_inv_received_document WHERE answer_sent ORDER BY answered_at DESC;
