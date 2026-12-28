package http

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/kurnhyalcantara/kingler/pkg/authuser"
	"github.com/kurnhyalcantara/kingler/pkg/httpapi"
	"github.com/kurnhyalcantara/kingler/pkg/validator"

	"github.com/kurnhyalcantara/corsola/internal/delivery/dto"
	"github.com/kurnhyalcantara/corsola/internal/delivery/mapper"
	"github.com/kurnhyalcantara/corsola/internal/usecase"
)

const draftsPath = "/api/v1/corporate/admin/change-request-drafts"

type DraftHandler struct {
	usecase *usecase.DraftUsecase
}

func NewDraftHandler(uc *usecase.DraftUsecase) *DraftHandler {
	return &DraftHandler{usecase: uc}
}

// Register memakai path lengkap karena pola route menjadi kunci katalog rc_feature.
func (h *DraftHandler) Register(r chi.Router, rd *httpapi.Renderer) {
	bank := r.With(httpapi.AuthenticatedUser(rd), bankPortalOnly(rd))
	bank.Post(draftsPath, rd.Handle(h.handleCreate))
	bank.Get(draftsPath, rd.Handle(h.handleList))
	bank.Get(draftsPath+"/{draft_id}", rd.Handle(h.handleGet))
	bank.Put(draftsPath+"/{draft_id}", rd.Handle(h.handleUpdate))
	bank.Post(draftsPath+"/{draft_id}/discard", rd.Handle(h.handleDiscard))
}

func (h *DraftHandler) handleCreate(r *http.Request) (data any, err error) {
	var req dto.CreateDraftRequest
	err = httpapi.PreparingRequest(r, &req)
	if err != nil {
		return
	}
	in, err := mapper.ToCreateDraftInput(req, callerID(r))
	if err != nil {
		return
	}
	draft, err := h.usecase.Create(r.Context(), in)
	if err != nil {
		return
	}
	data = mapper.ToDraftSavedResponse(draft)
	return
}

func (h *DraftHandler) handleList(r *http.Request) (data any, err error) {
	query := r.URL.Query()
	req := dto.ListDraftsRequest{Page: query.Get("page"), PageSize: query.Get("page_size")}
	err = validator.Validate(req)
	if err != nil {
		return
	}
	page, err := h.usecase.List(r.Context(), mapper.ToListDraftsInput(req, callerID(r)))
	if err != nil {
		return
	}
	data = mapper.ToDraftListResponse(page)
	return
}

func (h *DraftHandler) handleGet(r *http.Request) (data any, err error) {
	id, err := draftID(r)
	if err != nil {
		return
	}
	draft, err := h.usecase.Get(r.Context(), id, callerID(r))
	if err != nil {
		return
	}
	resp, err := mapper.ToDraftResponse(draft)
	if err != nil {
		return
	}
	data = resp
	return
}

func (h *DraftHandler) handleUpdate(r *http.Request) (data any, err error) {
	id, err := draftID(r)
	if err != nil {
		return
	}
	var req dto.UpdateDraftRequest
	err = httpapi.PreparingRequest(r, &req)
	if err != nil {
		return
	}
	in, err := mapper.ToUpdateDraftInput(id, req, callerID(r))
	if err != nil {
		return
	}
	draft, err := h.usecase.Update(r.Context(), in)
	if err != nil {
		return
	}
	data = mapper.ToDraftSavedResponse(draft)
	return
}

func (h *DraftHandler) handleDiscard(r *http.Request) (data any, err error) {
	id, err := draftID(r)
	if err != nil {
		return
	}
	err = h.usecase.Discard(r.Context(), id, callerID(r))
	return
}

func draftID(r *http.Request) (id string, err error) {
	req := dto.DraftIDRequest{ID: chi.URLParam(r, "draft_id")}
	err = validator.Validate(req)
	if err != nil {
		return
	}
	id = req.ID
	return
}

func callerID(r *http.Request) string {
	user, _ := authuser.FromContext(r.Context())
	return user.IdentityID
}
