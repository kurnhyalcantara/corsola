-- Jalankan sebagai admin. Role aplikasi bukan superuser dan bukan pemilik tabel, sehingga
-- corporate_history hanya dapat dibaca dan ditambah (PRD §12.3).
-- Password sengaja tidak ditulis di sini; tetapkan setelah migrasi: \password corsola_app
BEGIN;

-- Role berlaku untuk seluruh server PostgreSQL, jadi bisa saja sudah ada.
DO $$
BEGIN
    IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'corsola_app') THEN
        CREATE ROLE corsola_app;
    END IF;
END
$$;
ALTER ROLE corsola_app LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS;

GRANT USAGE ON SCHEMA public TO corsola_app;

-- Katalog respons hanya diubah lewat migrasi.
GRANT SELECT ON rc_general, rc_feature TO corsola_app;

GRANT SELECT, INSERT, UPDATE, DELETE ON outbox, processed_events TO corsola_app;

-- Tidak ada hard delete (PRD §12.1).
GRANT SELECT, INSERT, UPDATE ON
    change_requests, corporates, corporate_limit_sets, corporate_onboardings
TO corsola_app;

-- Isinya diganti utuh, atau dihapus permanen untuk draf.
GRANT SELECT, INSERT, UPDATE, DELETE ON
    change_request_drafts, corporate_addresses, corporate_contacts, corporate_limits,
    corporate_onboarding_admins
TO corsola_app;

-- Append-only.
GRANT SELECT, INSERT ON corporate_history TO corsola_app;

GRANT USAGE ON SEQUENCE outbox_id_seq, corporate_history_id_seq TO corsola_app;

COMMIT;
