package domain

import (
	"errors"
	"fmt"
	"time"
)

// ChangeSubject adalah aggregate yang disentuh pengajuan. Muat Corporate untuk semua
// tipe selain registrasi, Limits untuk UPDATE_LIMITS, serta Onboarding untuk
// CLOSE_CORPORATE dan CORRECT_INITIAL_ADMINS. Pada hasil persetujuan, hanya bagian yang
// tidak nil yang perlu disimpan.
type ChangeSubject struct {
	Corporate  *Corporate
	Limits     *LimitSet
	Onboarding *Onboarding
}

// applyCurrent menolak subjek yang sudah berubah sejak pengajuan dibuat.
func (s ChangeSubject) applyCurrent(r *ChangeRequest, now time.Time) (applied ChangeSubject, err error) {
	if r.Type != RequestRegisterCorporate {
		if s.Corporate == nil || s.Corporate.ID != r.CorporateID {
			err = fmt.Errorf("change request %s: subject does not match", r.ID)
			return
		}
		var version int64
		version, err = s.versionFor(r.Type)
		if err != nil {
			return
		}
		if version != r.BaseVersion {
			err = ErrRequestStale
			return
		}
	}
	applied, err = s.apply(r, now)
	if errors.Is(err, ErrCorporateStatus) || errors.Is(err, ErrOnboardingStatus) || errors.Is(err, ErrNoChanges) {
		err = ErrRequestStale
	}
	return
}

// apply bekerja pada salinan, sehingga s tidak berubah.
func (s ChangeSubject) apply(r *ChangeRequest, now time.Time) (applied ChangeSubject, err error) {
	if r.Type == RequestRegisterCorporate {
		return register(r, now)
	}

	corporate := *s.Corporate
	switch r.Type {
	case RequestUpdateLimits, RequestCorrectInitialAdmins:
		// Korporasinya sendiri tidak berubah, jadi versinya tidak naik.
	default:
		applied.Corporate = &corporate
	}
	switch r.Type {
	case RequestUpdateProfile:
		err = corporate.UpdateProfile(r.After.Corporate.Profile, now)
	case RequestUpdatePolicy:
		err = corporate.ChangePolicy(*r.After.Policy, now)
	case RequestSuspendCorporate:
		err = corporate.Suspend(r.After.ReasonCategory, now)
	case RequestReactivateCorporate:
		err = corporate.Reactivate(now)
	case RequestUpdateLimits:
		err = corporate.EnsureOpen()
		if err != nil {
			return
		}
		limits := *s.Limits
		applied.Limits = &limits
		err = limits.Replace(r.After.Limits, now)
	case RequestCloseCorporate:
		err = corporate.Close(now)
		if err != nil {
			return
		}
		if s.Onboarding == nil {
			err = fmt.Errorf("corporate %s: onboarding is not loaded", corporate.ID)
			return
		}
		if !s.Onboarding.IsFinal() {
			onboarding := *s.Onboarding
			applied.Onboarding = &onboarding
			err = onboarding.cancel(now)
		}
	case RequestCorrectInitialAdmins:
		err = corporate.EnsureOpen()
		if err != nil {
			return
		}
		if s.Onboarding == nil {
			err = fmt.Errorf("corporate %s: onboarding is not loaded", corporate.ID)
			return
		}
		onboarding := *s.Onboarding
		applied.Onboarding = &onboarding
		err = onboarding.replaceAdmins(r.ID, r.After.InitialAdmins, now)
	default:
		err = fmt.Errorf("change request %s: unknown type %s", r.ID, r.Type)
	}
	return
}

func register(r *ChangeRequest, now time.Time) (applied ChangeSubject, err error) {
	corporate, err := newCorporate(r.ID, *r.After.Corporate, *r.After.Policy, now)
	if err != nil {
		return
	}
	onboarding, err := newOnboarding(corporate.ID, r.ID, r.After.InitialAdmins, now)
	if err != nil {
		return
	}
	limits := newLimitSet(corporate.ID, r.After.Limits, now)
	applied = ChangeSubject{Corporate: &corporate, Limits: &limits, Onboarding: &onboarding}
	return
}

func (s ChangeSubject) versionFor(kind RequestType) (int64, error) {
	if kind != RequestUpdateLimits {
		return s.Corporate.Version, nil
	}
	if s.Limits == nil {
		return 0, fmt.Errorf("corporate %s: limits are not loaded", s.Corporate.ID)
	}
	return s.Limits.Version, nil
}

// snapshotFor mengambil nilai yang berlaku untuk ditampilkan sebagai "sebelum".
func (s ChangeSubject) snapshotFor(kind RequestType) (before ChangePayload) {
	switch kind {
	case RequestUpdateProfile:
		before.Corporate = &CorporateData{Profile: s.Corporate.Profile.canonical()}
	case RequestUpdatePolicy:
		policy := s.Corporate.Policy
		before.Policy = &policy
	case RequestUpdateLimits:
		before.Limits = canonicalLimits(s.Limits.Limits)
	case RequestSuspendCorporate, RequestReactivateCorporate, RequestCloseCorporate:
		before.Status, before.ReasonCategory = s.Corporate.Status, s.Corporate.SuspensionCategory
	}
	return
}
