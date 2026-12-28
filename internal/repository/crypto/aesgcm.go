// Package crypto memuat adapter enkripsi data pribadi.
package crypto

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"fmt"
	"slices"
)

const (
	// KeySize adalah panjang kunci AES-256.
	KeySize = 32

	formatV1       = 1
	maxKeyIDLength = 32
)

var ErrDecrypt = errors.New("crypto: ciphertext cannot be decrypted")

type AESGCM struct {
	active string
	aeads  map[string]cipher.AEAD
}

func NewAESGCM(active string, keys map[string][]byte) (*AESGCM, error) {
	aeads := make(map[string]cipher.AEAD, len(keys))
	for id, key := range keys {
		if id == "" || len(id) > maxKeyIDLength {
			return nil, fmt.Errorf("crypto: key id must be 1 to %d bytes, got %q", maxKeyIDLength, id)
		}
		if len(key) != KeySize {
			return nil, fmt.Errorf("crypto: key %q must be %d bytes, got %d", id, KeySize, len(key))
		}
		block, err := aes.NewCipher(key)
		if err != nil {
			return nil, fmt.Errorf("crypto: key %q: %w", id, err)
		}
		aeads[id], err = cipher.NewGCM(block)
		if err != nil {
			return nil, fmt.Errorf("crypto: key %q: %w", id, err)
		}
	}
	if aeads[active] == nil {
		return nil, fmt.Errorf("crypto: active key %q is not in the key list", active)
	}
	return &AESGCM{active: active, aeads: aeads}, nil
}

func (c *AESGCM) Encrypt(_ context.Context, plaintext, associatedData []byte) (ciphertext []byte, err error) {
	aead := c.aeads[c.active]
	header := append([]byte{formatV1, byte(len(c.active))}, c.active...) //nolint:gosec // panjangnya dibatasi NewAESGCM
	nonce := make([]byte, aead.NonceSize())
	_, err = rand.Read(nonce)
	if err != nil {
		err = fmt.Errorf("crypto: generate nonce: %w", err)
		return
	}
	ciphertext = aead.Seal(slices.Concat(header, nonce), nonce, plaintext, slices.Concat(header, associatedData))
	return
}

func (c *AESGCM) Decrypt(_ context.Context, ciphertext, associatedData []byte) (plaintext []byte, err error) {
	if len(ciphertext) < 2 || ciphertext[0] != formatV1 {
		err = fmt.Errorf("%w: unknown format", ErrDecrypt)
		return
	}
	headerLength := 2 + int(ciphertext[1])
	if len(ciphertext) < headerLength {
		err = fmt.Errorf("%w: truncated", ErrDecrypt)
		return
	}
	header, rest := ciphertext[:headerLength], ciphertext[headerLength:]
	aead, ok := c.aeads[string(header[2:])]
	if !ok {
		err = fmt.Errorf("%w: unknown key %q", ErrDecrypt, header[2:])
		return
	}
	if len(rest) < aead.NonceSize() {
		err = fmt.Errorf("%w: truncated", ErrDecrypt)
		return
	}
	plaintext, err = aead.Open(nil, rest[:aead.NonceSize()], rest[aead.NonceSize():], slices.Concat(header, associatedData))
	if err != nil {
		err = fmt.Errorf("%w: %w", ErrDecrypt, err)
	}
	return
}
