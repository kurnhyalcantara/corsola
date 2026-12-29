// Package postgres memuat adapter repository untuk PostgreSQL.
package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kurnhyalcantara/kingler/pkg/platform/postgres"

	"github.com/kurnhyalcantara/corsola/internal/domain"
	"github.com/kurnhyalcantara/corsola/internal/repository"
)

const foreignKeyViolation = "23503"

type DraftRepository struct {
	pool   *pgxpool.Pool
	crypto repository.CryptoPort
}

var _ repository.DraftRepository = (*DraftRepository)(nil)

func NewDraftRepository(pool *pgxpool.Pool, crypto repository.CryptoPort) *DraftRepository {
	return &DraftRepository{pool: pool, crypto: crypto}
}

func (r *DraftRepository) Create(ctx context.Context, draft domain.Draft) error {
	content, err := r.crypto.Encrypt(ctx, draft.Content, draftContentRef(draft.ID))
	if err != nil {
		return fmt.Errorf("draft repository: create: %w", err)
	}
	_, err = postgres.Conn(ctx, r.pool).Exec(ctx,
		`INSERT INTO change_request_drafts
		    (id, maker_id, request_type, corporate_id, content_enc, revision, created_at, updated_at)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		draft.ID, draft.MakerID, string(draft.Type), nullable(draft.CorporateID), content,
		draft.Revision, draft.CreatedAt, draft.UpdatedAt)
	return draftWriteError("create", err)
}

func (r *DraftRepository) Get(ctx context.Context, id, makerID string) (draft domain.Draft, err error) {
	if uuid.Validate(id) != nil {
		err = domain.ErrDraftNotFound
		return
	}
	var (
		found   domain.Draft
		content []byte
	)
	err = postgres.Conn(ctx, r.pool).QueryRow(ctx,
		`SELECT id::text, maker_id::text, request_type, COALESCE(corporate_id::text, ''), content_enc,
		        revision, created_at, updated_at
		 FROM change_request_drafts WHERE id = $1 AND maker_id = $2`, id, makerID).
		Scan(&found.ID, &found.MakerID, &found.Type, &found.CorporateID, &content,
			&found.Revision, &found.CreatedAt, &found.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		err = domain.ErrDraftNotFound
		return
	}
	if err != nil {
		err = fmt.Errorf("draft repository: get: %w", err)
		return
	}
	found.Content, err = r.crypto.Decrypt(ctx, content, draftContentRef(found.ID))
	if err != nil {
		err = fmt.Errorf("draft repository: get %s: %w", found.ID, err)
		return
	}
	found.CreatedAt, found.UpdatedAt = found.CreatedAt.UTC(), found.UpdatedAt.UTC()
	draft = found
	return
}

func (r *DraftRepository) List(ctx context.Context, makerID string, limit, offset int) (drafts []domain.Draft, total int, err error) {
	conn := postgres.Conn(ctx, r.pool)
	err = conn.QueryRow(ctx, `SELECT count(*) FROM change_request_drafts WHERE maker_id = $1`, makerID).Scan(&total)
	if err != nil {
		err = fmt.Errorf("draft repository: count: %w", err)
		return
	}
	rows, err := conn.Query(ctx,
		`SELECT id::text, maker_id::text, request_type, COALESCE(corporate_id::text, ''),
		        revision, created_at, updated_at
		 FROM change_request_drafts WHERE maker_id = $1
		 ORDER BY updated_at DESC, id DESC LIMIT $2 OFFSET $3`, makerID, limit, offset)
	if err != nil {
		err = fmt.Errorf("draft repository: list: %w", err)
		return
	}
	drafts, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (d domain.Draft, err error) {
		err = row.Scan(&d.ID, &d.MakerID, &d.Type, &d.CorporateID, &d.Revision, &d.CreatedAt, &d.UpdatedAt)
		d.CreatedAt, d.UpdatedAt = d.CreatedAt.UTC(), d.UpdatedAt.UTC()
		return
	})
	if err != nil {
		err = fmt.Errorf("draft repository: list: %w", err)
	}
	return
}

func (r *DraftRepository) Update(ctx context.Context, draft domain.Draft) error {
	content, err := r.crypto.Encrypt(ctx, draft.Content, draftContentRef(draft.ID))
	if err != nil {
		return fmt.Errorf("draft repository: update: %w", err)
	}
	conn := postgres.Conn(ctx, r.pool)
	// Syarat revisi di sini, bukan hanya di domain, yang mencegah dua tab saling menimpa.
	tag, err := conn.Exec(ctx,
		`UPDATE change_request_drafts
		 SET request_type = $3, corporate_id = $4, content_enc = $5, revision = $6, updated_at = $7
		 WHERE id = $1 AND maker_id = $2 AND revision = $6 - 1`,
		draft.ID, draft.MakerID, string(draft.Type), nullable(draft.CorporateID), content,
		draft.Revision, draft.UpdatedAt)
	if err != nil {
		return draftWriteError("update", err)
	}
	if tag.RowsAffected() == 1 {
		return nil
	}

	var exists bool
	err = conn.QueryRow(ctx,
		`SELECT EXISTS (SELECT FROM change_request_drafts WHERE id = $1 AND maker_id = $2)`,
		draft.ID, draft.MakerID).Scan(&exists)
	if err != nil {
		return fmt.Errorf("draft repository: update: %w", err)
	}
	if exists {
		return domain.ErrDraftOutdated
	}
	return domain.ErrDraftNotFound
}

func (r *DraftRepository) Delete(ctx context.Context, id, makerID string) error {
	if uuid.Validate(id) != nil {
		return domain.ErrDraftNotFound
	}
	tag, err := postgres.Conn(ctx, r.pool).Exec(ctx,
		`DELETE FROM change_request_drafts WHERE id = $1 AND maker_id = $2`, id, makerID)
	if err != nil {
		return fmt.Errorf("draft repository: delete: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrDraftNotFound
	}
	return nil
}

func (r *DraftRepository) DeleteUnchangedSince(ctx context.Context, cutoff time.Time, limit int) (deleted int, err error) {
	// FOR UPDATE memeriksa ulang updated_at, sehingga draf yang baru disimpan tidak terhapus.
	// SKIP LOCKED melewati baris yang sedang dihapus instance lain.
	tag, err := postgres.Conn(ctx, r.pool).Exec(ctx,
		`DELETE FROM change_request_drafts WHERE id = ANY (ARRAY(
		    SELECT id FROM change_request_drafts WHERE updated_at < $1
		    ORDER BY updated_at LIMIT $2 FOR UPDATE SKIP LOCKED))`, cutoff, limit)
	if err != nil {
		err = fmt.Errorf("draft repository: delete unchanged: %w", err)
		return
	}
	deleted = int(tag.RowsAffected())
	return
}

func draftContentRef(id string) []byte {
	return []byte("change_request_drafts.content_enc:" + id)
}

func draftWriteError(action string, err error) error {
	if err == nil {
		return nil
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == foreignKeyViolation {
		return domain.ErrDraftCorporateUnknown.WithCause(err)
	}
	return fmt.Errorf("draft repository: %s: %w", action, err)
}

func nullable(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
