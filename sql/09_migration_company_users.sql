-- =====================================================================
-- invsys — local company users + their invoicing permissions
-- (2026-11-30, invsys #14). Run in the INVSYS database (as invsys_app)
-- AFTER 01 to 08. Safe to run twice. Run it as a script (DBeaver: Alt+X, or
-- psql -v ON_ERROR_STOP=1 -f).
--
--   tbl_inv_company_user             the AlephK members that invsys knows for
--                                    a company (a local copy for control).
--   tbl_inv_company_user_permission  the invsys options (INV_*) of each one.
--
-- Rules (same idea as AlephTelos / shao tbl_company_user):
--   * The members, their names and their ROLE come from AlephK (usersAK:
--     company_users, usfirebasedata, companies.owner_firebase_uid).
--   * OWNER and MANAGER always have every option. When one of them enters
--     the company in invsys, he is added here (if missing) or only checked
--     (role / name / email refreshed when they changed).
--   * Other users need permissions: the owner or a manager gives them in
--     the Permissions screen; saving adds the user here.
--   * The role is refreshed from AlephK whenever invsys reads it; a member
--     removed from the company in AlephK is marked active = FALSE.
--   * Only OWNER / MANAGER manage permissions (the "Permissions" option is
--     never given to a user).
--
-- invsys checks at startup that both tables exist: run this script BEFORE
-- starting the new invsys version.
--
-- UNDO (only if needed; deletes the permissions given):
--   DROP TABLE IF EXISTS public.tbl_inv_company_user_permission;
--   DROP TABLE IF EXISTS public.tbl_inv_company_user;
-- =====================================================================


CREATE TABLE IF NOT EXISTS public.tbl_inv_company_user (
    company_user_id    BIGSERIAL     PRIMARY KEY,
    company_id         VARCHAR(100)  NOT NULL
                       REFERENCES public.tbl_inv_company (company_id) ON DELETE CASCADE,
    user_id            VARCHAR(128)  NOT NULL,                      -- AlephK user (Firebase uid)
    email              VARCHAR(200),                                -- copy from AlephK
    display_name       VARCHAR(200),                                -- copy from AlephK
    role               VARCHAR(40)   NOT NULL,                      -- copy of the AlephK role (OWNER, MANAGER, USER, ...)
    active             BOOLEAN       NOT NULL DEFAULT TRUE,         -- FALSE = no longer a member in AlephK
    created_by_user_id VARCHAR(128),                                -- who added him (NULL = added on his own entry)
    last_synced_at     TIMESTAMPTZ   NOT NULL DEFAULT now(),        -- last check against AlephK
    created_at         TIMESTAMPTZ   NOT NULL DEFAULT now(),
    updated_at         TIMESTAMPTZ   NOT NULL DEFAULT now(),
    CONSTRAINT ux_inv_company_user  UNIQUE (company_id, user_id),
    CONSTRAINT ck_inv_company_user_id   CHECK (btrim(user_id) <> ''),
    CONSTRAINT ck_inv_company_user_role CHECK (btrim(role) <> '')
);

CREATE INDEX IF NOT EXISTS ix_inv_company_user_company
    ON public.tbl_inv_company_user (company_id, active);


CREATE TABLE IF NOT EXISTS public.tbl_inv_company_user_permission (
    company_user_id    BIGINT        NOT NULL
                       REFERENCES public.tbl_inv_company_user (company_user_id) ON DELETE CASCADE,
    permission_code    VARCHAR(60)   NOT NULL,                      -- INV_*_ACCESS (menu key)
    granted_by_user_id VARCHAR(128),                                -- owner / manager who gave it
    created_at         TIMESTAMPTZ   NOT NULL DEFAULT now(),
    CONSTRAINT pk_inv_company_user_permission PRIMARY KEY (company_user_id, permission_code),
    CONSTRAINT ck_inv_permission_code CHECK (permission_code ~ '^INV_[A-Z_]{3,56}$')
);


-- Both tables belong to the invsys user.
ALTER TABLE public.tbl_inv_company_user OWNER TO invsys_app;
ALTER TABLE public.tbl_inv_company_user_permission OWNER TO invsys_app;

-- Check:
--   SELECT u.company_id, u.email, u.role, u.active, array_agg(p.permission_code ORDER BY p.permission_code) AS options
--   FROM public.tbl_inv_company_user u
--   LEFT JOIN public.tbl_inv_company_user_permission p ON p.company_user_id = u.company_user_id
--   GROUP BY u.company_user_id ORDER BY u.company_id, u.email;
