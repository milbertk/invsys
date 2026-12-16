# invsys — AlephK invoicing core

Go backend (module `github.com/milbertk/invsys`). It is a separate platform: AlephTelos, restaurant systems and a
future cashier / POS call it to create invoices. Each company is copied from usersAK with the same `company_id`.

- **Costa Rica:** Hacienda electronic invoices (v4.4). The P12, PIN and ATV password are stored encrypted.
- **United States:** simple numbered invoices (tax name, rate, prefix). No tax authority.

Structure (same as shao): `router/`, `HandlerLedgers/`, `bussunessLedger/`, `dataBasesLedger/`, `middlewares/`,
`shared/`, `sql/`. Shared libraries: `security`, `tracking`, `databasesmng`, `class`.

Setup: see [SETUP_README.md](SETUP_README.md). Change history: [AI_CHANGELOG.md](AI_CHANGELOG.md).

Roadmap:
1. ✅ Company setup (copy, country, Hacienda / US config).
2. Products, customers, invoices (US mode first), numbering, invoicing permissions and plan.
3. Hacienda: XML 4.4, XAdES-EPES signing with the P12, sending, status, response.
4. PDF and email, credit notes, receipts (tiquetes), AlephTelos connector.
