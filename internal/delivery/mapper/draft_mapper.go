// Package mapper memetakan DTO dan Protobuf dari dan ke use case.
package mapper

import (
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"github.com/kurnhyalcantara/corsola/internal/delivery/dto"
	"github.com/kurnhyalcantara/corsola/internal/domain"
	"github.com/kurnhyalcantara/corsola/internal/usecase"
)

// draftContent adalah bentuk domain.Draft.Content yang disimpan terenkripsi. Mengubah
// nama field-nya membuat draf lama terbaca tidak lengkap.
type draftContent struct {
	Reason            string                     `json:"reason"`
	ReferenceDocument string                     `json:"reference_document"`
	Payload           map[string]json.RawMessage `json:"payload"`
}

func ToCreateDraftInput(req dto.CreateDraftRequest, makerID string) (in usecase.CreateDraftInput, err error) {
	content, err := toDraftContent(req)
	if err != nil {
		return
	}
	in = usecase.CreateDraftInput{MakerID: makerID, DraftContent: content}
	return
}

func ToUpdateDraftInput(id string, req dto.UpdateDraftRequest, makerID string) (in usecase.UpdateDraftInput, err error) {
	content, err := toDraftContent(dto.CreateDraftRequest{
		RequestType: req.RequestType, CorporateID: req.CorporateID, Reason: req.Reason,
		ReferenceDocument: req.ReferenceDocument, Payload: req.Payload,
	})
	if err != nil {
		return
	}
	in = usecase.UpdateDraftInput{ID: id, MakerID: makerID, Revision: number(req.Revision), DraftContent: content}
	return
}

func ToListDraftsInput(req dto.ListDraftsRequest, makerID string) usecase.ListDraftsInput {
	return usecase.ListDraftsInput{MakerID: makerID, Page: number(req.Page), PageSize: number(req.PageSize)}
}

func ToDraftSavedResponse(draft domain.Draft) dto.DraftSavedResponse {
	return dto.DraftSavedResponse{
		DraftID: draft.ID, Revision: strconv.Itoa(draft.Revision), UpdatedAt: timestamp(draft.UpdatedAt),
	}
}

func ToDraftResponse(draft domain.Draft) (resp dto.DraftResponse, err error) {
	var content draftContent
	err = json.Unmarshal(draft.Content, &content)
	if err != nil {
		err = fmt.Errorf("mapper: draft %s content: %w", draft.ID, err)
		return
	}
	resp = dto.DraftResponse{
		DraftSummary: toDraftSummary(draft),
		Reason:       content.Reason, ReferenceDocument: content.ReferenceDocument, Payload: content.Payload,
	}
	return
}

func ToDraftListResponse(page usecase.DraftPage) dto.DraftListResponse {
	items := make([]dto.DraftSummary, 0, len(page.Items))
	for _, draft := range page.Items {
		items = append(items, toDraftSummary(draft))
	}
	return dto.DraftListResponse{
		Items: items, Page: strconv.Itoa(page.Page), PageSize: strconv.Itoa(page.PageSize), Total: strconv.Itoa(page.Total),
	}
}

func toDraftContent(req dto.CreateDraftRequest) (content usecase.DraftContent, err error) {
	payload := req.Payload
	if payload == nil {
		payload = map[string]json.RawMessage{}
	}
	raw, err := json.Marshal(draftContent{Reason: req.Reason, ReferenceDocument: req.ReferenceDocument, Payload: payload})
	if err != nil {
		err = fmt.Errorf("mapper: encode draft content: %w", err)
		return
	}
	content = usecase.DraftContent{Type: domain.RequestType(req.RequestType), CorporateID: req.CorporateID, Content: raw}
	return
}

func toDraftSummary(draft domain.Draft) dto.DraftSummary {
	return dto.DraftSummary{
		DraftID: draft.ID, RequestType: string(draft.Type), CorporateID: draft.CorporateID,
		Revision: strconv.Itoa(draft.Revision), CreatedAt: timestamp(draft.CreatedAt), UpdatedAt: timestamp(draft.UpdatedAt),
	}
}

// number menerima teks yang bentuknya sudah divalidasi di DTO; teks kosong menjadi nol.
func number(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

func timestamp(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }
