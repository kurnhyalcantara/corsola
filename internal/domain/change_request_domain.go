package domain

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"
)

const (
	RequestRegisterCorporate    RequestType = "REGISTER_CORPORATE"
	RequestUpdateProfile        RequestType = "UPDATE_PROFILE"
	RequestUpdatePolicy         RequestType = "UPDATE_POLICY"
	RequestUpdateLimits         RequestType = "UPDATE_LIMITS"
	RequestSuspendCorporate     RequestType = "SUSPEND_CORPORATE"
	RequestReactivateCorporate  RequestType = "REACTIVATE_CORPORATE"
	RequestCloseCorporate       RequestType = "CLOSE_CORPORATE"
	RequestCorrectInitialAdmins RequestType = "CORRECT_INITIAL_ADMINS"

	RequestPending   RequestStatus = "PENDING"
	RequestApproved  RequestStatus = "APPROVED"
	RequestRejected  RequestStatus = "REJECTED"
	RequestCancelled RequestStatus = "CANCELLED"
	RequestExpired   RequestStatus = "EXPIRED"
	RequestStale     RequestStatus = "STALE"

	// PersonalDataRetention dihitung sejak data admin awal tidak lagi diperlukan.
	PersonalDataRetention = 30 * 24 * time.Hour

	requestTTL         = 7 * 24 * time.Hour
	maxReasonLength    = 500
	maxReferenceLength = 128
)

type (
	RequestType   string
	RequestStatus string

	// Signer berasal dari konteks pengguna. Izinnya diperiksa use case ke Authority.
	Signer struct {
		IdentityID string
		AAL        string
	}

	CorporateData struct {
		CompanyCode string `json:"company_code,omitempty"` // hanya untuk registrasi
		Profile
	}

	// ChangePayload memuat nilai lengkap sesuai tipe pengajuan, bukan hanya yang berubah.
	// Limits nil berarti tidak termasuk isi; daftar kosong berarti seluruh limit dicabut.
	ChangePayload struct {
		Corporate      *CorporateData     `json:"corporate,omitempty"`
		Policy         *Policy            `json:"policy,omitempty"`
		Limits         []Limit            `json:"limits,omitzero"`
		InitialAdmins  []InitialAdminData `json:"initial_admins,omitempty"`
		Status         CorporateStatus    `json:"status,omitempty"` // diisi domain, bukan maker
		ReasonCategory SuspensionCategory `json:"reason_category,omitempty"`
	}

	ChangeRequest struct {
		ID                string
		Type              RequestType
		CorporateID       string // kosong sampai registrasi disetujui
		LockKey           string
		BaseVersion       int64 // versi limit untuk UPDATE_LIMITS, selain itu versi korporasi; 0 untuk registrasi
		Before            ChangePayload
		After             ChangePayload
		Summary           []Change // tanpa data pribadi, tetap ada setelah data admin awal dihapus
		ContentDigest     string
		Reason            string
		ReferenceDocument string
		Status            RequestStatus
		MakerID           string
		SubmittedAt       time.Time
		ExpiresAt         time.Time
		SignerID          string
		DecidedAt         time.Time
		DecisionReason    string
	}

	SubmitChange struct {
		Type              RequestType
		MakerID           string
		Reason            string
		ReferenceDocument string
		Payload           ChangePayload
		Subject           ChangeSubject // kosong untuk registrasi
	}
)

// NewChangeRequest memvalidasi isi, lalu mencoba perubahannya pada salinan subjek supaya
// perubahan yang mustahil ditolak sejak awal. Keunikan Company Code dan NPWP, serta satu
// PENDING per LockKey, dijaga repository.
func NewChangeRequest(in SubmitChange, now time.Time) (request ChangeRequest, err error) {
	var n normalizer
	n.text("reason", &in.Reason, maxReasonLength)
	n.optional("reference_document", &in.ReferenceDocument, maxReferenceLength)
	if in.ReferenceDocument == "" && in.Type.requiresReference() {
		n.fail("reference_document", "required")
	}
	if n.err != nil {
		err = n.err
		return
	}

	draft := ChangeRequest{
		Type: in.Type, Reason: in.Reason, ReferenceDocument: in.ReferenceDocument,
		Status: RequestPending, MakerID: in.MakerID, SubmittedAt: timestamp(now),
	}
	draft.ExpiresAt = draft.SubmittedAt.Add(requestTTL)
	draft.After, err = in.Payload.normalizedFor(in.Type)
	if err != nil {
		return
	}
	draft.ID, err = newID()
	if err != nil {
		return
	}

	if in.Type == RequestRegisterCorporate {
		draft.LockKey = "code:" + draft.After.Corporate.CompanyCode
	} else {
		if in.Subject.Corporate == nil {
			err = ErrCorporateNotFound
			return
		}
		draft.CorporateID = in.Subject.Corporate.ID
		draft.LockKey = draft.CorporateID
		draft.BaseVersion, err = in.Subject.versionFor(in.Type)
		if err != nil {
			return
		}
		draft.Before = in.Subject.snapshotFor(in.Type)
	}

	_, err = in.Subject.apply(&draft, now)
	if err != nil {
		return
	}
	draft.Summary = redactChanges(draft.Changes())
	draft.ContentDigest, err = draft.digest()
	if err != nil {
		return
	}
	request = draft
	return
}

// Approve memutuskan dan menerapkan pengajuan sekaligus; simpan pengajuan dan hasilnya
// dalam satu transaksi. Saat gagal, tidak ada yang berubah. Bila galatnya
// ErrRequestStale, pemanggil menandai pengajuan dengan MarkStale.
func (r *ChangeRequest) Approve(signer Signer, contentDigest string, subject ChangeSubject, now time.Time) (applied ChangeSubject, err error) {
	err = r.authorizeDecision(signer, now)
	if err != nil {
		return
	}
	// Digest dihitung ulang agar isi yang berubah di penyimpanan juga terdeteksi.
	digest, err := r.digest()
	if err != nil {
		return
	}
	if contentDigest != r.ContentDigest || digest != r.ContentDigest {
		err = ErrDigestMismatch
		return
	}
	applied, err = subject.applyCurrent(r, now)
	if err != nil {
		return ChangeSubject{}, err
	}
	if r.Type == RequestRegisterCorporate {
		r.CorporateID = applied.Corporate.ID
	}
	r.decide(RequestApproved, signer, "", now)
	return
}

func (r *ChangeRequest) Reject(signer Signer, reason string, now time.Time) error {
	var n normalizer
	n.text("reason", &reason, maxReasonLength)
	if n.err != nil {
		return n.err
	}
	err := r.authorizeDecision(signer, now)
	if err != nil {
		return err
	}
	r.decide(RequestRejected, signer, reason, now)
	return nil
}

// Cancel menyamarkan pengajuan milik maker lain sebagai tidak ditemukan.
func (r *ChangeRequest) Cancel(actorID string, now time.Time) error {
	if actorID != r.MakerID {
		return ErrRequestNotFound
	}
	return r.close(RequestCancelled, now)
}

func (r *ChangeRequest) Expire(now time.Time) error {
	if r.Status == RequestPending && now.Before(r.ExpiresAt) {
		return fmt.Errorf("change request %s: not expired yet", r.ID)
	}
	return r.close(RequestExpired, now)
}

func (r *ChangeRequest) MarkStale(now time.Time) error { return r.close(RequestStale, now) }

// RedactInitialAdmins menghapus data pribadi admin awal setelah masa simpannya lewat.
// onboarding hanya diperlukan untuk pengajuan yang disetujui. Digest dan Summary, yang
// memuat peran, tetap ada.
func (r *ChangeRequest) RedactInitialAdmins(onboarding *Onboarding, now time.Time) (redacted bool) {
	if len(r.After.InitialAdmins) == 0 || r.Status == RequestPending {
		return
	}
	endedAt := r.DecidedAt
	if r.Status == RequestApproved {
		if onboarding == nil || onboarding.CorporateID != r.CorporateID || !onboarding.IsFinal() {
			return
		}
		endedAt = onboarding.UpdatedAt
	}
	if now.Before(endedAt.Add(PersonalDataRetention)) {
		return
	}
	r.After.InitialAdmins = nil
	return true
}

func (r *ChangeRequest) authorizeDecision(signer Signer, now time.Time) error {
	switch {
	case signer.AAL != "AAL2" && signer.AAL != "AAL3":
		return ErrMFARequired
	case signer.IdentityID == "":
		return ErrForbidden
	case signer.IdentityID == r.MakerID:
		return ErrSignerIsMaker
	case r.Status != RequestPending:
		return ErrRequestNotPending
	case !now.Before(r.ExpiresAt):
		return ErrRequestExpired
	}
	return nil
}

func (r *ChangeRequest) decide(status RequestStatus, signer Signer, reason string, now time.Time) {
	r.Status, r.SignerID, r.DecisionReason, r.DecidedAt = status, signer.IdentityID, reason, timestamp(now)
}

func (r *ChangeRequest) close(status RequestStatus, now time.Time) error {
	if r.Status != RequestPending {
		return ErrRequestNotPending
	}
	r.Status, r.DecidedAt = status, timestamp(now)
	return nil
}

// digest mengikat persetujuan pada isi yang dilihat signer. ID pengajuan ikut dihitung
// agar data pribadi tidak dapat ditebak dengan mencocokkan hash.
func (r *ChangeRequest) digest() (string, error) {
	canonical, err := canonicalJSON(struct {
		ID                string        `json:"request_id"`
		Type              RequestType   `json:"request_type"`
		CorporateID       string        `json:"corporate_id"`
		BaseVersion       int64         `json:"base_version"`
		Reason            string        `json:"reason"`
		ReferenceDocument string        `json:"reference_document"`
		Before            ChangePayload `json:"before"`
		After             ChangePayload `json:"after"`
	}{r.ID, r.Type, r.CorporateID, r.BaseVersion, r.Reason, r.ReferenceDocument, r.Before, r.After})
	if err != nil {
		return "", fmt.Errorf("change request %s: encode content: %w", r.ID, err)
	}
	sum := sha256.Sum256(canonical)
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}

// canonicalJSON menghasilkan bentuk RFC 8785 untuk isi pengajuan: kunci ASCII terurut,
// angka hanya bilangan bulat, dan teksnya sudah disaring normalizer.
func canonicalJSON(value any) ([]byte, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var generic any
	err = decoder.Decode(&generic)
	if err != nil {
		return nil, err
	}
	// Encoder mengurutkan kunci map, sedangkan field struct mengikuti urutan deklarasi.
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	err = encoder.Encode(generic)
	if err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(out.Bytes(), []byte("\n")), nil
}

func (t RequestType) valid() bool {
	switch t {
	case RequestRegisterCorporate, RequestUpdateProfile, RequestUpdatePolicy, RequestUpdateLimits,
		RequestSuspendCorporate, RequestReactivateCorporate, RequestCloseCorporate, RequestCorrectInitialAdmins:
		return true
	}
	return false
}

func (t RequestType) requiresReference() bool {
	return t == RequestRegisterCorporate || t == RequestUpdateProfile ||
		t == RequestCloseCorporate || t == RequestCorrectInitialAdmins
}

// normalizedFor hanya mengambil bagian yang sesuai tipe pengajuan.
func (p ChangePayload) normalizedFor(kind RequestType) (payload ChangePayload, err error) {
	switch kind {
	case RequestRegisterCorporate:
		return p.normalizedRegistration()
	case RequestUpdateProfile:
		if p.Corporate == nil {
			err = invalidField("payload.corporate", "required")
			return
		}
		if p.Corporate.CompanyCode != "" {
			err = invalidField("corporate.company_code", "excluded")
			return
		}
		payload.Corporate, err = p.Corporate.normalized()
	case RequestUpdatePolicy:
		if p.Policy == nil {
			err = invalidField("payload.policy", "required")
			return
		}
		policy := *p.Policy
		payload.Policy, err = &policy, policy.validate()
	case RequestUpdateLimits:
		if p.Limits == nil {
			err = invalidField("payload.limits", "required")
			return
		}
		payload.Limits, err = normalizeLimits(p.Limits)
	case RequestSuspendCorporate:
		if !p.ReasonCategory.valid() {
			err = invalidField("reason_category", "oneof")
			return
		}
		payload.Status, payload.ReasonCategory = CorporateSuspended, p.ReasonCategory
	case RequestReactivateCorporate:
		payload.Status = CorporateActive
	case RequestCloseCorporate:
		payload.Status = CorporateClosed
	case RequestCorrectInitialAdmins:
		payload.InitialAdmins, err = normalizeInitialAdmins(p.InitialAdmins)
	default:
		err = invalidField("request_type", "oneof")
	}
	return
}

func (p ChangePayload) normalizedRegistration() (payload ChangePayload, err error) {
	if p.Corporate == nil {
		err = invalidField("payload.corporate", "required")
		return
	}
	code, err := ParseCompanyCode(p.Corporate.CompanyCode)
	if err != nil {
		return
	}
	payload.Corporate, err = p.Corporate.normalized()
	if err != nil {
		return
	}
	payload.Corporate.CompanyCode = code

	policy := DefaultPolicy()
	if p.Policy != nil {
		policy = *p.Policy
	}
	payload.Policy = &policy
	err = policy.validate()
	if err != nil {
		return
	}
	// Limit boleh kosong; transaksi ditolak sampai limit ditetapkan.
	payload.Limits, err = normalizeLimits(p.Limits)
	if err != nil {
		return
	}
	payload.InitialAdmins, err = normalizeInitialAdmins(p.InitialAdmins)
	return
}

func (d CorporateData) normalized() (*CorporateData, error) {
	profile, err := d.Profile.normalized()
	if err != nil {
		return nil, err
	}
	return &CorporateData{Profile: profile}, nil
}
