-- =====================================================================
-- invsys — fiscal credits (invsys #40, 2026-12-07). Run in the INVSYS
-- database (as invsys_app) AFTER 01 to 24. Safe to run twice. Run it as a
-- script (DBeaver: Alt+X, or psql -v ON_ERROR_STOP=1 -f).
--
-- The VAT credit of the purchases is taken from the answers the company
-- sends to Hacienda (invsys #39). A company that sells taxed and exempt
-- goods takes only a part of the VAT of its purchases as credit: the
-- proportionality percent (prorrata) its accountant calculates each year.
--
--   tbl_inv_company.vat_proportionality_percent   the % used by default for
--                                                 condition 05 (proportionality)
--   tbl_inv_company.vat_proportionality_year      the year of that percent
--
-- invsys checks at startup that these columns exist: run this script BEFORE
-- starting the new invsys version.
--
-- UNDO (only if needed):
--   ALTER TABLE public.tbl_inv_company
--       DROP CONSTRAINT IF EXISTS ck_inv_company_vat_proportionality,
--       DROP COLUMN IF EXISTS vat_proportionality_percent,
--       DROP COLUMN IF EXISTS vat_proportionality_year;
-- =====================================================================

ALTER TABLE public.tbl_inv_company
    ADD COLUMN IF NOT EXISTS vat_proportionality_percent NUMERIC(9,5),
    ADD COLUMN IF NOT EXISTS vat_proportionality_year    SMALLINT;

ALTER TABLE public.tbl_inv_company DROP CONSTRAINT IF EXISTS ck_inv_company_vat_proportionality;
ALTER TABLE public.tbl_inv_company ADD CONSTRAINT ck_inv_company_vat_proportionality CHECK (
    (vat_proportionality_percent IS NULL OR (vat_proportionality_percent >= 0 AND vat_proportionality_percent <= 100))
    AND (vat_proportionality_year IS NULL OR (vat_proportionality_year >= 2019 AND vat_proportionality_year <= 2100)));

-- Check:
--   SELECT company_id, vat_proportionality_percent, vat_proportionality_year FROM public.tbl_inv_company;
