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

	// AuthorityPort tidak boleh memakai cache (BR-CORP-015). Error-nya selalu
	// domain.ErrPermissionUnavailable, dan pemanggil harus menolak aksinya.
	AuthorityPort interface {
		CheckPermission(ctx context.Context, check PermissionCheck) (decision PermissionDecision, err error)
	}

	PermissionCheck struct {
		IdentityID  string
		Action      string
		CorporateID string // kosong untuk realm bank
	}

	PermissionDecision struct {
		Allowed bool
		Reason  string // hanya untuk log
	}
)
