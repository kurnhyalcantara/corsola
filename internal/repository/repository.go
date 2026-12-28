// Package repository memuat port outbound; adapter-nya ada di subpackage.
package repository

import (
	"context"

	"github.com/kurnhyalcantara/corsola/internal/domain"
)

type (
	DraftRepository interface {
		Create(ctx context.Context, draft domain.Draft) error
		Get(ctx context.Context, id, makerID string) (draft domain.Draft, err error)
		List(ctx context.Context, makerID string, limit, offset int) (drafts []domain.Draft, total int, err error)
		Update(ctx context.Context, draft domain.Draft) error
		Delete(ctx context.Context, id, makerID string) error
	}

	CryptoPort interface {
		Encrypt(ctx context.Context, plaintext, associatedData []byte) (ciphertext []byte, err error)
		Decrypt(ctx context.Context, ciphertext, associatedData []byte) (plaintext []byte, err error)
	}
)
