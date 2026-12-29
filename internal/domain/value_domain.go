package domain

import (
	"cmp"
	"fmt"
	"net/mail"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
)

var (
	companyCodePattern     = regexp.MustCompile(`^[A-Z0-9]{4,16}$`)
	taxIDPattern           = regexp.MustCompile(`^[0-9]{16}$`)
	countryPattern         = regexp.MustCompile(`^[A-Z]{2}$`)
	currencyPattern        = regexp.MustCompile(`^[A-Z]{3}$`)
	transactionTypePattern = regexp.MustCompile(`^[A-Z][A-Z0-9_]{0,63}$`)
	phonePattern           = regexp.MustCompile(`^\+[1-9][0-9]{7,14}$`)
	moneyPattern           = regexp.MustCompile(`^[0-9]+(\.[0-9]{1,2})?$`)
)

// moneyIntegerDigits mengikuti NUMERIC(20,2).
const moneyIntegerDigits = 18

type (
	// Money adalah desimal kanonik dua angka di belakang koma, misalnya "1000000.00".
	// Disimpan sebagai teks karena NUMERIC(20,2) melebihi int64 dan float64.
	Money string

	// normalizer merapikan field satu per satu dan menyimpan galat pertama.
	normalizer struct{ err error }
)

func NormalizeCompanyCode(raw string) string { return strings.ToUpper(strings.TrimSpace(raw)) }

func ParseCompanyCode(raw string) (code string, err error) {
	code = NormalizeCompanyCode(raw)
	if !companyCodePattern.MatchString(code) {
		return "", invalidField("corporate.company_code", "company_code")
	}
	return
}

// ParseMoney menerima desimal tanpa tanda, paling banyak dua angka di belakang koma.
func ParseMoney(raw string) (money Money, ok bool) {
	raw = strings.TrimSpace(raw)
	if !moneyPattern.MatchString(raw) {
		return
	}
	integer, fraction, _ := strings.Cut(raw, ".")
	integer = cmp.Or(strings.TrimLeft(integer, "0"), "0")
	if len(integer) > moneyIntegerDigits {
		return
	}
	return Money(integer + "." + (fraction + "00")[:2]), true
}

func (m Money) IsZero() bool { return m == "" || m == "0.00" }

// Compare hanya berlaku untuk nilai kanonik dari ParseMoney atau basis data.
func (m Money) Compare(other Money) int {
	return cmp.Or(cmp.Compare(len(m), len(other)), strings.Compare(string(m), string(other)))
}

func (n *normalizer) fail(field, rule string) {
	if n.err == nil {
		n.err = invalidField(field, rule)
	}
}

func (n *normalizer) text(field string, value *string, limit int) {
	n.optional(field, value, limit)
	if *value == "" {
		n.fail(field, "required")
	}
}

func (n *normalizer) optional(field string, value *string, limit int) {
	*value = strings.TrimSpace(*value)
	switch {
	case utf8.RuneCountInString(*value) > limit:
		n.fail(field, "max")
	case !utf8.ValidString(*value) || strings.ContainsFunc(*value, unprintable):
		n.fail(field, "printable")
	}
}

func (n *normalizer) code(field string, value *string, pattern *regexp.Regexp, rule string) {
	*value = strings.ToUpper(strings.TrimSpace(*value))
	if !pattern.MatchString(*value) {
		n.fail(field, rule)
	}
}

func (n *normalizer) email(field string, value *string) {
	*value = strings.ToLower(strings.TrimSpace(*value))
	addr, err := mail.ParseAddress(*value)
	if err != nil || addr.Address != *value || len(*value) > 254 {
		n.fail(field, "email")
	}
}

func (n *normalizer) phone(field string, value *string) {
	*value = strings.TrimSpace(*value)
	if !phonePattern.MatchString(*value) {
		n.fail(field, "e164")
	}
}

// unprintable juga menolak U+2028 dan U+2029: encoding/json meng-escape keduanya,
// sedangkan serialisasi kanonis RFC 8785 tidak.
func unprintable(r rune) bool {
	return r == '\u2028' || r == '\u2029' || (unicode.IsControl(r) && !strings.ContainsRune("\n\r\t", r))
}

func newID() (string, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return "", fmt.Errorf("domain: generate id: %w", err)
	}
	return id.String(), nil
}

// timestamp memotong waktu ke mikrodetik, ketelitian yang disimpan PostgreSQL.
func timestamp(t time.Time) time.Time { return t.UTC().Truncate(time.Microsecond) }
