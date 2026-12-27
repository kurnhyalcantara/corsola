package domain

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"
)

const (
	CorporateActive    CorporateStatus = "ACTIVE"
	CorporateSuspended CorporateStatus = "SUSPENDED"
	CorporateClosed    CorporateStatus = "CLOSED"

	SuspensionCompliance       SuspensionCategory = "COMPLIANCE"
	SuspensionCorporateRequest SuspensionCategory = "CORPORATE_REQUEST"
	SuspensionBankDecision     SuspensionCategory = "BANK_DECISION"

	AddressRegistered     AddressType = "REGISTERED"
	AddressCorrespondence AddressType = "CORRESPONDENCE"

	ContactPrimary   ContactRole = "PRIMARY"
	ContactFinance   ContactRole = "FINANCE"
	ContactTechnical ContactRole = "TECHNICAL"

	RequiredSigners     = 1
	DefaultDormancyDays = 90
	MinDormancyDays     = 30
	MaxDormancyDays     = 365

	maxContacts = 10
)

type (
	CorporateStatus    string
	SuspensionCategory string
	AddressType        string
	ContactRole        string

	// Address dan data di bawahnya memakai tag json sebagai isi pengajuan dan digest-nya.
	Address struct {
		Type       AddressType `json:"type"`
		Street     string      `json:"street"`
		City       string      `json:"city"`
		Province   string      `json:"province"`
		PostalCode string      `json:"postal_code"`
		Country    string      `json:"country"`
	}

	Contact struct {
		Role  ContactRole `json:"role"`
		Name  string      `json:"name"`
		Email string      `json:"email"`
		Phone string      `json:"phone"`
	}

	Profile struct {
		LegalName          string    `json:"legal_name"`
		TaxID              string    `json:"tax_id"`
		RegistrationNumber string    `json:"registration_number"`
		CIFNumber          string    `json:"cif_number"`
		Addresses          []Address `json:"addresses"`
		Contacts           []Contact `json:"contacts"`
	}

	Policy struct {
		MFARequired     bool `json:"mfa_required"`
		RequiredSigners int  `json:"required_signers"`
		DormancyDays    int  `json:"dormancy_days"`
	}

	Corporate struct {
		ID                 string
		CompanyCode        string
		Profile            Profile
		Policy             Policy
		Status             CorporateStatus
		SuspensionCategory SuspensionCategory // hanya saat SUSPENDED
		StatusChangedAt    time.Time
		Version            int64
		CreatedByRequest   string
		CreatedAt          time.Time
		UpdatedAt          time.Time
	}
)

func DefaultPolicy() Policy {
	return Policy{MFARequired: true, RequiredSigners: RequiredSigners, DormancyDays: DefaultDormancyDays}
}

// newCorporate hanya dipanggil dari persetujuan registrasi: korporasi langsung ACTIVE.
func newCorporate(requestID string, data CorporateData, policy Policy, now time.Time) (corporate Corporate, err error) {
	id, err := newID()
	if err != nil {
		return
	}
	now = timestamp(now)
	corporate = Corporate{
		ID:               id,
		CompanyCode:      data.CompanyCode,
		Profile:          data.clone(),
		Policy:           policy,
		Status:           CorporateActive,
		StatusChangedAt:  now,
		Version:          1,
		CreatedByRequest: requestID,
		CreatedAt:        now,
		UpdatedAt:        now,
	}
	return
}

func (c *Corporate) EnsureOpen() error {
	if c.Status != CorporateActive && c.Status != CorporateSuspended {
		return ErrCorporateStatus
	}
	return nil
}

func (c *Corporate) UpdateProfile(profile Profile, now time.Time) error {
	err := c.EnsureOpen()
	if err != nil {
		return err
	}
	profile, err = profile.normalized()
	if err != nil {
		return err
	}
	if profile.equal(c.Profile.canonical()) {
		return ErrNoChanges
	}
	c.Profile = profile
	c.touch(now)
	return nil
}

func (c *Corporate) ChangePolicy(policy Policy, now time.Time) error {
	err := c.EnsureOpen()
	if err != nil {
		return err
	}
	err = policy.validate()
	if err != nil {
		return err
	}
	if policy == c.Policy {
		return ErrNoChanges
	}
	c.Policy = policy
	c.touch(now)
	return nil
}

func (c *Corporate) Suspend(category SuspensionCategory, now time.Time) error {
	if c.Status != CorporateActive {
		return ErrCorporateStatus
	}
	if !category.valid() {
		return invalidField("reason_category", "oneof")
	}
	c.changeStatus(CorporateSuspended, category, now)
	return nil
}

func (c *Corporate) Reactivate(now time.Time) error {
	if c.Status != CorporateSuspended {
		return ErrCorporateStatus
	}
	c.changeStatus(CorporateActive, "", now)
	return nil
}

// Close bersifat final. Onboarding yang belum selesai dibatalkan oleh penerapan pengajuan.
func (c *Corporate) Close(now time.Time) error {
	err := c.EnsureOpen()
	if err != nil {
		return err
	}
	c.changeStatus(CorporateClosed, "", now)
	return nil
}

func (c *Corporate) changeStatus(status CorporateStatus, category SuspensionCategory, now time.Time) {
	c.Status, c.SuspensionCategory = status, category
	c.touch(now)
	c.StatusChangedAt = c.UpdatedAt
}

// touch menaikkan versi yang menjadi source_version di konsumen.
func (c *Corporate) touch(now time.Time) {
	c.Version++
	c.UpdatedAt = timestamp(now)
}

func (s SuspensionCategory) valid() bool {
	return s == SuspensionCompliance || s == SuspensionCorporateRequest || s == SuspensionBankDecision
}

func (p Policy) validate() error {
	if p.RequiredSigners != RequiredSigners {
		return invalidField("policy.required_signers", "eq")
	}
	if p.DormancyDays < MinDormancyDays || p.DormancyDays > MaxDormancyDays {
		return invalidField("policy.dormancy_days", "range")
	}
	return nil
}

func (p Profile) normalized() (Profile, error) {
	p = p.clone()
	var n normalizer
	n.text("corporate.legal_name", &p.LegalName, 200)
	n.code("corporate.tax_id", &p.TaxID, taxIDPattern, "tax_id")
	n.text("corporate.registration_number", &p.RegistrationNumber, 64)
	n.text("corporate.cif_number", &p.CIFNumber, 32)

	seen := map[AddressType]bool{}
	for i := range p.Addresses {
		address := &p.Addresses[i]
		path := "corporate.addresses." + string(address.Type)
		if address.Type != AddressRegistered && address.Type != AddressCorrespondence {
			n.fail("corporate.addresses.type", "oneof")
		}
		if seen[address.Type] {
			n.fail("corporate.addresses.type", "unique")
		}
		seen[address.Type] = true
		n.text(path+".street", &address.Street, 255)
		n.text(path+".city", &address.City, 100)
		n.text(path+".province", &address.Province, 100)
		n.text(path+".postal_code", &address.PostalCode, 16)
		n.code(path+".country", &address.Country, countryPattern, "iso3166_1_alpha2")
	}
	if !seen[AddressRegistered] {
		n.fail("corporate.addresses", "registered_required")
	}

	primary := false
	for i := range p.Contacts {
		contact := &p.Contacts[i]
		path := fmt.Sprintf("corporate.contacts.%d", i)
		switch contact.Role {
		case ContactPrimary:
			primary = true
		case ContactFinance, ContactTechnical:
		default:
			n.fail(path+".role", "oneof")
		}
		n.text(path+".name", &contact.Name, 200)
		n.email(path+".email", &contact.Email)
		n.phone(path+".phone", &contact.Phone)
	}
	if !primary {
		n.fail("corporate.contacts", "primary_required")
	}
	if len(p.Contacts) > maxContacts {
		n.fail("corporate.contacts", "max")
	}
	if n.err != nil {
		return Profile{}, n.err
	}
	// Diurutkan terakhir agar indeks pada galat sesuai urutan masukan.
	return p.canonical(), nil
}

// canonical mengurutkan alamat dan kontak agar beda urutan tidak dianggap perubahan.
func (p Profile) canonical() Profile {
	p = p.clone()
	slices.SortFunc(p.Addresses, func(a, b Address) int { return cmp.Compare(a.Type, b.Type) })
	slices.SortFunc(p.Contacts, func(a, b Contact) int {
		return cmp.Or(
			cmp.Compare(a.Role, b.Role), strings.Compare(a.Email, b.Email),
			strings.Compare(a.Name, b.Name), strings.Compare(a.Phone, b.Phone),
		)
	})
	return p
}

func (p Profile) clone() Profile {
	p.Addresses = slices.Clone(p.Addresses)
	p.Contacts = slices.Clone(p.Contacts)
	return p
}

func (p Profile) equal(other Profile) bool {
	return p.LegalName == other.LegalName && p.TaxID == other.TaxID &&
		p.RegistrationNumber == other.RegistrationNumber && p.CIFNumber == other.CIFNumber &&
		slices.Equal(p.Addresses, other.Addresses) && slices.Equal(p.Contacts, other.Contacts)
}
