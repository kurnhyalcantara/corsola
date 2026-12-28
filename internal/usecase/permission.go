// Package usecase memuat use case yang dipakai seluruh adapter inbound.
package usecase

import (
	"context"
	"log/slog"

	"github.com/kurnhyalcantara/corsola/internal/domain"
	"github.com/kurnhyalcantara/corsola/internal/repository"
)

const permissionChangeSubmit = "corporate.change.submit"

// authorizeBank memeriksa izin administrator bank, sehingga corporate_id selalu kosong.
func authorizeBank(ctx context.Context, authority repository.AuthorityPort, log *slog.Logger, identityID, action string) error {
	decision, err := authority.CheckPermission(ctx, repository.PermissionCheck{
		IdentityID: identityID, Action: action, CorporateID: "",
	})
	if err != nil {
		return err
	}
	if !decision.Allowed {
		log.WarnContext(ctx, "permission denied", "identity_id", identityID, "action", action, "reason", decision.Reason)
		return domain.ErrForbidden
	}
	return nil
}
