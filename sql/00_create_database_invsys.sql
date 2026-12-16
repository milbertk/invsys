-- =====================================================================
-- invsys — create the database and its user (2026-11-16, invsys #1).
-- Run ONCE as a PostgreSQL superuser (e.g. postgres), connected to the
-- "postgres" database. Same server as shao and usersAK.
--
--   psql -U postgres -h localhost -d postgres -v ON_ERROR_STOP=1 \
--        -v invsys_password='CHANGE-ME-long-random' -f sql/00_create_database_invsys.sql
--
-- DBeaver: replace :'invsys_password' below by the real password in quotes
-- ('...') and run it as a script (Alt+X). CREATE DATABASE can not run
-- inside a transaction: use auto-commit.
-- =====================================================================

-- 1) Login user of the invsys service (only owns the invsys database).
CREATE ROLE invsys_app LOGIN PASSWORD :'invsys_password';

-- 2) The database.
CREATE DATABASE invsys OWNER invsys_app ENCODING 'UTF8' TEMPLATE template0;

-- 3) Nobody else may connect by default.
REVOKE ALL ON DATABASE invsys FROM PUBLIC;
GRANT CONNECT, TEMPORARY ON DATABASE invsys TO invsys_app;

-- Next: connect to the NEW database as invsys_app and run
--   sql/01_migration_invsys_initial.sql
