// Package grpcclient memuat adapter ke service lain lewat gRPC.
package grpcclient

import (
	"context"
	"strings"
	"time"

	"google.golang.org/grpc"

	authorityv1 "github.com/kurnhyalcantara/probopass/gen/go/probopass/authority/v1"

	"github.com/kurnhyalcantara/corsola/internal/domain"
	"github.com/kurnhyalcantara/corsola/internal/repository"
)

type Authority struct {
	client  authorityv1.InternalAuthorityServiceClient
	timeout time.Duration
}

var _ repository.AuthorityPort = (*Authority)(nil)

func NewAuthority(conn grpc.ClientConnInterface, timeout time.Duration) *Authority {
	return &Authority{client: authorityv1.NewInternalAuthorityServiceClient(conn), timeout: timeout}
}

func (a *Authority) CheckPermission(ctx context.Context, check repository.PermissionCheck) (decision repository.PermissionDecision, err error) {
	ctx, cancel := context.WithTimeout(ctx, a.timeout)
	defer cancel()
	resp, err := a.client.CheckPermission(ctx, &authorityv1.CheckPermissionRequest{
		IdentityId:  check.IdentityID,
		Action:      check.Action,
		CorporateId: check.CorporateID,
	})
	if err != nil {
		err = domain.ErrPermissionUnavailable.WithCause(err)
		return
	}
	decision.Allowed = resp.GetAllowed()
	if !decision.Allowed {
		decision.Reason = strings.TrimPrefix(resp.GetReason().String(), "DENIAL_REASON_")
	}
	return
}
