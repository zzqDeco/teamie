package eino

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"github.com/mark3labs/mcp-go/client"
	"github.com/mark3labs/mcp-go/client/transport"
	"github.com/mark3labs/mcp-go/mcp"
	"go.uber.org/zap"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"teamie/pkg/observability"
	"teamie/services/agent-runtime/internal/domain"
	"time"
)

func (e *Engine) authorizeAppNotificationInput(ctx context.Context, imc *IM, _ *Lease, in Input) error {
	if !domain.ValidUUID(in.WorkspaceID) || !domain.ValidUUID(in.ConversationID) {
		return errContextUnavailable
	}
	if e.Config.FlagsFile != "" && !runtimeFlag(e.Config.FlagsFile, "im.marketplace.enabled") {
		return errContextUnavailable
	}
	var body AppNotificationBody
	if err := json.Unmarshal([]byte(in.Body), &body); err != nil || !domain.ValidUUID(body.AppID) {
		return errContextUnavailable
	}
	var out struct {
		Apps []imMarketplaceApp `json:"apps"`
	}
	if err := imc.CallMarketplace(ctx, http.MethodGet, "/api/v1/conversations/"+url.PathEscape(in.ConversationID)+"/apps", nil, &out); err != nil {
		var api *APIError
		if errors.As(err, &api) && (api.Status == 400 || api.Status == 403 || api.Status == 404) {
			return errContextUnavailable
		}
		return err
	}
	for _, app := range out.Apps {
		if app.ID == body.AppID && app.Enabled {
			return nil
		}
	}
	return errContextUnavailable
}

type mcpWatchKey struct {
	ConversationID string
	AppID          string
}

type mcpActiveSubscription struct {
	key         mcpWatchKey
	workspaceID string
	app         imMarketplaceApp
	expiresAt   time.Time
	cli         *client.Client
	ctx         context.Context
	cancel      context.CancelFunc
	lost        atomic.Bool
}

type mcpSubscriptionRetry struct {
	url   string
	after time.Time
	delay time.Duration
}

type mcpNotificationWatcher struct {
	store     *Store
	lease     *Lease
	im        *IM
	flagsFile string
	presence  *conversationPresenceState
	wakeCh    chan struct{}
	syncCh    chan struct{}
	now       func() time.Time

	scopeMu     sync.Mutex
	scope       presenceInitSnapshot
	scopeCtx    context.Context
	scopeCancel context.CancelFunc

	mu      sync.Mutex
	subs    map[mcpWatchKey]*mcpActiveSubscription
	retries map[mcpWatchKey]mcpSubscriptionRetry
}

func newMCPNotificationWatcher(store *Store, lease *Lease, im *IM, flagsFile string) *mcpNotificationWatcher {
	return &mcpNotificationWatcher{
		store:     store,
		lease:     lease,
		im:        im,
		flagsFile: flagsFile,
		wakeCh:    make(chan struct{}, 1),
		syncCh:    make(chan struct{}, 1),
		now:       time.Now,
		subs:      map[mcpWatchKey]*mcpActiveSubscription{},
		retries:   map[mcpWatchKey]mcpSubscriptionRetry{},
	}
}

// start coordinates external subscriptions independently of inbox ingestion and
// TurnLoop delivery. This goroutine only manages transports; notifications still
// enter through the fenced inbox and never mutate the Agent Session directly.
func (w *mcpNotificationWatcher) start(ctx context.Context) func() {
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer w.closeAll()
		defer func() {
			w.scopeMu.Lock()
			defer w.scopeMu.Unlock()
			if w.scopeCancel != nil {
				w.scopeCancel()
			}
		}()
		for {
			select {
			case <-ctx.Done():
				return
			case <-w.syncCh:
				w.sync(w.contextForScope(ctx))
			}
		}
	}()
	w.requestSync()
	return func() { cancel(); <-done }
}

func (w *mcpNotificationWatcher) currentScope() presenceInitSnapshot {
	ws, conv, typ := w.presence.Active()
	return presenceInitSnapshot{WorkspaceID: ws, ConversationID: conv, ConvType: typ}
}

func (w *mcpNotificationWatcher) contextForScope(ctx context.Context) context.Context {
	w.scopeMu.Lock()
	defer w.scopeMu.Unlock()
	scope := w.currentScope()
	if w.scopeCtx == nil || w.scopeCtx.Err() != nil || w.scope != scope {
		if w.scopeCancel != nil {
			w.scopeCancel()
		}
		w.scope = scope
		w.scopeCtx, w.scopeCancel = context.WithCancel(ctx)
	}
	return w.scopeCtx
}

func (w *mcpNotificationWatcher) requestSync() {
	// A switch cancels even an in-flight Initialize immediately. Reconciliation
	// requests for the same scope coalesce without restarting healthy streams.
	w.scopeMu.Lock()
	if w.scopeCancel != nil && w.scope != w.currentScope() {
		w.scopeCancel()
	}
	w.scopeMu.Unlock()
	select {
	case w.syncCh <- struct{}{}:
	default:
	}
}

func (w *mcpNotificationWatcher) presenceChanged() {
	w.requestSync()
	w.triggerWake()
}

func (w *mcpNotificationWatcher) setPresence(p *conversationPresenceState) {
	if w == nil {
		return
	}
	w.presence = p
}

func (w *mcpNotificationWatcher) triggerWake() {
	if w == nil {
		return
	}
	select {
	case w.wakeCh <- struct{}{}:
	default:
	}
}

func (w *mcpNotificationWatcher) wake() <-chan struct{} {
	if w == nil {
		return nil
	}
	return w.wakeCh
}

func (w *mcpNotificationWatcher) activeSubscriptionCount() int {
	if w == nil {
		return 0
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return len(w.subs)
}

func (w *mcpNotificationWatcher) closeAll() {
	if w == nil {
		return
	}
	w.mu.Lock()
	subs := make([]*mcpActiveSubscription, 0, len(w.subs))
	for k, sub := range w.subs {
		subs = append(subs, sub)
		delete(w.subs, k)
	}
	clear(w.retries)
	w.mu.Unlock()
	for _, sub := range subs {
		sub.cancel()
		_ = sub.cli.Close()
	}
}

func (w *mcpNotificationWatcher) sync(ctx context.Context) {
	if w == nil || w.store == nil || w.lease == nil || w.im == nil || strings.TrimSpace(w.im.BaseURL) == "" {
		return
	}
	if w.flagsFile != "" && !runtimeFlag(w.flagsFile, "im.marketplace.enabled") {
		w.closeAll()
		return
	}

	groupConvs := make([]Conversation, 0, 1)
	if w.presence != nil {
		wsID, activeConvID, activeConvType := w.presence.Active()
		if activeConvID == "" || activeConvType != "group" || !domain.ValidUUID(activeConvID) {
			w.closeAll()
			return
		}
		if !domain.ValidUUID(wsID) {
			var b Bootstrap
			if err := w.im.Call(ctx, http.MethodGet, "/api/v1/bootstrap", nil, &b); err != nil {
				return
			}
			for _, c := range b.Conversations {
				if c.ID == activeConvID && c.Type == "group" && domain.ValidUUID(c.WorkspaceID) {
					wsID = c.WorkspaceID
					break
				}
			}
			if !domain.ValidUUID(wsID) {
				w.closeAll()
				return
			}
		}
		groupConvs = append(groupConvs, Conversation{
			ID:          activeConvID,
			WorkspaceID: wsID,
			Type:        "group",
		})
	} else {
		var b Bootstrap
		if err := w.im.Call(ctx, http.MethodGet, "/api/v1/bootstrap", nil, &b); err != nil {
			return
		}
		for _, c := range b.Conversations {
			if c.Type == "group" && domain.ValidUUID(c.ID) && domain.ValidUUID(c.WorkspaceID) {
				groupConvs = append(groupConvs, c)
			}
		}
	}
	if len(groupConvs) == 0 {
		w.closeAll()
		return
	}

	type desiredTarget struct {
		workspaceID string
		convID      string
		app         imMarketplaceApp
	}
	desired := map[mcpWatchKey]desiredTarget{}
	for _, c := range groupConvs {
		var appsOut struct {
			Apps []imMarketplaceApp `json:"apps"`
		}
		if err := w.im.CallMarketplace(ctx, http.MethodGet, "/api/v1/conversations/"+url.PathEscape(c.ID)+"/apps", nil, &appsOut); err != nil {
			var api *APIError
			if errors.As(err, &api) && (api.Status == 400 || api.Status == 403 || api.Status == 404) {
				continue
			}
			if w.presence != nil {
				return
			}
			continue
		}
		for _, app := range appsOut.Apps {
			if app.Enabled && strings.TrimSpace(app.MCPURL) != "" && domain.ValidUUID(app.ID) {
				key := mcpWatchKey{ConversationID: c.ID, AppID: app.ID}
				desired[key] = desiredTarget{
					workspaceID: c.WorkspaceID,
					convID:      c.ID,
					app:         app,
				}
			}
		}
	}

	now := w.now().UTC()
	var toClose []*mcpActiveSubscription
	w.mu.Lock()
	for key, retry := range w.retries {
		if target, ok := desired[key]; !ok || target.app.MCPURL != retry.url {
			delete(w.retries, key)
		}
	}
	for key, sub := range w.subs {
		target, ok := desired[key]
		if !ok || sub.lost.Load() || sub.ctx.Err() != nil || sub.app.MCPURL != target.app.MCPURL || (!sub.expiresAt.IsZero() && now.Add(time.Minute).After(sub.expiresAt)) {
			toClose = append(toClose, sub)
			delete(w.subs, key)
		}
	}
	w.mu.Unlock()
	for _, sub := range toClose {
		sub.cancel()
		_ = sub.cli.Close()
	}

	for key, target := range desired {
		w.mu.Lock()
		_, exists := w.subs[key]
		retry := w.retries[key]
		w.mu.Unlock()
		if exists || now.Before(retry.after) {
			continue
		}
		started := w.startSubscription(ctx, key, target.workspaceID, target.convID, target.app)
		if ctx.Err() != nil {
			return
		}
		w.mu.Lock()
		if started {
			delete(w.retries, key)
		} else {
			delay := min(max(time.Second, retry.delay*2), 30*time.Second)
			w.retries[key] = mcpSubscriptionRetry{url: target.app.MCPURL, after: w.now().Add(delay), delay: delay}
		}
		w.mu.Unlock()
	}
}

func (w *mcpNotificationWatcher) startSubscription(ctx context.Context, key mcpWatchKey, workspaceID, convID string, app imMarketplaceApp) bool {
	var sessOut imConversationAppSession
	if err := w.im.CallMarketplace(ctx, http.MethodPost, "/api/v1/conversations/"+url.PathEscape(convID)+"/apps/"+url.PathEscape(app.ID)+"/session", map[string]any{}, &sessOut); err != nil {
		return false
	}
	expiresAt, _ := time.Parse(time.RFC3339, sessOut.ExpiresAt)
	headers := map[string]string{
		"Authorization": "Bearer " + sessOut.Token,
	}
	mcpURL := sessOut.App.MCPURL
	if mcpURL == "" {
		mcpURL = app.MCPURL
	}
	subCtx, cancel := context.WithCancel(ctx)
	sub := &mcpActiveSubscription{
		key:         key,
		workspaceID: workspaceID,
		app:         app,
		expiresAt:   expiresAt,
		ctx:         subCtx,
		cancel:      cancel,
	}
	cli, err := newMCPHTTPClientWithInvalidate(
		subCtx,
		mcpURL,
		headers,
		func() {
			if sub.lost.CompareAndSwap(false, true) {
				w.requestSync()
				w.triggerWake()
			}
		},
		transport.WithContinuousListening(),
	)
	if err != nil {
		cancel()
		return false
	}
	sub.cli = cli
	cli.OnNotification(func(n mcp.JSONRPCNotification) {
		w.handleNotification(subCtx, workspaceID, convID, app, n)
	})

	if err := cli.Start(subCtx); err != nil {
		cancel()
		_ = cli.Close()
		return false
	}
	initCtx, initCancel := context.WithTimeout(subCtx, 10*time.Second)
	_, initErr := cli.Initialize(initCtx, mcp.InitializeRequest{
		Params: mcp.InitializeParams{
			ProtocolVersion: mcp.LATEST_PROTOCOL_VERSION,
			ClientInfo: mcp.Implementation{
				Name:    "teamie-agent-runtime",
				Version: "1.0.0",
			},
		},
	})
	initCancel()
	if initErr != nil {
		cancel()
		_ = cli.Close()
		return false
	}

	w.mu.Lock()
	if ctx.Err() != nil {
		w.mu.Unlock()
		cancel()
		_ = cli.Close()
		return false
	}
	w.subs[key] = sub
	w.mu.Unlock()
	return true
}

func (w *mcpNotificationWatcher) handleNotification(ctx context.Context, workspaceID, convID string, app imMarketplaceApp, n mcp.JSONRPCNotification) {
	if w.presence != nil && w.presence.ActiveConversationID() != convID {
		return
	}
	method := strings.TrimSpace(n.Method)
	if method == "" {
		return
	}
	var paramsRaw json.RawMessage
	if raw, err := json.Marshal(n.Params); err == nil && string(raw) != "{}" && string(raw) != "null" {
		paramsRaw = raw
	}
	bodyBytes, err := json.Marshal(AppNotificationBody{
		AppID:   app.ID,
		Slug:    app.Slug,
		AppName: app.Name,
		Method:  method,
		Params:  paramsRaw,
	})
	if err != nil {
		return
	}
	bodyStr := string(bodyBytes)

	pctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()

	notifID := "mcp-notif:" + uuid.NewString()
	inserted, err := w.store.Repo().PersistAppNotificationInput(pctx, w.lease, workspaceID, convID, notifID, bodyStr, time.Now().UTC().Format(time.RFC3339Nano))
	if err == nil && inserted {
		observability.L(ctx).Info(
			"Marketplace MCP notification persisted",
			zap.String("event.action", "mcp-notification-persisted"),
			zap.String("custom.agent.id", w.lease.AgentID),
			zap.String("custom.app.id", observability.ID(app.ID)),
		)
		w.triggerWake()
	}
}
