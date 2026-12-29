package domain

import "time"

const (
	HistoryOnboardingAdminsCreated  HistoryAction = "ONBOARDING_ADMINS_CREATED"
	HistoryOnboardingCompleted      HistoryAction = "ONBOARDING_COMPLETED"
	HistoryOnboardingActionRequired HistoryAction = "ONBOARDING_ACTION_REQUIRED"
	HistoryOnboardingResumed        HistoryAction = "ONBOARDING_RESUMED"
	HistoryOnboardingCancelled      HistoryAction = "ONBOARDING_CANCELLED"
)

type (
	HistoryAction string

	// HistoryEntry bersifat append-only dan tidak memuat data pribadi.
	HistoryEntry struct {
		CorporateID string
		RequestID   string
		Action      HistoryAction
		ActorID     string // kosong untuk sistem
		Changes     []Change
		OccurredAt  time.Time
	}
)

// History mencatat keadaan pengajuan saat ini, misalnya CHANGE_APPROVED. ok bernilai
// false untuk registrasi yang belum atau tidak disetujui, karena korporasinya tidak ada.
func (r *ChangeRequest) History() (entry HistoryEntry, ok bool) {
	if r.CorporateID == "" {
		return
	}
	entry = HistoryEntry{
		CorporateID: r.CorporateID, RequestID: r.ID, Action: HistoryAction("CHANGE_" + string(r.Status)),
		Changes: r.Summary, OccurredAt: r.DecidedAt,
	}
	switch r.Status {
	case RequestPending:
		entry.Action, entry.ActorID, entry.OccurredAt = "CHANGE_SUBMITTED", r.MakerID, r.SubmittedAt
	case RequestCancelled:
		entry.ActorID = r.MakerID
	case RequestApproved, RequestRejected:
		entry.ActorID = r.SignerID
	}
	return entry, true
}
