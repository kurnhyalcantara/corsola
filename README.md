# corsola

Service Corporate Management untuk platform cash management: registrasi dan siklus hidup
korporasi, maker-signer, onboarding admin awal, limit, dan kebijakan korporasi.
Kebutuhannya ada di PRD Modul Corporate
(`../docs/cash-management-project/corporate-module-prd_id.md`), aturan umumnya di
Konvensi Platform.

Saat ini baru tersedia endpoint draf (API-CORP-13 sampai 17) dan job yang setiap jam
menghapus draf yang tidak diubah selama 30 hari. Endpoint lain, RPC, dan
event Corporate belum ada. Draf butuh `CheckPermission` dari Authority; selama RPC itu
belum terjangkau, semua permintaan ditolak dengan `ERR-CCR-008`.

## Prasyarat

- Go 1.26 dan golangci-lint v2.
- PostgreSQL dan Redis, misalnya dari repo infernape. Kafka hanya perlu bila
  `kafka.enabled: true`.

## Menjalankan

Buat database `corsola`, jalankan berkas di `migrations/` sesuai urutan nomornya
dengan client PostgreSQL apa pun, lalu:

```sh
cp config/config.example.yaml config/config.yaml   # sesuaikan user, password, dan kunci enkripsi
make run
curl -i localhost:9100/readyz
```

## Struktur

```
cmd/server/            # perintah serve dan version
config/                # pembacaan config YAML
container/             # perangkaian dependensi
internal/
├── domain/            # Corporate, CorporateOnboarding, CorporateChangeRequest
├── usecase/           # pengajuan, onboarding, limit, kebijakan
├── repository/        # port outbound dan adapternya
│   ├── postgres/      #   data utama
│   ├── outbox/        #   event
│   ├── crypto/        #   enkripsi data pribadi (AES-256-GCM)
│   └── grpcclient/    #   Identity, Authority
└── delivery/          # adapter inbound: http, grpc, event, dto, mapper
    └── scheduler/     #   job berkala: hapus draf lama; nanti onboarding worker, kedaluwarsa pengajuan
migrations/            # SQL, dijalankan manual
deployment/            # Dockerfile dan Compose
```

Folder yang masih kosong berisi `.gitkeep`; hapus saat kode pertamanya masuk.
`domain` dan `usecase` tidak mengimpor adapter. Adapter dirangkai hanya di
`container/container.go`.

## Penamaan

`corsola` dipakai untuk module Go, binary, database, dan topik `corsola.events`.
Kontrak ke luar memakai nama modulnya: `/api/v1/corporate`, `probopass.corporate.v1`,
`event_type` berprefiks `corporate.`, dan `source_service` `corporate-module`.

## Port

| Port | Isi | Terbuka ke luar network Docker |
|---|---|---|
| 8080 | REST | Lewat Kong |
| 9090 | gRPC antar service, mati selama `grpc_enabled: false` | Tidak |
| 9100 | `/healthz` dan `/readyz` | Tidak |

## Config

Config hanya dibaca dari file YAML, tanpa environment variable. Pilih file lain
dengan `--config`. Field dijelaskan di `config/config.example.yaml`; field yang
tidak dikenal atau nilai yang salah membuat service gagal start. `config.yaml`
memuat secret dan tidak di-commit.

### Kunci enkripsi

Data pribadi dienkripsi dengan kunci di `encryption.keys`. Buat kunci baru dengan
`openssl rand -base64 32`. Untuk mengganti kunci, tambahkan ID baru lalu ubah
`active_key`; kunci lama tetap diperlukan selama masih ada data yang memakainya.
Kunci yang hilang membuat datanya tidak dapat dibuka lagi.

## Test repository

Test di `internal/repository/postgres` dilewati kecuali `CORSOLA_TEST_DATABASE_URL`
menunjuk ke database khusus test yang sudah dimigrasi:

```sh
CORSOLA_TEST_DATABASE_URL=postgres://corsola_app@localhost:55432/corsola go test ./internal/repository/postgres
```

## Test E2E

`test/postman` berisi collection untuk endpoint draf, kasus positif dan negatif. Selama
Authority belum menyediakan `CheckPermission`, jalankan penggantinya di alamat
`authority.addr`:

```sh
go run ./test/authoritystub -addr 127.0.0.1:9091
make run
```

Di Postman, impor kedua file, pilih environment `corsola lokal`, lalu jalankan seluruh
collection berurutan. Dari terminal:

```sh
postman collection run test/postman/corsola-drafts.postman_collection.json \
  -e test/postman/corsola-local.postman_environment.json --no-report-events
```

Setiap run memakai maker acak dan membuang draf yang dibuatnya. Dengan Authority asli, isi
`maker_id` dan `other_maker_id` dengan identity yang berizin, `denied_identity` dengan yang
tidak berizin, dan `authority_stub` dengan `false`.

## Perintah

| Perintah | Kegunaan |
|---|---|
| `make build` | Build ke `bin/corsola` beserta versi, commit, dan tanggal |
| `make run` | Jalankan di host |
| `make test`, `make lint`, `make tidy` | Test, lint, dan rapikan `go.mod` |
| `make proto-update PROBOPASS_VERSION=...` | Ganti versi kontrak gRPC (probopass) |
| `make docker-build` | Build image `corsola:local` |
| `make compose-up`, `make compose-down` | Jalankan atau hentikan container; host di `config.yaml` harus memakai nama container |
