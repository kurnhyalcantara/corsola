package domain

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
)

const (
	RoleCorporateAdmin    InitialRole = "corporate_admin"    // maker
	RoleCorporateSysAdmin InitialRole = "corporate_sysadmin" // signer

	OnboardingWaitingIdentity  OnboardingStatus = "WAITING_IDENTITY"
	OnboardingWaitingAuthority OnboardingStatus = "WAITING_AUTHORITY"
	OnboardingActionRequired   OnboardingStatus = "ACTION_REQUIRED"
	OnboardingCompleted        OnboardingStatus = "COMPLETED"
	OnboardingCancelled        OnboardingStatus = "CANCELLED"

	StepIdentity  OnboardingStep = "IDENTITY"
	StepAuthority OnboardingStep = "AUTHORITY"

	ViolationMinAdmins     = "MIN_ADMINS"
	ViolationMaxAdmins     = "MAX_ADMINS"
	ViolationMakerMissing  = "MAKER_REQUIRED"
	ViolationSignerMissing = "SIGNER_REQUIRED"
	ViolationDuplicate     = "DUPLICATE"

	minInitialAdmins = 2
	maxInitialAdmins = 10

	firstRetryDelay = 5 * time.Second
	maxRetryDelay   = 5 * time.Minute
)

var adminRefPattern = regexp.MustCompile(`^[A-Z0-9]{1,8}$`)

type (
	InitialRole      string
	OnboardingStatus string
	OnboardingStep   string

	// InitialAdminData memuat data pribadi. Pemiliknya Identity; di sini hanya
	// tersimpan pada pengajuan sampai dihapus (FR-AUD-002).
	InitialAdminData struct {
		Ref      string      `json:"ref"`
		Username string      `json:"username"`
		FullName string      `json:"full_name"`
		Position string      `json:"position"`
		Email    string      `json:"email"`
		Phone    string      `json:"phone"`
		Role     InitialRole `json:"role"`
	}

	OnboardingAdmin struct {
		Ref            string
		Role           InitialRole
		IdentityID     string
		RoleAssignedAt time.Time
	}

	AdminField struct {
		Ref   string `json:"ref"`
		Field string `json:"field"`
	}

	// OnboardingFailure tidak boleh memuat data pribadi.
	OnboardingFailure struct {
		Code     string       `json:"code"`
		Failures []AdminField `json:"failures,omitempty"`
	}

	Onboarding struct {
		ID              string
		CorporateID     string
		SourceRequestID string // pengajuan yang memuat daftar admin yang berlaku
		Admins          []OnboardingAdmin
		Status          OnboardingStatus
		FailedStep      OnboardingStep     // hanya saat ACTION_REQUIRED
		Failure         *OnboardingFailure // hanya saat ACTION_REQUIRED
		AttemptCount    int
		NextAttemptAt   time.Time
		CompletedAt     time.Time
		UpdatedAt       time.Time
	}
)

func newOnboarding(corporateID, requestID string, admins []InitialAdminData, now time.Time) (onboarding Onboarding, err error) {
	id, err := newID()
	if err != nil {
		return
	}
	onboarding = Onboarding{ID: id, CorporateID: corporateID, SourceRequestID: requestID, Admins: onboardingAdmins(admins)}
	onboarding.moveTo(OnboardingWaitingIdentity, now)
	return
}

func (o *Onboarding) IsFinal() bool {
	return o.Status == OnboardingCompleted || o.Status == OnboardingCancelled
}

// RecordAdminsCreated menerima pasangan ref dan identity_id dari Identity.
// Identity membuat seluruh admin atau tidak sama sekali.
func (o *Onboarding) RecordAdminsCreated(identityIDs map[string]string, now time.Time) error {
	if o.Status != OnboardingWaitingIdentity {
		return ErrOnboardingStatus
	}
	admins := slices.Clone(o.Admins)
	seen := map[string]bool{}
	for i := range admins {
		id := identityIDs[admins[i].Ref]
		if id == "" || seen[id] {
			return fmt.Errorf("onboarding %s: missing or repeated identity for admin %s", o.ID, admins[i].Ref)
		}
		seen[id] = true
		admins[i].IdentityID = id
	}
	o.Admins = admins
	o.moveTo(OnboardingWaitingAuthority, now)
	return nil
}

func (o *Onboarding) RecordRolesAssigned(now time.Time) error {
	if o.Status != OnboardingWaitingAuthority {
		return ErrOnboardingStatus
	}
	o.moveTo(OnboardingCompleted, now)
	o.CompletedAt = o.UpdatedAt
	o.Admins = slices.Clone(o.Admins)
	for i := range o.Admins {
		o.Admins[i].RoleAssignedAt = o.UpdatedAt
	}
	return nil
}

// ScheduleRetry dipakai untuk gangguan sementara, termasuk proyeksi modul lain yang
// belum tersusul. Penolakan bisnis memakai RequireAction.
func (o *Onboarding) ScheduleRetry(now time.Time) error {
	_, err := o.waitingStep()
	if err != nil {
		return err
	}
	delay := maxRetryDelay
	// Pergeseran dibatasi agar tidak overflow.
	if o.AttemptCount < 10 {
		delay = min(firstRetryDelay<<o.AttemptCount, maxRetryDelay)
	}
	o.AttemptCount++
	o.UpdatedAt = timestamp(now)
	o.NextAttemptAt = o.UpdatedAt.Add(delay)
	return nil
}

func (o *Onboarding) RequireAction(failure OnboardingFailure, now time.Time) error {
	step, err := o.waitingStep()
	if err != nil {
		return err
	}
	o.moveTo(OnboardingActionRequired, now)
	o.FailedStep, o.Failure = step, &failure
	return nil
}

// Resume mengulang langkah yang gagal tanpa mengubah isi yang sudah disetujui.
func (o *Onboarding) Resume(now time.Time) error {
	if o.Status != OnboardingActionRequired {
		return ErrOnboardingStatus
	}
	status := OnboardingWaitingIdentity
	if o.FailedStep == StepAuthority {
		status = OnboardingWaitingAuthority
	}
	o.moveTo(status, now)
	return nil
}

func (o *Onboarding) ensureCorrectable() error {
	if o.Status != OnboardingActionRequired || o.FailedStep != StepIdentity {
		return ErrOnboardingStatus
	}
	return nil
}

func (o *Onboarding) replaceAdmins(requestID string, admins []InitialAdminData, now time.Time) error {
	err := o.ensureCorrectable()
	if err != nil {
		return err
	}
	o.SourceRequestID, o.Admins = requestID, onboardingAdmins(admins)
	o.moveTo(OnboardingWaitingIdentity, now)
	return nil
}

func (o *Onboarding) cancel(now time.Time) error {
	if o.IsFinal() {
		return ErrOnboardingStatus
	}
	o.moveTo(OnboardingCancelled, now)
	return nil
}

func (o *Onboarding) waitingStep() (OnboardingStep, error) {
	switch o.Status {
	case OnboardingWaitingIdentity:
		return StepIdentity, nil
	case OnboardingWaitingAuthority:
		return StepAuthority, nil
	default:
		return "", ErrOnboardingStatus
	}
}

// moveTo mengosongkan kegagalan dan menghitung ulang percobaan.
func (o *Onboarding) moveTo(status OnboardingStatus, now time.Time) {
	o.Status, o.FailedStep, o.Failure, o.AttemptCount = status, "", nil, 0
	o.UpdatedAt = timestamp(now)
	o.NextAttemptAt = o.UpdatedAt
}

func onboardingAdmins(admins []InitialAdminData) []OnboardingAdmin {
	result := make([]OnboardingAdmin, 0, len(admins))
	for _, admin := range admins {
		result = append(result, OnboardingAdmin{Ref: admin.Ref, Role: admin.Role})
	}
	return result
}

// normalizeInitialAdmins memeriksa bentuk (ERR-REQUEST-003), lalu komposisi admin
// (ERR-CORP-005). Format username diputuskan Identity lewat ValidateInitialAdmins.
func normalizeInitialAdmins(raw []InitialAdminData) ([]InitialAdminData, error) {
	var (
		n          normalizer
		admins     = slices.Clone(raw)
		violations []AdminViolation
		roles      = map[InitialRole]int{}
		seen       = map[string]bool{}
	)
	for i := range admins {
		admin := &admins[i]
		n.code(fmt.Sprintf("initial_admins.%d.ref", i), &admin.Ref, adminRefPattern, "ref")
		path := "initial_admins." + admin.Ref
		admin.Username = strings.ToLower(admin.Username)
		n.text(path+".username", &admin.Username, 64)
		n.text(path+".full_name", &admin.FullName, 200)
		n.text(path+".position", &admin.Position, 100)
		n.email(path+".email", &admin.Email)
		n.phone(path+".phone", &admin.Phone)
		if admin.Role != RoleCorporateAdmin && admin.Role != RoleCorporateSysAdmin {
			n.fail(path+".role", "oneof")
		}
		roles[admin.Role]++

		for _, unique := range []struct{ field, value string }{
			{"ref", admin.Ref}, {"username", admin.Username}, {"email", admin.Email}, {"phone", admin.Phone},
		} {
			key := unique.field + ":" + unique.value
			if seen[key] {
				violations = append(violations, AdminViolation{Ref: admin.Ref, Field: unique.field, Reason: ViolationDuplicate})
			}
			seen[key] = true
		}
	}
	if n.err != nil {
		return nil, n.err
	}

	compose := func(broken bool, field, reason string) {
		if broken {
			violations = append(violations, AdminViolation{Field: field, Reason: reason})
		}
	}
	compose(len(admins) < minInitialAdmins, "initial_admins", ViolationMinAdmins)
	compose(len(admins) > maxInitialAdmins, "initial_admins", ViolationMaxAdmins)
	compose(roles[RoleCorporateAdmin] == 0, "role", ViolationMakerMissing)
	compose(roles[RoleCorporateSysAdmin] == 0, "role", ViolationSignerMissing)
	if len(violations) > 0 {
		return nil, &AdminViolationError{Violations: violations, cause: ErrInitialAdminsInvalid}
	}
	slices.SortFunc(admins, func(a, b InitialAdminData) int { return cmp.Compare(a.Ref, b.Ref) })
	return admins, nil
}
