-- =====================================================================
-- invsys — point of sale v1 (2026-12-05, invsys #28). Run in the INVSYS
-- database (as invsys_app) AFTER 17. Safe to run twice. Run it as a script
-- (DBeaver: Alt+X, or psql -v ON_ERROR_STOP=1 -f).
--
--   tbl_inv_company.pos_ticket_output   what the point of sale does after a sale:
--       PRINT_80MM  print the ticket on an 80 mm printer (browser print)
--       PDF_EMAIL   no printer: show the PDF; the customer gets the e-mail
--                   (after Hacienda accepts an electronic document)
--   tbl_inv_product.pos_quick            the product has a quick button on the
--                                        point of sale screen
--
-- invsys checks at startup that these columns exist: run this script BEFORE
-- starting the new invsys version.
--
-- UNDO (only if needed):
--   ALTER TABLE public.tbl_inv_product DROP COLUMN IF EXISTS pos_quick;
--   ALTER TABLE public.tbl_inv_company DROP COLUMN IF EXISTS pos_ticket_output;
-- =====================================================================

ALTER TABLE public.tbl_inv_company
    ADD COLUMN IF NOT EXISTS pos_ticket_output VARCHAR(12) NOT NULL DEFAULT 'PRINT_80MM';

DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'ck_inv_company_pos_ticket_output') THEN
        ALTER TABLE public.tbl_inv_company
            ADD CONSTRAINT ck_inv_company_pos_ticket_output CHECK (pos_ticket_output IN ('PRINT_80MM', 'PDF_EMAIL'));
    END IF;
END $$;

ALTER TABLE public.tbl_inv_product
    ADD COLUMN IF NOT EXISTS pos_quick BOOLEAN NOT NULL DEFAULT FALSE;

CREATE INDEX IF NOT EXISTS ix_inv_product_pos_quick
    ON public.tbl_inv_product (company_id) WHERE pos_quick;

-- Check:
--   SELECT company_id, pos_ticket_output FROM public.tbl_inv_company;
--   SELECT code, description, pos_quick FROM public.tbl_inv_product WHERE pos_quick ORDER BY description;
