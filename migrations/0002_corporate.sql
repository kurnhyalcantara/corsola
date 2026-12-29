BEGIN;

CREATE TABLE change_requests (
    id                  UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    request_type        VARCHAR(32) NOT NULL CHECK (request_type IN (
                            'REGISTER_CORPORATE', 'UPDATE_PROFILE', 'UPDATE_POLICY', 'UPDATE_LIMITS',
                            'SUSPEND_CORPORATE', 'REACTIVATE_CORPORATE', 'CLOSE_CORPORATE',
                            'CORRECT_INITIAL_ADMINS')),
    corporate_id        UUID,                    -- NULL untuk registrasi yang belum disetujui
    lock_key            VARCHAR(64) NOT NULL,    -- corporate_id, atau 'code:' + Company Code untuk registrasi
    base_version        BIGINT,                  -- versi korporasi, atau versi limit untuk UPDATE_LIMITS, saat diajukan
    before_enc          BYTEA,
    after_enc           BYTEA NOT NULL,          -- isi pengajuan tanpa admin awal
    initial_admins_enc  BYTEA,                   -- dikosongkan sesuai FR-AUD-002
    summary             JSONB NOT NULL DEFAULT '{}',  -- field yang berubah tanpa data pribadi
    content_digest      VARCHAR(80) NOT NULL,
    reason              VARCHAR(500) NOT NULL,
    reference_document  VARCHAR(128) NOT NULL DEFAULT '',
    status              VARCHAR(16) NOT NULL DEFAULT 'PENDING' CHECK (status IN (
                            'PENDING', 'APPROVED', 'REJECTED', 'CANCELLED', 'EXPIRED', 'STALE')),
    maker_id            UUID NOT NULL,           -- referensi Identity, bukan foreign key
    submitted_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    expires_at          TIMESTAMPTZ NOT NULL,
    signer_id           UUID,
    decided_at          TIMESTAMPTZ,
    decision_reason     VARCHAR(500),
    CHECK (request_type = 'REGISTER_CORPORATE' OR (corporate_id IS NOT NULL AND base_version IS NOT NULL)),
    CHECK (status NOT IN ('APPROVED', 'REJECTED') OR (signer_id IS NOT NULL AND signer_id <> maker_id)),
    CHECK (status <> 'REJECTED' OR decision_reason IS NOT NULL)
);
CREATE UNIQUE INDEX uq_change_pending ON change_requests(lock_key) WHERE status = 'PENDING';
CREATE INDEX idx_change_corporate ON change_requests(corporate_id, submitted_at DESC);
CREATE INDEX idx_change_status ON change_requests(status, submitted_at DESC);
CREATE INDEX idx_change_expiry ON change_requests(expires_at) WHERE status = 'PENDING';

CREATE TABLE corporates (
    id                   UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    company_code         VARCHAR(16) NOT NULL UNIQUE CHECK (company_code ~ '^[A-Z0-9]{4,16}$'),
    legal_name           VARCHAR(200) NOT NULL,
    tax_id               VARCHAR(16) NOT NULL CHECK (tax_id ~ '^[0-9]{16}$'),
    registration_number  VARCHAR(64) NOT NULL,
    cif_number           VARCHAR(32) NOT NULL,
    status               VARCHAR(16) NOT NULL DEFAULT 'ACTIVE' CHECK (status IN ('ACTIVE', 'SUSPENDED', 'CLOSED')),
    suspension_category  VARCHAR(32) CHECK (suspension_category IN ('COMPLIANCE', 'CORPORATE_REQUEST', 'BANK_DECISION')),
    status_changed_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    mfa_required         BOOLEAN NOT NULL DEFAULT TRUE,
    required_signers     INT NOT NULL DEFAULT 1 CHECK (required_signers = 1),
    dormancy_days        INT NOT NULL DEFAULT 90 CHECK (dormancy_days BETWEEN 30 AND 365),
    version              BIGINT NOT NULL DEFAULT 1,
    created_by_request   UUID NOT NULL UNIQUE REFERENCES change_requests(id),
    created_at           TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at           TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK ((status = 'SUSPENDED') = (suspension_category IS NOT NULL))
);
CREATE UNIQUE INDEX uq_corporates_tax_id ON corporates(tax_id) WHERE status <> 'CLOSED';
CREATE INDEX idx_corporates_name ON corporates(lower(legal_name) text_pattern_ops);
CREATE INDEX idx_corporates_cif ON corporates(cif_number);
CREATE INDEX idx_corporates_status ON corporates(status, id);

CREATE TABLE change_request_drafts (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    maker_id      UUID NOT NULL,
    request_type  VARCHAR(32) NOT NULL,
    corporate_id  UUID REFERENCES corporates(id),
    content_enc   BYTEA NOT NULL,
    revision      INT NOT NULL DEFAULT 1,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_drafts_maker ON change_request_drafts(maker_id, updated_at DESC);
CREATE INDEX idx_drafts_cleanup ON change_request_drafts(updated_at);

CREATE TABLE corporate_addresses (
    corporate_id  UUID NOT NULL REFERENCES corporates(id),
    address_type  VARCHAR(16) NOT NULL CHECK (address_type IN ('REGISTERED', 'CORRESPONDENCE')),
    street        VARCHAR(255) NOT NULL,
    city          VARCHAR(100) NOT NULL,
    province      VARCHAR(100) NOT NULL,
    postal_code   VARCHAR(16) NOT NULL,
    country       CHAR(2) NOT NULL DEFAULT 'ID',
    PRIMARY KEY (corporate_id, address_type)
);

CREATE TABLE corporate_contacts (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    corporate_id  UUID NOT NULL REFERENCES corporates(id),
    contact_role  VARCHAR(16) NOT NULL CHECK (contact_role IN ('PRIMARY', 'FINANCE', 'TECHNICAL')),
    name_enc      BYTEA NOT NULL,
    email_enc     BYTEA NOT NULL,
    phone_enc     BYTEA NOT NULL,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_contacts_corporate ON corporate_contacts(corporate_id);

CREATE TABLE corporate_limit_sets (
    corporate_id  UUID PRIMARY KEY REFERENCES corporates(id),
    version       BIGINT NOT NULL DEFAULT 1,
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE corporate_limits (
    corporate_id      UUID NOT NULL REFERENCES corporate_limit_sets(corporate_id),
    transaction_type  VARCHAR(64) NOT NULL,      -- kode milik Transaction (OQ-08 PRD Workflow)
    currency          CHAR(3) NOT NULL,
    per_transaction   NUMERIC(20,2) NOT NULL CHECK (per_transaction > 0),
    daily             NUMERIC(20,2) NOT NULL,
    PRIMARY KEY (corporate_id, transaction_type, currency),
    CHECK (daily >= per_transaction)
);

CREATE TABLE corporate_onboardings (
    id                 UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    corporate_id       UUID NOT NULL UNIQUE REFERENCES corporates(id),
    source_request_id  UUID NOT NULL REFERENCES change_requests(id),
    status             VARCHAR(20) NOT NULL DEFAULT 'WAITING_IDENTITY' CHECK (status IN (
                           'WAITING_IDENTITY', 'WAITING_AUTHORITY', 'ACTION_REQUIRED', 'COMPLETED', 'CANCELLED')),
    failed_step        VARCHAR(16) CHECK (failed_step IN ('IDENTITY', 'AUTHORITY')),
    failure            JSONB,                     -- kode dan ref admin, tanpa data pribadi
    attempt_count      INT NOT NULL DEFAULT 0,
    next_attempt_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    completed_at       TIMESTAMPTZ,
    updated_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK ((status = 'ACTION_REQUIRED') = (failed_step IS NOT NULL)),
    CHECK ((status = 'COMPLETED') = (completed_at IS NOT NULL))
);
CREATE INDEX idx_onboarding_due ON corporate_onboardings(next_attempt_at)
    WHERE status IN ('WAITING_IDENTITY', 'WAITING_AUTHORITY');

CREATE TABLE corporate_onboarding_admins (
    onboarding_id     UUID NOT NULL REFERENCES corporate_onboardings(id),
    admin_ref         VARCHAR(8) NOT NULL,
    initial_role      VARCHAR(32) NOT NULL CHECK (initial_role IN ('corporate_admin', 'corporate_sysadmin')),
    identity_id       UUID UNIQUE,                -- diisi setelah Identity membuatnya
    role_assigned_at  TIMESTAMPTZ,
    PRIMARY KEY (onboarding_id, admin_ref),
    CHECK (role_assigned_at IS NULL OR identity_id IS NOT NULL)
);

CREATE TABLE corporate_history (
    id            BIGSERIAL PRIMARY KEY,
    corporate_id  UUID NOT NULL REFERENCES corporates(id),
    request_id    UUID REFERENCES change_requests(id),
    action        VARCHAR(40) NOT NULL,
    actor_id      UUID,                           -- NULL untuk sistem
    summary       JSONB NOT NULL DEFAULT '{}',    -- tanpa data pribadi
    occurred_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_history_corporate ON corporate_history(corporate_id, id DESC);

-- Satu pesan per kode, dipasangkan dengan endpoint yang dapat mengembalikannya (PRD §11.2, §11.3).
-- ERR-CCR-007 dan ERR-CCR-008 berlaku di semua endpoint. ERR-CORP-009 hanya muncul di gRPC, yang tidak mengirim teks.
INSERT INTO rc_feature (rc, type, title, description)
SELECT m.rc, f.type, m.title, m.description
FROM (VALUES
    ('ERR-CORP-001', 'Korporasi Tidak Ditemukan', 'Korporasi yang Anda cari tidak ditemukan.'),
    ('ERR-CORP-002', 'Company Code Sudah Dipakai', 'Company Code ini sudah atau pernah dipakai. Gunakan kode lain.'),
    ('ERR-CORP-003', 'NPWP Sudah Terdaftar', 'NPWP ini sudah terdaftar pada korporasi lain.'),
    ('ERR-CORP-004', 'Status Tidak Sesuai', 'Tindakan ini tidak dapat dilakukan pada status korporasi saat ini.'),
    ('ERR-CORP-005', 'Admin Awal Tidak Memenuhi Syarat', 'Periksa kembali jumlah, peran, dan data admin awal.'),
    ('ERR-CORP-006', 'Admin Awal Ditolak', 'Satu atau beberapa admin awal tidak dapat didaftarkan. Periksa kembali datanya.'),
    ('ERR-CORP-007', 'Status Onboarding Tidak Sesuai', 'Tindakan ini tidak dapat dilakukan pada status onboarding saat ini.'),
    ('ERR-CORP-008', 'Limit Tidak Valid', 'Periksa kembali nominal limit dan pastikan tidak ada limit yang berulang.'),
    ('ERR-CORP-010', 'Tidak Ada Perubahan', 'Data yang Anda ajukan sama dengan data yang berlaku.'),
    ('ERR-CCR-001', 'Pengajuan Tidak Ditemukan', 'Pengajuan yang Anda cari tidak ditemukan.'),
    ('ERR-CCR-002', 'Tidak Dapat Memutuskan', 'Anda tidak dapat memutuskan pengajuan yang Anda buat sendiri.'),
    ('ERR-CCR-003', 'Pengajuan Sudah Diproses', 'Pengajuan ini tidak lagi menunggu persetujuan.'),
    ('ERR-CCR-004', 'Isi Pengajuan Tidak Cocok', 'Muat ulang pengajuan, lalu periksa kembali isinya sebelum menyetujui.'),
    ('ERR-CCR-005', 'Pengajuan Kedaluwarsa', 'Batas waktu pengajuan sudah lewat. Buat pengajuan baru.'),
    ('ERR-CCR-006', 'Pengajuan Usang', 'Data yang berlaku telah berubah. Buat pengajuan baru.'),
    ('ERR-CCR-007', 'Akses Ditolak', 'Anda tidak berwenang melakukan tindakan ini.'),
    ('ERR-CCR-008', 'Izin Belum Dapat Diperiksa', 'Silakan coba beberapa saat lagi.'),
    ('ERR-CCR-009', 'Verifikasi Tambahan Diperlukan', 'Selesaikan verifikasi MFA untuk melanjutkan.'),
    ('ERR-CCR-010', 'Masih Ada Pengajuan Tertunda', 'Selesaikan pengajuan sebelumnya yang masih menunggu persetujuan.'),
    ('ERR-CCR-011', 'Admin Awal Belum Dapat Diperiksa', 'Silakan coba beberapa saat lagi.'),
    ('ERR-CCR-012', 'Draf Tidak Ditemukan', 'Draf yang Anda cari tidak ditemukan.'),
    ('ERR-CCR-013', 'Draf Sudah Berubah', 'Draf telah diubah di tempat lain. Muat ulang draf sebelum menyimpan.')
) AS m (rc, title, description)
JOIN (VALUES
    ('GET /api/v1/corporate/admin/corporates', ARRAY[]::TEXT[]),
    ('GET /api/v1/corporate/admin/corporates/{corporate_id}', ARRAY['ERR-CORP-001']),
    ('GET /api/v1/corporate/admin/corporates/{corporate_id}/history', ARRAY['ERR-CORP-001']),
    ('GET /api/v1/corporate/admin/corporates/{corporate_id}/onboarding', ARRAY['ERR-CORP-001']),
    ('POST /api/v1/corporate/admin/corporates/{corporate_id}/onboarding/resume', ARRAY['ERR-CORP-001', 'ERR-CORP-007']),
    ('POST /api/v1/corporate/admin/change-requests', ARRAY['ERR-CORP-001', 'ERR-CORP-002', 'ERR-CORP-003', 'ERR-CORP-004', 'ERR-CORP-005', 'ERR-CORP-006', 'ERR-CORP-007', 'ERR-CORP-008', 'ERR-CORP-010', 'ERR-CCR-010', 'ERR-CCR-011', 'ERR-CCR-012', 'ERR-CCR-013']),
    ('GET /api/v1/corporate/admin/change-requests', ARRAY[]::TEXT[]),
    ('GET /api/v1/corporate/admin/change-requests/{request_id}', ARRAY['ERR-CCR-001']),
    ('POST /api/v1/corporate/admin/change-requests/{request_id}/approve', ARRAY['ERR-CCR-001', 'ERR-CCR-002', 'ERR-CCR-003', 'ERR-CCR-004', 'ERR-CCR-005', 'ERR-CCR-006', 'ERR-CCR-009', 'ERR-CCR-011', 'ERR-CORP-006']),
    ('POST /api/v1/corporate/admin/change-requests/{request_id}/reject', ARRAY['ERR-CCR-001', 'ERR-CCR-002', 'ERR-CCR-003', 'ERR-CCR-005', 'ERR-CCR-009']),
    ('POST /api/v1/corporate/admin/change-requests/{request_id}/cancel', ARRAY['ERR-CCR-001', 'ERR-CCR-003']),
    ('GET /api/v1/corporate/me', ARRAY['ERR-CORP-001']),
    ('POST /api/v1/corporate/admin/change-request-drafts', ARRAY[]::TEXT[]),
    ('GET /api/v1/corporate/admin/change-request-drafts', ARRAY[]::TEXT[]),
    ('GET /api/v1/corporate/admin/change-request-drafts/{draft_id}', ARRAY['ERR-CCR-012']),
    ('PUT /api/v1/corporate/admin/change-request-drafts/{draft_id}', ARRAY['ERR-CCR-012', 'ERR-CCR-013']),
    ('POST /api/v1/corporate/admin/change-request-drafts/{draft_id}/discard', ARRAY['ERR-CCR-012'])
) AS f (type, codes)
    ON m.rc = ANY (f.codes) OR m.rc IN ('ERR-CCR-007', 'ERR-CCR-008');

COMMIT;
