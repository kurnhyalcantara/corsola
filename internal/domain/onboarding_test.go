package domain

import (
	"errors"
	"testing"
	"time"
)

func TestInitialAdmins(t *testing.T) {
	tests := map[string]struct {
		change func(a []InitialAdminData) []InitialAdminData
		want   error
		reason string
	}{
		"one admin":      {func(a []InitialAdminData) []InitialAdminData { return a[:1] }, ErrInitialAdminsInvalid, ViolationMinAdmins},
		"no signer":      {func(a []InitialAdminData) []InitialAdminData { a[1].Role = RoleCorporateAdmin; return a }, ErrInitialAdminsInvalid, ViolationSignerMissing},
		"no maker":       {func(a []InitialAdminData) []InitialAdminData { a[0].Role = RoleCorporateSysAdmin; return a }, ErrInitialAdminsInvalid, ViolationMakerMissing},
		"same email":     {func(a []InitialAdminData) []InitialAdminData { a[1].Email = " BUDI@acme.example"; return a }, ErrInitialAdminsInvalid, ViolationDuplicate},
		"same username":  {func(a []InitialAdminData) []InitialAdminData { a[1].Username = "Budi.Santoso "; return a }, ErrInitialAdminsInvalid, ViolationDuplicate},
		"same ref":       {func(a []InitialAdminData) []InitialAdminData { a[1].Ref = "a1"; return a }, ErrInitialAdminsInvalid, ViolationDuplicate},
		"privileged":     {func(a []InitialAdminData) []InitialAdminData { a[1].Role = "bank_admin"; return a }, errField, ""},
		"invalid number": {func(a []InitialAdminData) []InitialAdminData { a[1].Phone = "0812"; return a }, errField, ""},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := normalizeInitialAdmins(tt.change(validAdmins()))
			wantErr(t, err, tt.want)
			if tt.reason == "" {
				return
			}
			var violation *AdminViolationError
			if !errors.As(err, &violation) {
				t.Fatalf("err = %T, want violations", err)
			}
			for _, v := range violation.Violations {
				if v.Reason == tt.reason {
					return
				}
			}
			t.Errorf("violations = %+v, want %s", violation.Violations, tt.reason)
		})
	}
	wantErr(t, NewAdminRejection([]AdminViolation{{Ref: "A2", Field: "email", Reason: "ALREADY_USED"}}), ErrInitialAdminsRejected)
}

func TestOnboardingHappyPath(t *testing.T) {
	_, s := registered(t)
	o := s.Onboarding
	wantErr(t, o.RecordRolesAssigned(t0), ErrOnboardingStatus)
	for _, ids := range []map[string]string{{"A1": "i1"}, {"A1": "i1", "A2": "i1"}} {
		if o.RecordAdminsCreated(ids, t0) == nil || o.Status != OnboardingWaitingIdentity || o.Admins[0].IdentityID != "" {
			t.Fatalf("incomplete identities %v must change nothing: %+v", ids, o)
		}
	}
	noErr(t, o.RecordAdminsCreated(map[string]string{"A1": "i1", "A2": "i2"}, t0))
	noErr(t, o.RecordRolesAssigned(t0))
	if o.Status != OnboardingCompleted || o.CompletedAt.IsZero() || o.Admins[1].IdentityID != "i2" || o.Admins[1].RoleAssignedAt.IsZero() {
		t.Errorf("onboarding = %+v", o)
	}
	wantErr(t, o.Resume(t0), ErrOnboardingStatus)
	wantErr(t, o.cancel(t0), ErrOnboardingStatus)
	wantErr(t, o.ScheduleRetry(t0), ErrOnboardingStatus)
}

func TestOnboardingRetryAndResume(t *testing.T) {
	_, s := registered(t)
	o := s.Onboarding
	for i := range 80 {
		noErr(t, o.ScheduleRetry(t0))
		want := maxRetryDelay
		if i < 6 {
			want = firstRetryDelay << i
		}
		if got := o.NextAttemptAt.Sub(t0); got != want {
			t.Fatalf("delay %d = %s, want %s", i, got, want)
		}
	}
	noErr(t, o.RecordAdminsCreated(map[string]string{"A1": "i1", "A2": "i2"}, t0))
	noErr(t, o.RequireAction(OnboardingFailure{Code: "ROLE_NOT_INSTALLED"}, t0))
	if o.FailedStep != StepAuthority || o.Failure == nil || o.AttemptCount != 0 {
		t.Errorf("onboarding = %+v", o)
	}
	wantErr(t, o.replaceAdmins("r2", validAdmins(), t0), ErrOnboardingStatus)
	noErr(t, o.Resume(t0.Add(time.Minute)))
	if o.Status != OnboardingWaitingAuthority || o.FailedStep != "" || o.Failure != nil || o.Admins[0].IdentityID != "i1" {
		t.Errorf("onboarding = %+v", o)
	}
}
