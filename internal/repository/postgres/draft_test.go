package postgres

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kurnhyalcantara/corsola/internal/domain"
	"github.com/kurnhyalcantara/corsola/internal/repository/crypto"
)

const content = `{"payload":{"initial_admins":[{"email":"budi@acme.example"}]}}`

// newRepository butuh database yang sudah dimigrasi, lihat README.
func newRepository(t *testing.T) (*DraftRepository, *pgxpool.Pool) {
	t.Helper()
	url := os.Getenv("CORSOLA_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("CORSOLA_TEST_DATABASE_URL is not set")
	}
	pool, err := pgxpool.New(t.Context(), url)
	noErr(t, err)
	t.Cleanup(pool.Close)
	cipher, err := crypto.NewAESGCM("k1", map[string][]byte{"k1": bytes.Repeat([]byte{1}, crypto.KeySize)})
	noErr(t, err)
	return NewDraftRepository(pool, cipher), pool
}

func noErr(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func wantErr(t *testing.T, err, want error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Fatalf("err = %v, want %v", err, want)
	}
}

func create(t *testing.T, r *DraftRepository, makerID string, now time.Time) domain.Draft {
	t.Helper()
	d, err := domain.NewDraft(makerID, domain.RequestRegisterCorporate, "", json.RawMessage(content), now)
	noErr(t, err)
	noErr(t, r.Create(t.Context(), d))
	return d
}

func TestDraftIsStoredEncrypted(t *testing.T) {
	r, pool := newRepository(t)
	d := create(t, r, uuid.NewString(), time.Now())

	var stored []byte
	noErr(t, pool.QueryRow(t.Context(), `SELECT content_enc FROM change_request_drafts WHERE id = $1`, d.ID).Scan(&stored))
	if bytes.Contains(stored, []byte("budi")) {
		t.Error("personal data is stored in plain text")
	}

	got, err := r.Get(t.Context(), d.ID, d.MakerID)
	noErr(t, err)
	if string(got.Content) != content || got.Type != d.Type || got.CorporateID != "" || got.Revision != 1 ||
		!got.CreatedAt.Equal(d.CreatedAt) || !got.UpdatedAt.Equal(d.UpdatedAt) {
		t.Errorf("got %+v, want %+v", got, d)
	}
}

func TestDraftIsVisibleOnlyToItsMaker(t *testing.T) {
	r, _ := newRepository(t)
	d := create(t, r, uuid.NewString(), time.Now())
	other := uuid.NewString()

	_, err := r.Get(t.Context(), d.ID, other)
	wantErr(t, err, domain.ErrDraftNotFound)
	wantErr(t, r.Delete(t.Context(), d.ID, other), domain.ErrDraftNotFound)
	drafts, total, err := r.List(t.Context(), other, 10, 0)
	noErr(t, err)
	if len(drafts) != 0 || total != 0 {
		t.Errorf("other maker sees %d drafts, total %d", len(drafts), total)
	}
	_, err = r.Get(t.Context(), "not-a-uuid", d.MakerID)
	wantErr(t, err, domain.ErrDraftNotFound)

	noErr(t, r.Delete(t.Context(), d.ID, d.MakerID))
	_, err = r.Get(t.Context(), d.ID, d.MakerID)
	wantErr(t, err, domain.ErrDraftNotFound)
	noErr(t, d.Update(d.MakerID, 1, d.Type, "", d.Content, time.Now()))
	wantErr(t, r.Update(t.Context(), d), domain.ErrDraftNotFound)
}

func TestConcurrentUpdatesKeepOnlyOne(t *testing.T) {
	r, _ := newRepository(t)
	d := create(t, r, uuid.NewString(), time.Now())

	const tabs = 5
	var (
		wg   sync.WaitGroup
		errs = make([]error, tabs)
	)
	for i := range tabs {
		tab, err := r.Get(t.Context(), d.ID, d.MakerID)
		noErr(t, err)
		noErr(t, tab.Update(d.MakerID, 1, d.Type, "", json.RawMessage(`{"reason":"baru"}`), time.Now()))
		wg.Go(func() { errs[i] = r.Update(t.Context(), tab) })
	}
	wg.Wait()

	saved := 0
	for _, err := range errs {
		if err == nil {
			saved++
			continue
		}
		wantErr(t, err, domain.ErrDraftOutdated)
	}
	got, err := r.Get(t.Context(), d.ID, d.MakerID)
	noErr(t, err)
	if saved != 1 || got.Revision != 2 || string(got.Content) != `{"reason":"baru"}` {
		t.Errorf("saved = %d, draft = %+v", saved, got)
	}
}

func TestListPagesByLastChange(t *testing.T) {
	r, _ := newRepository(t)
	maker, now := uuid.NewString(), time.Now()
	oldest := create(t, r, maker, now.Add(-2*time.Hour))
	create(t, r, maker, now.Add(-time.Hour))
	newest := create(t, r, maker, now)

	first, total, err := r.List(t.Context(), maker, 2, 0)
	noErr(t, err)
	if total != 3 || len(first) != 2 || first[0].ID != newest.ID || first[0].Content != nil {
		t.Errorf("first page = %+v, total = %d", first, total)
	}
	second, _, err := r.List(t.Context(), maker, 2, 2)
	noErr(t, err)
	if len(second) != 1 || second[0].ID != oldest.ID {
		t.Errorf("second page = %+v", second)
	}
}

func TestUnknownCorporateIsRejected(t *testing.T) {
	r, _ := newRepository(t)
	d, err := domain.NewDraft(uuid.NewString(), domain.RequestUpdateProfile, uuid.NewString(), json.RawMessage(content), time.Now())
	noErr(t, err)
	wantErr(t, r.Create(t.Context(), d), domain.ErrDraftCorporateUnknown)

	saved := create(t, r, d.MakerID, time.Now())
	noErr(t, saved.Update(d.MakerID, 1, d.Type, d.CorporateID, d.Content, time.Now()))
	wantErr(t, r.Update(t.Context(), saved), domain.ErrDraftCorporateUnknown)
}

func TestDeleteUnchangedSince(t *testing.T) {
	r, pool := newRepository(t)
	maker, now := uuid.NewString(), time.Now()
	t.Cleanup(func() {
		_, err := pool.Exec(context.Background(), `DELETE FROM change_request_drafts WHERE maker_id = $1`, maker)
		noErr(t, err)
	})
	// Batas di masa lampau yang jauh, agar draf dari test lain tidak ikut terhapus.
	cutoff := now.Add(-100 * 365 * 24 * time.Hour)
	for i := range 3 {
		create(t, r, maker, cutoff.Add(-time.Duration(i+1)*time.Hour))
	}
	atCutoff := create(t, r, maker, cutoff)
	resaved := create(t, r, maker, cutoff.Add(-time.Hour))
	noErr(t, resaved.Update(maker, 1, resaved.Type, "", resaved.Content, now))
	noErr(t, r.Update(t.Context(), resaved))

	// Draf yang sedang disimpan maker (terkunci) dilewati tanpa menunggu.
	locked := create(t, r, maker, cutoff.Add(-24*time.Hour))
	tx, err := pool.Begin(t.Context())
	noErr(t, err)
	defer func() { _ = tx.Rollback(context.WithoutCancel(t.Context())) }()
	_, err = tx.Exec(t.Context(), `UPDATE change_request_drafts SET updated_at = now() WHERE id = $1`, locked.ID)
	noErr(t, err)

	for _, want := range []int{2, 1, 0} {
		deleted, err := r.DeleteUnchangedSince(t.Context(), cutoff, 2)
		noErr(t, err)
		if deleted != want {
			t.Errorf("deleted = %d, want %d", deleted, want)
		}
	}
	noErr(t, tx.Commit(t.Context()))
	deleted, err := r.DeleteUnchangedSince(t.Context(), cutoff, 2)
	noErr(t, err)
	if deleted != 0 {
		t.Error("a draft saved during the cleanup was deleted")
	}
	for _, d := range []domain.Draft{atCutoff, resaved, locked} {
		_, err = r.Get(t.Context(), d.ID, maker)
		noErr(t, err)
	}
}
