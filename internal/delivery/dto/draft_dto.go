// Package dto memuat struktur request dan response beserta aturan validasinya.
package dto

import "encoding/json"

type (
	// CreateDraftRequest boleh belum lengkap; isi payload baru divalidasi saat diajukan.
	CreateDraftRequest struct {
		RequestType       string                     `json:"request_type" validate:"required"`
		CorporateID       string                     `json:"corporate_id"`
		Reason            string                     `json:"reason" validate:"max=500"`
		ReferenceDocument string                     `json:"reference_document" validate:"max=128"`
		Payload           map[string]json.RawMessage `json:"payload"`
	}

	// UpdateDraftRequest tidak meng-embed CreateDraftRequest, karena nama struct-nya akan
	// muncul di nama field pada error validasi.
	UpdateDraftRequest struct {
		Revision          string                     `json:"revision" validate:"required,number,max=9"`
		RequestType       string                     `json:"request_type" validate:"required"`
		CorporateID       string                     `json:"corporate_id"`
		Reason            string                     `json:"reason" validate:"max=500"`
		ReferenceDocument string                     `json:"reference_document" validate:"max=128"`
		Payload           map[string]json.RawMessage `json:"payload"`
	}

	DraftIDRequest struct {
		ID string `json:"draft_id" validate:"required,uuid"`
	}

	ListDraftsRequest struct {
		Page     string `json:"page" validate:"omitempty,number,max=9"`
		PageSize string `json:"page_size" validate:"omitempty,number,max=9"`
	}

	DraftSavedResponse struct {
		DraftID   string `json:"draft_id"`
		Revision  string `json:"revision"`
		UpdatedAt string `json:"updated_at"`
	}

	DraftResponse struct {
		DraftSummary
		Reason            string                     `json:"reason"`
		ReferenceDocument string                     `json:"reference_document"`
		Payload           map[string]json.RawMessage `json:"payload"`
	}

	DraftSummary struct {
		DraftID     string `json:"draft_id"`
		RequestType string `json:"request_type"`
		CorporateID string `json:"corporate_id"`
		Revision    string `json:"revision"`
		CreatedAt   string `json:"created_at"`
		UpdatedAt   string `json:"updated_at"`
	}

	DraftListResponse struct {
		Items    []DraftSummary `json:"items"`
		Page     string         `json:"page"`
		PageSize string         `json:"page_size"`
		Total    string         `json:"total"`
	}
)
