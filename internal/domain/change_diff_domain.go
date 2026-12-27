package domain

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

const (
	WarningMFAWeakened  Warning = "MFA_WEAKENED"
	WarningNoLimits     Warning = "NO_LIMITS"
	WarningLimitRemoved Warning = "LIMIT_REMOVED"
	WarningFinalAction  Warning = "FINAL_ACTION"
)

type (
	Warning string

	Change struct {
		Path   string `json:"path"`
		Before string `json:"before"`
		After  string `json:"after"`
	}
)

// Changes memuat data pribadi, jadi hanya untuk pemeriksaan pengajuan oleh bank.
// Untuk event, log, dan histori, pakai Summary atau ChangedFields.
func (r *ChangeRequest) Changes() []Change {
	before, after := r.Before.flatten(), r.After.flatten()
	var changes []Change
	for path, value := range after {
		if before[path] != value {
			changes = append(changes, Change{Path: path, Before: before[path], After: value})
		}
	}
	for path, value := range before {
		if _, ok := after[path]; !ok && value != "" {
			changes = append(changes, Change{Path: path, Before: value})
		}
	}
	slices.SortFunc(changes, func(a, b Change) int { return cmp.Compare(a.Path, b.Path) })
	return changes
}

// ChangedFields hanya memuat nama field.
func (r *ChangeRequest) ChangedFields() []string {
	fields := make([]string, 0, len(r.Summary))
	for _, change := range r.Summary {
		fields = append(fields, change.Path)
	}
	return fields
}

func (r *ChangeRequest) Warnings() []Warning {
	var warnings []Warning
	if r.After.Policy != nil && !r.After.Policy.MFARequired && (r.Before.Policy == nil || r.Before.Policy.MFARequired) {
		warnings = append(warnings, WarningMFAWeakened)
	}
	if r.After.Limits != nil && len(r.After.Limits) == 0 {
		warnings = append(warnings, WarningNoLimits)
	}
	if slices.ContainsFunc(r.Before.Limits, func(old Limit) bool {
		return !slices.ContainsFunc(r.After.Limits, func(l Limit) bool { return l.key() == old.key() })
	}) {
		warnings = append(warnings, WarningLimitRemoved)
	}
	if r.Type == RequestCloseCorporate {
		warnings = append(warnings, WarningFinalAction)
	}
	return warnings
}

// redactChanges mengosongkan nilai data pribadi; nama field dan peran tetap ada.
func redactChanges(changes []Change) []Change {
	redacted := slices.Clone(changes)
	for i := range redacted {
		path := redacted[i].Path
		personal := strings.HasPrefix(path, "corporate.contacts.") || strings.HasPrefix(path, "initial_admins.")
		if personal && !strings.HasSuffix(path, ".role") {
			redacted[i].Before, redacted[i].After = "", ""
		}
	}
	return redacted
}

func (p ChangePayload) flatten() map[string]string {
	fields := map[string]string{}
	add := func(prefix string, pairs ...string) {
		for i := 0; i < len(pairs); i += 2 {
			fields[prefix+pairs[i]] = pairs[i+1]
		}
	}

	if p.Corporate != nil {
		c := p.Corporate
		add("corporate.", "legal_name", c.LegalName, "tax_id", c.TaxID,
			"registration_number", c.RegistrationNumber, "cif_number", c.CIFNumber)
		if c.CompanyCode != "" {
			add("corporate.", "company_code", c.CompanyCode)
		}
		for _, a := range c.Addresses {
			add("corporate.addresses."+string(a.Type)+".", "street", a.Street, "city", a.City,
				"province", a.Province, "postal_code", a.PostalCode, "country", a.Country)
		}
		for i, contact := range c.Contacts {
			add(fmt.Sprintf("corporate.contacts.%d.", i), "role", string(contact.Role),
				"name", contact.Name, "email", contact.Email, "phone", contact.Phone)
		}
	}
	if p.Policy != nil {
		add("policy.", "mfa_required", strconv.FormatBool(p.Policy.MFARequired),
			"required_signers", strconv.Itoa(p.Policy.RequiredSigners),
			"dormancy_days", strconv.Itoa(p.Policy.DormancyDays))
	}
	for _, l := range p.Limits {
		add("limits."+l.key()+".", "per_transaction", string(l.PerTransaction), "daily", string(l.Daily))
	}
	for _, a := range p.InitialAdmins {
		add("initial_admins."+a.Ref+".", "username", a.Username, "full_name", a.FullName,
			"position", a.Position, "email", a.Email, "phone", a.Phone, "role", string(a.Role))
	}
	if p.Status != "" {
		add("", "status", string(p.Status), "reason_category", string(p.ReasonCategory))
	}
	return fields
}
