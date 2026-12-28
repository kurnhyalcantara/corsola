// Package domain memuat entity, invarian, dan error domain.
package domain

import "github.com/kurnhyalcantara/kingler/pkg/apperror"

var (
	ErrCorporateNotFound     = apperror.New(apperror.KindNotFound, "ERR-CORP-001", "02")
	ErrCompanyCodeTaken      = apperror.New(apperror.KindAlreadyExists, "ERR-CORP-002", "02")
	ErrTaxIDTaken            = apperror.New(apperror.KindAlreadyExists, "ERR-CORP-003", "02")
	ErrCorporateStatus       = apperror.New(apperror.KindInvalid, "ERR-CORP-004", "02")
	ErrInitialAdminsInvalid  = apperror.New(apperror.KindInvalid, "ERR-CORP-005", "02")
	ErrInitialAdminsRejected = apperror.New(apperror.KindInvalid, "ERR-CORP-006", "06")
	ErrOnboardingStatus      = apperror.New(apperror.KindInvalid, "ERR-CORP-007", "02")
	ErrLimitInvalid          = apperror.New(apperror.KindInvalid, "ERR-CORP-008", "02")
	ErrLimitNotSet           = apperror.New(apperror.KindNotFound, "ERR-CORP-009", "02")
	ErrNoChanges             = apperror.New(apperror.KindInvalid, "ERR-CORP-010", "02")

	ErrRequestNotFound       = apperror.New(apperror.KindNotFound, "ERR-CCR-001", "02")
	ErrSignerIsMaker         = apperror.New(apperror.KindPermissionDenied, "ERR-CCR-002", "02")
	ErrRequestNotPending     = apperror.New(apperror.KindInvalid, "ERR-CCR-003", "02")
	ErrDigestMismatch        = apperror.New(apperror.KindInvalid, "ERR-CCR-004", "02")
	ErrRequestExpired        = apperror.New(apperror.KindInvalid, "ERR-CCR-005", "02")
	ErrRequestStale          = apperror.New(apperror.KindInvalid, "ERR-CCR-006", "02")
	ErrForbidden             = apperror.New(apperror.KindPermissionDenied, "ERR-CCR-007", "02")
	ErrPermissionUnavailable = apperror.New(apperror.KindPermissionDenied, "ERR-CCR-008", "02")
	ErrMFARequired           = apperror.New(apperror.KindPermissionDenied, "ERR-CCR-009", "02")
	ErrRequestLocked         = apperror.New(apperror.KindAlreadyExists, "ERR-CCR-010", "02")
	ErrIdentityUnavailable   = apperror.New(apperror.KindInvalid, "ERR-CCR-011", "02")
	ErrDraftNotFound         = apperror.New(apperror.KindNotFound, "ERR-CCR-012", "02")
	ErrDraftOutdated         = apperror.New(apperror.KindInvalid, "ERR-CCR-013", "02")

	ErrDraftCorporateUnknown = invalidField("corporate_id", "exists")
)

type (
	AdminViolation struct {
		Ref    string `json:"ref"`
		Field  string `json:"field"`
		Reason string `json:"reason"`
	}

	// AdminViolationError membawa rincian untuk data.violations. Kode errornya
	// ErrInitialAdminsInvalid (aturan domain) atau ErrInitialAdminsRejected (Identity).
	AdminViolationError struct {
		Violations []AdminViolation
		cause      error
	}
)

// NewAdminRejection dipakai saat Identity menolak admin awal.
func NewAdminRejection(violations []AdminViolation) error {
	return &AdminViolationError{Violations: violations, cause: ErrInitialAdminsRejected}
}

func (e *AdminViolationError) Error() string { return e.cause.Error() }

func (e *AdminViolationError) Unwrap() error { return e.cause }

func invalidField(field, rule string) *apperror.Error {
	return apperror.New(apperror.KindInvalid, apperror.CodeRequestField, apperror.ClientCodeRequest).
		WithData(map[string]string{field: rule})
}

func invalidLimit(field, rule string) error {
	return ErrLimitInvalid.WithData(map[string]string{field: rule})
}
