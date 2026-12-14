package main

import (
	"context"
	"net"

	"github.com/redis/go-redis/v9"
	"teamie/contracts/gen/im/kitex_gen/im/identityservice"
	"teamie/pkg/httpx"
	"teamie/pkg/observability"
	"teamie/pkg/postgres"
	"teamie/pkg/rpcx"
	httpadapter "teamie/services/identity/internal/adapter/http"
	rpcadapter "teamie/services/identity/internal/adapter/rpc"
	"teamie/services/identity/internal/app"
	"teamie/services/identity/internal/domain"
	"teamie/services/identity/internal/infra/crypto"
	"teamie/services/identity/internal/infra/flags"
	"teamie/services/identity/internal/infra/media"
	"teamie/services/identity/internal/infra/pg"
	redisinfra "teamie/services/identity/internal/infra/redis"
)

func main() {
	stopLogging := observability.Configure("teamie.identity", httpx.BuildVersion, httpx.BuildSHA)
	defer stopLogging()

	cfgFlags := httpx.Flags{Path: httpx.Env("FEATURE_FLAGS_FILE", "")}
	if err := cfgFlags.Validate(); err != nil {
		observability.Fatal("Service initialization failed", err)
	}
	dbURL := httpx.Env("DATABASE_URL", "")
	if dbURL == "" {
		observability.Fatal("DATABASE_URL is required", nil)
	}
	origin := httpx.Env("APP_ORIGIN", "")
	if origin == "" {
		observability.Fatal("APP_ORIGIN is required", nil)
	}

	ctx := context.Background()
	pool, err := postgres.Open(ctx, dbURL)
	if err != nil {
		observability.Fatal("Service initialization failed", err)
	}
	defer pool.Close()

	if err = pg.Migrate(ctx, pool); err != nil {
		observability.Fatal("Service initialization failed", err)
	}

	var rdb *redis.Client
	if redisAddr := httpx.Env("REDIS_ADDR", ""); redisAddr != "" {
		rdb = redis.NewClient(&redis.Options{Addr: redisAddr})
		defer rdb.Close()
	}

	repo := pg.New(postgres.New(pool))
	appSvc := &app.Service{
		Tx:                  repo,
		Users:               repo,
		Sessions:            repo,
		Invites:             repo,
		PasswordResets:      repo,
		Principals:          repo,
		Passwords:           crypto.BcryptHasher{},
		Tokens:              crypto.TokenGen{},
		Flags:               flags.New(cfgFlags),
		Avatars:             media.AvatarProcessor{},
		Hints:               redisinfra.Publisher{Client: rdb},
		BootstrapInviteCode: httpx.Env("BOOTSTRAP_INVITE_CODE", domain.DefaultBootstrapInviteCode),
		ControlToken:        httpx.Env("IM_PRINCIPAL_CONTROL_TOKEN", ""),
		RuntimeToken:        httpx.Env("IM_PRINCIPAL_RUNTIME_TOKEN", ""),
	}

	addr, err := net.ResolveTCPAddr("tcp", httpx.Env("RPC_ADDR", ":8881"))
	if err != nil {
		observability.Fatal("Service initialization failed", err)
	}
	rpcDrain := rpcx.NewDrainState()
	rpcSrv := identityservice.NewServer(&rpcadapter.Server{App: appSvc}, rpcx.ServerOptions(addr, 0, rpcDrain.ServerOption())...)
	defer rpcSrv.Stop()
	go func() {
		if err := rpcSrv.Run(); err != nil && !rpcDrain.Draining() {
			observability.Fatal("Service initialization failed", err)
		}
	}()

	httpHandler := (&httpadapter.Adapter{
		App:    appSvc,
		Origin: origin,
		Secure: httpx.Env("COOKIE_SECURE", "true") == "true",
	}).Routes()
	httpx.ServeLifecycle(
		httpx.Env("HTTP_ADDR", ":8081"),
		httpHandler,
		httpx.OnDrainStart(rpcDrain.MarkDraining),
		httpx.OnShutdown(func(context.Context) { _ = rpcSrv.Stop() }),
	)
}
