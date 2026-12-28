package domain

import (
	"bytes"
	"encoding/json"
	"slices"
	"time"

	"github.com/google/uuid"
)

const (
	// DraftRetention dihitung sejak draf terakhir diubah.
	DraftRetention = 30 * 24 * time.Hour

	maxDraftBytes = 64 << 10
)

// Draft hanya terlihat oleh pembuatnya dan tidak mengunci apa pun. Content berupa
// objek JSON mentah karena isian boleh belum lengkap; validasi penuh terjadi saat diajukan.
type Draft struct {
	ID          string
	MakerID     string
	Type        RequestType
	CorporateID string
	Content     json.RawMessage
	Revision    int
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

func NewDraft(makerID string, kind RequestType, corporateID string, content json.RawMessage, now time.Time) (draft Draft, err error) {
	err = validateDraft(kind, corporateID, content)
	if err != nil {
		return
	}
	id, err := newID()
	if err != nil {
		return
	}
	now = timestamp(now)
	draft = Draft{
		ID: id, MakerID: makerID, Type: kind, CorporateID: corporateID, Content: slices.Clone(content),
		Revision: 1, CreatedAt: now, UpdatedAt: now,
	}
	return
}

func (d *Draft) Update(makerID string, revision int, kind RequestType, corporateID string, content json.RawMessage, now time.Time) error {
	err := d.EnsureCurrent(makerID, revision)
	if err != nil {
		return err
	}
	err = validateDraft(kind, corporateID, content)
	if err != nil {
		return err
	}
	d.Type, d.CorporateID, d.Content = kind, corporateID, slices.Clone(content)
	d.Revision++
	d.UpdatedAt = timestamp(now)
	return nil
}

// EnsureOwner menyamarkan draf milik orang lain sebagai tidak ditemukan.
func (d *Draft) EnsureOwner(makerID string) error {
	if d.MakerID != makerID {
		return ErrDraftNotFound
	}
	return nil
}

// EnsureCurrent juga diperiksa saat draf diajukan.
func (d *Draft) EnsureCurrent(makerID string, revision int) error {
	err := d.EnsureOwner(makerID)
	if err != nil {
		return err
	}
	if d.Revision != revision {
		return ErrDraftOutdated
	}
	return nil
}

func validateDraft(kind RequestType, corporateID string, content json.RawMessage) error {
	if !kind.valid() {
		return invalidField("request_type", "oneof")
	}
	// uuid.Validate juga menerima bentuk lain, misalnya urn:uuid:.
	if corporateID != "" && (len(corporateID) != 36 || uuid.Validate(corporateID) != nil) {
		return invalidField("corporate_id", "uuid")
	}
	if len(content) > maxDraftBytes {
		return invalidField("payload", "max")
	}
	if !json.Valid(content) || !bytes.HasPrefix(bytes.TrimSpace(content), []byte("{")) {
		return invalidField("payload", "object")
	}
	return nil
}
