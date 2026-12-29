package usecase

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/kurnhyalcantara/corsola/internal/domain"
	"github.com/kurnhyalcantara/corsola/internal/repository"
)

type (
	fakeDrafts struct {
		rows          map[string]domain.Draft
		calls         int
		limit, offset int
		updateErr     error
		batches       []int // hasil DeleteUnchangedSince berurutan, lalu deleteErr
		deleteErr     error
		cutoff        time.Time
	}

	fakeAuthority struct {
		decision repository.PermissionDecision
		err      error
		checks   []repository.PermissionCheck
	}
)

func (f *fakeDrafts) Create(_ context.Context, d domain.Draft) error {
	f.calls++
	f.rows[d.ID] = d
	return nil
}

func (f *fakeDrafts) Get(_ context.Context, id, makerID string) (draft domain.Draft, err error) {
	f.calls++
	draft, ok := f.rows[id]
	if !ok || draft.MakerID != makerID {
		return domain.Draft{}, domain.ErrDraftNotFound
	}
	return
}

func (f *fakeDrafts) List(_ context.Context, _ string, limit, offset int) (drafts []domain.Draft, total int, err error) {
	f.calls++
	f.limit, f.offset = limit, offset
	return nil, len(f.rows), nil
}

func (f *fakeDrafts) Update(_ context.Context, d domain.Draft) error {
	f.calls++
	if f.updateErr != nil {
		return f.updateErr
	}
	f.rows[d.ID] = d
	return nil
}

func (f *fakeDrafts) Delete(ctx context.Context, id, makerID string) error {
	_, err := f.Get(ctx, id, makerID)
	if err != nil {
		return err
	}
	delete(f.rows, id)
	return nil
}

func (f *fakeDrafts) DeleteUnchangedSince(_ context.Context, cutoff time.Time, _ int) (deleted int, err error) {
	f.calls++
	f.cutoff = cutoff
	if len(f.batches) == 0 {
		return 0, f.deleteErr
	}
	deleted, f.batches = f.batches[0], f.batches[1:]
	return
}

func (f *fakeAuthority) CheckPermission(_ context.Context, check repository.PermissionCheck) (repository.PermissionDecision, error) {
	f.checks = append(f.checks, check)
	return f.decision, f.err
}

func newDraftUsecase() (*DraftUsecase, *fakeDrafts, *fakeAuthority) {
	drafts := &fakeDrafts{rows: map[string]domain.Draft{}}
	authority := &fakeAuthority{decision: repository.PermissionDecision{Allowed: true}}
	return NewDraftUsecase(DraftDeps{Drafts: drafts, Authority: authority, Log: slog.New(slog.DiscardHandler)}), drafts, authority
}

func incomplete(content string) DraftContent {
	return DraftContent{Type: domain.RequestRegisterCorporate, Content: json.RawMessage(content)}
}

func wantErr(t *testing.T, err, want error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Fatalf("err = %v, want %v", err, want)
	}
}

func TestDraftLifecycle(t *testing.T) {
	uc, drafts, authority := newDraftUsecase()
	created, err := uc.Create(t.Context(), CreateDraftInput{MakerID: "maker", DraftContent: incomplete(`{"payload":{}}`)})
	wantErr(t, err, nil)

	// Tab kedua membuka revisi 1, lalu menyimpan setelah tab pertama.
	updated, err := uc.Update(t.Context(), UpdateDraftInput{ID: created.ID, MakerID: "maker", Revision: 1, DraftContent: incomplete(`{"reason":"satu"}`)})
	wantErr(t, err, nil)
	if updated.Revision != 2 {
		t.Errorf("revision = %d, want 2", updated.Revision)
	}
	_, err = uc.Update(t.Context(), UpdateDraftInput{ID: created.ID, MakerID: "maker", Revision: 1, DraftContent: incomplete(`{"reason":"dua"}`)})
	wantErr(t, err, domain.ErrDraftOutdated)

	got, err := uc.Get(t.Context(), created.ID, "maker")
	wantErr(t, err, nil)
	if string(got.Content) != `{"reason":"satu"}` {
		t.Errorf("content = %s", got.Content)
	}

	wantErr(t, uc.Discard(t.Context(), created.ID, "maker"), nil)
	if len(drafts.rows) != 0 {
		t.Error("the discarded draft is still stored")
	}
	for _, check := range authority.checks {
		if check != (repository.PermissionCheck{IdentityID: "maker", Action: "corporate.change.submit"}) {
			t.Errorf("check = %+v", check)
		}
	}
	if len(authority.checks) != 5 {
		t.Errorf("permission checks = %d, want one per call", len(authority.checks))
	}
}

func TestDraftOfAnotherMakerIsNotFound(t *testing.T) {
	uc, _, _ := newDraftUsecase()
	created, err := uc.Create(t.Context(), CreateDraftInput{MakerID: "maker", DraftContent: incomplete(`{}`)})
	wantErr(t, err, nil)
	_, err = uc.Get(t.Context(), created.ID, "other")
	wantErr(t, err, domain.ErrDraftNotFound)
	_, err = uc.Update(t.Context(), UpdateDraftInput{ID: created.ID, MakerID: "other", Revision: 1, DraftContent: incomplete(`{}`)})
	wantErr(t, err, domain.ErrDraftNotFound)
	wantErr(t, uc.Discard(t.Context(), created.ID, "other"), domain.ErrDraftNotFound)
}

func TestUpdateReportsAChangeMadeAfterTheRead(t *testing.T) {
	uc, drafts, _ := newDraftUsecase()
	created, err := uc.Create(t.Context(), CreateDraftInput{MakerID: "maker", DraftContent: incomplete(`{}`)})
	wantErr(t, err, nil)
	drafts.updateErr = domain.ErrDraftOutdated
	draft, err := uc.Update(t.Context(), UpdateDraftInput{ID: created.ID, MakerID: "maker", Revision: 1, DraftContent: incomplete(`{}`)})
	wantErr(t, err, domain.ErrDraftOutdated)
	if draft.ID != "" {
		t.Errorf("draft = %+v, want none on error", draft)
	}
}

func TestDraftsNeedPermission(t *testing.T) {
	calls := map[string]func(ctx context.Context, uc *DraftUsecase) error{
		"create": func(ctx context.Context, uc *DraftUsecase) error {
			_, err := uc.Create(ctx, CreateDraftInput{MakerID: "maker", DraftContent: incomplete(`{}`)})
			return err
		},
		"get": func(ctx context.Context, uc *DraftUsecase) error { _, err := uc.Get(ctx, "1", "maker"); return err },
		"list": func(ctx context.Context, uc *DraftUsecase) error {
			_, err := uc.List(ctx, ListDraftsInput{MakerID: "maker"})
			return err
		},
		"update": func(ctx context.Context, uc *DraftUsecase) error {
			_, err := uc.Update(ctx, UpdateDraftInput{ID: "1", MakerID: "maker", Revision: 1, DraftContent: incomplete(`{}`)})
			return err
		},
		"discard": func(ctx context.Context, uc *DraftUsecase) error { return uc.Discard(ctx, "1", "maker") },
	}
	for name, call := range calls {
		t.Run(name, func(t *testing.T) {
			uc, drafts, authority := newDraftUsecase()
			authority.decision = repository.PermissionDecision{Reason: "NO_PERMISSION"}
			wantErr(t, call(t.Context(), uc), domain.ErrForbidden)
			authority.err = domain.ErrPermissionUnavailable
			wantErr(t, call(t.Context(), uc), domain.ErrPermissionUnavailable)
			if drafts.calls != 0 {
				t.Errorf("repository was called %d times without permission", drafts.calls)
			}
		})
	}
}

func TestListPaging(t *testing.T) {
	for name, tt := range map[string]struct{ page, size, limit, offset int }{
		"defaults":  {0, 0, 20, 0},
		"third":     {3, 10, 10, 20},
		"too large": {1, 1000, 100, 0},
		"negative":  {-1, -5, 20, 0},
	} {
		t.Run(name, func(t *testing.T) {
			uc, drafts, _ := newDraftUsecase()
			page, err := uc.List(t.Context(), ListDraftsInput{MakerID: "maker", Page: tt.page, PageSize: tt.size})
			wantErr(t, err, nil)
			if drafts.limit != tt.limit || drafts.offset != tt.offset || page.PageSize != tt.limit {
				t.Errorf("limit = %d, offset = %d, page = %+v", drafts.limit, drafts.offset, page)
			}
		})
	}
}

func TestDeleteExpired(t *testing.T) {
	down := errors.New("database down")
	for name, tt := range map[string]struct {
		batches []int
		err     error
		calls   int
		log     string
	}{
		"nothing expired":  {[]int{0}, nil, 1, ""},
		"several batches":  {[]int{500, 500, 3}, nil, 3, "count=1003"},
		"fails after some": {[]int{500}, down, 2, "count=500"},
	} {
		t.Run(name, func(t *testing.T) {
			var logs strings.Builder
			drafts, authority := &fakeDrafts{batches: tt.batches, deleteErr: tt.err}, &fakeAuthority{}
			uc := NewDraftUsecase(DraftDeps{
				Drafts:    drafts,
				Authority: authority,
				Log:       slog.New(slog.NewTextHandler(&logs, nil)),
			})
			wantErr(t, uc.DeleteExpired(t.Context()), tt.err)
			if drafts.calls != tt.calls || len(authority.checks) != 0 {
				t.Errorf("calls = %d, want %d; permission checks = %d, want 0", drafts.calls, tt.calls, len(authority.checks))
			}
			if age := time.Since(drafts.cutoff); age < 30*24*time.Hour || age > 30*24*time.Hour+time.Minute {
				t.Errorf("cutoff is %v ago, want 30 days", age)
			}
			if (tt.log == "") != (logs.String() == "") || !strings.Contains(logs.String(), tt.log) {
				t.Errorf("logs = %q, want %q", logs.String(), tt.log)
			}
		})
	}
}
