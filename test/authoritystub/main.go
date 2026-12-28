// Command authoritystub meniru CheckPermission milik Authority untuk uji E2E lokal.
// Semua izin diberikan kecuali untuk dua identity di bawah; jangan dipakai di luar uji.
package main

import (
	"context"
	"flag"
	"log/slog"
	"net"
	"os"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/kurnhyalcantara/kingler/pkg/platform/grpcserver"
	authorityv1 "github.com/kurnhyalcantara/probopass/gen/go/probopass/authority/v1"
)

// Kedua ID juga dipakai di test/postman.
const (
	deniedIdentity      = "01890000-0000-7000-8000-0000000000fd"
	unavailableIdentity = "01890000-0000-7000-8000-0000000000fe"
)

type stub struct {
	authorityv1.UnimplementedInternalAuthorityServiceServer
}

func (stub) CheckPermission(_ context.Context, req *authorityv1.CheckPermissionRequest) (*authorityv1.CheckPermissionResponse, error) {
	switch req.GetIdentityId() {
	case deniedIdentity:
		return &authorityv1.CheckPermissionResponse{Reason: authorityv1.DenialReason_DENIAL_REASON_NO_PERMISSION}, nil
	case unavailableIdentity:
		return nil, status.Error(codes.Unavailable, "simulated outage")
	}
	return &authorityv1.CheckPermissionResponse{Allowed: true}, nil
}

func main() {
	addr := flag.String("addr", "127.0.0.1:9091", "listen address")
	flag.Parse()

	err := serve(*addr)
	if err != nil {
		slog.Error("authority stub stopped", "error", err)
		os.Exit(1)
	}
}

func serve(addr string) error {
	server, err := grpcserver.New(grpcserver.Config{}, slog.Default())
	if err != nil {
		return err
	}
	authorityv1.RegisterInternalAuthorityServiceServer(server, stub{})
	listener, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", addr)
	if err != nil {
		return err
	}
	slog.Info("authority stub listening", "addr", addr)
	return server.Serve(listener)
}
