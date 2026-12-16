-- =====================================================================
-- invsys — received documents (Receiver messages screen) + the mailbox of
-- each company (2026-11-30, invsys #15). Run in the INVSYS database (as
-- invsys_app) AFTER 01 to 09. Safe to run twice. Run it as a script
-- (DBeaver: Alt+X, or psql -v ON_ERROR_STOP=1 -f).
--
--   tbl_inv_mailbox_config      how each company receives the invoices of
--                               its suppliers: OFF, OWN (its own mailbox,
--                               IMAP or POP3) or ALEPHK (the shared AlephK
--                               mailbox, configured in the invsys .env).
--   tbl_inv_mailbox_state       what invsys already read in each mailbox
--                               (IMAP: last UID) + the last check result.
--   tbl_inv_received_email      every e-mail read (once): subject, sender,
--                               result. Never deleted or marked in the mailbox.
--   tbl_inv_received_document   the electronic documents received (one per
--                               company + key), with the answer of the company.
--   tbl_inv_received_file       the files of each document: the supplier XML,
--                               the Hacienda answer XML and the PDF. The PDF
--                               content is removed after INVSYS_RECEIVED_PDF_DAYS
--                               (default 30); the XML files are kept.
--
-- invsys checks at startup that these tables exist: run this script BEFORE
-- starting the new invsys version.
--
-- UNDO (only if needed; deletes every received document and file):
--   DROP TABLE IF EXISTS public.tbl_inv_received_file;
--   DROP TABLE IF EXISTS public.tbl_inv_received_document;
--   DROP TABLE IF EXISTS public.tbl_inv_received_email;
--   DROP TABLE IF EXISTS public.tbl_inv_mailbox_state;
--   DROP TABLE IF EXISTS public.tbl_inv_mailbox_config;
-- =====================================================================


-- 1. Mailbox of each company --------------------------------------------
CREATE TABLE IF NOT EXISTS public.tbl_inv_mailbox_config (
    company_id         VARCHAR(100)  PRIMARY KEY
                       REFERENCES public.tbl_inv_company (company_id) ON DELETE CASCADE,
    mode               VARCHAR(10)   NOT NULL DEFAULT 'OFF',      -- OFF | OWN | ALEPHK
    protocol           VARCHAR(5)    NOT NULL DEFAULT 'IMAP',     -- IMAP | POP3 (mode OWN)
    host               VARCHAR(200),
    port               INTEGER,
    security           VARCHAR(10)   NOT NULL DEFAULT 'SSL',      -- SSL (TLS from the start) | STARTTLS
    username           VARCHAR(200),
    password_enc       TEXT,                                      -- ENCRYPTED (INVSYS_ENCRYPTION_KEY)
    folder             VARCHAR(200)  NOT NULL DEFAULT 'INBOX',    -- IMAP only
    updated_by_user_id VARCHAR(128),
    created_at         TIMESTAMPTZ   NOT NULL DEFAULT now(),
    updated_at         TIMESTAMPTZ   NOT NULL DEFAULT now(),
    CONSTRAINT ck_inv_mailbox_mode     CHECK (mode IN ('OFF', 'OWN', 'ALEPHK')),
    CONSTRAINT ck_inv_mailbox_protocol CHECK (protocol IN ('IMAP', 'POP3')),
    CONSTRAINT ck_inv_mailbox_security CHECK (security IN ('SSL', 'STARTTLS', 'NONE')),
    CONSTRAINT ck_inv_mailbox_port     CHECK (port IS NULL OR (port BETWEEN 1 AND 65535)),
    CONSTRAINT ck_inv_mailbox_own      CHECK (mode <> 'OWN' OR (host IS NOT NULL AND port IS NOT NULL
                                                               AND username IS NOT NULL AND password_enc IS NOT NULL))
);


-- 2. What was read in each mailbox ---------------------------------------
--    mailbox_key: 'ALEPHK' for the shared mailbox, 'OWN:<company>:<hash of
--    protocol, server, user, folder>' for a company mailbox (new settings =
--    new key = the new mailbox is read from the start).
CREATE TABLE IF NOT EXISTS public.tbl_inv_mailbox_state (
    mailbox_key        VARCHAR(160)  PRIMARY KEY,
    uid_validity       BIGINT,                                    -- IMAP UIDVALIDITY of the folder
    last_uid           BIGINT        NOT NULL DEFAULT 0,          -- IMAP: highest UID already read
    last_check_at      TIMESTAMPTZ,
    last_check_ok      BOOLEAN,
    last_check_message VARCHAR(500),
    last_check_new     INTEGER       NOT NULL DEFAULT 0,          -- documents added by the last check
    updated_at         TIMESTAMPTZ   NOT NULL DEFAULT now()
);


-- 3. E-mails read ---------------------------------------------------------
CREATE TABLE IF NOT EXISTS public.tbl_inv_received_email (
    email_id           BIGSERIAL     PRIMARY KEY,
    mailbox_key        VARCHAR(160)  NOT NULL,
    message_uid        VARCHAR(200)  NOT NULL,                    -- IMAP '<uidvalidity>:<uid>' / POP3 UIDL
    company_id         VARCHAR(100)  REFERENCES public.tbl_inv_company (company_id) ON DELETE CASCADE,
                                                                  -- NULL: shared mailbox, no company found
    message_id         VARCHAR(500),
    from_address       VARCHAR(320),
    subject            VARCHAR(500),
    email_date         TIMESTAMPTZ,
    status             VARCHAR(12)   NOT NULL,                    -- PROCESSED | NO_FILES | SKIPPED | UNMATCHED | ERROR
    note               VARCHAR(500),
    documents_added    INTEGER       NOT NULL DEFAULT 0,
    created_at         TIMESTAMPTZ   NOT NULL DEFAULT now(),
    CONSTRAINT ux_inv_received_email UNIQUE (mailbox_key, message_uid),
    CONSTRAINT ck_inv_received_email_status CHECK (status IN ('PROCESSED', 'NO_FILES', 'SKIPPED', 'UNMATCHED', 'ERROR'))
);

CREATE INDEX IF NOT EXISTS ix_inv_received_email_company
    ON public.tbl_inv_received_email (company_id, created_at DESC);


-- 4. Documents received ----------------------------------------------------
CREATE TABLE IF NOT EXISTS public.tbl_inv_received_document (
    received_id          BIGSERIAL     PRIMARY KEY,
    company_id           VARCHAR(100)  NOT NULL
                         REFERENCES public.tbl_inv_company (company_id) ON DELETE CASCADE,
    document_key         VARCHAR(50)   NOT NULL,                  -- Clave (50 digits)
    document_type        VARCHAR(2),                              -- 01 FE, 02 ND, 03 NC, 04 TE, 09 FEE, 10 REP...
    consecutive          VARCHAR(20),                             -- NumeroConsecutivo
    issue_date           TIMESTAMPTZ,                             -- FechaEmision
    issuer_id_type       VARCHAR(2),
    issuer_id            VARCHAR(20),
    issuer_name          VARCHAR(200),
    issuer_email         VARCHAR(200),
    receiver_id_type     VARCHAR(2),
    receiver_id          VARCHAR(20),
    receiver_name        VARCHAR(200),
    receiver_matches     BOOLEAN,                                 -- receiver = this company (NULL: no receiver in the XML)
    currency             VARCHAR(3),
    exchange_rate        NUMERIC(18,5),
    total_tax            NUMERIC(18,5),
    total                NUMERIC(18,5),
    hacienda_status      VARCHAR(10)   NOT NULL DEFAULT 'NONE',   -- NONE | ACCEPTED | REJECTED (answer XML of Hacienda)
    hacienda_detail      VARCHAR(1000),
    has_document_xml     BOOLEAN       NOT NULL DEFAULT FALSE,    -- FALSE: only the Hacienda answer arrived
    first_email_id       BIGINT        REFERENCES public.tbl_inv_received_email (email_id) ON DELETE SET NULL,
    subject              VARCHAR(500),
    from_address         VARCHAR(320),
    status               VARCHAR(10)   NOT NULL DEFAULT 'PENDING', -- PENDING | ACCEPTED | PARTIAL | REJECTED (answer of the company)
    answer_message_type  VARCHAR(2),                              -- 05 accepted | 06 partially accepted | 07 rejected
    answer_reason        VARCHAR(160),
    answer_tax_credit    VARCHAR(2),                              -- CondicionImpuesto 01..05
    answered_by_user_id  VARCHAR(128),
    answered_at          TIMESTAMPTZ,
    answer_sent          BOOLEAN       NOT NULL DEFAULT FALSE,    -- sent to Hacienda (not built yet)
    created_at           TIMESTAMPTZ   NOT NULL DEFAULT now(),
    updated_at           TIMESTAMPTZ   NOT NULL DEFAULT now(),
    CONSTRAINT ux_inv_received_document UNIQUE (company_id, document_key),
    CONSTRAINT ck_inv_received_key      CHECK (document_key ~ '^[0-9]{50}$'),
    CONSTRAINT ck_inv_received_hacienda CHECK (hacienda_status IN ('NONE', 'ACCEPTED', 'REJECTED')),
    CONSTRAINT ck_inv_received_status   CHECK (status IN ('PENDING', 'ACCEPTED', 'PARTIAL', 'REJECTED')),
    CONSTRAINT ck_inv_received_answer   CHECK (answer_message_type IS NULL OR answer_message_type IN ('05', '06', '07'))
);

CREATE INDEX IF NOT EXISTS ix_inv_received_document_company
    ON public.tbl_inv_received_document (company_id, status, created_at DESC);


-- 5. Files of each document -------------------------------------------------
CREATE TABLE IF NOT EXISTS public.tbl_inv_received_file (
    file_id            BIGSERIAL     PRIMARY KEY,
    received_id        BIGINT        NOT NULL
                       REFERENCES public.tbl_inv_received_document (received_id) ON DELETE CASCADE,
    email_id           BIGINT        REFERENCES public.tbl_inv_received_email (email_id) ON DELETE SET NULL,
    kind               VARCHAR(12)   NOT NULL,                    -- DOCUMENT_XML | HACIENDA_XML | PDF
    file_name          VARCHAR(255)  NOT NULL,
    content_type       VARCHAR(100)  NOT NULL,
    size_bytes         INTEGER       NOT NULL,
    sha256             VARCHAR(64)   NOT NULL,
    content            BYTEA,                                     -- NULL once removed (PDF after INVSYS_RECEIVED_PDF_DAYS)
    removed_at         TIMESTAMPTZ,
    created_at         TIMESTAMPTZ   NOT NULL DEFAULT now(),
    CONSTRAINT ux_inv_received_file UNIQUE (received_id, kind),   -- one of each kind (the first one received)
    CONSTRAINT ck_inv_received_file_kind CHECK (kind IN ('DOCUMENT_XML', 'HACIENDA_XML', 'PDF')),
    CONSTRAINT ck_inv_received_file_size CHECK (size_bytes >= 0)
);

CREATE INDEX IF NOT EXISTS ix_inv_received_file_pdf
    ON public.tbl_inv_received_file (created_at) WHERE kind = 'PDF' AND content IS NOT NULL;


-- Every table belongs to the invsys user.
ALTER TABLE public.tbl_inv_mailbox_config OWNER TO invsys_app;
ALTER TABLE public.tbl_inv_mailbox_state OWNER TO invsys_app;
ALTER TABLE public.tbl_inv_received_email OWNER TO invsys_app;
ALTER TABLE public.tbl_inv_received_document OWNER TO invsys_app;
ALTER TABLE public.tbl_inv_received_file OWNER TO invsys_app;   -- also moves the BIGSERIAL sequences

-- Check:
--   SELECT company_id, mode, protocol, host, username, folder FROM public.tbl_inv_mailbox_config;
--   SELECT mailbox_key, last_uid, last_check_at, last_check_ok, last_check_message FROM public.tbl_inv_mailbox_state;
--   SELECT d.company_id, d.document_key, d.issuer_name, d.total, d.hacienda_status, d.status,
--          string_agg(f.kind || CASE WHEN f.content IS NULL THEN ' (removed)' ELSE '' END, ', ') AS files
--   FROM public.tbl_inv_received_document d
--   LEFT JOIN public.tbl_inv_received_file f ON f.received_id = d.received_id
--   GROUP BY d.received_id ORDER BY d.created_at DESC;
