package domain

import (
	"errors"
	"testing"
	"time"

	"github.com/kurnhyalcantara/kingler/pkg/apperror"
)

var (
	t0       = time.Date(2026, 12, 26, 3, 0, 0, 0, time.UTC)
	signer   = Signer{IdentityID: "signer", AAL: "AAL2"}
	errField = apperror.New(apperror.KindInvalid, apperror.CodeRequestField, "")
)

func wantErr(t *testing.T, err, want error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Fatalf("err = %v, want %v", err, want)
	}
}

func noErr(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func validProfile() Profile {
	return Profile{
		LegalName: "PT Acme Nusantara", TaxID: "0012345678901000", RegistrationNumber: "9120001234567", CIFNumber: "1000234567",
		Addresses: []Address{{Type: AddressRegistered, Street: "Jl. Sudirman 1", City: "Jakarta", Province: "DKI Jakarta", PostalCode: "12190", Country: "ID"}},
		Contacts:  []Contact{{Role: ContactPrimary, Name: "Dewi Lestari", Email: "dewi@acme.example", Phone: "+6281200000001"}},
	}
}

func validAdmins() []InitialAdminData {
	return []InitialAdminData{
		{Ref: "A1", Username: "budi.santoso", FullName: "Budi Santoso", Position: "Finance Manager", Email: "budi@acme.example", Phone: "+6281200000002", Role: RoleCorporateAdmin},
		{Ref: "A2", Username: "sari.wijaya", FullName: "Sari Wijaya", Position: "Finance Director", Email: "sari@acme.example", Phone: "+6281200000003", Role: RoleCorporateSysAdmin},
	}
}

func transferLimit(perTransaction, daily Money) Limit {
	return Limit{TransactionType: "DOMESTIC_TRANSFER", Currency: "IDR", PerTransaction: perTransaction, Daily: daily}
}

func registration() SubmitChange {
	return SubmitChange{
		Type: RequestRegisterCorporate, MakerID: "maker", Reason: "Nasabah baru", ReferenceDocument: "ONB/1",
		Payload: ChangePayload{
			Corporate:     &CorporateData{CompanyCode: " acme01 ", Profile: validProfile()},
			Limits:        []Limit{transferLimit("1000000000", "5000000000.00")},
			InitialAdmins: validAdmins(),
		},
	}
}

func submit(t *testing.T, in SubmitChange) ChangeRequest {
	t.Helper()
	if in.MakerID == "" {
		in.MakerID, in.Reason, in.ReferenceDocument = "maker", "alasan", "SRT/1"
	}
	r, err := NewChangeRequest(in, t0)
	noErr(t, err)
	return r
}

func registered(t *testing.T) (ChangeRequest, ChangeSubject) {
	t.Helper()
	r := submit(t, registration())
	s, err := r.Approve(signer, r.ContentDigest, ChangeSubject{}, t0)
	noErr(t, err)
	return r, s
}
