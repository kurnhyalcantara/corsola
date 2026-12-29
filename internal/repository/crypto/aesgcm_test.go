package crypto

import (
	"bytes"
	"errors"
	"slices"
	"strings"
	"testing"
)

var (
	key1 = bytes.Repeat([]byte{1}, KeySize)
	key2 = bytes.Repeat([]byte{2}, KeySize)
)

func newCipher(t *testing.T, active string, keys map[string][]byte) *AESGCM {
	t.Helper()
	c, err := NewAESGCM(active, keys)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func encrypt(t *testing.T, c *AESGCM, plaintext, associatedData string) []byte {
	t.Helper()
	ciphertext, err := c.Encrypt(t.Context(), []byte(plaintext), []byte(associatedData))
	if err != nil {
		t.Fatal(err)
	}
	return ciphertext
}

func TestRoundTrip(t *testing.T) {
	c := newCipher(t, "k1", map[string][]byte{"k1": key1})
	first, second := encrypt(t, c, "budi@acme.example", "row-1"), encrypt(t, c, "budi@acme.example", "row-1")
	if bytes.Contains(first, []byte("budi")) {
		t.Error("ciphertext contains the plaintext")
	}
	if bytes.Equal(first, second) {
		t.Error("equal plaintexts must not give equal ciphertexts")
	}
	got, err := c.Decrypt(t.Context(), first, []byte("row-1"))
	if err != nil || string(got) != "budi@acme.example" {
		t.Errorf("got %q, %v", got, err)
	}
}

func TestRotationKeepsOldDataReadable(t *testing.T) {
	old := encrypt(t, newCipher(t, "k1", map[string][]byte{"k1": key1}), "isi", "row")
	rotated := newCipher(t, "k2", map[string][]byte{"k1": key1, "k2": key2})
	got, err := rotated.Decrypt(t.Context(), old, []byte("row"))
	if err != nil || string(got) != "isi" {
		t.Errorf("got %q, %v", got, err)
	}
	_, err = newCipher(t, "k1", map[string][]byte{"k1": key1}).Decrypt(t.Context(), encrypt(t, rotated, "isi", "row"), []byte("row"))
	if !errors.Is(err, ErrDecrypt) {
		t.Errorf("err = %v, want new data to need the new key", err)
	}
}

func TestDecryptRejects(t *testing.T) {
	c := newCipher(t, "k1", map[string][]byte{"k1": key1, "k2": key1})
	valid := encrypt(t, c, "isi", "row-1")
	_, err := c.Decrypt(t.Context(), valid, []byte("row-2"))
	if !errors.Is(err, ErrDecrypt) {
		t.Errorf("other row: err = %v", err)
	}
	for i := range valid {
		_, err = c.Decrypt(t.Context(), valid[:i], []byte("row-1"))
		if !errors.Is(err, ErrDecrypt) {
			t.Errorf("truncated to %d: err = %v", i, err)
		}
		changed := slices.Clone(valid)
		changed[i] ^= 3 // pada ID kunci, k1 menjadi k2
		_, err = c.Decrypt(t.Context(), changed, []byte("row-1"))
		if !errors.Is(err, ErrDecrypt) {
			t.Errorf("byte %d changed: err = %v", i, err)
		}
	}
}

func TestNewAESGCMRejects(t *testing.T) {
	for name, tt := range map[string]struct {
		active string
		keys   map[string][]byte
	}{
		"no keys":            {"k1", nil},
		"unknown active key": {"k2", map[string][]byte{"k1": key1}},
		"short key":          {"k1", map[string][]byte{"k1": key1[:16]}},
		"empty id":           {"", map[string][]byte{"": key1}},
		"long id":            {strings.Repeat("k", 33), map[string][]byte{strings.Repeat("k", 33): key1}},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := NewAESGCM(tt.active, tt.keys)
			if err == nil {
				t.Fatal("expected an error")
			}
		})
	}
}
