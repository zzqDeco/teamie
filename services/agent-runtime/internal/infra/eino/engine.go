package eino

import (
	"context"
	"errors"
	"github.com/google/uuid"
	"sync"
	wire "teamie/contracts/gen/agent/kitex_gen/agent"
	"teamie/contracts/gen/agent/kitex_gen/agent/agentcontrolservice"
	"teamie/contracts/gen/agent/kitex_gen/agent/modelgatewayservice"
	"teamie/contracts/gen/agent/kitex_gen/agent/sandboxservice"
	"teamie/contracts/gen/im/kitex_gen/im/identityservice"
	"teamie/pkg/rpcx"
	"teamie/services/agent-runtime/internal/domain"
	"time"
)

type Config struct{ ControlAddr, GatewayAddr, SandboxAddr, IdentityAddr, IMURL, IMRealtimeURL, MarketplaceURL, ControlToken, GatewayToken, SandboxToken, IMToken, FlagsFile, GatewayStreamURL string }

type Engine struct {
	Store                    *Store
	Config                   Config
	Control                  agentcontrolservice.Client
	Gateway                  modelgatewayservice.Client
	Sandbox                  sandboxservice.Client
	Identity                 identityservice.Client
	UnreadDigestInterval     time.Duration
	AnnouncementPollInterval time.Duration
	slots                    chan struct{}
	owner                    string
}

func (e *Engine) unreadDigestInterval() time.Duration {
	if e != nil && e.UnreadDigestInterval > 0 {
		return e.UnreadDigestInterval
	}
	return defaultUnreadDigestInterval
}

func (e *Engine) announcementPollInterval() time.Duration {
	if e != nil && e.AnnouncementPollInterval > 0 {
		return e.AnnouncementPollInterval
	}
	return defaultAnnouncementPollInterval
}

func (e *Engine) presenceEnabled() bool {
	return e != nil && presenceFlagEnabled(e.Config.FlagsFile)
}

func (e *Engine) marketplaceEnabled() bool {
	return e != nil && e.Config.FlagsFile != "" && runtimeFlag(e.Config.FlagsFile, "im.marketplace.enabled")
}

func New(store *Store, c Config) (*Engine, error) {
	if c.GatewayStreamURL == "" {
		c.GatewayStreamURL = "http://llm-gateway:8086/internal/v1/chat/stream"
	}
	cp, e := agentcontrolservice.NewClient("teamie.agent-control", rpcx.ClientOptions(c.ControlAddr, 4*time.Second, time.Second)...)
	if e != nil {
		return nil, e
	}
	// RPC now carries only bounded Ping/Cancel operations. Native model
	// generation follows HTTP disconnect/cancellation without an RPC timer.
	gwRPC, e := modelgatewayservice.NewClient("teamie.model-gateway", rpcx.ClientOptions(c.GatewayAddr, 4*time.Second, time.Second)...)
	if e != nil {
		return nil, e
	}
	gw, e := newGatewayHTTPClient(gwRPC, c.GatewayStreamURL)
	if e != nil {
		return nil, e
	}
	sb, e := sandboxservice.NewClient("teamie.sandbox", rpcx.ClientOptions(c.SandboxAddr, 70*time.Second, time.Second)...)
	if e != nil {
		return nil, e
	}
	id, e := identityservice.NewClient("teamie.identity", rpcx.ClientOptions(c.IdentityAddr, 4*time.Second, time.Second)...)
	if e != nil {
		return nil, e
	}
	return &Engine{Store: store, Config: c, Control: cp, Gateway: gw, Sandbox: sb, Identity: id, owner: uuid.NewString()}, nil
}

func (e *Engine) Ready(ctx context.Context) error {
	if err := e.Store.DB.Ping(ctx); err != nil {
		return err
	}
	r, err := e.Control.Ping(ctx, &wire.PingRequest{})
	if err != nil {
		return err
	}
	if !r.Ready {
		return errors.New("control_unavailable")
	}
	return nil
}

func (e *Engine) report(ctx context.Context, id, state, code string, active bool) {
	code = publicErrorCodeOptional(code)
	_ = e.Store.DB.ReportAgentState(ctx, id, e.owner, state, code, active)
	r := &wire.RuntimeReport{ServiceToken: e.Config.ControlToken, AgentId: id, RuntimeState: state, SessionId: "agent:" + id}
	if code != "" {
		r.LastError = &code
	}
	if active {
		v := time.Now().UTC().Format(time.RFC3339Nano)
		r.LastActiveAt = &v
	}
	_, _ = e.Control.ReportRuntime(ctx, r)
}

func safeGatewayCancel(ctx context.Context, client modelgatewayservice.Client, req *wire.CancelRequest) {
	if client == nil {
		return
	}
	defer func() { _ = recover() }()
	_, _ = client.Cancel(ctx, req)
}

func safeSandboxCancel(ctx context.Context, client sandboxservice.Client, req *wire.CancelRequest) {
	if client == nil {
		return
	}
	defer func() { _ = recover() }()
	_, _ = client.Cancel(ctx, req)
}

func (e *Engine) cancelRun(id string, run *Run) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		safeGatewayCancel(ctx, e.Gateway, &wire.CancelRequest{ServiceToken: e.Config.GatewayToken, AgentId: id, RunId: executionID(run)})
	}()
	go func() {
		defer wg.Done()
		safeSandboxCancel(ctx, e.Sandbox, &wire.CancelRequest{ServiceToken: e.Config.SandboxToken, AgentId: id, RunId: executionID(run)})
	}()
	wg.Wait()
}

func (e *Engine) OwnerID() string {
	return e.owner
}

func (e *Engine) CancelAgentTasks(ctx context.Context, agentID string) bool {
	return e.cancelAgentTasks(ctx, agentID)
}

func (e *Engine) WorkAgent(ctx context.Context, profile domain.AgentProfile, lease *domain.Lease) {
	e.work(ctx, agentDefinition(profile), lease)
}

func agentDefinition(profile domain.AgentProfile) *wire.AgentDefinition {
	def := &wire.AgentDefinition{
		Id:           profile.ID,
		OwnerId:      profile.OwnerID,
		Name:         profile.DisplayName,
		Description:  profile.RoleDescription,
		WorkspaceIds: append([]string(nil), profile.WorkspaceIDs...),
		Enabled:      profile.Enabled,
		Revision:     profile.Revision,
	}
	if profile.ModelID != "" {
		id := profile.ModelID
		def.ModelId = &id
	}
	if profile.Deleted {
		del := "deleted"
		def.DeletedAt = &del
	}
	return def
}
