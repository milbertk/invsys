-- =====================================================================
-- invsys — types of other charges in the database (2026-11-28, invsys #12).
-- Run in the INVSYS database (as invsys_app) AFTER 01 to 07.
-- Safe to run twice. Run it as a script (DBeaver: Alt+X, or psql -v ON_ERROR_STOP=1 -f).
--
--   tbl_inv_other_charge_type  the types of other charges (Hacienda v4.4
--                              TipoDocumentoOC). Before this script the 11
--                              codes were written in the code (backend +
--                              screen) and in a CHECK of tbl_inv_other_charge.
--
-- There is NO maintenance screen: the types change very rarely, so they are
-- changed with SQL (examples at the end). invsys reads the table again every
-- 5 minutes (or at restart), so a change is seen without a new version.
--
-- Columns that turn on special rules (the rules themselves stay in the code):
--   fixed_rate         a fixed % (06 = 10): the charge is always that %.
--   needs_type_name    the charge needs the type name (99 = TipoDocumentoOTROS).
--   needs_third_party  the charge needs the third party ID + name (04).
--   status             ACTIVE | INACTIVE (INACTIVE = not offered for new or
--                      edited charges; charges that already use it keep it).
-- A new Hacienda code that needs a NEW kind of rule still needs a code change.
--
-- What this script also does:
--   * removes the CHECK ck_inv_charge_type of tbl_inv_other_charge (it had the
--     11 codes written) and adds the foreign key fk_inv_other_charge_type, so a
--     charge can only use a type of this table and a used type cannot be
--     deleted (set it INACTIVE instead).
--
-- invsys checks at startup that this table exists: run this script BEFORE
-- starting the new invsys version.
--
-- UNDO (only if needed; the charges are kept):
--   ALTER TABLE public.tbl_inv_other_charge DROP CONSTRAINT IF EXISTS fk_inv_other_charge_type;
--   ALTER TABLE public.tbl_inv_other_charge ADD CONSTRAINT ck_inv_charge_type
--       CHECK (charge_type IN ('01','02','03','04','05','06','07','08','09','10','99'));
--   DROP TABLE IF EXISTS public.tbl_inv_other_charge_type;
-- =====================================================================


CREATE TABLE IF NOT EXISTS public.tbl_inv_other_charge_type (
    type_code          VARCHAR(2)    PRIMARY KEY,                    -- TipoDocumentoOC (2 digits)
    name_es            VARCHAR(150)  NOT NULL,                       -- name in Spanish (Hacienda's name)
    name_en            VARCHAR(150)  NOT NULL,                       -- name in English
    fixed_rate         NUMERIC(9,5),                                 -- fixed %, e.g. 10 for 06 (NULL = free)
    needs_type_name    BOOLEAN       NOT NULL DEFAULT FALSE,         -- 99: TipoDocumentoOTROS required
    needs_third_party  BOOLEAN       NOT NULL DEFAULT FALSE,         -- 04: IdentificacionTercero + NombreTercero
    sort_order         INTEGER       NOT NULL DEFAULT 100,           -- order in the screens (lower first)
    status             VARCHAR(10)   NOT NULL DEFAULT 'ACTIVE',      -- ACTIVE | INACTIVE
    created_at         TIMESTAMPTZ   NOT NULL DEFAULT now(),
    updated_at         TIMESTAMPTZ   NOT NULL DEFAULT now(),
    CONSTRAINT ck_inv_charge_type_code    CHECK (type_code ~ '^[0-9]{2}$'),
    CONSTRAINT ck_inv_charge_type_name_es CHECK (btrim(name_es) <> ''),
    CONSTRAINT ck_inv_charge_type_name_en CHECK (btrim(name_en) <> ''),
    CONSTRAINT ck_inv_charge_type_rate    CHECK (fixed_rate IS NULL OR (fixed_rate > 0 AND fixed_rate <= 100)),
    CONSTRAINT ck_inv_charge_type_status  CHECK (status IN ('ACTIVE', 'INACTIVE'))
);

-- The 11 codes of Hacienda v4.4 (same list the code had). ON CONFLICT DO
-- NOTHING: running the script again never overwrites a change you made.
INSERT INTO public.tbl_inv_other_charge_type
    (type_code, name_es, name_en, fixed_rate, needs_type_name, needs_third_party, sort_order)
VALUES
    ('06', 'Impuesto de servicio 10%',                               'Service charge 10%',                   10,   FALSE, FALSE, 10),
    ('01', 'Contribución parafiscal',                                'Parafiscal contribution',              NULL, FALSE, FALSE, 20),
    ('02', 'Timbre de la Cruz Roja',                                 'Red Cross stamp',                      NULL, FALSE, FALSE, 30),
    ('03', 'Timbre de Benemérito Cuerpo de Bomberos de Costa Rica',  'Costa Rica Fire Department stamp',     NULL, FALSE, FALSE, 40),
    ('04', 'Cobro de un tercero',                                    'Charge collected for a third party',   NULL, FALSE, TRUE,  50),
    ('05', 'Costos de exportación',                                  'Export costs',                         NULL, FALSE, FALSE, 60),
    ('07', 'Timbre de Colegios Profesionales',                       'Professional associations stamp',      NULL, FALSE, FALSE, 70),
    ('08', 'Depósitos de garantía',                                  'Guarantee deposits',                   NULL, FALSE, FALSE, 80),
    ('09', 'Multas o penalizaciones',                                'Fines or penalties',                   NULL, FALSE, FALSE, 90),
    ('10', 'Intereses moratorios',                                   'Late payment interest',                NULL, FALSE, FALSE, 100),
    ('99', 'Otros cargos',                                           'Other charges',                        NULL, TRUE,  FALSE, 990)
ON CONFLICT (type_code) DO NOTHING;

-- The charges now point to this table (the CHECK with the 11 codes goes away).
ALTER TABLE public.tbl_inv_other_charge DROP CONSTRAINT IF EXISTS ck_inv_charge_type;
DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint
        WHERE conname = 'fk_inv_other_charge_type'
          AND conrelid = 'public.tbl_inv_other_charge'::regclass
    ) THEN
        ALTER TABLE public.tbl_inv_other_charge
            ADD CONSTRAINT fk_inv_other_charge_type
            FOREIGN KEY (charge_type) REFERENCES public.tbl_inv_other_charge_type (type_code)
            ON UPDATE CASCADE ON DELETE RESTRICT;
    END IF;
END $$;

-- The table belongs to the invsys user.
ALTER TABLE public.tbl_inv_other_charge_type OWNER TO invsys_app;

-- Check:
--   SELECT type_code, name_es, fixed_rate, needs_type_name, needs_third_party, sort_order, status
--   FROM public.tbl_inv_other_charge_type ORDER BY sort_order, type_code;
--
-- Examples (no screen; seen by invsys within 5 minutes):
--   Rename:      UPDATE public.tbl_inv_other_charge_type
--                SET name_es = 'Nuevo nombre', name_en = 'New name', updated_at = now()
--                WHERE type_code = '07';
--   Hide:        UPDATE public.tbl_inv_other_charge_type
--                SET status = 'INACTIVE', updated_at = now() WHERE type_code = '08';
--   New code:    INSERT INTO public.tbl_inv_other_charge_type
--                    (type_code, name_es, name_en, sort_order)
--                VALUES ('11', 'Nombre en español', 'Name in English', 110);
