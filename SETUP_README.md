# invsys — setup guide (step 1)

How to create the database and run invsys on your computer. Same server and style as shao.

## 1. Create the database and its user (once)

As the PostgreSQL superuser, connected to the `postgres` database:

```bash
cd ~/projects/go/src/github.com/milbertk/invsys
psql -U postgres -h localhost -d postgres -v ON_ERROR_STOP=1 \
     -v invsys_password='CHANGE-ME-long-random' \
     -f sql/00_create_database_invsys.sql
```

DBeaver: open `sql/00_create_database_invsys.sql`, replace `:'invsys_password'` with your password in quotes
(`'...'`), use **auto-commit**, and run it as a script (Alt+X).

It creates the user `invsys_app` and the database `invsys` (owned by `invsys_app`, nobody else can connect).

## 2. Create the tables

Connected to the **new `invsys` database** as `invsys_app`:

```bash
psql -U invsys_app -h localhost -d invsys -v ON_ERROR_STOP=1 -f sql/01_migration_invsys_initial.sql
psql -U invsys_app -h localhost -d invsys -v ON_ERROR_STOP=1 -f sql/02_migration_economic_activities.sql
psql -U invsys_app -h localhost -d invsys -v ON_ERROR_STOP=1 -f sql/03_migration_company_profile.sql
psql -U invsys_app -h localhost -d invsys -v ON_ERROR_STOP=1 -f sql/04_migration_plans.sql
psql -U invsys_app -h localhost -d invsys -v ON_ERROR_STOP=1 -f sql/06_migration_products.sql
psql -U invsys_app -h localhost -d invsys -v ON_ERROR_STOP=1 -f sql/07_migration_customers_charges.sql
psql -U invsys_app -h localhost -d invsys -v ON_ERROR_STOP=1 -f sql/08_migration_other_charge_types.sql
psql -U invsys_app -h localhost -d invsys -v ON_ERROR_STOP=1 -f sql/09_migration_company_users.sql
psql -U invsys_app -h localhost -d invsys -v ON_ERROR_STOP=1 -f sql/10_migration_received_documents.sql
psql -U invsys_app -h localhost -d invsys -v ON_ERROR_STOP=1 -f sql/11_migration_received_accepted_amounts.sql
psql -U invsys_app -h localhost -d invsys -v ON_ERROR_STOP=1 -f sql/12_migration_received_answer_lines.sql
psql -U invsys_app -h localhost -d invsys -v ON_ERROR_STOP=1 -f sql/13_migration_issued_documents.sql
psql -U invsys_app -h localhost -d invsys -v ON_ERROR_STOP=1 -f sql/14_migration_issued_notes.sql
psql -U invsys_app -h localhost -d invsys -v ON_ERROR_STOP=1 -f sql/15_migration_issued_sending.sql
psql -U invsys_app -h localhost -d invsys -v ON_ERROR_STOP=1 -f sql/16_migration_cash_registers.sql
psql -U invsys_app -h localhost -d invsys -v ON_ERROR_STOP=1 -f sql/17_migration_issued_payments.sql
psql -U invsys_app -h localhost -d invsys -v ON_ERROR_STOP=1 -f sql/18_migration_pos.sql
psql -U invsys_app -h localhost -d invsys -v ON_ERROR_STOP=1 -f sql/19_migration_external_documents.sql
psql -U invsys_app -h localhost -d invsys -v ON_ERROR_STOP=1 -f sql/20_migration_cash_movements.sql
psql -U invsys_app -h localhost -d invsys -v ON_ERROR_STOP=1 -f sql/21_migration_multi_shift.sql
psql -U invsys_app -h localhost -d invsys -v ON_ERROR_STOP=1 -f sql/22_migration_voice.sql
psql -U invsys_app -h localhost -d invsys -v ON_ERROR_STOP=1 -f sql/23_migration_sending_queue.sql
psql -U invsys_app -h localhost -d invsys -v ON_ERROR_STOP=1 -f sql/24_migration_receiver_answers.sql
psql -U invsys_app -h localhost -d invsys -v ON_ERROR_STOP=1 -f sql/25_migration_fiscal_credits.sql
psql -U invsys_app -h localhost -d invsys -v ON_ERROR_STOP=1 -f sql/26_migration_exonerations.sql
psql -U invsys_app -h localhost -d invsys -v ON_ERROR_STOP=1 -f sql/27_migration_document_origin.sql
psql -U invsys_app -h localhost -d invsys -v ON_ERROR_STOP=1 -f sql/28_migration_brands.sql
psql -U invsys_app -h localhost -d invsys -v ON_ERROR_STOP=1 -f sql/29_migration_brand_logo_firebase.sql
psql -U invsys_app -h localhost -d invsys -v ON_ERROR_STOP=1 -f sql/30_migration_brand_activity.sql
```

Always run them in number order. Each one is safe to run twice. Tables: `tbl_inv_company`, `tbl_inv_hacienda_config`,
`tbl_inv_us_config`, `tbl_inv_document_sequence`, `tbl_inv_economic_activity` (from 02, which also moves the old
single activity column into the new table), `tbl_inv_company_logo` and the column
`tbl_inv_company.legal_representative` (from 03, invsys #5). **Run 03 before you start invsys #5**: the startup
check stops invsys if `tbl_inv_company_logo` is missing.
04 (invsys #8) creates the plans: `tbl_inv_plan` (catalog + the 10 starting plans), `tbl_inv_company_plan` (control
table, PENDING → ACTIVE) and `tbl_inv_plan_request` (the forms). **Run 04 before you start invsys #8.**
`sql/05_activate_plan.sql` is NOT a migration: you run it each time you activate or reject a plan (section 9).
06 (invsys #10) creates `tbl_inv_product` (products and services; the code is unique per company). **Run 06 before
you start invsys #10.** Its last line gives the table to `invsys_app`, so it also works if you run it as `postgres`.
07 (invsys #11) creates `tbl_inv_customer` (customers / receivers; one ID type + number per company; a customer can
also be a supplier) and `tbl_inv_other_charge` (other charges: 10% service, stamps...; the name is unique per company).
**Run 07 before you start invsys #11.** Its last lines give both tables to `invsys_app`, like 06.
08 (invsys #12) creates `tbl_inv_other_charge_type` (the types of other charges, Hacienda TipoDocumentoOC, with the 11
v4.4 codes) and replaces the CHECK of `tbl_inv_other_charge.charge_type` by a foreign key to it. **Run 08 before you
start invsys #12.** There is no screen for the types: change them with SQL (section 10).
09 (invsys #14) creates `tbl_inv_company_user` and `tbl_inv_company_user_permission` (the local users of each company
and their invoicing options, section 11). **Run 09 before you start invsys #14.**
10 (invsys #15) creates the tables of the Receiver messages screen: `tbl_inv_mailbox_config` (how each company
receives the documents of its suppliers), `tbl_inv_mailbox_state`, `tbl_inv_received_email`,
`tbl_inv_received_document` and `tbl_inv_received_file` (section 12). **Run 10 before you start invsys #15.**
11 (invsys #19) adds `answer_accepted_amount`, `answer_accepted_tax` and `answer_accepted_total` to
`tbl_inv_received_document` (accepted amounts of the answer, section 12); answers 05 already saved get their full
amounts. **Run 11 before you start invsys #19**: the startup check stops invsys if the columns are missing.
12 (invsys #20) creates `tbl_inv_received_answer_line`, the accepted items of the answer (section 12). **Run 11 and 12
before you start invsys #20.**
13 (invsys #21) creates the issued documents: `tbl_inv_issued_document`, `_line`, `_charge`, `_file` and `_event`
(section 14). 14 (invsys #23) adds `tbl_inv_issued_line.source_line_number`, `tbl_inv_issued_line.tariff_code` and
`tbl_inv_issued_charge.source_charge_number` (credit notes by items, section 16). **Run 13 and 14 before you start
invsys #23**: the startup check stops invsys if the tables or the columns are missing.
15 (invsys #24) adds the sending columns to `tbl_inv_issued_document` (`send_attempts`, `next_attempt_at`,
`last_error`, `email_sent_to`, `email_sent_at`, `email_attempts`, `email_error`, section 17). **Run 15 before you
start invsys #24.**
16 (invsys #26) creates `tbl_inv_branch`, `tbl_inv_cash_register`, `tbl_inv_cash_register_user` and
`tbl_inv_cash_shift`, adds `cash_register_id` and `shift_id` to `tbl_inv_issued_document`, and gives every company its
first branch ("Principal") and default register ("Caja 1") with its current branch and terminal (section 19).
**Run 16 before you start invsys #26.**
17 (invsys #27) creates `tbl_inv_issued_payment` (up to 4 payments per issued document) and gives every document that
already has a payment method one payment for its total (section 20). **Run 17 before you start invsys #27.**
18 (invsys #28) adds `tbl_inv_company.pos_ticket_output` (PRINT_80MM or PDF_EMAIL) and `tbl_inv_product.pos_quick`
(quick button of the point of sale) (section 21). **Run 18 before you start invsys #28.**
19 (invsys #29) adds `source_system` and `external_id` to `tbl_inv_issued_document` (documents sent by other systems,
the same sale only once) and creates `tbl_inv_cabys_code` (CABYS codes already checked with Hacienda's catalog)
(section 22). **Run 19 before you start invsys #29.**
To see which ones a database already has, run this as `invsys_app` (MISSING = run that script):

```sql
SELECT step, CASE WHEN ok THEN 'done' ELSE 'MISSING' END AS status
FROM (VALUES
  ('01', to_regclass('public.tbl_inv_hacienda_config') IS NOT NULL),
  ('02', to_regclass('public.tbl_inv_economic_activity') IS NOT NULL),
  ('03', to_regclass('public.tbl_inv_company_logo') IS NOT NULL),
  ('04', to_regclass('public.tbl_inv_company_plan') IS NOT NULL),
  ('06', to_regclass('public.tbl_inv_product') IS NOT NULL),
  ('07', to_regclass('public.tbl_inv_customer') IS NOT NULL),
  ('08', to_regclass('public.tbl_inv_other_charge_type') IS NOT NULL),
  ('09', to_regclass('public.tbl_inv_company_user') IS NOT NULL),
  ('10', to_regclass('public.tbl_inv_received_document') IS NOT NULL),
  ('11', EXISTS (SELECT 1 FROM information_schema.columns
                 WHERE table_name = 'tbl_inv_received_document' AND column_name = 'answer_accepted_total')),
  ('12', to_regclass('public.tbl_inv_received_answer_line') IS NOT NULL),
  ('13', to_regclass('public.tbl_inv_issued_document') IS NOT NULL),
  ('14', EXISTS (SELECT 1 FROM information_schema.columns
                 WHERE table_name = 'tbl_inv_issued_line' AND column_name = 'source_line_number')),
  ('15', EXISTS (SELECT 1 FROM information_schema.columns
                 WHERE table_name = 'tbl_inv_issued_document' AND column_name = 'send_attempts')),
  ('16', to_regclass('public.tbl_inv_cash_shift') IS NOT NULL),
  ('17', to_regclass('public.tbl_inv_issued_payment') IS NOT NULL),
  ('18', EXISTS (SELECT 1 FROM information_schema.columns
                 WHERE table_name = 'tbl_inv_product' AND column_name = 'pos_quick')),
  ('19', to_regclass('public.tbl_inv_cabys_code') IS NOT NULL)
) AS m(step, ok) ORDER BY step;
```
The "Search in Hacienda" button of Customers and the CABYS search of Products call Hacienda's public service
(`api.hacienda.go.cr`, no key): the server needs internet access to it.
Run the scripts as `invsys_app`: a table created by `postgres` can not be read by invsys ("permission denied").

**Rights check (invsys #32).** At startup invsys now writes `Startup check rights: ok`, or one
`Startup check WARNING rights: ...` line per table it can not use (it still starts). The same check by hand, connected
as `invsys_app` (every row must say `t t t`):

```sql
SELECT tablename, tableowner,
       has_table_privilege('public.' || tablename, 'SELECT') AS can_select,
       has_table_privilege('public.' || tablename, 'INSERT') AS can_insert,
       has_table_privilege('public.' || tablename, 'UPDATE') AS can_update
FROM pg_tables WHERE schemaname = 'public' AND tablename LIKE 'tbl_inv_%' ORDER BY tablename;
```

Fix for a table that `postgres` owns (connected as `postgres`; repeat for each table of the warning; sequences of
`BIGSERIAL` columns follow their table):

```sql
ALTER TABLE public.tbl_inv_cash_shift OWNER TO invsys_app;
```

Errors like "An internal error occurred while reading your cash registers": the invsys log has the real cause on the
line `[HGetMyCashRegisters] Failed: status=500 error=...` (`[HGetShifts]` for the shifts).

## 3. connection.json

```bash
cp connection.example.json connection.json
```

- `host / port / user / pass / database` = **the same values as shao's `connection.json`** (keys without the
  `shao` prefix: the usersAK database). The `security` and `tracking` libraries use them (login, company
  membership, `logintracking`), and invsys reads `public.companies` from there to copy the company.
- `invsyshost / invsysport / invsysuser / invsyspass / invsysdatabase` = the database from steps 1–2.

`connection.json` is in `.gitignore`. Never commit it.

## 4. .env

```bash
cp .env.example .env
```

- `JWT_SECRET` = **the same value as usersAppAK and shao** (so the user's login works here too).
- `INVSYS_ENCRYPTION_KEY` = a NEW key, at least 32 characters: `openssl rand -base64 48`.
  Write it in your password manager. If it is lost or changed, every company must upload its P12 again.

## 5. Build and run

```bash
go mod tidy          # downloads the libraries and creates go.sum (first time)
go build -o invsys . # or: go run .
./invsys             # http://localhost:8083
curl localhost:8083/health/ready   # {"ready":true,"checks":{...all "ok"}}
```

**At startup invsys checks everything** and stops with a clear message if something is wrong. You will see:
`Startup check invsysDB: ok`, `usersDB: ok`, `encryptionKey: ok`, `jwtSecret: ok`, `haciendaEndpoints: ok`, and one line
`Hacienda addresses from file hacienda_endpoints.json: sandbox=… production=…` (invsys #7).

| Message | Fix |
|---|---|
| `invsysDB: … password authentication failed` | `invsysuser` / `invsyspass` in connection.json |
| `invsysDB: … database "invsys" does not exist` | run `sql/00` (step 1) |
| `invsysDB: missing tables […]` | run the `sql/` scripts in number order (step 2) |
| `usersDB: missing tables […]` | the first 5 keys are not the usersAK database: copy them from shao's connection.json |
| `… connection.json: no such file` | create connection.json, and start invsys **from its folder** |
| `encryptionKey` / `jwtSecret` | `.env` (step 4) |
| `haciendaEndpoints: …` | `hacienda_endpoints.json` is wrong (bad JSON, unknown key, not https, production pointing to a test address…): fix it, or delete it to use the official addresses (step 5b) |

`GET /health/ready` gives the same checks while running: **200** = ready, **503** = something failed (only
"ok"/"fail" is shown to the caller; the reason goes to the invsys log). Use it later for server monitoring.

Tests: `JWT_SECRET=dev go test ./...`

## 5b. Hacienda addresses — `hacienda_endpoints.json` (invsys #7)

The addresses invsys uses to talk to Hacienda are in **`hacienda_endpoints.json`** (invsys folder), not in the code.
They are not secret, so the file is in git. Another path: `HACIENDA_ENDPOINTS_FILE=/opt/alephk/hacienda_endpoints.json`.

| Key | Sandbox (tests) | Production |
|---|---|---|
| `tokenUrl` (login) | `https://idp.comprobanteselectronicos.go.cr/auth/realms/rut-stag/protocol/openid-connect/token` | `…/auth/realms/rut/protocol/openid-connect/token` |
| `clientId` | `api-stag` | `api-prod` |
| `receptionUrl` (send / status) | `https://api-sandbox.comprobanteselectronicos.go.cr/recepcion/v1/` | `https://api.comprobanteselectronicos.go.cr/recepcion/v1/` |

- **Each company chooses its environment** in Company configuration → *Environment*: Test (sandbox) or Production.
  So "going to production" is **per company**: change *Environment* to Production and save the **production** ATV
  user, password and `.p12` key. You change the file only if Hacienda changes an address (then restart invsys).
- In 2026 the sandbox reception moved to its own host (`api-sandbox.…`); the old `…/recepcion-sandbox/v1` address fails.
  That is why the addresses are in a file.
- Without the file invsys uses the same official addresses (log: `built-in official addresses`). A wrong file stops
  invsys at startup with the reason.

## 6. Try the endpoints

Log in to AlephTelos (p3) first. The browser then has the `access_token` cookie. For curl, copy the token
and send it as `Authorization: Bearer <token>`.

| Method | Path | Who | Body |
|---|---|---|---|
| GET | `/companies/{companyId}/invoicing/setup` | any member | — |
| PUT | `/companies/{companyId}/invoicing/setup/country` | OWNER / MANAGER | `{"country":"CR"}` or `{"country":"US"}` |
| PUT | `/companies/{companyId}/invoicing/setup/hacienda` | OWNER / MANAGER | multipart: `data` (JSON) + `p12` (file) |
| PUT | `/companies/{companyId}/invoicing/setup/hacienda/activities` | OWNER / MANAGER | `{"activities":[{"code":"561001","description":"Restaurant","isDefault":true}]}` |
| PUT | `/companies/{companyId}/invoicing/setup/us` | OWNER / MANAGER | `{"taxName":"Sales tax","taxRate":7.25,"invoicePrefix":"INV-"}` |
| PUT | `/companies/{companyId}/invoicing/setup/company` | OWNER / MANAGER | multipart: `data` (JSON) + `p12`? + `logo`? (invsys #5) |
| PUT | `/companies/{companyId}/invoicing/setup/hacienda/p12` | OWNER / MANAGER | multipart: `p12` (file) + `p12Pin` (invsys #5) |
| DELETE | `/companies/{companyId}/invoicing/setup/hacienda/p12` | OWNER / MANAGER | — (invsys #5) |
| GET | `/companies/{companyId}/invoicing/setup/logo` | any member | — returns the image (invsys #5) |

Costa Rica example:

```bash
TOKEN=...; CID=...
curl -X PUT localhost:8083/companies/$CID/invoicing/setup/country \
     -H "Authorization: Bearer $TOKEN" -d '{"country":"CR"}'

curl -X PUT localhost:8083/companies/$CID/invoicing/setup/hacienda \
     -H "Authorization: Bearer $TOKEN" \
     -F 'data={"environment":"SANDBOX","identificationType":"02","identificationNumber":"3101123456",
              "legalName":"Mi Empresa S.A.",
              "provinceCode":"1","cantonCode":"01","districtCode":"01","otherAddress":"100 m norte del parque",
              "email":"facturas@miempresa.cr","atvUsername":"cpj-3-101-123456@stag.comprobanteselectronicos.go.cr",
              "atvPassword":"...","p12Pin":"1234"}' \
     -F 'p12=@/path/to/certificate.p12'

curl -X PUT localhost:8083/companies/$CID/invoicing/setup/hacienda/activities \
     -H "Authorization: Bearer $TOKEN" \
     -d '{"activities":[{"code":"561001","description":"Restaurant","isDefault":true},
                        {"code":"562100","description":"Catering","isDefault":false}]}'

curl localhost:8083/companies/$CID/invoicing/setup -H "Authorization: Bearer $TOKEN"
```

`result.ready = true` and `result.missing = []` mean the company is ready to invoice.
Missing codes: `COUNTRY`, `HACIENDA_DATA`, `ECONOMIC_ACTIVITY`, `ATV_USER`, `ATV_PASSWORD`, `P12_FILE`, `P12_EXPIRED`,
`US_CONFIG`, `SERVER_ENCRYPTION_KEY`.

Rules:
- The P12 is opened with its PIN **before** saving. A wrong PIN is refused, and the owner and expiry are read from it.
- Empty `atvPassword` / no `p12` file means keep the saved ones. `p12Pin` alone means change the PIN of the saved file.
- Economic activities: send the **full list** each time. Exactly one is the default (a single activity becomes the
  default automatically). Activities left out become inactive (kept as history). Each invoice will use one, or the default.
- Secrets are never returned, logged or tracked. Each action goes to `logintracking` with platform `Invsys`.

### Company configuration in one call (invsys #5)

The "Company configuration" screen sends everything to **one** service. It is saved in ONE transaction (all or
nothing). The first time it also turns on invoicing (company copy) with country CR.

```bash
curl -X PUT localhost:8083/companies/$CID/invoicing/setup/company \
     -H "Authorization: Bearer $TOKEN" \
     -F 'data={"billingMode":"NO_ELECTRONIC","legalRepresentative":"Ana Mora",
              "identificationType":"02","identificationNumber":"3101123456","legalName":"Mi Empresa S.A.",
              "commercialName":"Mi Empresa","provinceCode":"1","cantonCode":"01","districtCode":"01",
              "otherAddress":"100 m norte del parque","email":"facturas@miempresa.cr","phone":"88888888"}' \
     -F 'logo=@/path/to/logo.png'
```

- `billingMode`: `HACIENDA` (electronic invoices) or `NO_ELECTRONIC` (invoices without Hacienda). It is stored in
  `tbl_inv_company.hacienda_enabled`. `NO_ELECTRONIC` is ready with only the company data.
  Note: `PUT .../country` with `CR` turns `HACIENDA` on again; use this service to choose the mode.
- `legalName` / `commercialName` are optional (invsys #7): without `legalName` invsys uses the **legal name of the
  AlephK company** (or its company name), and the company name as commercial name when it is different. The screen
  does not send them, so they follow AlephK.
- **The P12 key, its PIN and the ATV password are optional the first time.** `GET setup` shows them in `missing`
  (`P12_FILE`, `ATV_PASSWORD`) until they are added.
- Optional in `data`: `atvUsername`, `atvPassword`, `p12Pin` (+ the `p12` file), `branchCode`, `terminalCode`,
  `environment`, `activities` (full list, like the activities service; empty = keep), `removeLogo: true`.
- `logo`: PNG or JPEG, max 300 KB (the real bytes are checked, not the file name). GET `.../setup/logo` returns it
  (the frontend reads it with fetch + login and shows it as a blob). `GET setup` only gives `logo.contentType`,
  `sizeBytes` and `updatedAt`.
- A company that invoices in the United States gets 409 (change the country first).

### P12 key later (invsys #5)

```bash
# add or replace the key
curl -X PUT localhost:8083/companies/$CID/invoicing/setup/hacienda/p12 \
     -H "Authorization: Bearer $TOKEN" -F 'p12=@/path/to/certificate.p12' -F 'p12Pin=1234'
# change only the PIN of the saved file
curl -X PUT localhost:8083/companies/$CID/invoicing/setup/hacienda/p12 -H "Authorization: Bearer $TOKEN" -F 'p12Pin=5678'
# remove a wrong key (the company data and the ATV user/password stay)
curl -X DELETE localhost:8083/companies/$CID/invoicing/setup/hacienda/p12 -H "Authorization: Bearer $TOKEN"
```

The company data must be saved first (409 otherwise). The file is opened with the PIN and an expired certificate
is refused before saving. Each action is tracked (`SaveCompanyConfig`, `SaveP12`, `DeleteP12`, `GetCompanyLogo`),
never with secrets.

## 6b. Frontend connection (invsys frontend #6)

The invsys React app (Company configuration) calls this backend at `REACT_APP_API_INVSYS` (its `.env`, from
`env.development.txt`), e.g. `http://192.168.100.110:8083`. Open the frontend with the **same host** as the login
backend (e.g. `http://192.168.100.110:3002`), so the browser sends the login cookie to usersAppAK and invsys.
The frontend ports 3002/3003 (localhost and 192.168.100.110) are in the CORS list (invsys #7).
For production change only `REACT_APP_API_INVSYS` in `.env.production`.

## 7. Server (later, when deploying)

Same as shao: systemd service `invsys`, `APP_ENV=production`, `ALLOWED_DOMAINS`, port 8083 behind Nginx/Caddy.
Back up `INVSYS_ENCRYPTION_KEY` together with the database backups. Without it, the backups of the P12 files can't be read.


## 8. Test with the Hacienda sandbox (invsys #7)

The sandbox is Hacienda's test environment: documents there have **no tax value**, and Hacienda can clean that
database at any time.

1. **Get the TEST credentials from Hacienda** (TRIBU-CR, before ATV; your accountant can help):
   - the **test API user and password** — the user looks like `cpj-3-101-123456@stag.comprobanteselectronicos.go.cr`
     (the production user ends with `@prod.comprobanteselectronicos.go.cr`);
   - the **test cryptographic key** (`.p12` file) and its **PIN**.
   Test and production credentials are different: never mix them.
2. **Check the login** from the invsys folder (the password is typed hidden; the token is never shown):
   ```bash
   devtools/hacienda-token-test.sh sandbox
   ```
   `✓ Login OK` = the user and password work and the addresses of `hacienda_endpoints.json` are right.
   `✗ Login FAILED (HTTP 401) Invalid user credentials` = wrong user/password, or a production user in the sandbox.
   Needs `curl` and `python3`.
3. **Save them in invsys**: Company configuration → *Costa Rica electronic invoice* → ATV user, password, `.p12`
   key + PIN, default economic activity, *Environment* = **Test (sandbox)** → Save. The yellow notice disappears when
   nothing is pending (`GET setup` → `ready: true`).
4. **Next step (not built yet)**: build, sign (XAdES-EPES) and send one invoice to the sandbox. invsys will use the
   addresses of `hacienda_endpoints.json` for the company environment.

To go live later: get the production credentials, run `devtools/hacienda-token-test.sh production`, then change the
company to *Environment = Production* with the production user, password and `.p12`.


## 9. Plans: requests, emails and activation (invsys #8)

**Plans** live in `tbl_inv_plan` (sql/04). Each plan is `SIMPLE` (invoices without Hacienda) or `ELECTRONIC`
(Hacienda); a company sees only the plans of its billing mode. Prices are in USD without taxes:
`price` = monthly (PREPAID), `unit_price` = per document (POSTPAID, needs a contract). Change them with the
`UPDATE` examples at the end of sql/04; running sql/04 again never overwrites your changes.

**Flow:** the customer chooses a plan → fills the form → `tbl_inv_company_plan` row **PENDING** + `tbl_inv_plan_request`
row → email to `SALES_EMAIL_TO` (all the data, Reply-To = customer) + confirmation to the customer (their language,
Reply-To = sales). The screens stay locked until you activate the plan:

```bash
# 1) open sql/05_activate_plan.sql, run the STEP 1 query, copy the company_plan_id
# 2) write it (and ACTIVATE or REJECT) in the DECLARE block, then:
psql -U invsys_app -h localhost -d invsys -v ON_ERROR_STOP=1 -f sql/05_activate_plan.sql
```

A plan with `auto_activate = TRUE` is ACTIVE at once (all start FALSE). The free trial is given once per company.
"Request API access" (Company configuration) saves a request of type `API` (no plan) and sends the same two emails.

**Email settings** (`.env`, never in git — same names as usersAppAK):

```env
SMTP_HOST=mail.yourdomain.com
SMTP_PORT=587            # 587 = STARTTLS, 465 = TLS
SMTP_USER=no-reply@yourdomain.com
SMTP_PASSWORD=
SMTP_FROM=no-reply@yourdomain.com
SMTP_FROM_NAME=AlephK Invoicing
SALES_EMAIL_TO=sales@yourdomain.com   # one or more, comma separated
```

At startup invsys logs `Plan request emails: on (...)` or `off (set ... in .env)`. Without them the requests are still
saved (`sales_email_sent` / `customer_email_sent` stay false) — invsys never stops for this.

```bash
# endpoints (TOKEN and CID as in section 6)
curl localhost:8083/companies/$CID/invoicing/plan -H "Authorization: Bearer $TOKEN"
curl -X POST localhost:8083/companies/$CID/invoicing/plan/request -H "Authorization: Bearer $TOKEN" \
     -H 'Content-Type: application/json' \
     -d '{"planCode":"ELE_TRIAL","contactName":"Ana Mora","contactEmail":"ana@example.com","preferredContact":"email"}'
curl -X POST localhost:8083/companies/$CID/invoicing/api-request -H "Authorization: Bearer $TOKEN" \
     -H 'Content-Type: application/json' -d '{"contactName":"Ana Mora","contactEmail":"ana@example.com","message":"POS"}'
```

Dates (`starts_at`, `ends_at`) use the database date (`current_date`): the server works in UTC.
The document limits are stored but not enforced yet (invoices are still mock data in the frontend).

## 10. Types of other charges — SQL only (invsys #12)

The types (TipoDocumentoOC) live in `tbl_inv_other_charge_type`. They change very rarely, so there is no maintenance
screen. invsys reads the table again every **5 minutes** (or at restart): a change is seen without a new version.

| Column | Meaning |
| --- | --- |
| `type_code` | 2 digits (Hacienda's code) |
| `name_es`, `name_en` | names shown in the screens (by language) |
| `fixed_rate` | fixed % (06 = 10); NULL = the user writes the % or amount |
| `needs_type_name` | the charge needs the type name (99, TipoDocumentoOTROS) |
| `needs_third_party` | the charge needs the third party ID + name (04) |
| `sort_order` | order in the lists (the first active one is the default of a new charge) |
| `status` | `ACTIVE` or `INACTIVE` (not offered for new charges; charges that use it keep it) |

```sql
-- rename a type
UPDATE public.tbl_inv_other_charge_type SET name_es = 'Nuevo nombre', name_en = 'New name', updated_at = now()
WHERE type_code = '07';
-- hide a type (a used type can not be deleted: the foreign key protects the charges)
UPDATE public.tbl_inv_other_charge_type SET status = 'INACTIVE', updated_at = now() WHERE type_code = '08';
-- a new code published by Hacienda
INSERT INTO public.tbl_inv_other_charge_type (type_code, name_es, name_en, sort_order)
VALUES ('11', 'Nombre en español', 'Name in English', 110);
```

The rules stay in the code and the columns only turn them on. A new code that needs a **new kind** of rule still needs
a code change.

```bash
# endpoint (any member; TOKEN and CID as in section 6)
curl "localhost:8083/companies/$CID/invoicing/other-charge-types?status=ALL" -H "Authorization: Bearer $TOKEN"
```

## 11. Users and permissions (invsys #14)

The members of a company and their **role** come from AlephK (usersAK: `company_users`, `usfirebasedata`,
`companies.owner_firebase_uid`, read only). invsys keeps a local copy in `tbl_inv_company_user` and the options of each
user in `tbl_inv_company_user_permission`.

| Who | Options | In the local table |
| --- | --- | --- |
| OWNER / MANAGER | every option, including Permissions | added when he enters invoicing (`my-access`), or only checked |
| Other members | only the options given on the Permissions screen | added when an owner or a manager saves his options |

* The role is read from AlephK on every request, so a role change applies at once; the local copy (role, name, e-mail)
  is refreshed by `my-access` and by the Permissions list. A member removed in AlephK becomes `active = false`.
* Nothing is saved before invoicing is activated (country chosen); owners and managers still have full access.
* The "Permissions" option is never given to a user (the API answers 400).
* Endpoints: `GET .../invoicing/my-access` (any member), `GET .../invoicing/users-access` and
  `PUT .../invoicing/users/{userId}/permissions` (OWNER / MANAGER).
* Today the options control the **menu**. The API of products, customers and other charges does not check them yet
  (planned as the next change).

## 12. Receiver messages: mailboxes and received documents (invsys #15)

Suppliers send their electronic documents by e-mail: the XML of the document, the XML answer of Hacienda
(`MensajeHacienda`) and usually a PDF. invsys reads a mailbox, keeps those files and shows them on the **Receiver
messages** screen, where the company accepts, partially accepts or rejects each invoice or note.

Each company chooses on that screen (**Mailbox settings**, OWNER / MANAGER only):

| Mode | How it works |
| --- | --- |
| Off | nothing is read |
| Own mailbox | IMAP (recommended) or POP3 of the company. The password is encrypted with `INVSYS_ENCRYPTION_KEY`. |
| AlephK mailbox | one shared mailbox of AlephK (below). Each document goes to the company whose Hacienda identification is the receiver of the XML. The company gives that address to its suppliers, or forwards its own e-mail to it. |

* invsys only **reads**: it never deletes, moves or marks a message (IMAP read-only + BODY.PEEK; POP3 without DELE).
* The first read of a mailbox takes the e-mails of the last `INVSYS_MAILBOX_FIRST_DAYS` days (30).
* Only `.xml`, `.pdf` and `.zip` files are used (also inside an e-mail forwarded as an attachment). The XML of the
  document, the Hacienda answer and the PDF of the same key join the same document, also when they arrive in
  different e-mails.
* **PDF files are removed after `INVSYS_RECEIVED_PDF_DAYS` days (30)**; the XML files are kept (they are the legal
  documents).
* Both modes (invsys #16): a document is kept only when the receiver identification inside its XML (cédula física,
  jurídica, DIMEX, NITE; digits compared, leading zeros ignored) is the Hacienda identification of the company
  (Company configuration). Any other document, or a tiquete without receiver, is ignored: only an `UNMATCHED` line
  in `tbl_inv_received_email` with the reason in `note`.
* The answer (accept / partial / reject) is **saved but not sent to Hacienda yet** (it needs the signing and sending
  engine, a later change).
* Accepted amounts by items (invsys #19 + #20, sql/11 + sql/12), in the currency of the document. **06**
  (partially accepted) chooses the items of the document XML it accepts — lines (`LineaDetalle`) and other charges
  (`OtrosCargos`) — each with a quantity or a percent (more than 0, at most 100):
  `"lines": [{"kind": "LINE", "number": 1, "quantity": 1}, {"kind": "CHARGE", "number": 1, "percent": 50}]`.
  invsys calculates the accepted amount and tax of each item from the XML, with the item's own tax (rate, discount,
  exemption: `SubTotal` and `ImpuestoNeto`), never from amounts sent by the browser. The sums are saved in
  `answer_accepted_amount / _tax / _total`; the items (with a copy of amount, tax and rate, for fiscal credits by rate)
  in `tbl_inv_received_answer_line`. Rules: at least one item, not every item at 100 % (that is 05), total more than 0
  and less than the document total. **05** saves every item at 100 % (when the XML can be read), **07** none.
  `GET .../received-documents/{receivedId}/lines` returns the items and the saved choice (tracking
  `GetReceivedDocumentLines` / `GetReceivedDocumentLinesFailed`). Partial answers saved before #20 have no items:
  answer them again.
* The endpoints check the option **Receiver messages** (`INV_RECEIVER_MESSAGES_ACCESS`) of the user (section 11).
* Gmail: IMAP with an **app password** (needs 2-Step Verification). Outlook.com / Microsoft 365: they do not accept
  passwords for IMAP / POP3; use the AlephK mailbox and a forward rule.
* A mail server on a private or local network (192.168.x.x, 10.x.x.x, localhost...) is refused.

`.env` (all optional):

```bash
INVSYS_MAILBOX_CHECK_MINUTES=10      # automatic check (0 = only the "Check now" button)
INVSYS_MAILBOX_FIRST_DAYS=30         # first read of a mailbox
INVSYS_MAILBOX_MAX_PER_CHECK=50      # e-mails downloaded per mailbox and check
INVSYS_MAILBOX_MAX_EMAIL_MB=25       # bigger e-mails are skipped
INVSYS_RECEIVED_PDF_DAYS=30          # 0 = keep the PDF files
# The shared AlephK mailbox (without these lines the option says "not available"):
INVSYS_ALEPH_MAILBOX_ADDRESS=facturas@aleph-k.com
INVSYS_ALEPH_MAILBOX_PROTOCOL=IMAP   # or POP3
INVSYS_ALEPH_MAILBOX_HOST=imap.your-mail-provider.com
INVSYS_ALEPH_MAILBOX_PORT=993        # 993 IMAP SSL, 143 IMAP STARTTLS, 995 POP3 SSL, 110 POP3 STARTTLS
INVSYS_ALEPH_MAILBOX_SECURITY=SSL    # or STARTTLS
INVSYS_ALEPH_MAILBOX_USER=facturas@aleph-k.com
INVSYS_ALEPH_MAILBOX_PASSWORD=...
INVSYS_ALEPH_MAILBOX_FOLDER=INBOX
# INVSYS_MAILBOX_ALLOW_INSECURE=true # ONLY for local tests (no TLS, local servers). Never in production.
```

At startup invsys logs one line `Received documents: ...` with these settings (never the password).

Endpoints (all with tracking):

```
GET  /companies/{companyId}/invoicing/mailbox                                         (option)
PUT  /companies/{companyId}/invoicing/mailbox                                         (OWNER / MANAGER)
POST /companies/{companyId}/invoicing/mailbox/test                                    (OWNER / MANAGER)
POST /companies/{companyId}/invoicing/mailbox/check                                   (option)
GET  /companies/{companyId}/invoicing/received-documents                              (option; filters + pages below)
GET  /companies/{companyId}/invoicing/received-documents/issuers?q=text               (option; autocomplete, 10 suppliers)
GET  /companies/{companyId}/invoicing/received-documents/{receivedId}/files/{fileId}  (option, always a download)
GET  /companies/{companyId}/invoicing/received-documents/{receivedId}/lines           (option; items for 06, invsys #20)
POST /companies/{companyId}/invoicing/received-documents/{receivedId}/answer          (option)
```

Filters of `received-documents` (invsys #17), all optional and combined: `status` (answer of the company:
PENDING / ACCEPTED / PARTIAL / REJECTED), `hacienda` (NONE / ACCEPTED / REJECTED), `q` (issuer name, ID or e-mail,
sender e-mail, subject; upper / lower case and accents ignored), `issuer` (exact issuer ID), `number` (consecutive or
key, digits), `dateFrom` / `dateTo` (YYYY-MM-DD, Costa Rica, both days included; issue date, else received date),
`page` and `pageSize` (25 / 50 / 100, **50 by default**, 100 at most). The answer is
`{ items, total, page, pageSize, pages }`, newest first. No new index is needed at this size (the queries go by
`company_id`); with many thousands of documents per company, an index on the document date can be added later.

Useful SQL:

```sql
-- What was read and why (last 50 e-mails)
SELECT created_at, mailbox_key, company_id, status, subject, note
FROM public.tbl_inv_received_email ORDER BY email_id DESC LIMIT 50;
-- Last check of each mailbox
SELECT mailbox_key, last_check_at, last_check_ok, last_check_message FROM public.tbl_inv_mailbox_state;
```

## 13. Check a key at Hacienda (invsys #18)

Screen **Check a key** (`/invsys/key-status`, option `INV_KEY_STATUS_ACCESS`): paste the key (clave numérica,
50 digits, spaces or dashes are fine) of **any** electronic document and invsys asks Hacienda its status. No
database change and no new `.env` entry.

```
GET /companies/{companyId}/invoicing/key-status?key=<50 digits>   (option; tracking GetKeyStatus / GetKeyStatusFailed)
```

How it works:

- Hacienda is asked with the **ATV API user and password of the company** (Company configuration) in the
  company's environment (`SANDBOX` or `PRODUCTION`, addresses from `hacienda_endpoints.json`). A `SANDBOX`
  company only finds test documents: real invoices answer "not registered" there.
- Answer: `ACCEPTED`, `REJECTED`, `PROCESSING` (recibido / procesando), `NOT_REGISTERED` (Hacienda never received
  that key), `ERROR` (Hacienda could not process it) or `UNKNOWN`. With the Hacienda answer XML the screen shows the
  issuer, the receiver, the totals and the reason, and the XML can be downloaded.
- The key itself is decoded without Hacienda: date, issuer, branch, terminal, document type, number, situation.
- If the key is a document the company **already received** (Receiver messages), its Hacienda status is updated
  and the Hacienda answer XML is saved when it was missing.
- Limits: **60 questions to Hacienda per company and hour**; accepted / rejected answers are kept in memory for 1 hour,
  the others for 1 minute (the same key again does not count).
- Errors: 400 wrong key, 409 company without electronic invoice / without ATV user / Hacienda refused the ATV user or
  password, 429 hourly limit, 503 Hacienda not answering. The ATV password and the token are never written to the
  logs or to the tracking.
- Give the option to the users in **Users and permissions** (OWNER / MANAGER always have it).

## 14. Issued documents: invoices, notes, cancellations, replacements (invsys #21)

The document screens of the frontend (Invoice, Credit note, Debit note, Purchase invoice, Export invoice,
Invoice cancellation) now save **real documents** in invsys. Since #24 an electronic document is then signed with
the .p12, sent to Hacienda and e-mailed to the customer when it is accepted (section 17).

1. Run `sql/13_migration_issued_documents.sql` (as `invsys_app`) **before** starting the new version (invsys
   checks the 5 new tables at startup).
2. Download the new Go library for the PDF: `go mod download` (or `go mod tidy`). It is
   `github.com/go-pdf/fpdf v0.9.0` (pure Go, MIT).
3. Add to the `.env` (you edit it yourself):

   ```
   # ProveedorSistemas of every XML: YOUR identification as provider of the system (9 to 20 digits).
   # Without it, invsys uses the identification of each company and logs a warning once.
   INVSYS_PROVIDER_ID=
   ```

4. Each company needs an **ACTIVE plan** (Plans; `sql/05_activate_plan.sql`). Every document counts against the
   plan: `MONTH` = documents of this calendar month (Costa Rica time), `TOTAL` = since the plan started, empty =
   no limit. Without a plan or with no documents left the answer is 409.

```
POST /companies/{companyId}/invoicing/issued-documents                          issue (option of the type)
GET  /companies/{companyId}/invoicing/issued-documents/references?types=&q=     documents to point to (any issuing option)
GET  /companies/{companyId}/invoicing/issued-documents/{issuedId}               detail (any issuing option)
GET  /companies/{companyId}/invoicing/issued-documents/{issuedId}/files/xml|pdf downloads (any issuing option)
POST /companies/{companyId}/invoicing/issued-documents/{issuedId}/cancel        { code: 01|13, reason } (INV_CANCELLATIONS_ACCESS)
```

Tracking: `IssueDocument`, `CancelIssuedDocument`, `GetIssuedReferences`, `GetIssuedDocument`,
`GetIssuedDocumentFile` and their `...Failed` variants.

How it works:

- **Types by billing mode.** Hacienda companies: 01 Factura, 04 Tiquete, 03 Nota de crédito, 02 Nota de débito,
  08 Factura de compra, 09 Factura de exportación. Companies without electronic invoice: IN (internal invoice) and
  internal credit / debit notes (no key, no XML, Hacienda status `NA`).
- **Options:** 01 / 04 / IN = `INV_INVOICES_ACCESS`, 03 = `INV_CREDIT_NOTES_ACCESS`, 02 = `INV_DEBIT_NOTES_ACCESS`,
  08 = `INV_PURCHASE_INVOICES_ACCESS`, 09 = `INV_EXPORT_INVOICES_ACCESS` (OWNER / MANAGER always).
- **The server calculates everything** (5 decimals, HALF UP, Anexos v4.4): line amount, discount, subtotal, VAT
  by rate, net tax, the summary (services / goods, taxed = rate above 0 / exempt = rate 0), other charges (a
  percentage is a percentage of the net sale; type 06 must be 10 %) and the total. The screen only shows a preview.
- **Numbers:** the consecutive (branch + terminal + type + 10 digits, one sequence per type, branch and terminal;
  internal invoice = type 00) and the internal number of the company (1, 2, 3... for every type) come from
  `tbl_inv_document_sequence`, locked inside the save: no repeated numbers and no gaps when a save fails.
- **Key (50):** 506 + ddmmyy (Costa Rica) + company ID (12) + consecutive + situation 1 + 8 random digits. In a
  purchase invoice the key is still the company's (the XML Emisor is the supplier).
- **XML v4.4** made with the official XSD of April 2026 (`ProveedorSistemas`, `CodigoActividadEmisor` in the
  CIIU 4 form `6209.0`, `CodigoTipoMoneda`, `PorcentajeOC`...). Every type was validated against its XSD in the
  tests. It is saved without signature (`tbl_inv_issued_file`, kind `XML`).
- **PDF** made when asked, in Spanish, with the logo of the company (no QR: Hacienda suspended it).
- **Reference (InformacionReferencia)** — the reason is ALWAYS required:
  - Credit / debit note: points to a document of invsys (TipoDocIR from that document: 01, 04, 17/18 for a
    purchase invoice, 19 for an export invoice) or to a typed one.
  - **Cancellation** (Invoice cancellation screen): credit note for the **full** amount with code **01** (cancels)
    or **13** (cancels because of a material error); the document is marked as cancelled. A document is cancelled
    only once. 01 / 13 are not accepted in the Credit note screen.
  - **Replacement:** a new invoice that points to the old one with code **15** (material error) or **16**
    (rejected by Hacienda; TipoDocIR 10; only for a document whose Hacienda status is REJECTED). The old document
    is marked as replaced (only once). Usual flow for a material error: cancel the old one (code 13) and make the
    new one with code 15.
  - Purchase invoice: the supporting document of the supplier is required (typed: contract, special regime, other...).
- **Not yet:** exonerations, REP (type 10), more than one payment method. Sending / signing / e-mail: section 17 (#24).
- Checked in Hacienda's sandbox by other implementations, still to confirm with your sandbox account: the 0 % rates
  go to the exempt totals; NC / ND of a purchase invoice use TipoDocIR 17 / 18. (#23: the old note "a purchase
  invoice is accepted only when the supplier is registered" was removed: v4.4 has purchase invoices to sellers with
  identification type 05 and 06, see section 16.)

## 15. Issued documents window (invsys #22)

Screen **Issued documents** (`/invsys/issued-documents`, new option `INV_ISSUED_DOCUMENTS_ACCESS`; give it in
**Users and permissions**, OWNER / MANAGER always have it): every document the company issued. No SQL, `.env` or
dependency change (it reads the tables of sql/13).

```
GET /companies/{companyId}/invoicing/issued-documents?kind=&category=&customerId=&receiver=&q=&number=&hacienda=&dateFrom=&dateTo=&page=&pageSize=
GET /companies/{companyId}/invoicing/issued-documents/receivers?q=                (customers autocomplete)
GET /companies/{companyId}/invoicing/issued-documents/{issuedId}/files/hacienda    (Hacienda answer; 404 until it arrives, #24)
```

Tracking: `GetIssuedDocuments`, `GetIssuedReceivers` and their `...Failed` variants.

- `kind` (comma list): `INVOICE` (01 + internal), `TICKET`, `EXPORT`, `PURCHASE`, `CREDIT_NOTE` (not a cancellation),
  `DEBIT_NOTE`, `ANNULMENT` (credit note of a cancellation), `REPLACEMENT` (codes 15 / 16).
- `category`: `SALE`, `EXPORT`, `PURCHASE` (a note has the category of its document).
- Customer: `customerId` (chosen suggestion), `receiver` (identification of a document without customer) or `q`
  (name / ID contains; case and accents ignored).
- `number`: internal number (exact), consecutive or key (contains; spaces and dashes ignored).
- `hacienda`: `NOT_SENT`, `SENT`, `PROCESSING`, `ACCEPTED`, `REJECTED`, `ERROR`, `NA` (internal).
- `dateFrom` / `dateTo`: YYYY-MM-DD, Costa Rica, both days included (the screen sends this month by default).
- `pageSize` 25 or 50 (anything else = 50); answer `{ items, total, page, pageSize, pages }`, newest first.
- The detail and the files also open with this option (and with any option that issues documents).

## 16. Notes, cancellations, purchase and export invoices: v4.4 rules (invsys #23)

1. Run `sql/14_migration_issued_notes.sql` (as `invsys_app`) **before** starting the new version (invsys checks the
   3 new columns at startup). No `.env` or dependency change.

```
GET  /companies/{companyId}/invoicing/issued-documents/{issuedId}/balance   balance + what is left of each line (any issuing option or the window)
POST /companies/{companyId}/invoicing/issued-documents/{issuedId}/cancel    now also cancels a credit note (with a debit note)
```

Tracking: `GetIssuedBalance` and `GetIssuedBalanceFailed`; `CancelIssuedDocument` now records the note made
(`noteId`, `noteType`, `noteConsecutive`, `noteKey`, `total`, `reactivatedId`).

- **Balance of a document** = total + active debit notes − active credit notes (a note is active while it is not
  cancelled and not rejected by Hacienda; a debit note that cancels a credit note does not add). It is in the detail
  (`balance`) and in `/balance` with each line (`creditedQuantity`, `availableQuantity`) and other charge.
- **Credit notes:** never more than what is left (0.01 of margin for the rounding of the parts). A line can be linked
  to a line of the document (`lines[].sourceLine`, screen "Choose items"): only its quantity is used, everything else
  comes from that line (product, CABYS, price, VAT, tariff code) and its discount is the same part of the line
  discount (the last part takes the rest, so the parts add up). A line is never credited twice. An other charge can be
  linked too (`otherCharges[].sourceCharge`): a percentage keeps its percentage, a fixed amount credits the amount
  typed (never more than what is left of it). Free lines are still allowed (they count only in the total).
- **Every note** (credit or debit) has the customer and the currency of its document; the exchange rate of the
  document is used when none is typed. A cancelled document, or one rejected by Hacienda, gets no notes (a rejected
  document has no legal effect: it is replaced with code 16). Code 12 (credit for a later exoneration) is not offered
  until the exonerations exist.
- **Cancellations:** a credit note for WHAT IS LEFT of the document (its lines and other charges not credited yet; all
  of it when it has no credit notes). When the document has credit notes with free lines, the cancellation is refused
  if it would credit more than what is left: make a credit note for the rest instead. The debit notes of a document are
  cancelled one by one. A **credit note** is cancelled with a **debit note** for its full amount (code 01 / 13); when
  that credit note was the cancellation of a document, the document is active again (history `REACTIVATED`).
- **Purchase invoice (v4.4):** a supplier with identification type 05 (Extranjero No Domiciliado: services or
  intangibles from abroad) uses the reference type 16 (Comprobante de Proveedor No Domiciliado); type 16 is refused in
  any other case. Identification type 06 (No Contribuyente: used goods from a person who is not a taxpayer) is only
  accepted as the supplier of a purchase invoice (and its notes).
- **Export invoice:** each line keeps the tariff code (`tariff_code`, PartidaArancelaria, 12 digits): typed on the line
  (`lines[].tariffCode`) or taken from the product. Its notes write it in their XML too. The screen only warns when a
  good has none (the rule could not be confirmed in the official text: confirm with your sandbox account).
- Confirm with your accountant: cancelling with code 01 / 13 only what is left of a document that already has partial
  credit notes; the exchange rate of the notes (the rate of the document; another one can be typed); the VAT of
  services bought abroad in a purchase invoice (reverse charge).

## 17. Sending to Hacienda and e-mail to the customer (invsys #24)

After saving, an electronic document (also notes, cancellations and replacements) is **signed and sent to Hacienda
by the server**, and the customer gets it by e-mail when Hacienda accepts it. The screen shows the status live.

1. Run `sql/15_migration_issued_sending.sql` (as `invsys_app`) **before** starting the new version (invsys checks the
   7 new columns at startup). Documents saved **before** this script are **not** sent by themselves (they could be old
   tests): open them in Issued documents → View and press **Send now** when you want to send one.
2. No new `.env` variable and no new Go library. The e-mail uses the **same SMTP settings** as the plan e-mails
   (`SMTP_HOST`, `SMTP_PORT` 587 STARTTLS / 465 TLS, `SMTP_USER`, `SMTP_PASSWORD`, `SMTP_FROM`; `SALES_EMAIL_TO` is not
   needed for this). At startup invsys logs `Sending to Hacienda: on (...); customer e-mails on` or says which SMTP
   setting is missing. Without SMTP the documents are still sent to Hacienda; only the e-mail is skipped.
3. Each company needs in **Company configuration**: the environment (SANDBOX first), the ATV API user and password of
   that environment and the `.p12` key with its PIN (the same data as section 8). The Hacienda addresses come from
   `hacienda_endpoints.json` (section 5b).

```
POST /companies/{companyId}/invoicing/issued-documents/{issuedId}/send    "Send now"   (NOT_SENT or ERROR)
POST /companies/{companyId}/invoicing/issued-documents/{issuedId}/check   "Check now"  (SENT, PROCESSING, or ERROR after sending)
POST /companies/{companyId}/invoicing/issued-documents/{issuedId}/email   "Resend e-mail" { "to": "" | "a@b.com, c@d.com" } (ACCEPTED)
```

All three answer `{ message, document }` and need any issuing option or `INV_ISSUED_DOCUMENTS_ACCESS`. Tracking:
`SendIssuedDocument`, `CheckIssuedDocument`, `EmailIssuedDocument` and their `...Failed` variants (status, number of
tries; never a password, a PIN or an e-mail address).

- **Signature:** XAdES-EPES (Hacienda's policy, SHA-256 of the resolution), RSA-SHA256, Canonical XML 1.0, three
  references (document with the enveloped-signature transform, KeyInfo, SignedProperties), the signing time in Costa
  Rica time. The structure is the one CRLibre and other systems have used with Hacienda for years. Every signature is
  verified again before it is sent. The signed XML is saved once (`SIGNED_XML`) and is what "XML" downloads now.
  Checked here: the official v4.4 XSD **without changes** (the signature is required) for 01, 02, 03, 04, 08, 09, and
  an independent check of the signature with libxml2. **Still to confirm with your sandbox account** (the workspace
  can not reach Hacienda).
- **Sending:** `POST recepcion` with `clave`, `fecha`, `emisor`, `receptor` (read from the signed XML; in a purchase
  invoice the emisor is the supplier; a ticket without receiver has no `receptor`) and the XML in base64. Status flow:
  `NOT_SENT → SENT → PROCESSING → ACCEPTED | REJECTED | ERROR`. The answer XML (`HACIENDA_XML`) and Hacienda's
  `DetalleMensaje` (`hacienda_detail`) are saved. History events: `SENT`, `ACCEPTED`, `REJECTED`, `HACIENDA_ERROR`,
  `EMAILED`.
- **Sending queue** (since invsys #37, section 28; before: a background job every 15 s): it does every step whose
  `next_attempt_at` is due.
  Hacienda not answering → tries again after 1, 2, 5, 10, 30 minutes, then every hour. Answer still processing → asks
  after 10 s, 30 s, 2 min, 10 min, then every hour; after 48 hours only "Check now". Sent but Hacienda still does not
  have the key after 15 minutes → it is sent again with the same signed XML (before sending again invsys always asks
  Hacienda first, so a document Hacienda already has is not sent twice).
- **A note waits** until the document it points to was sent (a minute later it looks again).
- **Configuration problems** (wrong ATV password, Hacienda refusing the user, bad PIN, damaged or expired `.p12`, no
  credentials): a clear message on the document (`last_error`) and **no loop**: the same configuration is not tried
  again (a wrong password many times could lock the ATV user). When the Company configuration is saved again, the job
  sends it by itself; "Send now" always tries once.
- **A document made in SANDBOX is never sent to PRODUCTION** (and the other way): if the company changes environment,
  the old documents get ERROR with that reason. Issue new documents.
- **Hacienda refuses the sending (HTTP 400):** ERROR with Hacienda's reason (`X-Error-Cause`), no automatic retry;
  "Send now" tries again.
- **Rejected notes / replacements:** a cancellation (credit note, or debit note that cancelled a credit note) rejected
  by Hacienda no longer cancels: the document is active again (`REACTIVATED`; for a debit note, its credit note cancels
  the document again). A rejected replacement frees the old document (it can be replaced again).
- **E-mail:** when the document is ACCEPTED, to the e-mails of the customer saved with the document (or the supplier
  in a purchase invoice), up to 5, with the PDF, the signed XML and Hacienda's answer. From: the commercial name of the
  company (with `SMTP_FROM` as address); Reply-To: the company e-mail. A failure is tried again 10 minutes later, up to
  3 times. "Resend e-mail" sends it again to the customer or to the addresses typed.
- Check with SQL:

```sql
SELECT consecutive, document_type, hacienda_status, send_attempts, next_attempt_at, last_error,
       email_sent_to, email_sent_at, email_error
FROM public.tbl_inv_issued_document WHERE electronic ORDER BY issued_id DESC LIMIT 30;
```

- **Test in the sandbox (please):** save an invoice to a customer with your own e-mail → it should go to SENT and
  ACCEPTED in a few seconds and arrive by e-mail; also a credit note, a ticket, a purchase invoice and an export
  invoice. If Hacienda rejects the signature, send me the `DetalleMensaje` (it is in the history and in "Hacienda
  answer").
- **Not yet:** the answers of Receiver messages (MensajeReceptor) are still not signed and sent; REP (type 10);
  exonerations.

## 18. Products used in issued documents (invsys #25)

No migration and no new `.env` variable: only rebuild and restart invsys.

- `DELETE /companies/{companyId}/invoicing/products/{productId}` now answers **409** when the product is used in issued
  documents (lines of `tbl_inv_issued_line`), with the message "this product is used in N issued document(s): set it
  as Inactive instead of deleting it". The product is not deleted; set `status = INACTIVE` with the normal update
  (`PUT`). An unused product is deleted as before. The tracking `DeleteInvoicingProductFailed` has `usedInDocuments`.
- Issued documents never change when a product changes or is set as Inactive: each line keeps its own copy (code,
  CABYS, description, price, VAT).
- Check with SQL which products are used:

```sql
SELECT p.code, p.description, p.status, count(DISTINCT l.issued_id) AS documents
FROM public.tbl_inv_product p
LEFT JOIN public.tbl_inv_issued_line l ON l.product_id = p.product_id
GROUP BY p.product_id, p.code, p.description, p.status ORDER BY p.code;
```

- Frontend #25 (same change): the Product list of the document lines can be searched and has "— free line —" and
  "+ New product" (it uses the normal `POST .../products`, so only the OWNER or a MANAGER can save); the CABYS search
  is next to the CABYS of free lines (normal `GET .../cabys`).

## 19. Branches, cash registers and cashier shifts (invsys #26)

Run `sql/16_migration_cash_registers.sql` (section 2), then rebuild and restart invsys. No new `.env` variable.

- Hacienda numbers each document with the **branch** (3 digits) and the **terminal / point of sale** (5 digits):
  `001 00001 01 0000000001`. Now every **cash register** is one terminal of one branch, with its own consecutive
  numbers (the counters of `tbl_inv_document_sequence` were already per branch and terminal). sql/16 makes the first
  branch and register of each company from its current codes, so the numbers continue where they were.
- Exactly **one register is the default**. Its branch and terminal are copied into the Company configuration
  (`tbl_inv_hacienda_config`), so the Company configuration shows them **read only**: change them on the Cash
  registers screen. A company without registers gets one automatically ("Principal" / "Caja 1").
- **Which register a document uses** (`cashRegisterId` in `POST .../issued-documents` and in `.../cancel`; empty = the
  suggested one): the register of the user's open shift; otherwise owners and managers any active register (the
  default first), a user with assigned registers only those, any other user the default register.
- **Rules**: a register (or branch) that was used is not deleted, it is made inactive; the default register can not be
  inactive or deleted (choose another default first); the branch and terminal of a register that issued documents can
  not change (create a new register); a branch with active registers can not be inactive.
- **Shifts** (option `INV_CASH_REGISTERS_ACCESS`; owners and managers always): open with the colones in the drawer,
  close with the cash count. The documents the cashier issues on that register while the shift is open are linked to
  it (`shift_id`); documents of other users are not. **Expected cash** = opening + cash sales − cash refunds (credit
  notes) − cash purchases (payment method 01, not on credit; documents rejected by Hacienda are not counted). The close
  saves expected, counted and difference (colones), plus a summary by document type, currency and payment method
  (`closing_summary`, dollars counted optional). A cashier sees and closes only his shifts.
- Endpoints (OWNER / MANAGER unless said):

```
GET/POST        /companies/{companyId}/invoicing/branches
PUT/DELETE      /companies/{companyId}/invoicing/branches/{branchId}
GET/POST        /companies/{companyId}/invoicing/cash-registers
PUT/DELETE      /companies/{companyId}/invoicing/cash-registers/{registerId}
PUT             /companies/{companyId}/invoicing/cash-registers/{registerId}/users     { "userIds": [...] }
GET             /companies/{companyId}/invoicing/cash-registers/mine                   any member
POST            /companies/{companyId}/invoicing/cash-registers/{registerId}/shifts    option; { "openingCash": 50000 }
GET             /companies/{companyId}/invoicing/shifts?registerId=&status=&dateFrom=&dateTo=   option
GET             /companies/{companyId}/invoicing/shifts/{shiftId}                       option
POST            /companies/{companyId}/invoicing/shifts/{shiftId}/close                 option; { "countedCash": 152500 }
```

- Check with SQL:

```sql
SELECT b.branch_code, b.name AS branch, r.terminal_code, r.name AS register, r.is_default, r.status,
       (SELECT count(*) FROM public.tbl_inv_issued_document d WHERE d.cash_register_id = r.cash_register_id) AS documents
FROM public.tbl_inv_cash_register r JOIN public.tbl_inv_branch b ON b.branch_id = r.branch_id
WHERE r.company_id = '<company id>' ORDER BY b.branch_code, r.terminal_code;

SELECT shift_id, user_label, status, opened_at, opening_cash, closed_at, expected_cash, counted_cash, cash_difference
FROM public.tbl_inv_cash_shift WHERE company_id = '<company id>' ORDER BY opened_at DESC LIMIT 20;
```

- Tracking: `GetBranches`, `CreateBranch`, `UpdateBranch`, `DeleteBranch`, `GetCashRegisters`, `CreateCashRegister`,
  `UpdateCashRegister`, `DeleteCashRegister`, `ReplaceCashRegisterUsers`, `GetMyCashRegisters`, `OpenShift`,
  `CloseShift`, `GetShift`, `GetShifts` (each with its `...Failed`); `IssueDocument` and `CancelIssuedDocument` now
  have `cashRegisterId` and `shiftId`. No e-mails or notes in the tracking.

## 20. More than one payment method per document (invsys #27)

Run `sql/17_migration_issued_payments.sql` (section 2), then rebuild and restart invsys. No new `.env` variable.

- Hacienda v4.4 allows up to **4 MedioPago** per document (each with its `TotalMedioPago`). `POST .../issued-documents`
  accepts `"payments": [{ "method": "01", "amount": "5000", "cashReceived": "10000" }, { "method": "02", "amount":
  "7500" }]`:
  - the payments add up to the total of the document; **one payment may have no amount: it is the rest** (one payment
    alone = the whole total); a difference of up to 0.01 (rounding of the screen) goes to the last payment typed, so the
    XML always adds up exactly;
  - the amounts typed must be more than 0; `99` needs `methodOther` (3 to 100 characters);
  - `cashReceived` only for cash (01): it must be at least the amount; the change is calculated and printed;
  - no payments: cash for the total, except on credit (02 / 10) where the document has no payment (as before). The old
    `paymentMethod` field still works (one payment).
- The XML has one `MedioPago` per payment; the PDF lists them ("Medios de pago", with the cash received and the change).
  `tbl_inv_issued_document.payment_method` keeps the first payment. The detail answer has `payments`.
- A cancellation note refunds with the same payment methods, in proportion to its total.
- Shift totals (section 19) now add the cash **payments** (cash 5 000 + card 7 500 = 5 000 of expected cash); the
  closing summary is version 2.
- Check with SQL:

```sql
SELECT d.consecutive, d.total, p.payment_number, p.payment_method, p.amount, p.cash_received, p.change_given
FROM public.tbl_inv_issued_document d JOIN public.tbl_inv_issued_payment p ON p.issued_id = d.issued_id
WHERE d.company_id = '<company id>' ORDER BY d.issued_id DESC, p.payment_number LIMIT 20;
```

## 21. Point of sale v1 (invsys #28)

Run `sql/18_migration_pos.sql` (section 2), then rebuild and restart invsys. No new `.env` variable. The screen is
`/invsys/pos` (option `INV_POS_ACCESS`; owners and managers always).

- **A sale at the point of sale** is a normal `POST .../issued-documents` with `"channel": "POS"`: a ticket (04), an
  invoice (01) or an internal invoice (IN), on the register of the cashier's **open shift** (without it: 409 "the point of
  sale needs your open shift"). The cashier needs `INV_POS_ACCESS` (or the option of the document type). The same option
  opens and closes his shift (Cash registers endpoints). `"receiptEmail"` (optional) is the e-mail for a sale without a
  customer e-mail: the customer gets the PDF and XML when Hacienda accepts it.
- **After the sale** (`GET / PUT .../invoicing/pos-settings`, `{ "ticketOutput": "PRINT_80MM" | "PDF_EMAIL" }`; reading
  = any member, saving = OWNER / MANAGER, in Company configuration): `PRINT_80MM` prints the ticket on an 80 mm printer
  (the browser print window; choose the printer and "no margins" once); `PDF_EMAIL` shows the PDF and the e-mail.
- **Quick buttons**: products with `posQuick: true` (Products screen, switch "Quick button in the point of sale").
- Tracking: `GetPosSettings`, `SavePosSettings` (and `...Failed`); `IssueDocument` has `channel` and `payments`.

## 22. Documents from other systems and the CABYS check (invsys #29)

Run `sql/19_migration_external_documents.sql` (section 2), then rebuild and restart invsys. No new `.env` variable.
The server must reach `api.hacienda.go.cr` (the CABYS service of section 10, `HACIENDA_CABYS_URL` changes it).

A document does **not** need a customer or a product saved in invsys: other systems (the public API later, Service Hub,
the restaurants) send the customer with the document and lines without `productId`. The document always keeps its own
copy of both. `POST .../issued-documents` accepts:

```
"receiver": { "identificationType": "02", "identificationNumber": "3101123456", "name": "...", "email": "...",
              "phone": "...", "provinceCode": "1", "cantonCode": "01", "districtCode": "01", "otherAddress": "...",
              "economicActivityCode": "4711.0" }      the same fields and rules as a customer (instead of customerId)
"saveCustomer": true                                  also save it in Customers: a new ID is created; an ID already
                                                      saved gets only the data that came (status, usual sale
                                                      condition and credit days stay); a purchase invoice marks it
                                                      as supplier
"source": "SERVICE_HUB", "externalId": "ORDER-1234"  the system and its ID of the sale (source: 2 to 30 capital
                                                      letters, digits or _; empty = INVSYS, the screens)
```

- `customerId` and `receiver` together: 400. `saveCustomer` needs `receiver` with an ID.
- **The same sale only once:** a second document with the same `source` + `externalId` answers **409** with the first
  document (`issuedId`, `consecutive`, `key`, `haciendaStatus`) — the other system can send again safely after a
  timeout. The same number from another system is another sale.
- **Cédula jurídica** (customers and receivers): 10 digits, or 10 digits and capital letters for new legal persons
  (Hacienda's update of 2026-04-22, e.g. `3-101-A00001` → `3101A00001`).
- **CABYS of each line** (electronic documents): the code must be in Hacienda's catalog, else 400 "line N: the CABYS
  code ... is not in Hacienda's catalog". Codes already checked are kept in `tbl_inv_cabys_code` (found: 30 days, not
  found: 1 day); at most 20 new codes are asked per document. **If Hacienda's service does not answer**, the document
  is saved anyway with a warning (Hacienda checks the code when the document is sent).
- **Goods or service** comes from the CABYS code: sections 0–4 goods, 5–9 services (the summary totals of the XML).
  A product saved with the other type, or a goods code with a service unit (Sp, Os...), gives a warning.
- **Warnings** (the document is saved): a VAT rate different from the catalog's for that CABYS code, the product type,
  codes not checked. The answer has `"warnings": [...]` and the message ends with "Check the warnings."
- The history says who sent a document ("enviado por SERVICE_HUB (ORDER-1234)"). Tracking of `IssueDocument` (and
  `...Failed`) has `source`, `externalId`, `inlineReceiver`, `saveCustomer`, `customerId` and the number of `warnings`
  (never an e-mail).
- Check with SQL:

```sql
SELECT source_system, external_id, consecutive, receiver_id, customer_id
FROM public.tbl_inv_issued_document WHERE company_id = '<company id>' ORDER BY issued_id DESC LIMIT 20;
SELECT cabys_code, found, tax_rate, checked_at FROM public.tbl_inv_cabys_code ORDER BY checked_at DESC LIMIT 20;
```

## 23. Import invoices from Excel or CSV (invsys #30)

No migration and no new `.env` variable: rebuild and restart invsys. New option **Import invoices**
(`INV_IMPORT_DOCUMENTS_ACCESS`, menu *Documents*): owners and managers always have it; give it to other users in
*Permissions*. Each row also needs the option of its document type (Invoices).

One row = one invoice (or ticket) with **one line**. The screen *Import invoices* downloads the template:

```
GET  /companies/{companyId}/invoicing/issued-documents/import/template?format=xlsx|csv&lang=en|es   (json = the column help)
POST /companies/{companyId}/invoicing/issued-documents/import/check     multipart: file (.xlsx / .csv, max 2 MB,
                                                                         500 rows) + saveCustomers=true|false
```

- **Columns** (English or Spanish headers, the help is on sheet 2 of the Excel template and on the screen):
  Reference (required), Document type (01 / 04; empty = 01 with a customer ID, else 04; a company without electronic
  invoice always makes its internal invoice), Customer ID type (empty = guessed by the length), Customer ID, name,
  e-mail, phone, activity, Product code, CABYS, Description, Quantity (empty = 1), Unit (empty = the product's, else
  Sp for a service CABYS and Unid for goods), Unit price (without VAT unless *Price includes VAT* = yes), Discount
  (amount), VAT rate (13 / 4 / 2 / 1 / 0.5 / 8 or the 2-digit code; empty = the product's, else the rate of the
  CABYS code in Hacienda's catalog), Currency (CRC / USD + Exchange rate), Sale condition (+ Credit days), Payment
  method, Notes.
- **Customer:** a customer saved in Customers with that ID is used as it is; otherwise the data of the row go in the
  document, and with *Also save the new customers* they are saved in Customers too (#29 rules).
- **Check first, nothing saved:** `import/check` checks every row with the rules of a save (CABYS, VAT, customer,
  conditions) and answers per row `READY` (with the total, the warnings and the body of the document), `ERROR`
  (with the reason) or `ALREADY_INVOICED`. It also gives `documentsLeft` of the plan.
- **Issue:** the screen asks for confirmation and sends each READY row with the normal `POST .../issued-documents`
  (`source = IMPORT`, `externalId = Reference`): the same tracking, numbers and Hacienda sending as any document.
  **A reference is never invoiced twice** (409 → "already invoiced"), so a file can be imported again safely after
  an error or a closed window. At the end the screen downloads a CSV with the result of every row.
- Dates: every document is issued today (Hacienda does not accept old dates for new documents).
- Tracking: `CheckImport` / `CheckImportFailed` (counts only: rows, ready, errors, already invoiced, new customers —
  never the customers of the file), `GetImportTemplate` / `GetImportTemplateFailed`, and `IssueDocument` of each row.
- Check with SQL:

```sql
SELECT external_id AS reference, consecutive, hacienda_status, total
FROM public.tbl_inv_issued_document
WHERE company_id = '<company id>' AND source_system = 'IMPORT' ORDER BY issued_id DESC LIMIT 50;
```

## 24. Cash closing, cash pickups and "only assigned users" (invsys #33)

Run `sql/20_migration_cash_movements.sql` **connected as invsys_app** (section 2), then rebuild and restart invsys.
No new `.env` variable. New option **Cash closing** (`INV_CASH_CLOSING_ACCESS`): owners and managers always have
it; give it to the cashiers in *Permissions* (a cashier can have *Point of sale* + *Cash closing* without *Cash
registers*).

```
GET  /companies/{companyId}/invoicing/cash-registers/settings              { onlyAssignedUsers }   (OWNER / MANAGER)
PUT  /companies/{companyId}/invoicing/cash-registers/settings              { "onlyAssignedUsers": true }
POST /companies/{companyId}/invoicing/shifts/{shiftId}/movements           { movementType: PICKUP | ADD, currency: CRC | USD,
                                                                             amount, handedTo, notes }
POST /companies/{companyId}/invoicing/cash-movements/{movementId}/cancel   { reason }   (OWNER / MANAGER)
GET  /companies/{companyId}/invoicing/cash-movements?registerId=&shiftId=&movementType=&status=&dateFrom=&dateTo=
```

- **Only assigned users** (Cash registers screen, owners and managers): off = a user without registers uses the
  default register (as before); on = he can not use any register, so he can not issue documents either until he is
  assigned. **Owners and managers always use every register**, on or off.
- **Cash pickup** (money from the drawer to the safe or the main cash, "retiro parcial"): on an open shift, by its
  cashier, an owner or a manager; who receives the money is required. It can not be more than the expected cash of its
  currency (409 with the amount). **Cash added** (coins for change) raises the expected cash.
- Expected cash = opening + cash sales − cash refunds − cash purchases + cash added − pickups (summary version 3, saved
  with the close). A movement is never deleted: an owner or a manager **cancels** it with a reason while the shift is
  open; cancelled movements are listed but not counted.
- The options *Cash registers*, *Point of sale* and *Cash closing* all open, see and close the cashier's own shift; a
  cashier sees only his shifts and their movements, owners and managers all of them.
- `cash-registers/mine` also answers `busyRegisterIds` (registers with an open shift of another cashier) and
  `onlyAssignedUsers`; a shift has its `branchName` and its `movements`.
- Tracking: `AddCashMovement`, `CancelCashMovement`, `GetCashMovements`, `GetCashRegisterSettings`,
  `SaveCashRegisterSettings` and their `Failed` variants (ids, type, currency and amount only — never the name of who
  took the money, the notes or the reason).
- Check with SQL:

```sql
SELECT m.created_at, r.name AS register, m.movement_type, m.currency, m.amount, m.handed_to, m.status
FROM public.tbl_inv_cash_movement m JOIN public.tbl_inv_cash_register r ON r.cash_register_id = m.cash_register_id
WHERE m.company_id = '<company id>' ORDER BY m.movement_id DESC LIMIT 50;
```

## 25. Reports (invsys #34)

No migration and no new `.env` variable: rebuild and restart invsys. New option **Reports** (`INV_REPORTS_ACCESS`):
owners and managers always have it; give it to other users in *Permissions*. Whoever has it sees the documents of the
whole company (not only his own). The **user permissions** report is only for owners and managers (it reads
`GET .../invoicing/users-access`).

```
GET /companies/{companyId}/invoicing/reports/options      users, branches and registers of the filters, local currency
GET /companies/{companyId}/invoicing/reports/{report}?dateFrom=YYYY-MM-DD&dateTo=YYYY-MM-DD&userId=&branch=&registerId=
      &documentType=01|02|03|04|08|09|IN&hacienda=&currency=CRC|USD&view=BY_CURRENCY|LOCAL
      &groupBy=USER|REGISTER|BRANCH|DAY|MONTH|DOCUMENT_TYPE|PAYMENT_METHOD   (SUMMARY)
      &top=10|20|50|100&rankBy=AMOUNT|QUANTITY                              (TOP_PRODUCTS, TOP_CUSTOMERS)
      &status=ACTIVE|INACTIVE|ALL                                            (CATALOG)
```

| report | what it has |
|---|---|
| `INVOICES` | invoices, tickets and exports (01, IN, 04, 09) with totals per currency |
| `CREDIT_NOTES` / `DEBIT_NOTES` / `ANNULMENTS` | each kind of note (annulments = notes that cancel a whole document) |
| `MOVEMENTS` | every document with its sign and the net of each day |
| `SUMMARY` | grouped by user, register, branch, day, month, document type or payment method (chart + table) |
| `PRODUCTS_SOLD` / `TOP_PRODUCTS` | quantity, net, tax and total of each product (top 10 / 20 / 50 / 100 by amount or quantity) |
| `CATALOG` | the products of the catalog (not filtered by date) |
| `VAT` | sales by VAT rate with the credit notes subtracted, always in the local currency (help for the D-104; sales side only) |
| `SHIFTS` | cash shifts: expected, counted, difference, pickups and cash added per currency |
| `TOP_CUSTOMERS` | customers by amount, net of their notes (documents without a customer apart) |

- Dates are Costa Rica days (default: from the 1st of this month to today), at most 366 days and 20 000 documents in
  one report (400 asking for a shorter period).
- Sign: sales and debit notes add; credit notes and annulments subtract; purchases subtract (their credit notes add).
- Documents **rejected by Hacienda** are listed but never summed. A Hacienda company's VAT report only uses its
  electronic documents.
- `view=BY_CURRENCY` (default) keeps the real amounts with separate totals per currency; `view=LOCAL` converts each
  document with its own exchange rate to colones (Costa Rica company) or dollars (US company). The cash shifts are
  always per currency.
- Tracking: `GetReport`, `GetReportOptions` and their `Failed` variants (the report, the filters — codes and ids — and
  the number of rows; never customer data, names or e-mails).

## 26. Several open shifts per cashier (invsys #35)

Run `sql/21_migration_multi_shift.sql` **connected as invsys_app** (section 2), then rebuild and restart invsys (the
startup check stops invsys if the new column is missing). No new `.env` variable.

- New company rule in *Cash registers → Cashiers*: **"A cashier can have open shifts on several registers"**, off by
  default. Off = one open shift per cashier, as before. On = one open shift per register: a cashier can keep his shift
  open on Caja 1 and open another on Caja 2. Two cashiers never share a register.
- sql/21 drops the unique index `ux_inv_cash_shift_open_user`; invsys checks the rule itself when a shift is opened,
  under a lock of the cashier (two clicks at the same moment can not open two shifts while the rule is off).
- `GET .../cash-registers/mine` also answers `openShifts` (every open shift of the user, newest first) and
  `multiShift`; `openShift` stays (the newest one).
- `PUT .../cash-registers/settings` accepts `{"onlyAssignedUsers": …, "multiShift": …}`; a rule left out keeps its
  value. Tracking `GetCashRegisterSettings` / `SaveCashRegisterSettings` records both rules.
- A document goes to the register asked, linked to the cashier's shift on it; nothing asked = his newest open shift;
  a register where he has no open shift is refused while he has open shifts (409).
- Turning the rule off later does not close anything: open shifts stay until they are counted and closed; only a new
  second shift is refused.

## 27. Invoice by voice: daily limit per plan (invsys #36)

Run `sql/22_migration_voice.sql` **connected as invsys_app** (section 2), then rebuild and restart invsys (the startup
check stops invsys if the new table or column is missing). No new `.env` variable in invsys: the AI is Aleph, the
assistant of usersAppAK (its `ANTHROPIC_API_KEY`, same model as the chat), so usersAppAK must run #52 or later.

- The invoice screen (Factura / Tiquete electrónico, or the internal invoice) has **Dictate**, and the menu has
  **Documents → Invoice by voice** (`/invsys/voice-invoice`, the same screen with the panel open; same option as
  Invoice). The normal form does not change: the panel only fills it, and the document is saved by the same save
  after the user confirms the summary.
- Each sentence: the browser asks invsys to count it (`POST /companies/{companyId}/invoicing/voice/usage`), then
  sends it to usersAppAK `POST /aichat/voice-invoice`, which answers actions (add line, quantity, price, discount,
  customer, payments, ...). invsys never receives the words. Short answers ("yes", "the first one", "undo") are read
  by the browser and do not count.
- invsys #38: when Aleph could not answer (no connection, an error of usersAppAK such as "unknown route" when
  usersAppAK was not rebuilt), the browser gives the sentence back
  (`POST /companies/{companyId}/invoicing/voice/usage/return`, never below 0). "Add line" / "next product" is also
  read by the browser and does not count. Nothing to configure.
- Limit per company and day (Costa Rica date), from the plan: `tbl_inv_plan.voice_daily_limit` — NULL = no limit,
  0 = the plan does not include it, N = N sentences. First values: TRIAL 20, BASIC 40, STANDARD 80, BUSINESS 150,
  POSTPAID 300. Change one with:

  ```sql
  UPDATE public.tbl_inv_plan SET voice_daily_limit = 60, updated_at = now() WHERE plan_code = 'ELE_BASIC';
  ```

- Answers: 200 `{ day, used, limit, remaining, included, planCode }`; 429 when the sentences of today are used; 403
  when the plan has 0 or the user does not have the Invoice option; 409 without an active plan. The tracking
  (`GetVoiceUsage`, `TakeVoiceSentence` and their Failed) has only the counts and the plan code.
- Usage of a day: `SELECT * FROM public.tbl_inv_voice_usage ORDER BY usage_day DESC;`
- Dictation uses the browser (Chrome or Edge; not Firefox) and needs the microphone permission; typing always works.
  The React app needs the live assistant (`REACT_APP_ASSISTANT_MODE` not `mock`).

## 28. Sending queue to Hacienda (invsys #37)

Saving an electronic document (from any screen, the point of sale, the import, voice or other systems through the API;
also notes, cancellations, purchase and export invoices) **only puts it in the queue**: it is saved as `NOT_SENT` with
`next_attempt_at = now` and the save answers at once. It never waits for Hacienda and never starts a sending of its
own. Internal invoices (without electronic invoice) are never queued.

The **sender** of invsys works on the queue with a fixed team of workers: it signs and sends, asks for the answer,
retries (the same waits as section 17) and e-mails the customer. It takes the due documents **by turns per company**
(the first one of every company, then the second one...), so a big import of one company does not make the others
wait. It looks at the queue when a document is saved, when a worker finishes and more is waiting, and every 3 seconds.
Each document is taken in the database (a lease of 2 minutes), so two invsys processes never work on the same one.
Only **one Hacienda login per company at a time**: the other sendings of that company wait for its token; a refused
ATV user / password is not tried again for one minute (a burst of documents never repeats a wrong password many times,
which could lock the ATV user). "Send now", "Check now" and "Resend e-mail" stay immediate (the user waits for that
one document) and "Send now" / "Check now" always try the login again.

1. Run `sql/23_migration_sending_queue.sql` (as `invsys_app`): only an index so the sender finds the next documents
   fast with a big queue. invsys works without it, so the startup check does not ask for it.
2. Optional `.env` lines (the defaults are fine for one server):

```
# INVSYS_SENDING_WORKERS=4        # documents worked on at the same time by this process (1 to 32)
# INVSYS_SENDING_PER_COMPANY=2    # at most this many of ONE company at the same time (not more than the workers)
# INVSYS_RUN_MODE=all             # all | api | sender (below)
```

3. `INVSYS_RUN_MODE`:
   - `all` (default): one process serves the screens / API **and** does the background work (the sending queue and the
     mailbox reader of section 12). This is how invsys ran before.
   - `api`: only the screens / API. Documents are saved and wait in the queue; the mailboxes are not read. **Another
     invsys with `INVSYS_RUN_MODE=sender` must run**, or nothing is sent.
   - `sender`: only the background work, **no HTTP port**. Same binary, same `.env`, `connection.json` and database as
     the `api` process; run it as a second service (for example a second systemd unit). A wrong value is reported in
     the log and runs as `all`.
4. At startup invsys logs `Run mode: all` and, when it sends, `Sending to Hacienda: queue 4 workers, at most 2 per
   company, looks every 3s; waiting now: N, later: M; customer e-mails on`.

See the queue:

```sql
SELECT company_id, count(*) FILTER (WHERE next_attempt_at <= now()) AS waiting_now,
       count(*) FILTER (WHERE next_attempt_at >  now()) AS later
FROM public.tbl_inv_issued_document
WHERE electronic AND next_attempt_at IS NOT NULL
GROUP BY company_id ORDER BY waiting_now DESC;
```

The workers limit the work of **one** process; with two `sender` processes the limits apply to each one.


## 29. Receiver answers sent to Hacienda (invsys #39) — sql/24

The answer of the company to a received invoice or note (Receiver messages: accepted 05, partially accepted 06,
rejected 07) is now **sent to Hacienda** as a signed `MensajeReceptor` v4.4, with the same ATV user and `.p12` as the
issued documents (Company configuration). No new `.env` line.

1. Run `sql/24_migration_receiver_answers.sql` (as `invsys_app`) **before** starting this version: the startup check
   asks for `tbl_inv_received_event` and the new `answer_*` columns of `tbl_inv_received_document`.
2. On the screen: **Save** keeps a draft; **Save and send to Hacienda** (or **Send to Hacienda** later) makes it final:
   it takes its own consecutive (branch + terminal of the default cash register, type 05 / 06 / 07, 10 digits), the
   date, the main activity of the company and the Hacienda environment, and it can not be changed anymore.
3. The background sender (same process as section 28: `INVSYS_RUN_MODE=all` or `sender`) signs it once (file
   `ANSWER_XML`), sends it (`POST recepcion` with `consecutivoReceptor`) and asks for the result
   (`GET recepcion/{clave}-{consecutivo}`): 10 s, 30 s, 2 min, 10 min, then every hour, for 48 hours. Hacienda not
   answering: 1, 2, 5, 10, 30 minutes, then every hour. The answer of Hacienda is kept (`ANSWER_HACIENDA_XML`).
   Log at startup: `Receiver answers: answers to Hacienda: N due now, M later`.
4. **Rejected** (or **ERROR**) by Hacienda: the reason is shown and the company can answer again (new consecutive).
   A wrong ATV password / bad `.p12` is shown as "Company configuration: ..." and looked at again after 30 minutes or
   with **Send now**. An answer made in SANDBOX is never sent with PRODUCTION credentials (answer again).
5. It can not be sent when the document was not issued to the identification of the company, or Hacienda rejected
   the supplier document.

Endpoints (option Receiver messages, `lt` tracking with counts and statuses only):
`GET .../received-documents/{id}` (detail + history), `POST .../answer` (`creditPercent`, `send`),
`POST .../answer/send` (Send to Hacienda / Send now), `POST .../answer/check` (Check now).

Sandbox test: answer one received document of the sandbox with 05 + Send; it must end ACCEPTED.

```sql
SELECT received_id, answer_message_type, answer_consecutive, answer_hacienda_status, answer_send_attempts,
       answer_next_attempt_at, answer_last_error
FROM public.tbl_inv_received_document WHERE answer_sent ORDER BY updated_at DESC LIMIT 20;
```


## 30. Fiscal credits (invsys #40) — sql/25

The answer of #39 also says how much of the VAT of the purchase is a **credit** (`MontoTotalImpuestoAcreditar`) and
how much is an **expense** (`MontoTotalDeGastoAplicable`), by its condition:

| Condition | Credit |
|---|---|
| 01 general credit, 03 capital goods | the whole accepted tax |
| 02 partial credit | accepted tax × the percent typed |
| 04 current expense | 0 |
| 05 proportionality (prorrata) | accepted tax × the % of the company (or the one typed) |

Expense = accepted amount + (accepted tax − credit).

1. Run `sql/25_migration_fiscal_credits.sql` (as `invsys_app`) before starting this version (columns
   `tbl_inv_company.vat_proportionality_percent` / `_year`).
2. **Company configuration → Fiscal credits** (owners and managers): the proportionality % of the year, as your
   accountant calculates it. Condition 05 uses it when the answer has no percent.
3. **Reports → Fiscal credits**: every purchase answered 05 / 06, by the date of the supplier document, in colones.
   Only answers **accepted by Hacienda** are summed; sent ones are "pending"; saved / rejected ones are listed, not summed.
4. **Reports → VAT summary** now also shows the purchases credit and the **VAT to pay** (sales VAT − credit). It is a
   help for the D-104: your accountant decides.

`GET / PUT /companies/{companyId}/invoicing/fiscal-settings` (`lt` GetFiscalSettings / SaveFiscalSettings, no amounts).


## 31. Exonerations (invsys #41) — sql/26

A customer with an exoneration document (DGT authorization, diplomat, special law, free-trade zone...) pays less or
no VAT. The document is saved once in **Customers → Exonerations** (owners and managers; any user sees them) and
chosen on the invoice; every line with VAT then carries the `Exoneracion` of Hacienda v4.4:

- `TarifaExonerada` = the rate of the document (percentage points, 13 = all the VAT), at most the rate of the line;
- `MontoExoneracion` = base × TarifaExonerada / 100; `ImpuestoNeto` = tax − MontoExoneracion;
- the summary puts `MontoTotal × TarifaExonerada / Tarifa` in `TotalServExonerado` / `TotalMercExonerada`.

1. Run `sql/26_migration_exonerations.sql` (as `invsys_app`) before starting this version (table
   `tbl_inv_customer_exoneration`, `exoneration_id` on the documents, `exo_*` on the lines).
2. Only electronic invoices, tickets and notes with the customer (not purchase nor export invoices). The exoneration
   must be ACTIVE, already issued and not expired on the day of the document. Each line keeps a copy, so a credit note
   of those lines (or a cancellation) keeps the exoneration even if the customer's document changes later.
3. No delete: set an old exoneration INACTIVE. The PDF shows "Exonerado X %: number (−VAT)".
4. Not yet: the credit note code 12 ("exoneración posterior a la facturación").

Endpoints: `GET / POST .../customers/{customerId}/exonerations`, `PUT .../exonerations/{exonerationId}`
(`lt` with type, institution, rate and status, never the document number).


## 32. Cash closing list, declared amounts and active users (invsys #42)

No migration and no `.env` line.

- The cash closing (live and saved, `closing_summary` version 4) lists **every document of the shift**: time, type and
  number, customer, payment, total. Documents rejected by Hacienda are marked and not summed.
- At the close the cashier may **declare** the totals of card, SINPE Móvil, transfer and the other methods (only
  amounts, no authorization numbers); the closing shows expected / declared / difference for each one.
- Cash registers offer and show **only active users**: an active member of the company in AlephK whose AlephK user is
  active (`usfirebasedata`: `localstatus = 'ACTIVE'`, `active = 'true'`, `disabled = 'false'`, the same rule as the
  login). A user deactivated later disappears from the register and is removed the next time it is saved. AlephK is
  the only switch.


## 33. The origin of each document and documents from other systems (invsys #43) — sql/27

Every document of the company passes through Aleph Invoicing and is in **Issued documents**, wherever it was made.
Each document now keeps its **origin**: where it was made (`channel`) and the system that sent it (`source_system`).

| Origin | channel | source_system |
|---|---|---|
| Invoice and the other forms | FORM | INVSYS |
| Point of sale | POS | INVSYS |
| Invoice by voice | VOICE | INVSYS |
| Import invoices (Excel / CSV) | IMPORT | IMPORT |
| Another system (Service Hub, a restaurant...) | EXTERNAL | its code, e.g. `SERVICE_HUB` |

1. Run `sql/27_migration_document_origin.sql` (as `invsys_app`) before starting this version (column `channel`,
   check `ck_inv_issued_channel`, index `ix_inv_issued_origin`). Old imported documents become IMPORT and old
   documents of other systems EXTERNAL; the rest stay FORM (old point of sale and voice documents can not be told apart).
2. **Issued documents**: Origin column and filter (`?origin=FORM|POS|VOICE|IMPORT|EXTERNAL|<system code>`); the
   answer lists the other systems of the company (`systems`). The detail shows the origin.
3. **Reports**: Origin filter (`&origin=`) and the Summary grouped by origin (`groupBy=ORIGIN`); the report options
   list the other systems.

**Documents from other systems** (Service Hub, restaurants, AlephTelos...), `POST .../invoicing/issued-documents` with
`"source"` and `"externalId"`:

- The cashiers are created **only in Aleph Invoicing** (Cash registers). The other system copies them
  (`GET .../invoicing/cash-registers`) and sends `"cashRegisterId"` with every document: required for another system
  (400 without it). The register must be one the user of that system may use.
- Those documents **never go into an Aleph Invoicing cash shift**, even when that user has one open: the other system
  closes its own cash.
- `"channel"` is only for the Aleph Invoicing screens (`POS`, `VOICE`); another system sending it gets a 400.
- Plan: the documents count against the company's Aleph Invoicing plan. Without an active plan, or with no documents
  left, the answer is 409 with `{"code":"NO_ACTIVE_PLAN"}` or `{"code":"PLAN_LIMIT"}` and a message that starts with
  "Aleph Invoicing:", so the other system can show it to its user.

No new `.env` line. `lt` tracking keeps codes only (channel, source, the plan code).

## 34. Brands of one company and one identification number per company (invsys #44) — sql/28

One legal identification number invoices from **one** company of Aleph Invoicing: same Hacienda configuration,
`.p12` key, consecutive numbers, plan and VAT reports. Other brands of the same owner are **brands** of that company
(trade name + logo), not a second company.

1. Run `sql/28_migration_brands.sql` (as `invsys_app`) before starting this version: `tbl_inv_company.multi_brand`,
   `tbl_inv_brand`, `tbl_inv_brand_logo`, `tbl_inv_branch.brand_id`, `tbl_inv_issued_document.brand_id`. The old
   documents stay of the company itself. Optional check at the end of the script: identification numbers used by more
   than one company.
2. **Brands** (OWNER / MANAGER change them, any member reads them): `GET/POST .../invoicing/brands`,
   `PUT .../brands/{brandId}` (name 3–80 = Hacienda NombreComercial, optional e-mail and phone, active),
   `PUT/DELETE .../brands/{brandId}/logo` (PNG / JPEG up to 300 KB; a new logo is a new row, old documents keep theirs),
   `GET .../brands/logos/{logoId}` (the image), `PUT .../brands/settings {"multiBrand": true}`,
   `PUT .../brands/branches {"branches":[{"branchId":1,"brandId":2}]}` (default brand of each branch).
   Brands are never deleted: they are turned off.
3. **Documents**: with Multi-brand on, `"brandId"` in `POST .../issued-documents` (also from other systems), or the
   default brand of the branch of the register; without it the company itself. The brand name goes in
   `Emisor/NombreComercial` of the XML, the PDF, the 80 mm ticket and the e-mail (From name); its e-mail receives the
   answers (Reply-To) and its phone / e-mail / logo are printed. The document keeps them in `parties.brand`. Credit and
   debit notes keep the brand of their document. With Multi-brand off a `brandId` answers 400.
4. **Issued documents and Reports**: Brand filter (`?brand=<id>` or `COMPANY` = without brand), the brand name in each
   row, Summary grouped by brand (`groupBy=BRAND`); the report options list the brands.
5. **One identification number per company**: saving the Company configuration answers 409
   `{"code":"IDENTIFICATION_IN_USE"}` when another active company already invoices with that number (with electronic
   invoice, any other company counts; without it, only companies that send to Hacienda). Add the brand in Brands of
   that company instead. In AlephK (usersAppAK #57) the owner may still have two companies with the same number (e.g.
   two brands in AlephTelos with their own plans), after confirming it.

No new `.env` line. `lt` tracking keeps ids, switches and counts only (never brand names, e-mails or phones).

## 35. Brand logos in Firebase Storage, Brand in the point of sale, by voice and in the import (invsys #45) — sql/29

1. Run `sql/29_migration_brand_logo_firebase.sql` **as `invsys_app`** before starting this version
   (`tbl_inv_brand_logo.storage_path`, `logo_url`). If `sql/28` was run as `postgres`, the Brands screen says "An
   internal error occurred while reading the brands" and the startup shows `Startup check WARNING rights: ...
   tbl_inv_brand`; fix it connected as `postgres`:
   `ALTER TABLE public.tbl_inv_brand OWNER TO invsys_app; ALTER TABLE public.tbl_inv_brand_logo OWNER TO invsys_app;`
2. **Logos in Firebase Storage** (the same bucket as AlephTelos): the Brands screen uploads the image to
   `companies/{companyId}/invoicing-brands/{brandId}/<uuid>-<file>` and sends
   `PUT .../brands/{brandId}/logo` with JSON `{"logoUrl": "<download URL>", "storagePath": "<that path>"}`. invsys
   accepts only `https://firebasestorage.googleapis.com/v0/b/<bucket>/o/...?alt=media` URLs inside that folder
   (like shao), downloads the image once (PNG / JPEG, max 300 KB, no redirects, 15 s) and keeps a **copy** with the
   URL: printing or sending a document again never depends on Firebase. Firebase unreachable or the file missing:
   502 "the logo could not be read from Firebase Storage: try again" (nothing saved). The multipart upload of #44 is
   still accepted. The URL (it has a token) is never returned nor tracked.
3. Optional `.env` line (not a secret): `FIREBASE_STORAGE_BUCKET=kdauth-9893b.firebasestorage.app` = only that bucket
   is accepted. Without it any Firebase bucket is accepted, but the company and brand folder is still required. The
   startup writes which one is used (`Brand logos: ...`).
4. **Firebase Storage rules**: publish the new `invoicing-brands` block of `p3/storage.rules` (AlephK #56) in the
   Firebase console, or the upload of the screen is refused ("unauthorized").
5. **Import**: optional column `Brand` / `Marca` (the name of an active brand, case and spaces ignored; needs
   Multi-brand on). Empty: the brand of the branch of the register, or the company.
6. **Point of sale and invoice by voice** (frontend #45, usersAppAK #59): with Multi-brand on, the point of sale has a
   Brand field (starts on "Automatic" = the brand of the branch) and Aleph understands "marca ..." / "brand ..." in the
   invoice by voice. Both send `brandId` as the form does.
7. **Notes**: a debit or credit note (02 / 03) and a cancellation ALWAYS keep the brand of their document; a `brandId`
   sent with a note is ignored.

## 36. The economic activity of each brand (invsys #46) — sql/30

1. Run `sql/30_migration_brand_activity.sql` **as `invsys_app`** before starting this version (`tbl_inv_brand.activity_code`).
2. **Company configuration → Economic activities**: add every activity of the identification exactly as Hacienda (ATV)
   shows it (6 characters, for example `6209.0`), one of them the default.
3. **Settings → Brands**: each brand can choose one of those activities ("Company default" = the default activity).
   `GET .../brands` returns `activities` (the active ones, the default first) and each brand its `activityCode`;
   `POST` / `PUT .../brands` take `"activityCode"` (`""` = the default; another value must be an active activity).
4. A document with a brand (form, point of sale, voice, import, the default brand of the branch, or `brandId` of another
   system) is issued with the activity of that brand: XML `CodigoActividadEmisor`, the PDF and the column
   `activity_code`. Without a brand, or a brand without its own activity: the default activity, as before.
5. Notes and cancellations keep the brand **and the activity** of their document (from `parties.brand.activityCode`),
   even if the brand changed later.
6. If the activity of the brand is no longer active, the document is refused (400 "invalid brand: its economic activity
   is no longer active in Company configuration; choose another one in Brands"). Company configuration refuses to
   remove an activity an active brand uses ("used by the brand ...").
