package grpcclient

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"testing"
	"time"

	"github.com/kurnhyalcantara/kingler/pkg/apperror"
	"github.com/kurnhyalcantara/kingler/pkg/authuser"
	"github.com/kurnhyalcantara/kingler/pkg/platform/grpcclient"
	"github.com/kurnhyalcantara/kingler/pkg/platform/grpcserver"
	authorityv1 "github.com/kurnhyalcantara/probopass/gen/go/probopass/authority/v1"

	"github.com/kurnhyalcantara/corsola/internal/domain"
	"github.com/kurnhyalcantara/corsola/internal/repository"
)

type fakeAuthority struct {
	authorityv1.UnimplementedInternalAuthorityServiceServer
	check func(ctx context.Context, req *authorityv1.CheckPermissionRequest) (*authorityv1.CheckPermissionResponse, error)
}

func (f *fakeAuthority) CheckPermission(ctx context.Context, req *authorityv1.CheckPermissionRequest) (*authorityv1.CheckPermissionResponse, error) {
	if f.check == nil {
		return f.UnimplementedInternalAuthorityServiceServer.CheckPermission(ctx, req)
	}
	return f.check(ctx, req)
}

// dial memakai server dan client kingler yang sama dengan produksi.
func dial(t *testing.T, service *fakeAuthority, timeout time.Duration) *Authority {
	t.Helper()
	server, err := grpcserver.New(grpcserver.Config{}, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	authorityv1.RegisterInternalAuthorityServiceServer(server, service)
	var lc net.ListenConfig
	ln, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = server.Serve(ln) }()
	t.Cleanup(server.Stop)
	return connect(t, ln.Addr().String(), timeout)
}

func connect(t *testing.T, addr string, timeout time.Duration) *Authority {
	t.Helper()
	conn, err := grpcclient.New(addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return NewAuthority(conn, timeout)
}

func TestCheckPermission(t *testing.T) {
	user, err := authuser.Parse([]string{`{"identity_id":"maker"}`})
	if err != nil {
		t.Fatal(err)
	}
	ctx := authuser.NewContext(t.Context(), user)
	for name, tt := range map[string]struct {
		resp *authorityv1.CheckPermissionResponse
		want repository.PermissionDecision
	}{
		"allowed": {&authorityv1.CheckPermissionResponse{Allowed: true}, repository.PermissionDecision{Allowed: true}},
		"denied": {
			&authorityv1.CheckPermissionResponse{Reason: authorityv1.DenialReason_DENIAL_REASON_NO_PERMISSION},
			repository.PermissionDecision{Reason: "NO_PERMISSION"},
		},
		"empty answer is a denial": {&authorityv1.CheckPermissionResponse{}, repository.PermissionDecision{Reason: "UNSPECIFIED"}},
	} {
		t.Run(name, func(t *testing.T) {
			authority := dial(t, &fakeAuthority{check: func(ctx context.Context, req *authorityv1.CheckPermissionRequest) (*authorityv1.CheckPermissionResponse, error) {
				caller, _ := authuser.FromContext(ctx)
				if caller.IdentityID != "maker" || req.GetIdentityId() != "maker" || req.GetAction() != "corporate.change.submit" || req.GetCorporateId() != "" {
					t.Errorf("caller = %+v, request = %v", caller, req)
				}
				return tt.resp, nil
			}}, 5*time.Second)
			got, err := authority.CheckPermission(ctx, repository.PermissionCheck{IdentityID: "maker", Action: "corporate.change.submit"})
			if err != nil || got != tt.want {
				t.Errorf("got %+v, %v; want %+v", got, err, tt.want)
			}
		})
	}
}

func TestCheckPermissionFailsClosed(t *testing.T) {
	for name, authority := range map[string]*Authority{
		"unreachable":   connect(t, "127.0.0.1:1", 5*time.Second),
		"not built yet": dial(t, &fakeAuthority{}, 5*time.Second),
		"business error": dial(t, &fakeAuthority{check: func(context.Context, *authorityv1.CheckPermissionRequest) (*authorityv1.CheckPermissionResponse, error) {
			return nil, apperror.New(apperror.KindInvalid, "ERR-AZ-001", "02")
		}}, 5*time.Second),
		"too slow": dial(t, &fakeAuthority{check: func(ctx context.Context, _ *authorityv1.CheckPermissionRequest) (*authorityv1.CheckPermissionResponse, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		}}, 50*time.Millisecond),
	} {
		t.Run(name, func(t *testing.T) {
			got, err := authority.CheckPermission(t.Context(), repository.PermissionCheck{IdentityID: "maker", Action: "x"})
			if got.Allowed || !errors.Is(err, domain.ErrPermissionUnavailable) {
				t.Errorf("got %+v, %v; want ErrPermissionUnavailable", got, err)
			}
		})
	}
}
