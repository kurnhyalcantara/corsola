package domain

import (
	"slices"
	"testing"
)

func TestCorporateLifecycle(t *testing.T) {
	_, s := registered(t)
	c := s.Corporate
	wantErr(t, c.Reactivate(t0), ErrCorporateStatus)
	wantErr(t, c.Suspend("", t0), errField)
	noErr(t, c.Suspend(SuspensionCompliance, t0))
	wantErr(t, c.Suspend(SuspensionCompliance, t0), ErrCorporateStatus)
	noErr(t, c.Reactivate(t0))
	if c.SuspensionCategory != "" || c.Version != 3 {
		t.Errorf("corporate = %+v", c)
	}
	noErr(t, c.Suspend(SuspensionBankDecision, t0))
	noErr(t, c.Close(t0))
	if c.Status != CorporateClosed || c.SuspensionCategory != "" {
		t.Errorf("corporate = %+v", c)
	}
	for _, err := range []error{
		c.Close(t0), c.Reactivate(t0), c.Suspend(SuspensionCompliance, t0),
		c.UpdateProfile(validProfile(), t0), c.ChangePolicy(DefaultPolicy(), t0),
	} {
		wantErr(t, err, ErrCorporateStatus)
	}
	if c.Version != 5 {
		t.Errorf("version = %d, want failed changes to keep it at 5", c.Version)
	}
}

func TestPolicy(t *testing.T) {
	for _, p := range []Policy{
		{true, 2, 90}, {true, 0, 90}, {true, 1, 10}, {true, 1, 366},
	} {
		wantErr(t, p.validate(), errField)
	}
	for _, days := range []int{30, 365} {
		noErr(t, Policy{true, 1, days}.validate())
	}
}

func TestProfileValidation(t *testing.T) {
	tests := map[string]func(p *Profile){
		"tax id":             func(p *Profile) { p.TaxID = "123" },
		"legal name":         func(p *Profile) { p.LegalName = "  " },
		"line separator":     func(p *Profile) { p.LegalName = "PT\u2028A" },
		"no registered":      func(p *Profile) { p.Addresses[0].Type = AddressCorrespondence },
		"registered twice":   func(p *Profile) { p.Addresses = append(p.Addresses, p.Addresses[0]) },
		"country":            func(p *Profile) { p.Addresses[0].Country = "IDN" },
		"no primary contact": func(p *Profile) { p.Contacts[0].Role = ContactFinance },
		"contact role":       func(p *Profile) { p.Contacts = append(p.Contacts, Contact{Role: "CEO"}) },
		"contact email":      func(p *Profile) { p.Contacts[0].Email = "Dewi <dewi@acme.example>" },
		"contact phone":      func(p *Profile) { p.Contacts[0].Phone = "0812" },
		"too many contacts":  func(p *Profile) { p.Contacts = slices.Repeat(p.Contacts, 11) },
	}
	for name, change := range tests {
		t.Run(name, func(t *testing.T) {
			p := validProfile()
			change(&p)
			_, err := p.normalized()
			wantErr(t, err, errField)
		})
	}
}

func TestReorderedContactsAreNotAChange(t *testing.T) {
	_, s := registered(t)
	p := validProfile()
	p.Contacts = append(p.Contacts, Contact{Role: ContactFinance, Name: "Ani", Email: "ani@acme.example", Phone: "+6281200000009"})
	noErr(t, s.Corporate.UpdateProfile(p, t0))
	slices.Reverse(p.Contacts)
	wantErr(t, s.Corporate.UpdateProfile(p, t0), ErrNoChanges)
}

func TestLimits(t *testing.T) {
	for name, limits := range map[string][]Limit{
		"above daily": {transferLimit("6", "5")},
		"zero":        {transferLimit("0", "5")},
		"negative":    {transferLimit("-1", "5")},
		"no daily":    {transferLimit("1", "")},
		"repeated":    {transferLimit("1", "5"), transferLimit("2", "5")},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := normalizeLimits(limits)
			wantErr(t, err, ErrLimitInvalid)
		})
	}
	_, err := normalizeLimits([]Limit{{TransactionType: "X", Currency: "RP", PerTransaction: "1", Daily: "1"}})
	wantErr(t, err, errField)

	_, s := registered(t)
	got, err := s.Limits.LimitFor("DOMESTIC_TRANSFER", "IDR")
	if err != nil || got.PerTransaction != "1000000000.00" {
		t.Errorf("limit = %+v, %v", got, err)
	}
	_, err = s.Limits.LimitFor("DOMESTIC_TRANSFER", "USD")
	wantErr(t, err, ErrLimitNotSet)
}
