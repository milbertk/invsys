-- =====================================================================
-- invsys — accepted items of the answer to a received document
-- (2026-12-02, invsys #20). Run in the INVSYS database (as invsys_app)
-- AFTER 11. Safe to run twice. Run it as a script (DBeaver: Alt+X, or
-- psql -v ON_ERROR_STOP=1 -f).
--
-- A partial acceptance (06) chooses the items of the supplier document it
-- accepts (lines and other charges of the XML), each with a quantity or a
-- percent; the accepted amount and tax of each item are calculated by
-- invsys with the item's own tax. Their sums are the totals of sql/11.
--   05 accepted  -> every item at 100 %
--   06 partial   -> the chosen items
--   07 rejected  -> no items
-- A copy of each item (amount, tax, rate) is kept for the reports of fiscal
-- credits by tax rate. Amounts in the currency of the document.
--
-- invsys checks at startup that this table exists: run this script BEFORE
-- starting the new invsys version.
--
-- UNDO (only if needed; the accepted items are lost):
--   DROP TABLE IF EXISTS public.tbl_inv_received_answer_line;
-- =====================================================================

CREATE TABLE IF NOT EXISTS public.tbl_inv_received_answer_line (
    received_id        BIGINT        NOT NULL
                       REFERENCES public.tbl_inv_received_document (received_id) ON DELETE CASCADE,
    line_kind          VARCHAR(6)    NOT NULL,          -- LINE (LineaDetalle) | CHARGE (OtrosCargos)
    line_number        INTEGER       NOT NULL,          -- NumeroLinea (charges: 1, 2... in order)
    code               VARCHAR(60),                     -- CABYS / Codigo (charges: TipoDocumento)
    description        VARCHAR(400)  NOT NULL DEFAULT '',
    unit               VARCHAR(20),
    quantity           NUMERIC(18,5),                   -- quantity of the item in the document
    line_amount        NUMERIC(18,5) NOT NULL,          -- without tax, after discounts
    tax_code           VARCHAR(4),                      -- 01 = IVA
    tax_rate_code      VARCHAR(4),                      -- CodigoTarifa / CodigoTarifaIVA
    tax_rate           NUMERIC(9,5),                    -- percent (13, 4, 2, 1, 0...)
    line_tax           NUMERIC(18,5) NOT NULL DEFAULT 0, -- net tax of the item
    accepted_percent   NUMERIC(9,5)  NOT NULL,
    accepted_quantity  NUMERIC(18,5),
    accepted_amount    NUMERIC(18,5) NOT NULL,          -- accepted part of line_amount
    accepted_tax       NUMERIC(18,5) NOT NULL,          -- accepted part of line_tax
    created_at         TIMESTAMPTZ   NOT NULL DEFAULT now(),
    CONSTRAINT pk_inv_received_answer_line PRIMARY KEY (received_id, line_kind, line_number),
    CONSTRAINT ck_inv_received_answer_line_kind CHECK (line_kind IN ('LINE', 'CHARGE')),
    CONSTRAINT ck_inv_received_answer_line_number CHECK (line_number > 0),
    CONSTRAINT ck_inv_received_answer_line_percent CHECK (accepted_percent > 0 AND accepted_percent <= 100),
    CONSTRAINT ck_inv_received_answer_line_amounts CHECK (
        line_amount >= 0 AND line_tax >= 0 AND accepted_amount >= 0 AND accepted_tax >= 0
        AND accepted_amount <= line_amount AND accepted_tax <= line_tax)
);

ALTER TABLE public.tbl_inv_received_answer_line OWNER TO invsys_app;

-- Check:
--   SELECT d.document_key, d.issuer_name, d.status, l.line_kind, l.line_number, l.description,
--          l.tax_rate, l.line_amount, l.line_tax, l.accepted_percent, l.accepted_amount, l.accepted_tax
--   FROM public.tbl_inv_received_answer_line l
--   JOIN public.tbl_inv_received_document d USING (received_id)
--   ORDER BY d.answered_at DESC, l.line_kind, l.line_number;
