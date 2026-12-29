package domain

import (
	"cmp"
	"slices"
	"time"
)

type (
	Limit struct {
		TransactionType string `json:"transaction_type"`
		Currency        string `json:"currency"`
		PerTransaction  Money  `json:"per_transaction"`
		Daily           Money  `json:"daily"`
	}

	// LimitSet memuat seluruh limit satu korporasi dan selalu diganti utuh.
	// Versinya terpisah dari versi korporasi.
	LimitSet struct {
		CorporateID string
		Version     int64
		Limits      []Limit
		UpdatedAt   time.Time
	}
)

func newLimitSet(corporateID string, limits []Limit, now time.Time) LimitSet {
	return LimitSet{CorporateID: corporateID, Version: 1, Limits: slices.Clone(limits), UpdatedAt: timestamp(now)}
}

// Replace mencabut limit yang tidak ada di daftar baru.
func (s *LimitSet) Replace(limits []Limit, now time.Time) error {
	limits, err := normalizeLimits(limits)
	if err != nil {
		return err
	}
	if slices.Equal(limits, canonicalLimits(s.Limits)) {
		return ErrNoChanges
	}
	s.Limits = limits
	s.Version++
	s.UpdatedAt = timestamp(now)
	return nil
}

// LimitFor gagal bila limit belum ditetapkan: tidak ada limit bukan berarti tanpa batas.
func (s *LimitSet) LimitFor(transactionType, currency string) (Limit, error) {
	for _, limit := range s.Limits {
		if limit.TransactionType == transactionType && limit.Currency == currency {
			return limit, nil
		}
	}
	return Limit{}, ErrLimitNotSet
}

func (l Limit) key() string { return l.TransactionType + "." + l.Currency }

func normalizeLimits(raw []Limit) ([]Limit, error) {
	limits := make([]Limit, 0, len(raw))
	seen := map[string]bool{}
	for _, limit := range raw {
		var n normalizer
		n.code("limits.transaction_type", &limit.TransactionType, transactionTypePattern, "transaction_type")
		n.code("limits.currency", &limit.Currency, currencyPattern, "iso4217")
		if n.err != nil {
			return nil, n.err
		}

		path := "limits." + limit.key()
		if seen[limit.key()] {
			return nil, invalidLimit(path, "unique")
		}
		seen[limit.key()] = true

		var perTransactionOK, dailyOK bool
		limit.PerTransaction, perTransactionOK = ParseMoney(string(limit.PerTransaction))
		limit.Daily, dailyOK = ParseMoney(string(limit.Daily))
		switch {
		case !perTransactionOK || limit.PerTransaction.IsZero():
			return nil, invalidLimit(path+".per_transaction", "positive_decimal")
		case !dailyOK || limit.Daily.IsZero():
			return nil, invalidLimit(path+".daily", "positive_decimal")
		case limit.PerTransaction.Compare(limit.Daily) > 0:
			return nil, invalidLimit(path+".per_transaction", "lte_daily")
		}
		limits = append(limits, limit)
	}
	return canonicalLimits(limits), nil
}

// canonicalLimits tidak pernah nil, sehingga daftar kosong tetap tertulis di isi pengajuan.
func canonicalLimits(limits []Limit) []Limit {
	sorted := append([]Limit{}, limits...)
	slices.SortFunc(sorted, func(a, b Limit) int { return cmp.Compare(a.key(), b.key()) })
	return sorted
}
