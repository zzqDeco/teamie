// Package ws implements the inbound WebSocket and HTTP typing adapter for the
// Realtime service using generated Thrift DTOs and route bindings (teamie/contracts/gen/im/hertz_gen/im/realtime).
package ws

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
	realtimegen "teamie/contracts/gen/im/hertz_gen/im/realtime"
	"teamie/pkg/httpx"
	httpadapter "teamie/services/realtime/internal/adapter/http"
	"teamie/services/realtime/internal/app"
	"teamie/services/realtime/internal/domain"
)

type actorContextKey struct{}

// WithActor attaches the authenticated domain.User to ctx.
func WithActor(ctx context.Context, u domain.User) context.Context {
	return context.WithValue(ctx, actorContextKey{}, u)
}

func actorFromContext(ctx context.Context) (domain.User, bool) {
	u, ok := ctx.Value(actorContextKey{}).(domain.User)
	return u, ok
}

type peer struct {
	user      string
	token     string
	conn      *websocket.Conn
	queue     chan domain.Hint
	done      chan struct{}
	drain     chan struct{}
	writeDone chan struct{}
	once      sync.Once
	drainOnce sync.Once
}

func (p *peer) UserID() string     { return p.user }
func (p *peer) Token() string      { return p.token }
func (p *peer) Send(h domain.Hint) { p.enqueue(h) }
func (p *peer) Close()             { p.close() }

func (p *peer) beginDrain() {
	p.drainOnce.Do(func() {
		if p.drain != nil {
			close(p.drain)
		}
	})
}

func (p *peer) close() {
	p.once.Do(func() {
		close(p.done)
		if p.conn != nil {
			_ = p.conn.Close()
		}
	})
}

func (p *peer) enqueue(h domain.Hint) {
	select {
	case <-p.done:
		return
	default:
	}
	select {
	case p.queue <- h:
	default:
	}
}

// ToServerFrame converts a domain.Event into a generated RealtimeServerFrame DTO.
func ToServerFrame(ev domain.Event) *realtimegen.RealtimeServerFrame {
	switch ev.Type {
	case "typing":
		convID := ev.ConversationID
		userID := ev.UserID
		displayName := ev.DisplayName
		isTyping := ev.IsTyping
		return &realtimegen.RealtimeServerFrame{
			Type:           ev.Type,
			ConversationId: &convID,
			UserId:         &userID,
			DisplayName:    &displayName,
			IsTyping:       &isTyping,
		}
	case "receipts.changed":
		convID := ev.ConversationID
		return &realtimegen.RealtimeServerFrame{
			Type:           ev.Type,
			ConversationId: &convID,
		}
	case "presence":
		userID := ev.UserID
		state := ev.State
		return &realtimegen.RealtimeServerFrame{
			Type:   ev.Type,
			UserId: &userID,
			State:  &state,
		}
	case "profile.updated":
		userID := ev.UserID
		avatarVersion := ev.AvatarVersion
		frame := &realtimegen.RealtimeServerFrame{
			Type:          ev.Type,
			UserId:        &userID,
			AvatarVersion: &avatarVersion,
		}
		if ev.DisplayName != "" {
			dn := ev.DisplayName
			frame.DisplayName = &dn
		}
		if ev.Status != nil {
			st := &realtimegen.ProfileStatusDTO{}
			if ev.Status.Emoji != "" {
				v := ev.Status.Emoji
				st.Emoji = &v
			}
			if ev.Status.Text != "" {
				v := ev.Status.Text
				st.Text = &v
			}
			if ev.Status.ExpiresAt != "" {
				v := ev.Status.ExpiresAt
				st.ExpiresAt = &v
			}
			if ev.Status.Availability != "" {
				v := ev.Status.Availability
				st.Availability = &v
			}
			frame.Status = st
		}
		return frame
	default:
		return &realtimegen.RealtimeServerFrame{
			Type: ev.Type,
		}
	}
}

// Adapter implements the generated realtimegen.RealtimeWSService contract and
// wires WebSocket and HTTP routes to the Realtime application service.
type Adapter struct {
	App                  *app.HubService
	Service              func() *app.HubService
	Auth                 httpx.Identity
	Origin               string
	RevalidationInterval func() time.Duration
	Clients              func() []domain.Client
	RegisterPeer         func(userID, token string, conn *websocket.Conn) (domain.Client, <-chan domain.Event, <-chan struct{})
	UnregisterPeer       func(c domain.Client)

	mu             sync.Mutex
	peers          map[*peer]struct{}
	peersByUser    map[string]int
	reservedByUser map[string]int
	reservedTotal  int
	reserveWake    chan struct{}
	draining       atomic.Bool
}

var errServiceDraining = errors.New("service draining")

var _ realtimegen.RealtimeWSService = (*Adapter)(nil)

func (a *Adapter) hubService() *app.HubService {
	if a.Service != nil {
		return a.Service()
	}
	return a.App
}

// ActiveClients returns a snapshot of connected WebSocket clients.
func (a *Adapter) ActiveClients() []domain.Client {
	if a.Clients != nil {
		return a.Clients()
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make([]domain.Client, 0, len(a.peers))
	for p := range a.peers {
		out = append(out, p)
	}
	return out
}

// CloseAll closes all active WebSocket connections managed by this adapter.
func (a *Adapter) CloseAll() {
	a.mu.Lock()
	peers := make([]*peer, 0, len(a.peers))
	for p := range a.peers {
		peers = append(peers, p)
	}
	a.mu.Unlock()
	for _, p := range peers {
		p.close()
	}
}

// Drain sends RFC 6455 1001 Going Away close frames to all active WebSocket peers
// via their single-writer loops and waits up to ctx's deadline (capped at 2s) for
// them to close cleanly so clients immediately reconnect and catch up via cursor.
func (a *Adapter) Drain(ctx context.Context) {
	if ctx == nil {
		ctx = context.Background()
	}
	drainCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()

	waited := make(map[*peer]struct{})
	for {
		a.mu.Lock()
		a.draining.Store(true)
		var pendingPeers []*peer
		for p := range a.peers {
			if _, seen := waited[p]; !seen {
				waited[p] = struct{}{}
				pendingPeers = append(pendingPeers, p)
			}
		}
		reserved := a.reservedTotal
		var resWake <-chan struct{}
		if reserved > 0 && len(pendingPeers) == 0 {
			if a.reserveWake == nil {
				a.reserveWake = make(chan struct{})
			}
			resWake = a.reserveWake
		}
		a.mu.Unlock()

		if len(pendingPeers) == 0 && reserved == 0 {
			if len(waited) == 0 && a.Clients != nil {
				for _, c := range a.Clients() {
					c.Close()
				}
			}
			return
		}

		var waitChs []<-chan struct{}
		for _, p := range pendingPeers {
			if p.writeDone != nil {
				p.beginDrain()
				waitChs = append(waitChs, p.writeDone)
			} else {
				p.close()
			}
		}

		for _, ch := range waitChs {
			select {
			case <-ch:
			case <-drainCtx.Done():
				a.CloseAll()
				return
			}
		}

		if resWake != nil {
			select {
			case <-resWake:
			case <-drainCtx.Done():
				a.CloseAll()
				return
			}
		}
	}
}

func (a *Adapter) tryReservePeer(userID string) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	if a.draining.Load() {
		return errServiceDraining
	}

	userCount := a.reservedByUser[userID]
	totalCount := a.reservedTotal
	if a.Clients != nil {
		clients := a.Clients()
		totalCount += len(clients)
		for _, c := range clients {
			if c.UserID() == userID {
				userCount++
			}
		}
	} else {
		totalCount += len(a.peers)
		userCount += a.peersByUser[userID]
	}
	if userCount >= domain.MaxPeersPerUser || totalCount >= domain.MaxTotalPeers {
		return domain.ErrTooManyConnections()
	}
	if a.reservedByUser == nil {
		a.reservedByUser = make(map[string]int)
	}
	a.reservedByUser[userID]++
	a.reservedTotal++
	return nil
}

func (a *Adapter) releasePeerReservation(userID string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.consumeReservationLocked(userID)
}

func (a *Adapter) consumeReservationLocked(userID string) {
	if n := a.reservedByUser[userID]; n > 0 {
		if n == 1 {
			delete(a.reservedByUser, userID)
		} else {
			a.reservedByUser[userID] = n - 1
		}
		if a.reservedTotal > 0 {
			a.reservedTotal--
		}
	}
	if a.reservedTotal == 0 && a.reserveWake != nil {
		close(a.reserveWake)
		a.reserveWake = nil
	}
}

func (a *Adapter) registerPeer(userID, token string, conn *websocket.Conn) (domain.Client, <-chan domain.Event, <-chan struct{}) {
	a.mu.Lock()
	a.consumeReservationLocked(userID)
	draining := a.draining.Load()
	if a.RegisterPeer != nil {
		c, q, d := a.RegisterPeer(userID, token, conn)
		a.mu.Unlock()
		if draining && c != nil {
			c.Close()
		}
		return c, q, d
	}
	p := &peer{
		user:  userID,
		token: token,
		conn:  conn,
		queue: make(chan domain.Hint, 16),
		done:  make(chan struct{}),
		drain: make(chan struct{}),
	}
	if conn != nil {
		p.writeDone = make(chan struct{})
	}
	if draining {
		p.beginDrain()
	}
	if a.peers == nil {
		a.peers = map[*peer]struct{}{}
	}
	if a.peersByUser == nil {
		a.peersByUser = map[string]int{}
	}
	a.peers[p] = struct{}{}
	a.peersByUser[userID]++
	a.mu.Unlock()
	return p, p.queue, p.done
}

func (a *Adapter) unregisterPeer(c domain.Client) {
	if a.UnregisterPeer != nil {
		a.UnregisterPeer(c)
		return
	}
	p, ok := c.(*peer)
	if !ok {
		c.Close()
		return
	}
	p.close()
	a.mu.Lock()
	if _, exists := a.peers[p]; exists {
		delete(a.peers, p)
		if n := a.peersByUser[p.user]; n <= 1 {
			delete(a.peersByUser, p.user)
		} else {
			a.peersByUser[p.user] = n - 1
		}
	}
	a.mu.Unlock()
}

func (a *Adapter) ConnectWS(_ context.Context, req *realtimegen.ConnectWSReq) (*realtimegen.EmptyResp, error) {
	if req.GetOrigin() != a.Origin {
		return nil, domain.ErrUntrustedOrigin()
	}
	return &realtimegen.EmptyResp{}, nil
}

func (a *Adapter) PublishTyping(ctx context.Context, req *realtimegen.PublishTypingReq) (*realtimegen.EmptyResp, error) {
	user, ok := actorFromContext(ctx)
	if !ok {
		return nil, domain.Err(401, "unauthenticated", "Sign in to continue")
	}
	if !req.IsSetIsTyping() {
		return nil, domain.ErrInvalidRequest("isTyping is required")
	}
	svc := a.hubService()
	if err := svc.PublishTyping(ctx, a.ActiveClients, user, req.ID, req.GetIsTyping()); err != nil {
		return nil, err
	}
	return &realtimegen.EmptyResp{}, nil
}

func (a *Adapter) GetWorkspacePresence(ctx context.Context, req *realtimegen.GetWorkspacePresenceReq) (*realtimegen.WorkspacePresenceResp, error) {
	user, ok := actorFromContext(ctx)
	if !ok {
		return nil, domain.Err(401, "unauthenticated", "Sign in to continue")
	}
	svc := a.hubService()
	items, err := svc.WorkspacePresence(ctx, a.ActiveClients, user, req.ID)
	if err != nil {
		return nil, err
	}
	out := make([]*realtimegen.PresenceItemDTO, 0, len(items))
	for _, it := range items {
		out = append(out, &realtimegen.PresenceItemDTO{
			UserId: it.UserID,
			State:  it.State,
		})
	}
	return &realtimegen.WorkspacePresenceResp{Items: out}, nil
}

// Routes mounts the Realtime WebSocket and HTTP endpoints onto an http.ServeMux
// using the generated realtimegen.RegisterRealtimeWSServiceRoutes router bindings.
func (a *Adapter) Routes() http.Handler {
	m := http.NewServeMux()
	httpadapter.RegisterHealthRoutes(m, func(r *http.Request) error {
		return a.hubService().CheckDependencies(r.Context())
	})
	realtimegen.RegisterRealtimeWSServiceRoutes(m, realtimegen.RealtimeWSServiceRouteHandlers{
		ConnectWS:            a.handleWS,
		PublishTyping:        httpx.Auth(a.Auth, a.Origin, a.handleTyping),
		GetWorkspacePresence: httpx.Auth(a.Auth, a.Origin, a.handleWorkspacePresence),
	})
	return m
}

func (a *Adapter) handleWorkspacePresence(w http.ResponseWriter, r *http.Request, s httpx.Session) error {
	w.Header().Set("Cache-Control", "no-store")
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	ctx = WithActor(ctx, domain.User{
		ID:           s.User.ID,
		Email:        s.User.Email,
		DisplayName:  s.User.DisplayName,
		Kind:         s.User.Kind,
		PlatformRole: s.User.PlatformRole,
		CreatedAt:    s.User.CreatedAt,
	})
	resp, err := a.GetWorkspacePresence(ctx, &realtimegen.GetWorkspacePresenceReq{ID: r.PathValue("id")})
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, resp)
	return nil
}

func (a *Adapter) handleTyping(w http.ResponseWriter, r *http.Request, s httpx.Session) error {
	w.Header().Set("Cache-Control", "no-store")
	var req realtimegen.PublishTypingReq
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return err
	}
	req.ID = r.PathValue("id")
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	ctx = WithActor(ctx, domain.User{
		ID:           s.User.ID,
		Email:        s.User.Email,
		DisplayName:  s.User.DisplayName,
		Kind:         s.User.Kind,
		PlatformRole: s.User.PlatformRole,
		CreatedAt:    s.User.CreatedAt,
	})
	if _, err := a.PublishTyping(ctx, &req); err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusNoContent, nil)
	return nil
}

func (a *Adapter) handleWS(w http.ResponseWriter, r *http.Request) {
	if a.draining.Load() {
		httpx.WriteJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "draining"})
		return
	}
	origin := r.Header.Get("Origin")
	if _, err := a.ConnectWS(r.Context(), &realtimegen.ConnectWSReq{Origin: &origin}); err != nil {
		httpx.WriteError(w, err)
		return
	}
	svc := a.hubService()
	ss, err := svc.Identity.Validate(r.Context(), httpx.Token(r))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	if err := a.tryReservePeer(ss.User.ID); err != nil {
		if errors.Is(err, errServiceDraining) {
			httpx.WriteJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "draining"})
			return
		}
		httpx.WriteError(w, err)
		return
	}
	upgrader := websocket.Upgrader{
		ReadBufferSize:   4096,
		WriteBufferSize:  4096,
		HandshakeTimeout: 5 * time.Second,
		CheckOrigin:      func(r *http.Request) bool { return r.Header.Get("Origin") == a.Origin },
	}
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		a.releasePeerReservation(ss.User.ID)
		return
	}
	client, queue, done := a.registerPeer(ss.User.ID, httpx.Token(r), conn)
	svc.ConnectPresence(r.Context(), a.ActiveClients, client, ss.User)
	defer func() {
		a.unregisterPeer(client)
		a.hubService().DisconnectPresence(a.ActiveClients, client)
	}()
	go a.writeLoop(client, conn, queue, done)
	conn.SetReadLimit(4096)
	_ = conn.SetReadDeadline(time.Now().Add(60 * time.Second))
	conn.SetPongHandler(func(string) error { return conn.SetReadDeadline(time.Now().Add(60 * time.Second)) })
	for {
		_, rawMsg, err := conn.ReadMessage()
		if err != nil {
			return
		}
		var frame realtimegen.RealtimeClientFrame
		if err = json.Unmarshal(rawMsg, &frame); err != nil {
			continue
		}
		curSvc := a.hubService()
		switch frame.GetType() {
		case "typing":
			if !validTypingFrame(rawMsg, frame) || (curSvc.Flags != nil && !curSvc.Flags.TypingPublishEnabled()) {
				continue
			}
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			current, err := curSvc.Identity.Validate(ctx, client.Token())
			if err != nil {
				cancel()
				if isUnauthenticated(err) {
					return
				}
				continue
			}
			_ = curSvc.PublishTyping(ctx, a.ActiveClients, current.User, frame.GetConversationId(), frame.GetIsTyping())
			cancel()
		case "presence":
			var rawFields map[string]json.RawMessage
			if json.Unmarshal(rawMsg, &rawFields) != nil {
				continue
			}
			validFields := true
			for k := range rawFields {
				if k != "type" && k != "state" {
					validFields = false
					break
				}
			}
			if !validFields || !frame.IsSetState() {
				continue
			}
			state := frame.GetState()
			if state != "active" && state != "idle" {
				continue
			}
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			current, err := curSvc.Identity.Validate(ctx, client.Token())
			if err != nil {
				cancel()
				if isUnauthenticated(err) {
					return
				}
				continue
			}
			_ = curSvc.ReportPresence(ctx, a.ActiveClients, client, current.User, state)
			cancel()
		}
	}
}

func (a *Adapter) writeLoop(client domain.Client, conn *websocket.Conn, queue <-chan domain.Event, done <-chan struct{}) {
	var drainCh <-chan struct{}
	if p, ok := client.(*peer); ok {
		drainCh = p.drain
		if p.writeDone != nil {
			defer close(p.writeDone)
		}
	}
	defer client.Close()
	writeGoingAway := func() {
		_ = conn.WriteControl(
			websocket.CloseMessage,
			websocket.FormatCloseMessage(websocket.CloseGoingAway, "server draining"),
			time.Now().Add(time.Second),
		)
	}
	select {
	case <-drainCh:
		writeGoingAway()
		return
	default:
	}
	write := func(frame *realtimegen.RealtimeServerFrame) error {
		_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		return conn.WriteJSON(frame)
	}
	if write(ToServerFrame(domain.Event{Type: "ready"})) != nil || write(ToServerFrame(domain.Event{Type: "sync.required"})) != nil {
		return
	}
	heartbeat := time.NewTicker(20 * time.Second)
	interval := 10 * time.Second
	if a.RevalidationInterval != nil {
		if d := a.RevalidationInterval(); d > 0 {
			interval = d
		}
	}
	revalidate := time.NewTicker(interval)
	fallback := time.NewTicker(5 * time.Second)
	defer heartbeat.Stop()
	defer revalidate.Stop()
	defer fallback.Stop()
	for {
		select {
		case <-done:
			return
		case <-drainCh:
			writeGoingAway()
			return
		case hint := <-queue:
			if write(ToServerFrame(hint)) != nil {
				return
			}
		case <-fallback.C:
			a.hubService().SweepPresence(context.Background(), a.ActiveClients)
			if write(ToServerFrame(domain.Event{Type: "sync.required"})) != nil {
				return
			}
		case <-revalidate.C:
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			_, err := a.hubService().Identity.Validate(ctx, client.Token())
			cancel()
			if err != nil && isUnauthenticated(err) {
				_ = conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.ClosePolicyViolation, "session expired"), time.Now().Add(time.Second))
				return
			}
		case <-heartbeat.C:
			if err := conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(5*time.Second)); err != nil {
				return
			}
		}
	}
}

func isUnauthenticated(err error) bool {
	if err == nil {
		return false
	}
	var coded interface{ StatusCode() int }
	return errors.As(err, &coded) && coded.StatusCode() == http.StatusUnauthorized
}

type typingClientFrame struct {
	Type           string  `json:"type"`
	ConversationID *string `json:"conversationId"`
	IsTyping       *bool   `json:"isTyping"`
}

func validConversationID(id string) bool {
	return id != "" && len(id) <= 160 && strings.TrimSpace(id) == id && !strings.ContainsAny(id, "\x00\r\n")
}

func validTypingFrame(rawMsg []byte, frame realtimegen.RealtimeClientFrame) bool {
	if !frame.IsSetConversationId() || !frame.IsSetIsTyping() || !validConversationID(frame.GetConversationId()) {
		return false
	}
	var strict typingClientFrame
	dec := json.NewDecoder(bytes.NewReader(rawMsg))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&strict); err != nil {
		return false
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		return false
	}
	if strict.Type != "typing" || strict.ConversationID == nil || strict.IsTyping == nil || !validConversationID(*strict.ConversationID) {
		return false
	}
	var rawFields map[string]json.RawMessage
	if json.Unmarshal(rawMsg, &rawFields) != nil || len(rawFields) != 3 {
		return false
	}
	for k := range rawFields {
		if k != "type" && k != "conversationId" && k != "isTyping" {
			return false
		}
	}
	return true
}
