-- =====================================================================
-- invsys — accepted amounts of the answer to a received document
-- (2026-12-02, invsys #19). Run in the INVSYS database (as invsys_app)
-- AFTER 10. Safe to run twice. Run it as a script (DBeaver: Alt+X, or
-- psql -v ON_ERROR_STOP=1 -f).
--
-- When the company answers a supplier document (Receiver messages):
--   05 accepted            -> the full amounts of the document are saved
--   06 partially accepted  -> the user types the accepted amount (without tax)
--                             and the accepted tax; total = amount + tax
--   07 rejected            -> no amounts (NULL)
-- The amounts are in the currency of the document (currency / exchange_rate
-- of the same row). They are the base for the fiscal credits later, and for
-- the receiver message sent to Hacienda when that is built.
--
-- Answers 05 saved before this script get their full amounts here. Answers
-- 06 saved before have no amounts: the screen asks to answer them again.
--
-- invsys checks at startup that these columns exist: run this script BEFORE
-- starting the new invsys version.
--
-- UNDO (only if needed; the amounts are lost):
--   ALTER TABLE public.tbl_inv_received_document
--       DROP CONSTRAINT IF EXISTS ck_inv_received_accepted,
--       DROP COLUMN IF EXISTS answer_accepted_amount,
--       DROP COLUMN IF EXISTS answer_accepted_tax,
--       DROP COLUMN IF EXISTS answer_accepted_total;
-- =====================================================================

ALTER TABLE public.tbl_inv_received_document
    ADD COLUMN IF NOT EXISTS answer_accepted_amount NUMERIC(18,5),   -- accepted amount without tax
    ADD COLUMN IF NOT EXISTS answer_accepted_tax    NUMERIC(18,5),   -- accepted tax (VAT to credit)
    ADD COLUMN IF NOT EXISTS answer_accepted_total  NUMERIC(18,5);   -- amount + tax

-- Not negative, and total = amount + tax (all three, or none).
ALTER TABLE public.tbl_inv_received_document DROP CONSTRAINT IF EXISTS ck_inv_received_accepted;
ALTER TABLE public.tbl_inv_received_document ADD CONSTRAINT ck_inv_received_accepted CHECK (
    (answer_accepted_amount IS NULL AND answer_accepted_tax IS NULL AND answer_accepted_total IS NULL)
    OR (answer_accepted_amount >= 0 AND answer_accepted_tax >= 0
        AND answer_accepted_total = answer_accepted_amount + answer_accepted_tax)
);

-- Answers 05 already saved: the full amounts of the document.
UPDATE public.tbl_inv_received_document
SET answer_accepted_amount = total - COALESCE(total_tax, 0),
    answer_accepted_tax    = COALESCE(total_tax, 0),
    answer_accepted_total  = total
WHERE answer_message_type = '05'
  AND answer_accepted_total IS NULL
  AND total IS NOT NULL
  AND total >= COALESCE(total_tax, 0)
  AND COALESCE(total_tax, 0) >= 0;

-- Check:
--   SELECT document_key, issuer_name, currency, total_tax, total, status,
--          answer_accepted_amount, answer_accepted_tax, answer_accepted_total
--   FROM public.tbl_inv_received_document
--   WHERE status IN ('ACCEPTED', 'PARTIAL') ORDER BY answered_at DESC;
