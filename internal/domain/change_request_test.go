package domain

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestRegistration(t *testing.T) {
	r := submit(t, registration())
	if r.LockKey != "code:ACME01" || r.CorporateID != "" || !r.ExpiresAt.Equal(t0.Add(7*24*time.Hour)) || *r.After.Policy != DefaultPolicy() {
		t.Errorf("request = %+v", r)
	}
	if _, ok := r.History(); ok {
		t.Error("a pending registration has no corporate history")
	}

	s, err := r.Approve(signer, r.ContentDigest, ChangeSubject{}, t0)
	noErr(t, err)
	c := s.Corporate
	if c.Status != CorporateActive || c.Version != 1 || c.CompanyCode != "ACME01" || c.CreatedByRequest != r.ID || r.CorporateID != c.ID {
		t.Errorf("corporate = %+v", c)
	}
	if s.Limits.CorporateID != c.ID || s.Limits.Version != 1 || len(s.Limits.Limits) != 1 {
		t.Errorf("limits = %+v", s.Limits)
	}
	if s.Onboarding.Status != OnboardingWaitingIdentity || s.Onboarding.SourceRequestID != r.ID || len(s.Onboarding.Admins) != 2 {
		t.Errorf("onboarding = %+v", s.Onboarding)
	}
	entry, ok := r.History()
	if !ok || entry.Action != "CHANGE_APPROVED" || entry.ActorID != "signer" || entry.CorporateID != c.ID {
		t.Errorf("history = %+v, %v", entry, ok)
	}
}

func TestSubmitErrors(t *testing.T) {
	_, s := registered(t)
	closed := s
	corporate := *s.Corporate
	noErr(t, corporate.Close(t0))
	closed.Corporate = &corporate
	withCode := CorporateData{CompanyCode: "OTHER1", Profile: validProfile()}
	same := CorporateData{Profile: validProfile()}

	tests := map[string]struct {
		in   SubmitChange
		want error
	}{
		"unknown type":      {SubmitChange{Type: "X", Subject: s}, errField},
		"no corporate":      {SubmitChange{Type: RequestCloseCorporate}, ErrCorporateNotFound},
		"no payload":        {SubmitChange{Type: RequestUpdateLimits, Subject: s}, errField},
		"company code":      {SubmitChange{Type: RequestUpdateProfile, Subject: s, Payload: ChangePayload{Corporate: &withCode}}, errField},
		"same profile":      {SubmitChange{Type: RequestUpdateProfile, Subject: s, Payload: ChangePayload{Corporate: &same}}, ErrNoChanges},
		"same limits":       {SubmitChange{Type: RequestUpdateLimits, Subject: s, Payload: ChangePayload{Limits: []Limit{transferLimit("1000000000.0", "5000000000")}}}, ErrNoChanges},
		"no category":       {SubmitChange{Type: RequestSuspendCorporate, Subject: s}, errField},
		"not suspended":     {SubmitChange{Type: RequestReactivateCorporate, Subject: s}, ErrCorporateStatus},
		"closed":            {SubmitChange{Type: RequestUpdateLimits, Subject: closed, Payload: ChangePayload{Limits: []Limit{}}}, ErrCorporateStatus},
		"nothing to repair": {SubmitChange{Type: RequestCorrectInitialAdmins, Subject: s, Payload: ChangePayload{InitialAdmins: validAdmins()}}, ErrOnboardingStatus},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			tt.in.MakerID, tt.in.Reason, tt.in.ReferenceDocument = "maker", "alasan", "SRT/1"
			_, err := NewChangeRequest(tt.in, t0)
			wantErr(t, err, tt.want)
		})
	}

	in := SubmitChange{Type: RequestCloseCorporate, MakerID: "maker", Reason: "alasan", Subject: s}
	_, err := NewChangeRequest(in, t0)
	wantErr(t, err, errField)
	in.ReferenceDocument, in.Reason = "SRT/1", strings.Repeat("x", 501)
	_, err = NewChangeRequest(in, t0)
	wantErr(t, err, errField)
	if s.Corporate.Version != 1 || s.Corporate.Status != CorporateActive || s.Onboarding.Status != OnboardingWaitingIdentity {
		t.Error("submitting must not change the subject")
	}
}

func TestDecisionErrors(t *testing.T) {
	r := submit(t, registration())
	tests := map[string]struct {
		signer Signer
		digest string
		now    time.Time
		want   error
	}{
		"aal1":    {Signer{"signer", "AAL1"}, r.ContentDigest, t0, ErrMFARequired},
		"maker":   {Signer{"maker", "AAL2"}, r.ContentDigest, t0, ErrSignerIsMaker},
		"unknown": {Signer{"", "AAL2"}, r.ContentDigest, t0, ErrForbidden},
		"digest":  {signer, "sha256:0", t0, ErrDigestMismatch},
		"expired": {signer, r.ContentDigest, r.ExpiresAt, ErrRequestExpired},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := r.Approve(tt.signer, tt.digest, ChangeSubject{}, tt.now)
			wantErr(t, err, tt.want)
			if r.Status != RequestPending || r.SignerID != "" || r.CorporateID != "" {
				t.Errorf("a failed approval must change nothing: %+v", r)
			}
		})
	}

	tampered := r
	tampered.After.Limits = []Limit{transferLimit("5000000000.00", "5000000000.00")}
	_, err := tampered.Approve(signer, r.ContentDigest, ChangeSubject{}, t0)
	wantErr(t, err, ErrDigestMismatch)

	wantErr(t, r.Reject(signer, " ", t0), errField)
	wantErr(t, r.Reject(Signer{"maker", "AAL2"}, "x", t0), ErrSignerIsMaker)
	wantErr(t, r.Cancel("other", t0), ErrRequestNotFound)
	if r.Expire(t0) == nil {
		t.Error("a request must not expire early")
	}
	noErr(t, r.Reject(signer, "NPWP tidak sesuai", t0))
	wantErr(t, r.Cancel("maker", t0), ErrRequestNotPending)
	wantErr(t, r.Expire(r.ExpiresAt), ErrRequestNotPending)
	wantErr(t, r.MarkStale(t0), ErrRequestNotPending)
}

func TestApplyEveryChange(t *testing.T) {
	profile := validProfile()
	profile.LegalName = "PT Acme Baru"
	tests := map[RequestType]struct {
		payload          ChangePayload
		corporateVersion int64 // 0 bila korporasi tidak ikut disimpan
		warnings         []Warning
		fields           []string
	}{
		RequestUpdateProfile: {ChangePayload{Corporate: &CorporateData{Profile: profile}}, 2, nil, []string{"corporate.legal_name"}},
		RequestUpdatePolicy:  {ChangePayload{Policy: &Policy{false, 1, 90}}, 2, []Warning{WarningMFAWeakened}, []string{"policy.mfa_required"}},
		RequestUpdateLimits: {ChangePayload{Limits: []Limit{}}, 0, []Warning{WarningNoLimits, WarningLimitRemoved},
			[]string{"limits.DOMESTIC_TRANSFER.IDR.daily", "limits.DOMESTIC_TRANSFER.IDR.per_transaction"}},
		RequestSuspendCorporate: {ChangePayload{ReasonCategory: SuspensionCompliance}, 2, nil, []string{"reason_category", "status"}},
		RequestCloseCorporate:   {ChangePayload{}, 2, []Warning{WarningFinalAction}, []string{"status"}},
	}
	for kind, tt := range tests {
		t.Run(string(kind), func(t *testing.T) {
			_, s := registered(t)
			r := submit(t, SubmitChange{Type: kind, Subject: s, Payload: tt.payload})
			if r.LockKey != s.Corporate.ID || !slices.Equal(r.Warnings(), tt.warnings) || !slices.Equal(r.ChangedFields(), tt.fields) {
				t.Errorf("lock = %s, warnings = %v, fields = %v", r.LockKey, r.Warnings(), r.ChangedFields())
			}
			applied, err := r.Approve(signer, r.ContentDigest, s, t0)
			noErr(t, err)
			var version int64
			if applied.Corporate != nil {
				version = applied.Corporate.Version
			}
			if version != tt.corporateVersion || s.Corporate.Version != 1 {
				t.Errorf("version = %d, want %d; original = %d", version, tt.corporateVersion, s.Corporate.Version)
			}
			if kind == RequestUpdateLimits && (applied.Limits.Version != 2 || len(s.Limits.Limits) != 1) {
				t.Errorf("limits = %+v, original = %+v", applied.Limits, s.Limits)
			}
			if kind == RequestCloseCorporate && applied.Onboarding.Status != OnboardingCancelled {
				t.Errorf("onboarding = %+v", applied.Onboarding)
			}
		})
	}
}

func TestStaleSubject(t *testing.T) {
	_, s := registered(t)
	r := submit(t, SubmitChange{Type: RequestUpdatePolicy, Subject: s, Payload: ChangePayload{Policy: &Policy{true, 1, 60}}})
	limits := submit(t, SubmitChange{Type: RequestUpdateLimits, Subject: s, Payload: ChangePayload{Limits: []Limit{}}})
	noErr(t, s.Corporate.Close(t0))

	_, err := r.Approve(signer, r.ContentDigest, s, t0)
	wantErr(t, err, ErrRequestStale)
	// Versi limit tidak berubah, tetapi korporasinya sudah ditutup.
	_, err = limits.Approve(signer, limits.ContentDigest, s, t0)
	wantErr(t, err, ErrRequestStale)
	noErr(t, r.MarkStale(t0))
	if r.Status != RequestStale {
		t.Errorf("status = %s", r.Status)
	}
}

func TestCorrectInitialAdmins(t *testing.T) {
	_, s := registered(t)
	noErr(t, s.Onboarding.RequireAction(OnboardingFailure{Code: "ALREADY_USED", Failures: []AdminField{{"A2", "email"}}}, t0))
	admins := validAdmins()
	admins[1].Email = "sari.w@acme.example"
	r := submit(t, SubmitChange{Type: RequestCorrectInitialAdmins, Subject: s, Payload: ChangePayload{InitialAdmins: admins}})

	resumed := *s.Onboarding
	noErr(t, resumed.Resume(t0))
	_, err := r.Approve(signer, r.ContentDigest, ChangeSubject{Corporate: s.Corporate, Onboarding: &resumed}, t0)
	wantErr(t, err, ErrRequestStale)

	applied, err := r.Approve(signer, r.ContentDigest, s, t0)
	noErr(t, err)
	if applied.Corporate != nil || applied.Onboarding.Status != OnboardingWaitingIdentity || applied.Onboarding.SourceRequestID != r.ID {
		t.Errorf("applied = %+v", applied.Onboarding)
	}
}

func TestPersonalDataStaysOutOfSummary(t *testing.T) {
	r, s := registered(t)
	raw, err := json.Marshal(r.Summary)
	noErr(t, err)
	for _, personal := range []string{"budi", "Budi", "sari", "+62812", "Dewi", "dewi@", "Finance"} {
		if strings.Contains(string(raw), personal) {
			t.Errorf("summary contains %q", personal)
		}
	}
	if !slices.Contains(r.Summary, Change{Path: "initial_admins.A2.role", After: "corporate_sysadmin"}) {
		t.Error("summary must keep the initial roles")
	}

	later := t0.Add(PersonalDataRetention)
	if r.RedactInitialAdmins(s.Onboarding, later) {
		t.Error("admins are still needed while onboarding is open")
	}
	noErr(t, s.Onboarding.cancel(t0))
	if r.RedactInitialAdmins(s.Onboarding, later.Add(-time.Second)) || !r.RedactInitialAdmins(s.Onboarding, later) {
		t.Error("admins must be removed exactly after the retention period")
	}
	if r.After.InitialAdmins != nil || r.ContentDigest == "" || len(r.Summary) == 0 {
		t.Errorf("request = %+v", r)
	}
}

func TestDigestSurvivesStorage(t *testing.T) {
	_, s := registered(t)
	for _, in := range []SubmitChange{
		registration(),
		{Type: RequestUpdateLimits, Subject: s, Payload: ChangePayload{Limits: []Limit{}}},
	} {
		r := submit(t, in)
		raw, err := json.Marshal(r.After)
		noErr(t, err)
		stored := r
		stored.After = ChangePayload{}
		noErr(t, json.Unmarshal(raw, &stored.After))
		if !reflect.DeepEqual(stored.After, r.After) {
			t.Errorf("payload = %+v, want %+v", stored.After, r.After)
		}
		_, err = stored.Approve(signer, r.ContentDigest, in.Subject, t0)
		noErr(t, err)
	}
	if a, b := submit(t, registration()), submit(t, registration()); a.ContentDigest == b.ContentDigest {
		t.Error("the digest must depend on the request id")
	}
}

func TestCanonicalJSON(t *testing.T) {
	got, err := canonicalJSON(struct {
		B string `json:"b"`
		A int    `json:"a"`
	}{"<é&\n>", 1})
	if want := `{"a":1,"b":"<é&\n>"}`; err != nil || string(got) != want {
		t.Errorf("got %s, %v; want %s", got, err, want)
	}
}
