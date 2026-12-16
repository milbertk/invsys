-- =====================================================================
-- invsys — sending the electronic documents to Hacienda and e-mailing them
-- to the customer (2026-12-03, invsys #24). Run in the INVSYS database (as
-- invsys_app) AFTER 14. Safe to run twice. Run it as a script (DBeaver:
-- Alt+X, or psql -v ON_ERROR_STOP=1 -f).
--
-- After saving, invsys signs the document with the .p12 key of the company,
-- sends it to Hacienda and asks for the answer until it is final (ACCEPTED,
-- REJECTED or ERROR). When it is ACCEPTED, the PDF, the signed XML and the
-- answer of Hacienda are e-mailed to the customer. A background job retries
-- what failed (Hacienda not answering, e-mail server down) with growing waits.
--
--   send_attempts     times invsys tried to send the document
--   next_attempt_at   next automatic step (send, ask the answer or e-mail);
--                     NULL = nothing automatic left (or waiting for "Send now")
--   last_error        why the last try failed (shown on the screen)
--   email_sent_to     addresses of the last e-mail sent with the document
--   email_sent_at     when it was sent
--   email_attempts    e-mails tried (automatic retries stop at 3)
--   email_error       why the last e-mail failed
--
-- Documents saved BEFORE this script keep next_attempt_at = NULL: they are NOT
-- sent automatically (they could be old tests). Open them in Issued documents
-- -> View and press "Send now" when you want to send one.
--
-- invsys checks at startup that these columns exist: run this script BEFORE
-- starting the new invsys version.
--
-- UNDO (only if needed; the sending data is lost, the documents stay):
--   DROP INDEX IF EXISTS public.ix_inv_issued_next_attempt;
--   ALTER TABLE public.tbl_inv_issued_document
--       DROP CONSTRAINT IF EXISTS ck_inv_issued_send_attempts,
--       DROP COLUMN IF EXISTS send_attempts,
--       DROP COLUMN IF EXISTS next_attempt_at,
--       DROP COLUMN IF EXISTS last_error,
--       DROP COLUMN IF EXISTS email_sent_to,
--       DROP COLUMN IF EXISTS email_sent_at,
--       DROP COLUMN IF EXISTS email_attempts,
--       DROP COLUMN IF EXISTS email_error;
-- =====================================================================

ALTER TABLE public.tbl_inv_issued_document
    ADD COLUMN IF NOT EXISTS send_attempts   INTEGER      NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS next_attempt_at TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS last_error      VARCHAR(500),
    ADD COLUMN IF NOT EXISTS email_sent_to   VARCHAR(500),
    ADD COLUMN IF NOT EXISTS email_sent_at   TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS email_attempts  INTEGER      NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS email_error     VARCHAR(500);

ALTER TABLE public.tbl_inv_issued_document DROP CONSTRAINT IF EXISTS ck_inv_issued_send_attempts;
ALTER TABLE public.tbl_inv_issued_document ADD CONSTRAINT ck_inv_issued_send_attempts CHECK (
    send_attempts >= 0 AND email_attempts >= 0);

-- The background job looks for the documents whose next step is due.
CREATE INDEX IF NOT EXISTS ix_inv_issued_next_attempt
    ON public.tbl_inv_issued_document (next_attempt_at) WHERE next_attempt_at IS NOT NULL;

-- Check:
--   SELECT consecutive, document_type, hacienda_status, send_attempts, next_attempt_at,
--          last_error, email_sent_to, email_sent_at, email_error
--   FROM public.tbl_inv_issued_document
--   WHERE electronic
--   ORDER BY issued_id DESC LIMIT 50;
