package usecase

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"github.com/kurnhyalcantara/corsola/internal/domain"
	"github.com/kurnhyalcantara/corsola/internal/repository"
)

const (
	defaultPageSize = 20
	maxPageSize     = 100
	maxPage         = 1_000_000 // mencegah offset meluap

	expiredDraftBatch = 500
)

type (
	DraftDeps struct {
		Drafts    repository.DraftRepository
		Authority repository.AuthorityPort
		Log       *slog.Logger
	}

	DraftUsecase struct {
		deps DraftDeps
	}

	DraftContent struct {
		Type        domain.RequestType
		CorporateID string
		Content     json.RawMessage
	}

	CreateDraftInput struct {
		MakerID string
		DraftContent
	}

	UpdateDraftInput struct {
		ID       string
		MakerID  string
		Revision int
		DraftContent
	}

	// ListDraftsInput memakai nilai bawaan untuk Page dan PageSize yang nol.
	ListDraftsInput struct {
		MakerID  string
		Page     int
		PageSize int
	}

	// DraftPage berisi draf tanpa Content, beserta halaman yang benar-benar dipakai.
	DraftPage struct {
		Items    []domain.Draft
		Page     int
		PageSize int
		Total    int
	}
)

func NewDraftUsecase(deps DraftDeps) *DraftUsecase {
	return &DraftUsecase{deps: deps}
}

func (u *DraftUsecase) Create(ctx context.Context, in CreateDraftInput) (draft domain.Draft, err error) {
	err = u.authorize(ctx, in.MakerID)
	if err != nil {
		return
	}
	created, err := domain.NewDraft(in.MakerID, in.Type, in.CorporateID, in.Content, time.Now())
	if err != nil {
		return
	}
	err = u.deps.Drafts.Create(ctx, created)
	if err != nil {
		return
	}
	draft = created
	return
}

func (u *DraftUsecase) Get(ctx context.Context, id, makerID string) (draft domain.Draft, err error) {
	err = u.authorize(ctx, makerID)
	if err != nil {
		return
	}
	return u.deps.Drafts.Get(ctx, id, makerID)
}

func (u *DraftUsecase) List(ctx context.Context, in ListDraftsInput) (page DraftPage, err error) {
	err = u.authorize(ctx, in.MakerID)
	if err != nil {
		return
	}
	number, size := min(max(in.Page, 1), maxPage), min(in.PageSize, maxPageSize)
	if size < 1 {
		size = defaultPageSize
	}
	items, total, err := u.deps.Drafts.List(ctx, in.MakerID, size, (number-1)*size)
	if err != nil {
		return
	}
	page = DraftPage{Items: items, Page: number, PageSize: size, Total: total}
	return
}

// Update mengganti seluruh isi draf. Revisi diperiksa di domain, lalu sekali lagi oleh
// repository untuk perubahan yang masuk di antara baca dan tulis.
func (u *DraftUsecase) Update(ctx context.Context, in UpdateDraftInput) (draft domain.Draft, err error) {
	err = u.authorize(ctx, in.MakerID)
	if err != nil {
		return
	}
	updated, err := u.deps.Drafts.Get(ctx, in.ID, in.MakerID)
	if err != nil {
		return
	}
	err = updated.Update(in.MakerID, in.Revision, in.Type, in.CorporateID, in.Content, time.Now())
	if err != nil {
		return
	}
	err = u.deps.Drafts.Update(ctx, updated)
	if err != nil {
		return
	}
	draft = updated
	return
}

func (u *DraftUsecase) Discard(ctx context.Context, id, makerID string) error {
	err := u.authorize(ctx, makerID)
	if err != nil {
		return err
	}
	return u.deps.Drafts.Delete(ctx, id, makerID)
}

// DeleteExpired dijalankan scheduler, jadi tidak memeriksa izin. Draf dihapus bertahap agar
// transaksinya pendek; bila gagal di tengah, sisanya dihapus pada jadwal berikutnya.
func (u *DraftUsecase) DeleteExpired(ctx context.Context) error {
	cutoff, total := time.Now().Add(-domain.DraftRetention), 0
	defer func() {
		if total > 0 {
			u.deps.Log.InfoContext(ctx, "expired drafts deleted", "count", total)
		}
	}()
	for {
		deleted, err := u.deps.Drafts.DeleteUnchangedSince(ctx, cutoff, expiredDraftBatch)
		if err != nil {
			return err
		}
		total += deleted
		if deleted < expiredDraftBatch {
			return nil
		}
	}
}

func (u *DraftUsecase) authorize(ctx context.Context, makerID string) error {
	return authorizeBank(ctx, u.deps.Authority, u.deps.Log, makerID, permissionChangeSubmit)
}
