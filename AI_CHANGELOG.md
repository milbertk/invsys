# AI Change Log — invsys (AlephK invoicing core, Go backend)

Keeps the latest 15 changes made with Claude (oldest are removed). Newest first.

---

## 54. 2026-12-14 — Invoice PDF: a brand first with "Una marca de <legal name>"; activity codes; legal line at the end

**Backups:** `.ai_backups/2026-12-14_before_pdf_brand_activity/` (`__` = `/`). No migration, no new file.

**Description:** Milbert: with a brand the PDF should lead with the brand and end with a small "a brand of <company>";
check the Hacienda requirements of the printed version. The resolution line was already in the footer
("Comprobante electrónico versión 4.4 · Resolución MH-DGT-RES-0027-2024"); the PDF did not show the economic activity
codes of the XML (CodigoActividadEmisor / Receptor); the QR of MH-DGT-RES-0027-2024 is suspended by Hacienda (not
added). Approved "please go ahead" (point 3 not chosen: the legal line is repeated once at the end, the footer stays).
- `bussunessLedger/blinvoiceissued/bPDF.go`: with `parties.Brand` the bold title is the brand (CommercialName) and the
  last header line is "Una marca de <company.Name>" (italic, small); without a brand nothing changes. "Actividad
  económica: <code>" for the company (the brand's activity when it has one, #46) and for the customer when it has one.
  After the notes of an electronic document: "Comprobante electrónico versión 4.4, emitido conforme a la Resolución
  MH-DGT-RES-0027-2024 de la Dirección General de Tributación." Every PDF made from now on (also of older documents:
  the PDF is made when it is opened).
- `bPDF_test.go`: `TestPDFBrandActivityAndLegal`. `bBrand_test.go`: expects "(Una marca de Empresa Legal SA)".
Tested: vet, `go test ./...` (all ok); the real PDF of 09900002010000000001 (Kuantum) rendered and checked.
**Revert:** stop invsys, copy the `.bak` files back (restores #53), rebuild + start.

---

## 53. 2026-12-14 — Reports RECEIVED (supplier invoices by answer) and BALANCE (sales vs purchases)

**Backups:** `.ai_backups/2026-12-14_before_received_balance_reports/` (`__` = `/`; the README lists the 4 new files).
No migration, no new endpoint (GET .../invoicing/reports/{report}), same option INV_REPORTS_ACCESS.

**Description:** Milbert wants to control spending: the supplier invoices of Receiver messages by status (accepted total /
partial, pending, rejected) in a range of dates, and a balance with three parts (sales with Hacienda status, received
purchases with the answer, own purchase invoices) with summary + detail. Defaults approved: sales net of notes, accepted
statuses, supplier document date. Approved "Yes, go ahead, apply it, please."
- New `dataBasesLedger/invoicereport/report_received.go`: `SelectReceivedRows` (types 01/02/03 with XML, by
  COALESCE(issue_date, created_at), status filter). `report_filter.go`: `ReportFilter.HaciendaIn` (IN list).
- New `bussunessLedger/blinvoicereport/bReceived.go`: `buildReceived` (local currency; 05/06 count with the accepted
  amount, others with the document amounts; supplier credit notes sign -1; by status ACCEPTED/PARTIAL/PENDING/REJECTED).
- New `bBalance.go`: `buildBalance` (sales = categories SALE/EXPORT signed; purchases = category PURCHASE turned so a
  purchase invoice adds to the spending; received from buildReceived; spending; balance = sales - spending).
- `bFilters.go`: reports RECEIVED / BALANCE (in `Reports`), `ReportInput.Received / Sales / Purchases`, filters
  (received: ALL, PENDING, ACCEPTED_ANY, ACCEPTED, PARTIAL, REJECTED; sales / purchases: ACCEPTED (+ NA), PENDING
  (NOT_SENT, SENT, PROCESSING, ERROR), REJECTED, ALL), `filterValue`; both always LOCAL. Defaults: RECEIVED all;
  BALANCE accepted / accepted total + partial / accepted. `bReports.go`: dispatch + `balanceReport`.
- `HandlerLedgers/invoicereportininvsys/HGetReport.go`: query `received`, `sales`, `purchases`; tracking unchanged
  (`lt` GetReport with SearchFilters(r), which records the new filters).
- New `bBalance_test.go`.
Tested: build, vet, `go test ./...` (all ok); both reports against the local database (read only): RECEIVED 2026 = 14
documents (2 accepted ₡17 190, 1 partial ₡800, 11 pending ₡466 947); BALANCE December with the defaults = sales
₡57 353.80, received ₡5 999.99, purchase invoices ₡26 170.80, balance ₡25 183.00.
**Revert:** stop invsys, copy the `.bak` files back (restores #52), delete the 4 new files, rebuild + start. Revert React
#60 too.

---

## 52. 2026-12-14 — A register opened by a user is only his (every register); a second open register needs confirmation

**Backups:** `.ai_backups/2026-12-14_before_one_register_per_user/` (`__` = `/`). No migration, no new file.

**Description:** Milbert: a register opened by a user can not be used by anybody else; with "several open registers"
off a user works with one; on, he can open a second one but must confirm it (the screen asks to type a number).
Owners and managers are blocked too (recommended; not objected). Approved "Yes, please go ahead, apply it ...".
- `bussunessLedger/blinvoicecashregister/bRegisters.go`: `ResolveRegister` refuses ANY register with another user's
  open shift (was: only with shift control, #51); with several open registers allowed, a free register that controls
  shifts can be chosen while the user has another open (`secondShiftChoice`, pure); `ClaimShiftForIssue` checks the
  busy register for every register in the save transaction, and a second automatic shift needs
  `RegisterChoice.ConfirmSecondShift`. `bShifts.go`: `OpenShiftInput.ConfirmSecondShift`; `BOpenShift` refuses a second
  open register without it. `bErrors.go`: `ErrSecondShiftNotConfirmed`; `ErrUserHasOpenShift` text ("open cash
  register", the new name of the setting).
- `bussunessLedger/blinvoiceissued/bIssue.go`: `IssueInput.ConfirmSecondShift` -> the register choice.
  `blinvoiceimport/bImport.go`: `ImportOptions.ConfirmSecondShift` -> every document; ErrSecondShiftNotConfirmed is a
  row error. `HCheckImport.go`: form field `confirmSecondShift` + tracking.
- Handlers: 409 for ErrSecondShiftNotConfirmed (issued documents, cash registers); `lt` `OpenShift` +
  confirmSecondShift.
- `bCashRegisters_test.go`: `TestSecondShiftChoice`; the nil-exec claim cases updated.
Tested: build, vet, `go test ./...` (all ok); a ROLLED BACK transaction on the local database (owner shift on register 1
without shift control: another user -> "in use by owner@test since ..."; a test register with shift control: several
registers off -> "you already have an open cash register: close it first ...", on without confirmation -> "confirm
that you want to open a second one", confirmed -> second automatic shift); after the rollback nothing changed.
**Revert:** stop invsys, copy the `.bak` files back (restores #51), rebuild + start. Revert React #58 too.

---

## 51. 2026-12-13 — Shift control per cash register: a sale opens the shift; the register is the user's until closed — sql/31

**Backups:** `.ai_backups/2026-12-13_before_register_shift_control/` (`__` = `/`). **Migration:** new
`sql/31_migration_register_shift_control.sql` (`tbl_inv_cash_register.shift_control`, `tbl_inv_cash_shift.auto_opened`,
both BOOLEAN DEFAULT FALSE) — ALREADY RUN on the local database (2026-12-13); run it on any other database BEFORE
starting this version (`RequiredInvsysColumns` checks it).

**Description:** Milbert wants, per register (not a company setting), "Control shifts on this register": a sale opens
the user's shift automatically and nobody else can use the register until it is closed (by him, an owner or a
manager). Off = as before. Opening cash of an automatic shift: ₡0 (recommended; not asked). Approved "Please, yes, go
ahead. Apply it."
- `dataBasesLedger/invoicecashregister/cash_register.go`: `ShiftControl` (select / insert / update);
  `LockRegisterForIssue` also returns shift_control. `shift.go`: `AutoOpened` (select / Open). `register_settings.go`:
  `SelectBusyRegisters` (register, user label, opened at). `dbManager/health.go`: the 2 new columns.
- `bussunessLedger/blinvoicecashregister/bRegisters.go`: `RegisterInput.ShiftControl`; `RegisterChoice.ShiftControl /
  AutoOpened / System`; `ResolveRegister` refuses a controlled register with another user's open shift
  (`RegisterBusyError`, errors.Is `ErrRegisterBusy`: who and since when); `ConfirmChoice` re-reads shift_control under
  the lock; new `ClaimShiftForIssue` (in the save transaction, cashier lock): own open shift -> use it; another user's ->
  RegisterBusyError; none -> opens one (opening 0, auto_opened, note) unless the user has another open shift and
  several are not allowed (ErrUserHasOpenShift); a race on the unique index -> busy. Documents of another system
  (`ResolveRegisterForSystem`, System=true) never get a shift. `MyRegistersView.busyRegisters`. `bErrors.go`:
  `ErrRegisterBusy` (`ErrRegisterInUse` already meant "used, can not be deleted").
- `bussunessLedger/blinvoiceissued/bIssue.go`: after ConfirmChoice, `ClaimShiftForIssue` and `doc.ShiftID` from the
  choice. `blinvoiceimport/bImport.go`: ErrRegisterBusy / ErrUserHasOpenShift are row errors.
- Handlers: 409 for ErrRegisterBusy / ErrUserHasOpenShift (issued documents) and ErrRegisterBusy (cash registers);
  `lt` `CreateCashRegister` / `UpdateCashRegister` + shiftControl (IssueDocument already records shiftId).
- `bCashRegisters_test.go`: `TestRegisterShiftControl`.
Tested: build, vet, `go test ./...` (all ok); migration run; a ROLLED BACK transaction on the local database: register
1 with shift_control, ConfirmChoice reads it, the owner's own open shift is reused, another user gets "the cash register
Caja 1 is in use by milbert123@gmail.com since 13/12/2026 22:46 ..."; after the rollback: 1 open shift, shift_control
false (nothing changed).
**Revert:** stop invsys, copy the `.bak` files back (restores #50), delete sql/31, rebuild + start (the columns can stay;
UNDO in sql/31). Revert React #57 too.

---

## 50. 2026-12-13 — Import invoices: automatic Reference when empty; branch / cash register of the file

**Backups:** `.ai_backups/2026-12-13_before_import_auto_reference/` (`__` = `/`). No migration, no new setting, no new
endpoint.

**Description:** Milbert thought Reference was the consecutive and wanted it automatic, and wanted to choose the branch
and the cash register before loading the file. Reference is the sale number (external ID that blocks invoicing twice);
the consecutive was already automatic. Approved "Yes, go ahead, apply it."
- `bussunessLedger/blinvoiceimport/bColumns.go`: Reference Required NO + help (it is not the consecutive; empty =
  automatic; the risk of changing the file); `mapHeader` no longer needs the Reference column (only one column of the
  template).
- `bImport.go`: a row without reference gets `IMP-<8 hex of the cells of the file>-<row>` (`fileFingerprint` of the
  cells, so saving the file again keeps the references; `autoReference`); `RowCheck.autoReference`,
  `ImportCheckView.autoReferences` + a file warning. `ImportOptions.CashRegisterID`: checked once with
  `blinvoicecashregister.ResolveRegister` (same rules as an invoice: allowed registers, open shift) -> 4xx with its
  message; every READY document carries `cashRegisterId`; `ImportCheckView.register` {id, name, branch, terminal}.
- `HandlerLedgers/invoiceissuedininvsys/HCheckImport.go`: form field `cashRegisterId` (positive number, else 400);
  tracking (`lt`) `CheckImport` / `CheckImportFailed` + cashRegisterId, autoReferences.
- `bImport_test.go`: header without Reference, `TestAutoReference`.
Tested: build, vet, `go test ./bussunessLedger/blinvoiceimport/`; a temporary program against the local database
(nothing saved): a row without reference -> IMP-47067A10-0002 READY, the other keeps V-TEST-1; with register 1 every
document has cashRegisterId 1 (Caja 1, 099 / 00001); register 999999 -> "cash register not found"; 0 documents saved.
**Revert:** stop invsys, copy the `.bak` files back (restores #49), rebuild + start. Revert React #55 too.

---

## 49. 2026-12-12 — Advanced search of the reference document (number, customer, range of dates)

**Backups:** `.ai_backups/2026-12-12_before_reference_advanced_search/` (`__` = `/`; the README lists the new file). No
migration, no new setting, no new endpoint.

**Description:** a credit note cannot be made without its reference document; when the quick search does not find it,
Milbert wants a button with more specific filters (range of dates first, number, customer). Approved "Yes, go ahead,
apply it." The quick search (`q`) works as before.
- `dataBasesLedger/invoiceissued/issued_document.go`: `ReferenceFilter` + `Number`, `Customer`, `From`, `To`;
  `SelectReferenceCandidates` adds optional conditions $5..$8 (number in consecutive / key / internal number; customer
  in receiver name / ID, without accents; issued_at >= from and < the day after "to").
- `bussunessLedger/blinvoiceissued/bQuery.go`: new `ReferenceQuery` and `referenceFilter` (pure); `BReferenceCandidates
  (companyID, ReferenceQuery)`: types checked as before, number without spaces / dashes, dates YYYY-MM-DD Costa Rica
  (`parseDay` of bList.go), "to" not before "from", customer <= 100, number <= 50; 50 results with any advanced
  filter (20 for the quick search, as before).
- `HandlerLedgers/invoiceissuedininvsys/HGetIssuedReferences.go`: reads `number`, `customer`, `dateFrom`, `dateTo`;
  same permission (IssueOptions); tracking unchanged (`lt` `GetIssuedReferences` with `SearchFilters(r)`, which already
  records the new parameters; `GetIssuedReferencesFailed` with the status, 400 for a bad date).
- New `bussunessLedger/blinvoiceissued/bReferences_test.go`.
Tested: build, vet, `go test ./bussunessLedger/blinvoiceissued/`; the query against the local database (quick search
"a" = the same 4 documents as before, December range, number, customer + day, an empty range).
**Revert:** stop invsys, copy the `.bak` files back (restores #48), delete `bReferences_test.go`, rebuild + start.
Revert React #51 too.

---

## 48. 2026-12-11 — "Test connection" of the ATV user and password in Company configuration

**Backups:** `.ai_backups/2026-12-11_before_test_login/` (`__` = `/`; the README lists the 5 new files). No migration,
no new setting.

**Description:** the owner wants to check the ATV user and password with Hacienda before the first invoice and see why
Hacienda refuses them. Approved "Please go ahead." (the optional extra, waking the documents blocked by a configuration
problem after a successful test, was NOT included: it needs its own approval).
- New `bussunessLedger/blhaciendaapi/bTestLogin.go` (+ `bTestLogin_test.go`): `TestLogin` = always a NEW login (no
  token in memory, no refused memory), one per ATV user at a time; reads Hacienda's answer: OK, BAD_CREDENTIALS,
  ACCOUNT_DISABLED, ACCOUNT_LOCKED, ACCOUNT_NOT_READY, WRONG_CLIENT, NOT_ALLOWED, TIMEOUT, UNAVAILABLE, with the HTTP
  status, `error` / `error_description` of Hacienda, the session time and the account name; the token is never
  returned; a network error keeps only its kind (no address). A refused password is remembered for the sendings (a
  minute, as #37); an accepted one keeps its token.
- `bussunessLedger/blhaciendaapi/bToken.go`: the login request moved to `postLogin` and the token cache to
  `storeToken` (shared by `Token` and `TestLogin`; same behaviour and messages).
- New `bussunessLedger/blinvoicecompany/bTestLogin.go` (+ `bTestLogin_test.go`): `BTestHaciendaLogin` tests the
  values on the screen, an empty field uses the saved one (never saved by the test); answered here without calling
  Hacienda: NO_USER, NO_PASSWORD, WRONG_ENVIRONMENT (@stag user with Production / @prod with Sandbox); warning
  IDENTIFICATION_MISMATCH (cédula inside the user); at most 5 tests that reach Hacienda per company every 10 minutes
  (`TooManyLoginTestsError`, 429). `bErrors.go`: `ErrorDetails` code TOO_MANY_LOGIN_TESTS + retryAfterSeconds.
- New `HandlerLedgers/invoicecompanyininvsys/HTestHaciendaLogin.go`: `POST .../setup/hacienda/test-login` (OWNER /
  MANAGER); `lt` `TestHaciendaLogin` (environment, code, calledHacienda, usedSavedUser / usedSavedPassword, warnings,
  httpStatus, durationMs) and `TestHaciendaLoginFailed` (status); never the user, password, token or Hacienda's
  text. `invoiceCompanyHandlerCommon.go`: 429 + the route in the comment. `router/router.go`: the route.
Tested: vet + unit tests; new local suite login48 (31 checks: saved values, typed wrong password not saved, Hacienda's
reasons, local checks without calling Hacienda, 403 / 400 / 405, the limit of 5 + Retry-After, no secret in the
answer, tracking or logs); sending24 115, keystatus 20, brand44 108, issued23 185, origin43 43, import30 58, external29
48, voice36 51, report34 79, cashreg26 152, cash33 81, shifts35 45, exo41 50, answers39 96, recv 102, answer20 22.
**AI knowledge:** updated (React #48, usersAppAK #62).
**Revert:** stop invsys, copy the `.bak` files back (restores #47), delete the 5 new files, rebuild + start. Revert
React #48 / usersAppAK #62 too.

---

## 47. 2026-12-10 — The list of economic activities in Company configuration; the brand guard on every save

**Backups:** `.ai_backups/2026-12-10_before_activity_list/` (`__` = `/`). No new files, no migration.

**Description:** Brands offered only the default activity ("economic activity by default"): Company configuration had
one field and saving it replaced the whole list; the #46 guard was only on `PUT .../setup/hacienda/activities`, a
route the screen does not use. Approved "Yes, go ahead."
- `bussunessLedger/blinvoicecompany/bActivities.go`: `keepBrandActivities` (shared guard: an activity used by an
  active brand stays).
- `bussunessLedger/blinvoicecompany/bCompanyConfig.go`: the guard also in `BSaveCompanyConfig` (the save of the
  screen) before `ReplaceActivities`.
- `bussunessLedger/blinvoiceissued/bIssue.go`: `useBrandActivity` returns an error: an electronic document whose
  brand activity is not 6 characters is refused (409, setup incomplete; no brand name in the message) instead of an
  XML without `CodigoActividadEmisor`. `bBrand_test.go`: `TestUseBrandActivity`.
- `HandlerLedgers/invoicecompanyininvsys/HSaveCompanyConfig.go` / `HSaveActivities.go`: `lt`
  `SaveCompanyConfigFailed` / `SaveEconomicActivitiesFailed` (status and count only, never the message).
Tested: vet + unit tests; brand44 now 108 checks (G3: Company configuration can not remove an activity a brand uses,
saves the list with another default, a brand activity of 4 characters is refused with a clear message), issued23
185, origin43 43, import30 58, external29 48, sending24 115, voice36 51, report34 79, cashreg26 152, cash33 81,
shifts35 45, exo41 50, answers39 96, recv 102, answer20 22, keystatus 20.
**AI knowledge:** updated (React #47, usersAppAK #61).
**Revert:** stop invsys, copy the `.bak` files back (restores #46), rebuild + start. Revert React #47 / usersAppAK
#61 too.

---

## 46. 2026-12-10 — The economic activity of each brand — sql/30

**Backups:** `.ai_backups/2026-12-10_before_brand_activity/` (`__` = `/`; the README lists the new files).

**Description:** with brands, the owner chooses the brand of each invoice only to change the logo and the economic
activity ("it's the only thing that changes"); approved "Please go ahead" (one activity per brand, chosen from the
company activities; the brand decides, no separate field on the invoice).
- New `sql/30_migration_brand_activity.sql`: `tbl_inv_brand.activity_code` + check `ck_inv_brand_activity` (UNDO in
  the header). `dataBasesLedger/dbManager/health.go`: the column is required.
- `dataBasesLedger/invoicebrand/brand.go`: `BrandS.ActivityCode` in select / insert / update;
  `SelectActiveBrandActivities`.
- `bussunessLedger/blinvoicebrand/bBrands.go`: `BrandInput.ActivityCode`, `BrandsView.Activities` (`ActivityOption`),
  `checkBrandActivity` (an active activity of the company), `Snapshot.ActivityCode`, `activeSnapshot` +
  `ErrBrandActivityInactive` for a new document (no brand name in the message: it goes to the tracking).
- `bussunessLedger/blinvoiceissued/bIssue.go`: `useBrandActivity` (the issuer activity of a document with a brand;
  notes / cancellations from the brand of their document).
- `bussunessLedger/blinvoicecompany/bActivities.go`: `activitiesInUse` (an activity used by an active brand stays) +
  new `bActivitiesBrand_test.go`.
- `HandlerLedgers/invoicebrandininvsys/HSaveBrand.go`: `activityCode` in the doc comment; `lt` with `ownActivity`.
- `SETUP_README.md`: psql line + section 36.
Tested: vet + unit tests; brand44 now 95 checks (activities list, unknown / malformed activity 400, ticket with the
brand activity in the column, parties and XML `CodigoActividadEmisor`, company documents keep the default, activity in
use can not be removed, credit note keeps the activity of its document after the brand changed, activity turned off
→ 400, tracking without names), issued23 185, origin43 43, import30 58, external29 48, sending24 115, voice36 51,
report34 79, cashreg26 152, cash33 81, shifts35 45, exo41 50, answers39 96, recv 102, answer20 22, keystatus 20.
**AI knowledge:** updated (React #46, usersAppAK #60).
**Revert:** stop invsys, copy the `.bak` files back (restores #45), delete `sql/30` and `bActivitiesBrand_test.go`,
rebuild + start; UNDO of `sql/30` only if needed. Revert React #46 / usersAppAK #60 too.

---

## 45. 2026-12-09 — Brand logos in Firebase Storage with a copy in invsys; Brand column in the import — sql/29

**Backups:** `.ai_backups/2026-12-09_before_brand_firebase/` (`__` = `/`; the README lists the new files).

**Description:** asked that the brand logo use the same Firebase Storage as AlephTelos, that the brand be available in
every invoice option with Multi-brand (notes and cancellations keep it) and that the voice invoice and Aleph know it;
approved "Yes, go ahead. Apply your recommendations" (Firebase + a copy in invsys; debit notes keep the brand too).
- New `sql/29_migration_brand_logo_firebase.sql`: `tbl_inv_brand_logo.storage_path`, `logo_url` (UNDO in the header;
  also the fix for `sql/28` run as `postgres`).
- `dataBasesLedger/dbManager/health.go`: the two columns are required.
- `dataBasesLedger/invoicebrand/brand.go`: `LogoS.StoragePath` / `LogoURL` (the URL is never sent back), insert / select.
- New `bussunessLedger/blinvoicebrand/bFirebaseLogo.go` (+ `bFirebaseLogo_test.go`): `ValidateFirebaseLogo` (https
  `firebasestorage.googleapis.com/v0/b/<bucket>/o/...?alt=media`, `FIREBASE_STORAGE_BUCKET` when set, folder
  `companies/{companyId}/invoicing-brands/{brandId}/`, no `..`, path = URL), `BSaveFirebaseLogo` (brand first, download
  once: 15 s, no redirects, max 300 KB, PNG / JPEG by the bytes; the copy + URL saved), `ErrLogoDownload`.
- `HandlerLedgers/invoicebrandininvsys/HBrandLogo.go`: `PUT .../brands/{brandId}/logo` with JSON = Firebase logo
  (multipart still accepted); `lt` `SaveBrandLogo` / `Failed` with `source` firebase | upload, never the URL.
  `invoiceBrandHandlerCommon.go`: `ErrLogoDownload` → 502 with a fixed message.
- `bussunessLedger/blinvoiceimport` (`bColumns.go`, `bRows.go`, `bImport.go`, test): optional column Brand / Marca
  (active brand by name; needs Multi-brand; empty = the brand of the branch, or the company).
- `bussunessLedger/blinvoiceissued/bIssue.go`: a debit / credit note (02 / 03) ALWAYS keeps the brand of its document
  (a `brandId` sent with it is ignored; before, a brandId won); `isNoteType`.
- `main.go`: startup line `Brand logos: ...` (bucket or any). `SETUP_README.md`: psql line + section 35.
Tested: vet + unit tests; brand44 now 78 checks (a credit note keeps its brand; Firebase logo with a local stand-in of Firebase: copy kept when the
file is gone, missing file 502, GIF / over 300 KB / other site / other brand folder / other bucket / unknown field
400, unknown brand 404, cashier 403, tracking without URL or token), issued23 185, origin43 43 (its plan date now
uses Costa Rica's date), import30 58 (24 columns), external29 48, sending24 115, voice36 51, report34 79, cashreg26
152, cash33 81, shifts35 45, exo41 50, answers39 96, recv 102, answer20 22, keystatus 20.
**AI knowledge:** updated (React #45, usersAppAK #59).
**Revert:** stop invsys, copy the `.bak` files back (restores #44), delete `sql/29`, `bFirebaseLogo.go`,
`bFirebaseLogo_test.go`, rebuild + start; UNDO of `sql/29` only if needed. Revert React #45 / usersAppAK #59 / AlephK
#56 too.

---

## 44. 2026-12-09 — Brands of one company (trade name, logo, e-mail, phone; default brand per branch; documents with a brand); one identification number per company — sql/28

**Backups:** `.ai_backups/2026-12-09_before_brands/` (`__` = `/`; the README lists the new files).

**Description:** has two businesses (brands) under the same legal ID. Agreed: one identification number invoices from
ONE company of Aleph Invoicing (same Hacienda key, consecutive numbers, plan and VAT reports) and its other brands are
"trade names" with their own logo; in AlephK / AlephTelos a second company with the same ID is allowed (usersAppAK
#57). Approved "Please go ahead ... create this change and go ahead".
- `sql/28_migration_brands.sql`: `tbl_inv_company.multi_brand`, `tbl_inv_brand` (name 3–80 unique per company,
  e-mail, phone, logo_id, active), `tbl_inv_brand_logo` (a new logo is a new row), `tbl_inv_branch.brand_id`,
  `tbl_inv_issued_document.brand_id` + index. UNDO in its header. `health.go` checks them.
- New `dataBasesLedger/invoicebrand`, `bussunessLedger/blinvoicebrand` (NormalizeBrand, ValidateLogo, BGetBrands,
  BSaveSettings, BCreateBrand / BUpdateBrand, BSaveLogo, BGetLogo, BSaveBranchBrands, ResolveForDocument, Snapshot)
  and `HandlerLedgers/invoicebrandininvsys` (GET / POST `.../brands`, PUT `.../brands/{id}`, PUT / DELETE
  `.../brands/{id}/logo`, PUT `.../brands/settings`, PUT `.../brands/branches`, GET `.../brands/logos/{logoId}`; reading
  = any member, changing = OWNER / MANAGER; `lt` with ids / switches / counts only). Router.
- Documents: `brandId` in the issue body (also other systems; 400 with Multi-brand off, turned off or unknown); without
  it the default brand of the branch of the register (Multi-brand on), else the company. The brand goes in
  `parties.brand` (name, e-mail, phone, logo id) and its name in `Emisor/NombreComercial`; `brand_id` saved. Notes and
  cancellations keep the brand of their document. PDF: brand logo / phone / e-mail; e-mail: From = brand, Reply-To =
  brand e-mail.
- Issued documents `?brand=<id>|COMPANY` + `brandId` / `brandName` per row; Reports `brand` filter, `groupBy=BRAND`
  (key `COMPANY` = without brand), options `multiBrand` + `brands`.
- `blinvoicecompany`: `ErrIdentificationInUse` (409, `result.code` IDENTIFICATION_IN_USE) when another active company
  already invoices with that number (`invoicecompany.OtherCompanyUsesIdentification`), in Company configuration and the
  Hacienda save. SETUP_README §34.
Tested: vet / unit (NormalizeBrand, ValidateLogo, SnapshotOf, ParseBrand, the brand on the e-mail / PDF / list, the
brand filter and group of the reports, the error code); new suite brand44 58 checks; issued23 185, origin43 43,
external29 48, import30 58, sending24 115, voice36 51, report34 79, cashreg26 152, cash33 81, shifts35 45, exo41 50,
answers39 96, recv 102, answer20 22, keystatus 20. AI knowledge: updated (React mockAssistant #44, usersAppAK
bAISystemKnowledge #57).

**Created:** `sql/28_migration_brands.sql`, `dataBasesLedger/invoicebrand/brand.go`,
`bussunessLedger/blinvoicebrand/bBrands.go`, `bBrands_test.go`, `HandlerLedgers/invoicebrandininvsys/` (5 files),
`bussunessLedger/blinvoiceissued/bBrand_test.go`, `bussunessLedger/blinvoicecompany/bErrors_test.go`.
**Modified:** `dataBasesLedger/dbManager/health.go`, `dataBasesLedger/invoicecompany/hacienda_config.go`,
`dataBasesLedger/invoiceissued/issued_document.go`, `issued_list.go`, `dataBasesLedger/invoicereport/report_documents.go`,
`report_filter.go`, `bussunessLedger/blinvoicecompany/bCompanyConfig.go`, `bErrors.go`, `bHacienda.go`,
`bussunessLedger/blinvoiceissued/bIssue.go`, `bXML.go`, `bCancel.go`, `bPDF.go`, `bQuery.go`, `bSendEmail.go`, `bList.go`,
`bussunessLedger/blinvoicereport/bFilters.go`, `bDocuments.go`, `bReports.go`, `bReports_test.go`,
`HandlerLedgers/invoicecompanyininvsys/invoiceCompanyHandlerCommon.go`, `HandlerLedgers/invoiceissuedininvsys/HIssueDocument.go`,
`HGetIssuedDocuments.go`, `HandlerLedgers/invoicereportininvsys/HGetReport.go`, `invoiceReportHandlerCommon.go`,
`router/router.go`, `SETUP_README.md`, `AI_CHANGELOG.md`.

**Revert:** stop invsys, copy the backups back, delete the created files, rebuild and start; then (only if needed) the
UNDO of `sql/28`. A second company with the same identification number would be accepted again. Revert invsys
frontend #44 and usersAppAK #57 too.

---

## 43. 2026-12-08 — The origin of each document (Origin filter in Issued documents and Reports); documents of other systems with their own cash register and no shift; a plan code for other systems — sql/27

**Backups:** `.ai_backups/2026-12-08_before_document_origin/` (`__` = `/`; the README lists the new file).

**Description:** asked that every document, wherever it is made (Aleph Invoicing, Service Hub, restaurants...), passes
through Aleph Invoicing and shows its origin; Service Hub uses the company's Aleph Invoicing plan (a clear message when
there is no plan or the limit is reached, nothing changed in AlephTelos now); the cashiers exist only in Aleph
Invoicing and the other systems copy them; approved "Please apply it" (with the register / shift observation).
- `sql/27_migration_document_origin.sql`: `tbl_inv_issued_document.channel` FORM | POS | VOICE | IMPORT | EXTERNAL
  (old IMPORT / EXTERNAL from `source_system`, the rest FORM), check `ck_inv_issued_channel` (channel agrees with the
  system), index `ix_inv_issued_origin`. UNDO in its header. `health.go` checks the column.
- `invoiceissued`: `Channel`, `ChannelOf`, `KnownChannel`, `SelectSystems`; list filter `Channel` / `Source`.
- `blinvoiceissued`: channel POS / VOICE (`"channel":"VOICE"`, types 01 / 04 / IN) / IMPORT / EXTERNAL; a document of
  another system needs `cashRegisterId` (400 that says to copy `GET .../cash-registers`), refuses a channel, and uses
  `blinvoicecashregister.ResolveRegisterForSystem` (the register asked, allowed for the user, never a shift);
  `FromOtherSystem`, `ParseOrigin`; list `?origin=` + items with channel / sourceSystem / externalId + `systems`.
- `HIssueDocument`: no plan / plan used up → 409 with `{"code":"NO_ACTIVE_PLAN"|"PLAN_LIMIT"}`; for another system the
  message starts "Aleph Invoicing:" and says "Aleph Invoicing → Plans"; `lt` reason = the code.
- Reports: `origin` filter, `groupBy=ORIGIN` (key `EXTERNAL:<system>`), report options `systems`. SETUP_README §33.
Tested: vet / unit (ParseOrigin, ChannelOf, report origin); new suite origin43 43 checks; issued23 185, external29 48
(now sends cashRegisterId), import30 58, sending24 115, voice36 51, report34 79, cashreg26 152, cash33 81, shifts35 45,
exo41 50, answers39 96, recv 102, answer20 22, keystatus 20. AI knowledge: updated (React mockAssistant #43, usersAppAK
bAISystemKnowledge #56).

**Created:** `sql/27_migration_document_origin.sql`.
**Modified:** `dataBasesLedger/invoiceissued/issued_document.go`, `issued_list.go`, `dataBasesLedger/invoicereport/report_filter.go`,
`report_documents.go`, `dataBasesLedger/dbManager/health.go`, `bussunessLedger/blinvoiceissued/bIssue.go`, `bExternal.go`,
`bList.go`, `bList_test.go`, `bussunessLedger/blinvoicecashregister/bRegisters.go`, `bussunessLedger/blinvoicereport/bFilters.go`,
`bDocuments.go`, `bReports.go`, `bReports_test.go`, `HandlerLedgers/invoiceissuedininvsys/HIssueDocument.go`,
`HGetIssuedDocuments.go`, `invoiceIssuedHandlerCommon.go`, `HandlerLedgers/invoicereportininvsys/HGetReport.go`,
`invoiceReportHandlerCommon.go`, `SETUP_README.md`, `AI_CHANGELOG.md`.

**Revert:** stop invsys, copy the backups back, delete `sql/27`, rebuild and start; then (only if needed) the UNDO of
`sql/27`. Other systems would again be able to send without a cash register. Revert invsys frontend #43 and usersAppAK
#56 too.

---

## 42. 2026-12-08 — Cash closing: every document of the shift, declared amounts per method, "Credit (collected later)"; cash registers with active users only

**Backups:** `.ai_backups/2026-12-08_before_answers_fiscal_exo_cash/` (one folder for #39–#42: the files before this round; `__` = `/`; the README lists the new files).

**Description:** approved with #39–#41 ("apply them like you consider necessary ... don't ask me anything").
- The shift summary (`closing_summary` version 4, no migration) adds `documentList` (time, type and number, customer,
  payment methods, total; rejected by Hacienda marked, not summed; at most 1 000 listed) from the new
  `invoicecashregister.SelectShiftDocuments`.
- Closing a shift accepts optional `declared` amounts per method (02, 03, 04, 05, 06, 07, 99; cash 01 is counted, not
  declared); each method shows expected / declared / difference. Only amounts: no authorization numbers. `lt` gets
  only the number of declared methods.
- Cash registers list and accept only ACTIVE users: member of the company in AlephK and `usfirebasedata`
  `localstatus = 'ACTIVE' AND active = 'true' AND disabled = 'false'` (the same rule as the login). An inactive user
  is dropped from the register when it is saved and his assignment is ignored. Owners and managers always use every
  register. AlephK is the only switch (no switch in invsys).
- `blinvoicecompanyuser.UserAccessView.Active` so the screens can hide inactive users. SETUP_README §32.
Tested: vet / unit; cash33 81 checks (list, declared, inactive user hidden and dropped), cashreg26 152, shifts35 45,
issued23 185. AI knowledge: updated (React mockAssistant #39-#42, usersAppAK bAISystemKnowledge #55).

**Modified:** `dataBasesLedger/invoicecashregister/shift.go`, `dataBasesLedger/invoicecompanyuser/alephk_member.go`,
`bussunessLedger/blinvoicecashregister/bShifts.go`, `bRegisters.go`, `bCashRegisters_test.go`, `bMovements_test.go`,
`bussunessLedger/blinvoicecompanyuser/bAccess.go`, `SETUP_README.md`, `AI_CHANGELOG.md`.

**Revert:** copy the backups of these files back, rebuild and restart. Nothing to undo in the database (old closings
keep version 4 fields; the screens ignore them). Revert invsys frontend #42 too.

---

## 41. 2026-12-08 — Exonerations: customer documents, Exoneracion v4.4 on each line, credit notes keep it — sql/26

**Backups:** `.ai_backups/2026-12-08_before_answers_fiscal_exo_cash/` (one folder for #39–#42: the files before this round; `__` = `/`; the README lists the new files).

**Description:** approved in the same message ("your accountant: which customers and taxes").
- `sql/26_migration_exonerations.sql`: `tbl_inv_customer_exoneration` (type 01-11 / 99, number, article, clause,
  institution 01-12 / 99, issued, optional expiry, rate in points, ACTIVE / INACTIVE), `exoneration_id` on the
  documents, `exo_*` snapshot columns on the lines (UNDO in its header).
- `invoicecustomer/customer_exoneration.go`, `blinvoicecustomer/bExonerations.go` (+ test), handler `HExonerations`
  (GET any member; POST / PUT owner or manager; `lt` with type, institution, rate and status, never the number).
- Issue: `exonerationId` in the body; only 01, 02, 03, 04 electronic with the customer; ACTIVE, issued and not expired
  on the document date. Each taxed line: TarifaExonerada = min(document rate, line rate), MontoExoneracion = base ×
  TarifaExonerada / 100, ImpuestoNeto = tax − exo; summary TotalServ/MercExonerado = MontoTotal × TarifaExonerada /
  Tarifa; the breakdown uses the net tax. Credit notes and cancellations copy the line snapshot (`bBalance`,
  `bCancel`). The PDF shows "Exonerado X %". Credit note code 12 is still refused.
- Routes `GET / POST .../customers/{customerId}/exonerations`, `PUT .../exonerations/{exonerationId}`. SETUP_README §31.
Tested: vet / unit (bExoneration, bExonerations); exo41 suite 50 checks (XML amounts, capped rate, expired / other
company / inactive refused, credit note keeps it, purchase refused, tracking without the number); issued23 185.
AI knowledge: updated (React mockAssistant #39-#42, usersAppAK bAISystemKnowledge #55).

**Created:** `sql/26_migration_exonerations.sql`, `dataBasesLedger/invoicecustomer/customer_exoneration.go`,
`bussunessLedger/blinvoicecustomer/bExonerations.go`, `bExonerations_test.go`,
`bussunessLedger/blinvoiceissued/bExoneration.go`, `bExoneration_test.go`,
`HandlerLedgers/invoicecustomerininvsys/HExonerations.go`.
**Modified:** `dataBasesLedger/invoiceissued/issued_document.go`, `issued_detail.go`, `dataBasesLedger/dbManager/health.go`,
`bussunessLedger/blinvoiceissued/bCalculate.go`, `bBalance.go`, `bXML.go`, `bIssue.go`, `bCancel.go`, `bPDF.go`,
`router/router.go`, `SETUP_README.md`.

**Revert:** copy the backups back, delete the created files, rebuild and restart; then (only if needed) run the UNDO of
`sql/26` — documents already sent with an exoneration stay at Hacienda.

---

## 40. 2026-12-08 — Fiscal credits: credit / expense of each answer, company proportionality %, Fiscal credits report, VAT to pay — sql/25

**Backups:** `.ai_backups/2026-12-08_before_answers_fiscal_exo_cash/` (one folder for #39–#42: the files before this round; `__` = `/`; the README lists the new files).

**Description:** approved in the same message ("#39 and your accountant: proportionality rule").
- Credit rule (`blinvoicereceived/bAnswerCredit.go`): 01 / 03 = all the accepted tax, 02 = tax × percent typed, 04 = 0,
  05 = tax × the % typed or the company %; expense = amount + tax − credit. Saved with the answer and written in
  `MontoTotalImpuestoAcreditar` / `MontoTotalDeGastoAplicable`.
- `sql/25_migration_fiscal_credits.sql`: `tbl_inv_company.vat_proportionality_percent` / `_year`;
  `invoicecompany.SelectFiscalSettings / UpdateFiscalSettings`, `blinvoicecompany/bFiscalSettings.go` (+ test),
  handler `HFiscalSettings` (GET any member, PUT owner / manager; `lt` without amounts).
- Report FISCAL_CREDITS (`invoicereport/report_fiscal.go`, `blinvoicereport/bFiscalCredits.go` + test): by the supplier
  document date, in colones; only answers accepted by Hacienda are summed, sent = pending, saved / rejected listed.
  VAT summary adds `purchases` (credit, pending, VAT to pay). SETUP_README §30.
Tested: vet / unit; answers39 suite (with #39) 96 checks; report34 79 (now 13 reports). AI knowledge: updated (React
mockAssistant #39-#42, usersAppAK bAISystemKnowledge #55).

**Created:** `sql/25_migration_fiscal_credits.sql`, `bussunessLedger/blinvoicecompany/bFiscalSettings.go`,
`bFiscalSettings_test.go`, `HandlerLedgers/invoicecompanyininvsys/HFiscalSettings.go`,
`dataBasesLedger/invoicereport/report_fiscal.go`, `bussunessLedger/blinvoicereport/bFiscalCredits.go`,
`bFiscalCredits_test.go`, `bussunessLedger/blinvoicereceived/bAnswerCredit.go`, `bAnswerCredit_test.go`.
**Modified:** `dataBasesLedger/invoicecompany/inv_company.go`, `bussunessLedger/blinvoicereport/bVat.go`, `bReports.go`,
`bFilters.go`, `bussunessLedger/blinvoicereceived/bDocuments.go`, `router/router.go`, `SETUP_README.md`.

**Revert:** with #39 (same files); delete the created files, copy the backups back, rebuild; UNDO of `sql/25` in its
header only if needed.

---
