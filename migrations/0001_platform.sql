BEGIN;

CREATE TABLE rc_general (
    rc          TEXT PRIMARY KEY,
    title       TEXT NOT NULL,
    description TEXT NOT NULL
);

CREATE TABLE rc_feature (
    rc          TEXT NOT NULL,
    type        TEXT NOT NULL,
    title       TEXT NOT NULL,
    description TEXT NOT NULL,
    PRIMARY KEY (rc, type)
);

CREATE TABLE outbox (
    id         BIGSERIAL   PRIMARY KEY,
    event_id   UUID        NOT NULL UNIQUE,
    topic      TEXT        NOT NULL,
    key        TEXT        NOT NULL DEFAULT '',
    payload    BYTEA       NOT NULL,
    headers    JSONB       NOT NULL DEFAULT '{}',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    sent_at    TIMESTAMPTZ
);
CREATE INDEX outbox_unsent_idx ON outbox (id) WHERE sent_at IS NULL;
CREATE INDEX outbox_sent_at_idx ON outbox (sent_at) WHERE sent_at IS NOT NULL;

CREATE TABLE processed_events (
    event_id     UUID        PRIMARY KEY,
    processed_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

INSERT INTO rc_general (rc, title, description) VALUES
    ('00', 'Berhasil', 'Permintaan Anda berhasil diproses.'),
    ('ERR-SYSTEM-001', 'Terjadi Kesalahan', 'Kami belum dapat memproses permintaan Anda. Silakan coba beberapa saat lagi. Jika masih terjadi, hubungi layanan bantuan.'),
    ('ERR-REQUEST-001', 'Permintaan Tidak Valid', 'Format permintaan tidak dapat dibaca.'),
    ('ERR-REQUEST-003', 'Data Tidak Valid', 'Periksa kembali data yang Anda isi.');

COMMIT;
