package ws

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"teamie/pkg/httpx"
	"teamie/services/realtime/internal/app"
	"teamie/services/realtime/internal/domain"
)

type stubValidator struct {
	mu       sync.Mutex
	sessions map[string]domain.User
	onValid  func(userID string)
}

func (v *stubValidator) Validate(_ context.Context, token string) (domain.Session, error) {
	v.mu.Lock()
	u, ok := v.sessions[token]
	onValid := v.onValid
	v.mu.Unlock()
	if !ok {
		return domain.Session{}, domain.Err(401, "unauthenticated", "Sign in to continue")
	}
	if onValid != nil {
		onValid(u.ID)
	}
	return domain.Session{User: u, CSRFToken: "csrf"}, nil
}

func (v *stubValidator) Ping(context.Context) error { return nil }

type stubAccess struct {
	accessCalls atomic.Int64
	members     []string
}

func (a *stubAccess) CheckAccess(_ context.Context, userID, conversationID string) (domain.AccessResult, error) {
	a.accessCalls.Add(1)
	if conversationID != "conv-1" {
		return domain.AccessResult{}, nil
	}
	for _, m := range a.members {
		if m == userID {
			return domain.AccessResult{
				Allowed:       true,
				MemberIDs:     append([]string(nil), a.members...),
				TypingEnabled: true,
			}, nil
		}
	}
	return domain.AccessResult{}, nil
}

func (a *stubAccess) CheckWorkspaceAccess(context.Context, string, string) (domain.WorkspaceAccessResult, error) {
	return domain.WorkspaceAccessResult{}, nil
}

func (a *stubAccess) SharedWorkspaceMembers(context.Context, string) ([]string, bool, error) {
	return nil, false, nil
}

func (a *stubAccess) Ping(context.Context) error { return nil }

func readInitialWSFrames(t *testing.T, c *websocket.Conn) {
	t.Helper()
	_ = c.SetReadDeadline(time.Now().Add(2 * time.Second))
	for _, want := range []string{"ready", "sync.required"} {
		var frame map[string]any
		if err := c.ReadJSON(&frame); err != nil {
			t.Fatalf("read initial %s frame: %v", want, err)
		}
		if frame["type"] != want {
			t.Fatalf("initial frame type = %v, want %s", frame["type"], want)
		}
	}
}

func TestConcurrentWebSocketHandshakesEnforcePerUserLimit(t *testing.T) {
	const burst = 24
	const origin = "https://teamie.example"
	token := strings.Repeat("a", 64)

	var arrived atomic.Int32
	release := make(chan struct{})
	var releaseOnce sync.Once

	validator := &stubValidator{
		sessions: map[string]domain.User{
			token: {ID: "alice", DisplayName: "Alice", Kind: "human"},
		},
		onValid: func(string) {
			if int(arrived.Add(1)) >= burst {
				releaseOnce.Do(func() { close(release) })
			}
			select {
			case <-release:
			case <-time.After(2 * time.Second):
			}
		},
	}

	var policy domain.TypingTracker
	streamApp := &app.StreamApp{
		Identity: validator,
		Chat:     &stubAccess{members: []string{"alice"}},
		Policy:   &policy,
	}
	adapter := &Adapter{
		App:    streamApp,
		Origin: origin,
	}
	streamApp.Clients = adapter.ActiveClients

	server := httptest.NewServer(adapter.Routes())
	defer server.Close()
	defer adapter.CloseAll()

	wsURL := "ws" + strings.TrimPrefix(server.URL, "http") + "/api/v1/ws"
	headers := http.Header{
		"Origin": {origin},
		"Cookie": {httpx.CookieName + "=" + token},
	}

	var (
		wg       sync.WaitGroup
		mu       sync.Mutex
		conns    []*websocket.Conn
		rejected int
	)
	for range burst {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c, resp, err := websocket.DefaultDialer.Dial(wsURL, headers)
			if err == nil {
				mu.Lock()
				conns = append(conns, c)
				mu.Unlock()
				return
			}
			if resp != nil {
				defer resp.Body.Close()
				if resp.StatusCode == http.StatusTooManyRequests {
					mu.Lock()
					rejected++
					mu.Unlock()
					return
				}
				t.Errorf("unexpected status = %d, err = %v", resp.StatusCode, err)
				return
			}
			t.Errorf("dial failed without HTTP response: %v", err)
		}()
	}
	wg.Wait()
	defer func() {
		for _, c := range conns {
			_ = c.Close()
		}
	}()

	if len(conns) != domain.MaxPeersPerUser {
		t.Fatalf("established connections = %d, want %d", len(conns), domain.MaxPeersPerUser)
	}
	if rejected != burst-domain.MaxPeersPerUser {
		t.Fatalf("rejected 429 connections = %d, want %d", rejected, burst-domain.MaxPeersPerUser)
	}
	for _, c := range conns {
		readInitialWSFrames(t, c)
	}
	if got := len(adapter.ActiveClients()); got != domain.MaxPeersPerUser {
		t.Fatalf("ActiveClients = %d, want %d", got, domain.MaxPeersPerUser)
	}

	// Disable barrier for subsequent sequential checks.
	validator.mu.Lock()
	validator.onValid = nil
	validator.mu.Unlock()

	// Closing two connections frees capacity for exactly two new connections.
	_ = conns[0].Close()
	_ = conns[1].Close()
	conns = conns[2:]

	deadline := time.Now().Add(2 * time.Second)
	for len(adapter.ActiveClients()) != domain.MaxPeersPerUser-2 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if got := len(adapter.ActiveClients()); got != domain.MaxPeersPerUser-2 {
		t.Fatalf("ActiveClients after close = %d, want %d", got, domain.MaxPeersPerUser-2)
	}

	for range 2 {
		c, _, err := websocket.DefaultDialer.Dial(wsURL, headers)
		if err != nil {
			t.Fatalf("expected connection after close to succeed: %v", err)
		}
		readInitialWSFrames(t, c)
		conns = append(conns, c)
	}
	if c, resp, err := websocket.DefaultDialer.Dial(wsURL, headers); err == nil {
		_ = c.Close()
		t.Fatal("connection beyond MaxPeersPerUser succeeded")
	} else if resp == nil || resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("expected 429 Too Many Requests, got resp=%v err=%v", resp, err)
	}
}

func TestConcurrentWebSocketHandshakesEnforceMaxTotalPeers(t *testing.T) {
	// 1. Stress test atomic reservation + registration across 10,400 concurrent attempts.
	t.Run("concurrent reservation and registration at MaxTotalPeers", func(t *testing.T) {
		adapter := &Adapter{}
		const totalAttempts = domain.MaxTotalPeers + 400
		start := make(chan struct{})
		var (
			wg        sync.WaitGroup
			admitted  atomic.Int32
			throttled atomic.Int32
		)
		for i := range totalAttempts {
			wg.Add(1)
			userID := fmt.Sprintf("user-%d", i/domain.MaxPeersPerUser)
			go func(uid string) {
				defer wg.Done()
				<-start
				if err := adapter.tryReservePeer(uid); err != nil {
					throttled.Add(1)
					return
				}
				adapter.registerPeer(uid, "tok", nil)
				admitted.Add(1)
			}(userID)
		}
		close(start)
		wg.Wait()

		if got := int(admitted.Load()); got != domain.MaxTotalPeers {
			t.Fatalf("admitted = %d, want %d", got, domain.MaxTotalPeers)
		}
		if got := int(throttled.Load()); got != totalAttempts-domain.MaxTotalPeers {
			t.Fatalf("throttled = %d, want %d", got, totalAttempts-domain.MaxTotalPeers)
		}
		if got := len(adapter.ActiveClients()); got != domain.MaxTotalPeers {
			t.Fatalf("ActiveClients = %d, want %d", got, domain.MaxTotalPeers)
		}
	})

	// 2. End-to-end concurrent WebSocket handshakes competing for the last 4 global slots.
	t.Run("concurrent HTTP WebSocket upgrades at MaxTotalPeers boundary", func(t *testing.T) {
		const remainingSlots = 4
		const contenders = 16
		const origin = "https://teamie.example"

		sessions := make(map[string]domain.User, contenders)
		for i := range contenders {
			tok := fmt.Sprintf("tok-%060d", i)
			sessions[tok] = domain.User{
				ID:          fmt.Sprintf("contender-%d", i),
				DisplayName: fmt.Sprintf("Contender %d", i),
				Kind:        "human",
			}
		}

		var arrived atomic.Int32
		release := make(chan struct{})
		var releaseOnce sync.Once

		validator := &stubValidator{
			sessions: sessions,
			onValid: func(string) {
				if int(arrived.Add(1)) >= contenders {
					releaseOnce.Do(func() { close(release) })
				}
				select {
				case <-release:
				case <-time.After(2 * time.Second):
				}
			},
		}

		var policy domain.TypingTracker
		streamApp := &app.StreamApp{
			Identity: validator,
			Chat:     &stubAccess{},
			Policy:   &policy,
		}
		adapter := &Adapter{
			App:    streamApp,
			Origin: origin,
		}
		streamApp.Clients = adapter.ActiveClients

		// Pre-populate MaxTotalPeers - remainingSlots active peers across distinct users.
		prefill := domain.MaxTotalPeers - remainingSlots
		for i := range prefill {
			uid := fmt.Sprintf("existing-%d", i/domain.MaxPeersPerUser)
			adapter.registerPeer(uid, "existing-token", nil)
		}

		server := httptest.NewServer(adapter.Routes())
		defer server.Close()
		defer adapter.CloseAll()

		wsURL := "ws" + strings.TrimPrefix(server.URL, "http") + "/api/v1/ws"

		var (
			wg       sync.WaitGroup
			mu       sync.Mutex
			conns    []*websocket.Conn
			rejected int
		)
		for i := range contenders {
			wg.Add(1)
			tok := fmt.Sprintf("tok-%060d", i)
			go func(token string) {
				defer wg.Done()
				headers := http.Header{
					"Origin": {origin},
					"Cookie": {httpx.CookieName + "=" + token},
				}
				c, resp, err := websocket.DefaultDialer.Dial(wsURL, headers)
				if err == nil {
					mu.Lock()
					conns = append(conns, c)
					mu.Unlock()
					return
				}
				if resp != nil {
					defer resp.Body.Close()
					if resp.StatusCode == http.StatusTooManyRequests {
						mu.Lock()
						rejected++
						mu.Unlock()
						return
					}
					t.Errorf("unexpected status = %d, err = %v", resp.StatusCode, err)
					return
				}
				t.Errorf("dial failed without HTTP response: %v", err)
			}(tok)
		}
		wg.Wait()
		defer func() {
			for _, c := range conns {
				_ = c.Close()
			}
		}()

		if len(conns) != remainingSlots {
			t.Fatalf("upgraded connections = %d, want %d", len(conns), remainingSlots)
		}
		if rejected != contenders-remainingSlots {
			t.Fatalf("rejected 429 connections = %d, want %d", rejected, contenders-remainingSlots)
		}
		if got := len(adapter.ActiveClients()); got != domain.MaxTotalPeers {
			t.Fatalf("total ActiveClients = %d, want %d", got, domain.MaxTotalPeers)
		}
	})
}

func TestFailedAndAbortedUpgradesReleaseReservedCapacity(t *testing.T) {
	const origin = "https://teamie.example"
	token := strings.Repeat("a", 64)

	validator := &stubValidator{
		sessions: map[string]domain.User{
			token: {ID: "alice", DisplayName: "Alice", Kind: "human"},
		},
	}
	var policy domain.TypingTracker
	streamApp := &app.StreamApp{
		Identity: validator,
		Chat:     &stubAccess{members: []string{"alice"}},
		Policy:   &policy,
	}
	adapter := &Adapter{
		App:    streamApp,
		Origin: origin,
	}
	streamApp.Clients = adapter.ActiveClients

	server := httptest.NewServer(adapter.Routes())
	defer server.Close()
	defer adapter.CloseAll()

	// Issue non-WebSocket GET requests that pass origin, auth, and capacity reservation
	// but fail in upgrader.Upgrade.
	for range domain.MaxPeersPerUser * 2 {
		req, err := http.NewRequest(http.MethodGet, server.URL+"/api/v1/ws", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Origin", origin)
		req.Header.Set("Cookie", httpx.CookieName+"="+token)
		resp, err := server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode == http.StatusSwitchingProtocols {
			t.Fatal("plain HTTP GET unexpectedly upgraded to WebSocket")
		}
	}

	adapter.mu.Lock()
	reservedTotal := adapter.reservedTotal
	reservedUsers := len(adapter.reservedByUser)
	adapter.mu.Unlock()
	if reservedTotal != 0 || reservedUsers != 0 {
		t.Fatalf("leaked reservation after failed upgrades: reservedTotal=%d reservedUsers=%d", reservedTotal, reservedUsers)
	}

	// All MaxPeersPerUser valid WebSocket connections for Alice must now succeed.
	wsURL := "ws" + strings.TrimPrefix(server.URL, "http") + "/api/v1/ws"
	headers := http.Header{
		"Origin": {origin},
		"Cookie": {httpx.CookieName + "=" + token},
	}
	conns := make([]*websocket.Conn, 0, domain.MaxPeersPerUser)
	defer func() {
		for _, c := range conns {
			_ = c.Close()
		}
	}()
	for i := range domain.MaxPeersPerUser {
		c, _, err := websocket.DefaultDialer.Dial(wsURL, headers)
		if err != nil {
			t.Fatalf("connection %d after failed upgrades failed: %v", i, err)
		}
		readInitialWSFrames(t, c)
		conns = append(conns, c)
	}
}

func TestTypingFrameStrictValidationAndCoalescing(t *testing.T) {
	const origin = "https://teamie.example"
	aliceToken := strings.Repeat("a", 64)
	bobToken := strings.Repeat("b", 64)

	validator := &stubValidator{
		sessions: map[string]domain.User{
			aliceToken: {ID: "alice", DisplayName: "Alice", Kind: "human"},
			bobToken:   {ID: "bob", DisplayName: "Bob", Kind: "human"},
		},
	}
	access := &stubAccess{members: []string{"alice", "bob"}}
	var policy domain.TypingTracker
	streamApp := &app.StreamApp{
		Identity: validator,
		Chat:     access,
		Policy:   &policy,
	}
	adapter := &Adapter{
		App:    streamApp,
		Origin: origin,
	}
	streamApp.Clients = adapter.ActiveClients

	server := httptest.NewServer(adapter.Routes())
	defer server.Close()
	defer adapter.CloseAll()

	wsURL := "ws" + strings.TrimPrefix(server.URL, "http") + "/api/v1/ws"
	connect := func(token string) *websocket.Conn {
		t.Helper()
		headers := http.Header{
			"Origin": {origin},
			"Cookie": {httpx.CookieName + "=" + token},
		}
		c, _, err := websocket.DefaultDialer.Dial(wsURL, headers)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = c.Close() })
		readInitialWSFrames(t, c)
		return c
	}

	alice := connect(aliceToken)
	bob := connect(bobToken)

	invalidFrames := []string{
		`{"type":"typing","conversationId":"conv-1"}`,
		`{"type":"typing","conversationId":"conv-1","isTyping":null}`,
		`{"type":"typing","conversationId":"conv-1","isTyping":"true"}`,
		`{"type":"typing","conversationId":"conv-1","isTyping":true,"userId":"forged"}`,
		`{"type":"typing","conversationId":"conv-1","isTyping":true,"extra":123}`,
		`{"type":"typing","isTyping":true}`,
		`{"type":"typing","conversationId":"","isTyping":true}`,
		`{"type":"typing","conversationId":"   ","isTyping":true}`,
		`{"type":"typing","conversationId":"conv\n1","isTyping":true}`,
		fmt.Sprintf(`{"type":"typing","conversationId":"%s","isTyping":true}`, strings.Repeat("c", 161)),
	}
	for _, raw := range invalidFrames {
		if err := alice.WriteMessage(websocket.TextMessage, []byte(raw)); err != nil {
			t.Fatalf("write invalid frame %s: %v", raw, err)
		}
	}

	// Send a valid typing start frame right after all invalid frames.
	if err := alice.WriteMessage(websocket.TextMessage, []byte(`{"type":"typing","conversationId":"conv-1","isTyping":true}`)); err != nil {
		t.Fatal(err)
	}

	readTyping := func(wantActive bool) {
		t.Helper()
		_ = bob.SetReadDeadline(time.Now().Add(time.Second))
		var ev map[string]any
		if err := bob.ReadJSON(&ev); err != nil {
			t.Fatalf("read typing frame: %v", err)
		}
		if ev["type"] != "typing" || ev["conversationId"] != "conv-1" || ev["userId"] != "alice" || ev["displayName"] != "Alice" || ev["isTyping"] != wantActive {
			t.Fatalf("unexpected typing frame: %#v", ev)
		}
	}
	readTyping(true)

	// A single in-process PublishTyping + Deliver cycle invokes CheckAccess 3 times
	// (sender check in PublishTyping, sender recheck in Deliver, and recipient check for Bob).
	// None of the 10 preceding invalid frames on the same socket may invoke PublishTyping.
	if got := access.accessCalls.Load(); got != 3 {
		t.Fatalf("CheckAccess calls = %d, want 3 (invalid frames must not call PublishTyping)", got)
	}

	// While Alice's typing state is active, send a frame missing isTyping and a stop frame with an unknown field.
	// Neither may clear Alice's typing state or reset the positive-hint throttle.
	if err := alice.WriteMessage(websocket.TextMessage, []byte(`{"type":"typing","conversationId":"conv-1"}`)); err != nil {
		t.Fatal(err)
	}
	if err := alice.WriteMessage(websocket.TextMessage, []byte(`{"type":"typing","conversationId":"conv-1","isTyping":false,"extra":"ignored"}`)); err != nil {
		t.Fatal(err)
	}
	// A repeated positive hint within the 300ms throttle window must still be coalesced
	// because no valid stop frame was accepted.
	if err := alice.WriteMessage(websocket.TextMessage, []byte(`{"type":"typing","conversationId":"conv-1","isTyping":true}`)); err != nil {
		t.Fatal(err)
	}

	// Now send a valid typing stop frame; Bob must receive isTyping=false immediately.
	if err := alice.WriteMessage(websocket.TextMessage, []byte(`{"type":"typing","conversationId":"conv-1","isTyping":false}`)); err != nil {
		t.Fatal(err)
	}
	readTyping(false)

	// After a valid stop frame, an immediate valid start frame must be delivered without throttling.
	var validStart map[string]any
	_ = json.Unmarshal([]byte(`{"type":"typing","conversationId":"conv-1","isTyping":true}`), &validStart)
	if err := alice.WriteJSON(validStart); err != nil {
		t.Fatal(err)
	}
	readTyping(true)
}

func TestGracefulDrainSendsGoingAwayAndReconnectCatchesUpCursor(t *testing.T) {
	const origin = "https://teamie.example"
	aliceToken := strings.Repeat("a", 64)
	bobToken := strings.Repeat("b", 64)

	validator := &stubValidator{
		sessions: map[string]domain.User{
			aliceToken: {ID: "alice", DisplayName: "Alice", Kind: "human"},
			bobToken:   {ID: "bob", DisplayName: "Bob", Kind: "human"},
		},
	}
	access := &stubAccess{members: []string{"alice", "bob"}}

	// Simulated durable sync log backing GET /api/v1/workspaces/{id}/sync?after=<cursor>.
	type syncEvent struct {
		Cursor int    `json:"cursor"`
		Body   string `json:"body"`
	}
	var (
		syncMu     sync.Mutex
		syncEvents = []syncEvent{{Cursor: 1, Body: "msg-before-cutover"}}
	)
	appendSyncEvent := func(body string) int {
		syncMu.Lock()
		defer syncMu.Unlock()
		next := len(syncEvents) + 1
		syncEvents = append(syncEvents, syncEvent{Cursor: next, Body: body})
		return next
	}
	syncServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		after, _ := strconv.Atoi(r.URL.Query().Get("after"))
		syncMu.Lock()
		var delta []syncEvent
		for _, ev := range syncEvents {
			if ev.Cursor > after {
				delta = append(delta, ev)
			}
		}
		syncMu.Unlock()
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"events": delta})
	}))
	defer syncServer.Close()

	fetchSyncSince := func(cursor int) ([]string, int) {
		t.Helper()
		resp, err := http.Get(fmt.Sprintf("%s/sync?after=%d", syncServer.URL, cursor))
		if err != nil {
			t.Fatalf("sync GET failed: %v", err)
		}
		defer resp.Body.Close()
		var payload struct {
			Events []syncEvent `json:"events"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
			t.Fatalf("decode sync payload: %v", err)
		}
		bodies := make([]string, 0, len(payload.Events))
		newCursor := cursor
		for _, ev := range payload.Events {
			if ev.Cursor != newCursor+1 {
				t.Fatalf("non-contiguous cursor %d after %d", ev.Cursor, newCursor)
			}
			newCursor = ev.Cursor
			bodies = append(bodies, ev.Body)
		}
		return bodies, newCursor
	}

	startSlot := func(grace time.Duration) (string, *Adapter, *httpx.DrainController, chan struct{}) {
		t.Helper()
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatalf("net.Listen: %v", err)
		}
		addr := ln.Addr().String()
		_ = ln.Close()

		var policy domain.TypingTracker
		streamApp := &app.StreamApp{
			Identity: validator,
			Chat:     access,
			Policy:   &policy,
		}
		adapter := &Adapter{
			App:    streamApp,
			Origin: origin,
		}
		streamApp.Clients = adapter.ActiveClients

		h := httpx.NewServer(addr, adapter.Routes())
		ctrl := httpx.DrainControllerFor(h)
		done := make(chan struct{})
		go func() {
			defer close(done)
			httpx.RunServer(h,
				httpx.WithDrainGrace(grace),
				httpx.WithShutdownTimeout(3*time.Second),
				httpx.OnPreShutdown(adapter.Drain),
			)
		}()

		httpClient := &http.Client{
			Timeout:   time.Second,
			Transport: &http.Transport{DisableKeepAlives: true},
		}
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			resp, err := httpClient.Get("http://" + addr + "/readyz")
			if err == nil {
				_ = resp.Body.Close()
				if resp.StatusCode == http.StatusOK {
					return addr, adapter, ctrl, done
				}
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("slot on %s did not become ready", addr)
		return "", nil, nil, nil
	}

	addrA, _, ctrlA, doneA := startSlot(40 * time.Millisecond)
	headersBob := http.Header{
		"Origin": {origin},
		"Cookie": {httpx.CookieName + "=" + bobToken},
	}

	wsConnA, _, err := websocket.DefaultDialer.Dial("ws://"+addrA+"/api/v1/ws", headersBob)
	if err != nil {
		t.Fatalf("dial slot A ws: %v", err)
	}
	defer wsConnA.Close()
	readInitialWSFrames(t, wsConnA)

	gotBodies, cursor := fetchSyncSince(0)
	if len(gotBodies) != 1 || gotBodies[0] != "msg-before-cutover" || cursor != 1 {
		t.Fatalf("initial sync = %v (cursor=%d), want [msg-before-cutover] (1)", gotBodies, cursor)
	}

	// Start replacement canary Slot B before draining Slot A.
	addrB, _, ctrlB, doneB := startSlot(10 * time.Millisecond)
	defer func() {
		ctrlB.BeginDrain()
		<-doneB
	}()

	// Begin graceful drain on Slot A: /readyz must immediately flip to 503 while /healthz stays 200.
	ctrlA.BeginDrain()
	probeClient := &http.Client{
		Timeout:   time.Second,
		Transport: &http.Transport{DisableKeepAlives: true},
	}
	readyResp, err := probeClient.Get("http://" + addrA + "/readyz")
	if err != nil {
		t.Fatalf("GET slot A /readyz: %v", err)
	}
	_ = readyResp.Body.Close()
	if readyResp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("draining slot A /readyz status = %d, want 503", readyResp.StatusCode)
	}
	healthResp, err := probeClient.Get("http://" + addrA + "/healthz")
	if err != nil {
		t.Fatalf("GET slot A /healthz: %v", err)
	}
	_ = healthResp.Body.Close()
	if healthResp.StatusCode != http.StatusOK {
		t.Fatalf("draining slot A /healthz status = %d, want 200", healthResp.StatusCode)
	}

	// Persist messages while Slot A drains and closes Bob's WebSocket.
	appendSyncEvent("msg-during-drain-1")
	appendSyncEvent("msg-during-drain-2")

	// Bob's WebSocket on Slot A must receive RFC 6455 1001 Going Away.
	_ = wsConnA.SetReadDeadline(time.Now().Add(2 * time.Second))
	for {
		var frame map[string]any
		err = wsConnA.ReadJSON(&frame)
		if err != nil {
			break
		}
	}
	var closeErr *websocket.CloseError
	if !errors.As(err, &closeErr) || closeErr.Code != websocket.CloseGoingAway {
		t.Fatalf("expected WebSocket CloseGoingAway (1001) on drain, got err=%v", err)
	}

	select {
	case <-doneA:
	case <-time.After(3 * time.Second):
		t.Fatal("slot A did not finish graceful shutdown within 3s")
	}

	// Bob reconnects to Slot B, receives sync.required, and catches up from durable cursor=1 without loss.
	wsConnB, _, err := websocket.DefaultDialer.Dial("ws://"+addrB+"/api/v1/ws", headersBob)
	if err != nil {
		t.Fatalf("dial slot B ws: %v", err)
	}
	defer wsConnB.Close()
	readInitialWSFrames(t, wsConnB)

	caughtUp, newCursor := fetchSyncSince(cursor)
	if newCursor != 3 || len(caughtUp) != 2 || caughtUp[0] != "msg-during-drain-1" || caughtUp[1] != "msg-during-drain-2" {
		t.Fatalf("cursor catch-up after reconnect = %v (cursor=%d), want [msg-during-drain-1 msg-during-drain-2] (3)", caughtUp, newCursor)
	}

	// Verify live WebSocket frames work immediately on Slot B after reconnect.
	headersAlice := http.Header{
		"Origin": {origin},
		"Cookie": {httpx.CookieName + "=" + aliceToken},
	}
	aliceConnB, _, err := websocket.DefaultDialer.Dial("ws://"+addrB+"/api/v1/ws", headersAlice)
	if err != nil {
		t.Fatalf("dial alice slot B ws: %v", err)
	}
	defer aliceConnB.Close()
	readInitialWSFrames(t, aliceConnB)

	if err := aliceConnB.WriteMessage(websocket.TextMessage, []byte(`{"type":"typing","conversationId":"conv-1","isTyping":true}`)); err != nil {
		t.Fatalf("write typing on slot B: %v", err)
	}
	_ = wsConnB.SetReadDeadline(time.Now().Add(time.Second))
	var liveEv map[string]any
	if err := wsConnB.ReadJSON(&liveEv); err != nil {
		t.Fatalf("read live typing frame on slot B: %v", err)
	}
	if liveEv["type"] != "typing" || liveEv["userId"] != "alice" {
		t.Fatalf("unexpected live frame on slot B: %#v", liveEv)
	}
}

func TestDrainSynchronizesAdmissionDuringValidateAndUpgrade(t *testing.T) {
	const origin = "https://teamie.example"
	aliceToken := strings.Repeat("a", 64)

	t.Run("rejects with 503 when Drain starts during Identity.Validate", func(t *testing.T) {
		inValidate := make(chan struct{})
		releaseValidate := make(chan struct{})
		var once sync.Once

		validator := &stubValidator{
			sessions: map[string]domain.User{
				aliceToken: {ID: "alice", DisplayName: "Alice", Kind: "human"},
			},
			onValid: func(string) {
				once.Do(func() {
					close(inValidate)
					<-releaseValidate
				})
			},
		}
		var policy domain.TypingTracker
		adapter := &Adapter{
			App: &app.StreamApp{
				Identity: validator,
				Chat:     &stubAccess{members: []string{"alice"}},
				Policy:   &policy,
			},
			Origin: origin,
		}
		adapter.App.Clients = adapter.ActiveClients

		srv := httptest.NewServer(adapter.Routes())
		defer srv.Close()

		wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/api/v1/ws"
		headers := http.Header{
			"Origin": {origin},
			"Cookie": {httpx.CookieName + "=" + aliceToken},
		}

		type dialResult struct {
			conn *websocket.Conn
			resp *http.Response
			err  error
		}
		dialCh := make(chan dialResult, 1)
		go func() {
			conn, resp, err := websocket.DefaultDialer.Dial(wsURL, headers)
			dialCh <- dialResult{conn: conn, resp: resp, err: err}
		}()

		<-inValidate
		// Drain finishes its snapshot while handleWS is still blocked in Identity.Validate.
		adapter.Drain(context.Background())
		close(releaseValidate)

		res := <-dialCh
		if res.conn != nil {
			_ = res.conn.Close()
		}
		if res.err == nil {
			t.Fatal("expected WebSocket upgrade to be rejected once draining")
		}
		if res.resp == nil || res.resp.StatusCode != http.StatusServiceUnavailable {
			status := 0
			if res.resp != nil {
				status = res.resp.StatusCode
			}
			t.Fatalf("upgrade status = %d, want 503 Service Unavailable (err=%v)", status, res.err)
		}
	})

	t.Run("immediately sends GoingAway when Drain starts between reservation and registerPeer", func(t *testing.T) {
		validator := &stubValidator{
			sessions: map[string]domain.User{
				aliceToken: {ID: "alice", DisplayName: "Alice", Kind: "human"},
			},
		}
		var policy domain.TypingTracker
		adapter := &Adapter{
			App: &app.StreamApp{
				Identity: validator,
				Chat:     &stubAccess{members: []string{"alice"}},
				Policy:   &policy,
			},
			Origin: origin,
		}
		adapter.App.Clients = adapter.ActiveClients

		// Simulate a peer that already passed tryReservePeer right before Drain started,
		// and finishes upgrader.Upgrade + registerPeer while Drain is waiting on reservedTotal.
		if err := adapter.tryReservePeer("alice"); err != nil {
			t.Fatalf("tryReservePeer before drain: %v", err)
		}

		var serverConn *websocket.Conn
		connReady := make(chan struct{})
		upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
		rawSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			c, err := upgrader.Upgrade(w, r, nil)
			if err != nil {
				return
			}
			serverConn = c
			close(connReady)
		}))
		defer rawSrv.Close()

		clientConn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(rawSrv.URL, "http"), nil)
		if err != nil {
			t.Fatalf("dial raw ws: %v", err)
		}
		defer clientConn.Close()
		<-connReady

		drainDone := make(chan time.Duration, 1)
		go func() {
			start := time.Now()
			adapter.Drain(context.Background())
			drainDone <- time.Since(start)
		}()

		// Wait until Drain has set draining=true and is waiting on the in-flight reservation.
		deadline := time.Now().Add(time.Second)
		for !adapter.draining.Load() && time.Now().Before(deadline) {
			time.Sleep(time.Millisecond)
		}
		if !adapter.draining.Load() {
			t.Fatal("Drain did not mark adapter as draining")
		}

		client, queue, done := adapter.registerPeer("alice", aliceToken, serverConn)
		defer adapter.unregisterPeer(client)
		go adapter.writeLoop(client, serverConn, queue, done)

		_ = clientConn.SetReadDeadline(time.Now().Add(time.Second))
		var readErr error
		for {
			var frame map[string]any
			readErr = clientConn.ReadJSON(&frame)
			if readErr != nil {
				break
			}
		}
		var closeErr *websocket.CloseError
		if !errors.As(readErr, &closeErr) || closeErr.Code != websocket.CloseGoingAway {
			t.Fatalf("expected CloseGoingAway (1001) for peer registered during drain, got %v", readErr)
		}

		select {
		case elapsed := <-drainDone:
			if elapsed > 1500*time.Millisecond {
				t.Fatalf("Drain stalled (%v) instead of completing promptly after writeLoop exit", elapsed)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("Drain did not complete")
		}
	})
}

type flakyValidator struct {
	mu      sync.Mutex
	user    domain.User
	nextErr error
	calls   atomic.Int32
}

func (v *flakyValidator) Validate(_ context.Context, _ string) (domain.Session, error) {
	v.calls.Add(1)
	v.mu.Lock()
	err := v.nextErr
	u := v.user
	v.mu.Unlock()
	if err != nil {
		return domain.Session{}, err
	}
	return domain.Session{User: u, CSRFToken: "csrf"}, nil
}

func (v *flakyValidator) Ping(context.Context) error { return nil }

func TestTransientIdentity503KeepsWebSocketAliveWhile401ClosesWithPolicyViolation(t *testing.T) {
	validator := &flakyValidator{
		user: domain.User{ID: "alice", DisplayName: "Alice", Kind: "human"},
	}
	access := &stubAccess{members: []string{"alice", "bob"}}
	var policy domain.TypingTracker
	svc := &app.StreamApp{
		Identity: validator,
		Chat:     access,
		Policy:   &policy,
	}
	adapter := &Adapter{
		App:                  svc,
		Origin:               "https://app.example.test",
		RevalidationInterval: func() time.Duration { return 30 * time.Millisecond },
	}
	svc.Clients = adapter.ActiveClients
	srv := httptest.NewServer(adapter.Routes())
	defer srv.Close()
	defer adapter.CloseAll()

	h := http.Header{
		"Origin": {"https://app.example.test"},
		"Cookie": {httpx.CookieName + "=" + strings.Repeat("a", 64)},
	}
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http")+"/api/v1/ws", h)
	if err != nil {
		t.Fatalf("dial ws: %v", err)
	}
	defer conn.Close()

	// Drain initial ready + sync.required frames.
	readInitialWSFrames(t, conn)

	// Inject transient 503 identity_unavailable and wait past multiple 30ms revalidation ticks + a typing frame.
	validator.mu.Lock()
	validator.nextErr = httpx.Err(503, "identity_unavailable", "Identity service is temporarily unavailable")
	validator.mu.Unlock()

	if err := conn.WriteJSON(map[string]any{"type": "typing", "conversationId": "conv-1", "isTyping": true}); err != nil {
		t.Fatalf("send typing during 503: %v", err)
	}
	beforeCalls := validator.calls.Load()
	deadline := time.Now().Add(time.Second)
	for validator.calls.Load() < beforeCalls+2 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if validator.calls.Load() < beforeCalls+2 {
		t.Fatalf("expected revalidation ticks during 503, calls=%d", validator.calls.Load())
	}

	// Restore healthy Identity and verify the same WS still receives delivered events (not closed).
	validator.mu.Lock()
	validator.nextErr = nil
	validator.mu.Unlock()

	delivered := make(chan map[string]any, 1)
	go func() {
		_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
		for {
			var frame map[string]any
			if err := conn.ReadJSON(&frame); err != nil {
				return
			}
			if frame["type"] == "receipts.changed" {
				delivered <- frame
				return
			}
		}
	}()
	svc.Deliver(context.Background(), adapter.ActiveClients(), domain.Event{
		Type:           "receipts.changed",
		ConversationID: "conv-1",
		UserIDs:        []string{"alice"},
	})
	select {
	case frame := <-delivered:
		if frame["conversationId"] != "conv-1" {
			t.Fatalf("unexpected receipts.changed frame: %+v", frame)
		}
	case <-time.After(time.Second):
		t.Fatal("WebSocket was closed or failed to deliver after transient 503 recovered")
	}

	// Now return genuine 401 unauthenticated -> must close with 1008 Policy Violation.
	validator.mu.Lock()
	validator.nextErr = httpx.Err(401, "unauthenticated", "Session expired or revoked")
	validator.mu.Unlock()

	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	var readErr error
	for {
		var frame map[string]any
		readErr = conn.ReadJSON(&frame)
		if readErr != nil {
			break
		}
	}
	var closeErr *websocket.CloseError
	if !errors.As(readErr, &closeErr) || closeErr.Code != websocket.ClosePolicyViolation {
		t.Fatalf("expected ClosePolicyViolation (1008) on 401, got %v", readErr)
	}
}
