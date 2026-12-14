package realtime

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"teamie/contracts/gen/im/kitex_gen/im"
	"teamie/pkg/httpx"
	"teamie/services/realtime/internal/app"
	"teamie/services/realtime/internal/domain"
)

type workspacePresenceAccess struct {
	mu              sync.Mutex
	convAllowed     map[string]bool
	wsAllowed       map[string]bool
	wsHumanMembers  []string
	sharedMembers   []string
	presenceEnabled bool
}

func (a *workspacePresenceAccess) CheckAccess(_ context.Context, user, conversation string) (*im.AccessResponse, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return &im.AccessResponse{
		Allowed:       conversation == "conv-1" && a.convAllowed[user],
		MemberIds:     []string{"alice", "bob"},
		TypingEnabled: true,
	}, nil
}

func (a *workspacePresenceAccess) CheckWorkspaceAccess(_ context.Context, user, workspace string) (*im.WorkspaceAccessResponse, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if workspace != "ws-1" || !a.wsAllowed[user] {
		return &im.WorkspaceAccessResponse{Allowed: false}, nil
	}
	return &im.WorkspaceAccessResponse{
		Allowed:         true,
		MemberIds:       append([]string(nil), a.wsHumanMembers...),
		PresenceEnabled: a.presenceEnabled,
	}, nil
}

func (a *workspacePresenceAccess) GetSharedWorkspaceMembers(_ context.Context, user string) (*im.SharedWorkspaceMembersResponse, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.wsAllowed[user] {
		return &im.SharedWorkspaceMembersResponse{PresenceEnabled: a.presenceEnabled}, nil
	}
	return &im.SharedWorkspaceMembersResponse{
		MemberIds:       append([]string(nil), a.sharedMembers...),
		PresenceEnabled: a.presenceEnabled,
	}, nil
}

func (*workspacePresenceAccess) Ping(context.Context) error { return nil }

func TestPresenceLifecycleMultiTabAndWorkspaceQuery(t *testing.T) {
	aliceToken := strings.Repeat("a", 64)
	bobToken := strings.Repeat("b", 64)
	carolToken := strings.Repeat("c", 64)
	agentToken := strings.Repeat("d", 64)

	identity := &testIdentity{sessions: map[string]httpx.User{
		aliceToken: {ID: "alice", DisplayName: "Alice", Kind: "human"},
		bobToken:   {ID: "bob", DisplayName: "Bob", Kind: "human"},
		carolToken: {ID: "carol", DisplayName: "Carol", Kind: "human"},
		agentToken: {ID: "agent-1", DisplayName: "Helper", Kind: "agent"},
	}}
	access := &workspacePresenceAccess{
		convAllowed:     map[string]bool{"alice": true, "bob": true},
		wsAllowed:       map[string]bool{"alice": true, "bob": true, "agent-1": true},
		wsHumanMembers:  []string{"alice", "bob"},
		sharedMembers:   []string{"alice", "bob", "agent-1"},
		presenceEnabled: true,
	}

	now := time.Date(2026, 10, 27, 12, 0, 0, 0, time.UTC)
	var nowMu sync.Mutex
	h := &Hub{
		Identity: identity,
		Chat:     access,
		Origin:   "https://teamie.example",
	}
	h.presence.Now = func() time.Time {
		nowMu.Lock()
		defer nowMu.Unlock()
		return now
	}
	h.presence.IdleTimeout = 5 * time.Minute
	h.presence.OfflineGrace = 80 * time.Millisecond

	server := httptest.NewServer(h.Routes())
	defer server.Close()
	wsURL := "ws" + strings.TrimPrefix(server.URL, "http") + "/api/v1/ws"

	connect := func(token string) *websocket.Conn {
		t.Helper()
		headers := http.Header{"Origin": {h.Origin}, "Cookie": {httpx.CookieName + "=" + token}}
		c, _, err := websocket.DefaultDialer.Dial(wsURL, headers)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = c.Close() })
		for _, kind := range []string{"ready", "sync.required"} {
			var v map[string]any
			if err = c.ReadJSON(&v); err != nil || v["type"] != kind {
				t.Fatalf("handshake event = %#v, err = %v", v, err)
			}
		}
		return c
	}

	readPresence := func(c *websocket.Conn, wantUser, wantState string) {
		t.Helper()
		_ = c.SetReadDeadline(time.Now().Add(time.Second))
		var ev map[string]any
		if err := c.ReadJSON(&ev); err != nil {
			t.Fatalf("read presence error: %v", err)
		}
		if ev["type"] != "presence" || ev["userId"] != wantUser || ev["state"] != wantState {
			t.Fatalf("presence frame = %#v, want userId=%s state=%s", ev, wantUser, wantState)
		}
	}

	bobWS := connect(bobToken)
	aliceTab1 := connect(aliceToken)
	readPresence(bobWS, "alice", "online")

	// Agent connection never publishes human presence.
	_ = connect(agentToken)

	// Second tab for Alice does not re-emit "online" because Alice is already online.
	aliceTab2 := connect(aliceToken)

	// Tab 1 goes idle while Tab 2 remains active -> Alice stays online.
	if err := aliceTab1.WriteJSON(map[string]any{"type": "presence", "state": "idle"}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(25 * time.Millisecond)
	if snap := h.presence.Snapshot([]string{"alice"}); len(snap) != 1 || snap[0].State != "online" {
		t.Fatalf("Alice should remain online while Tab 2 is active, got %#v", snap)
	}

	// Unknown fields in presence frame must be rejected without changing state.
	if err := aliceTab2.WriteJSON(map[string]any{"type": "presence", "state": "idle", "userId": "forged"}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(25 * time.Millisecond)
	if snap := h.presence.Snapshot([]string{"alice"}); len(snap) != 1 || snap[0].State != "online" {
		t.Fatalf("presence frame with unknown field changed state: %#v", snap)
	}

	// Tab 2 goes idle -> all Alice tabs are idle -> transitions to "away".
	if err := aliceTab2.WriteJSON(map[string]any{"type": "presence", "state": "idle"}); err != nil {
		t.Fatal(err)
	}
	readPresence(bobWS, "alice", "away")
	readPresence(aliceTab1, "alice", "away")
	readPresence(aliceTab2, "alice", "away")

	// GET /api/v1/workspaces/ws-1/presence returns Alice (away) and Bob (online), omitting Agent.
	getPresence := func(token string) (*http.Response, []map[string]any) {
		t.Helper()
		req, _ := http.NewRequest(http.MethodGet, server.URL+"/api/v1/workspaces/ws-1/presence", nil)
		req.Header.Set("Cookie", httpx.CookieName+"="+token)
		res, err := server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var body struct {
			Items []map[string]any `json:"items"`
		}
		_ = json.NewDecoder(res.Body).Decode(&body)
		return res, body.Items
	}

	res, items := getPresence(bobToken)
	if res.StatusCode != 200 || len(items) != 2 || items[0]["userId"] != "alice" || items[0]["state"] != "away" || items[1]["userId"] != "bob" || items[1]["state"] != "online" {
		t.Fatalf("workspace presence = %d %#v", res.StatusCode, items)
	}

	// Non-member Carol gets 404 not_found.
	resCarol, _ := getPresence(carolToken)
	if resCarol.StatusCode != 404 {
		t.Fatalf("non-member status = %d, want 404", resCarol.StatusCode)
	}

	// Disconnect both of Alice's tabs -> after grace period transitions to "offline".
	_ = aliceTab1.Close()
	_ = aliceTab2.Close()
	readPresence(bobWS, "alice", "offline")

	// Disabled feature flag returns 200 {items: []}.
	flagsFile := filepath.Join(t.TempDir(), "flags.json")
	if err := os.WriteFile(flagsFile, []byte(`{"revision":"disabled","flags":{"im.presence.publish":false}}`), 0600); err != nil {
		t.Fatal(err)
	}
	h.Flags = httpx.Flags{Path: flagsFile}
	resDisabled, itemsDisabled := getPresence(bobToken)
	if resDisabled.StatusCode != 200 || len(itemsDisabled) != 0 {
		t.Fatalf("disabled presence = %d %#v, want 200 []", resDisabled.StatusCode, itemsDisabled)
	}
}

func TestReceiptsChangedCoalescingAndAccessCheck(t *testing.T) {
	access := &workspacePresenceAccess{
		convAllowed:     map[string]bool{"alice": true, "carol": true, "bob": false},
		wsAllowed:       map[string]bool{"alice": true},
		sharedMembers:   []string{"alice", "carol"},
		presenceEnabled: true,
	}
	pAlice := &peer{user: "alice", token: "tok-a", queue: make(chan Hint, 8), done: make(chan struct{})}
	pCarol := &peer{user: "carol", token: "tok-c", queue: make(chan Hint, 8), done: make(chan struct{})}
	pBob := &peer{user: "bob", token: "tok-b", queue: make(chan Hint, 8), done: make(chan struct{})}
	h := &Hub{
		Chat:  access,
		peers: map[*peer]struct{}{pAlice: {}, pCarol: {}, pBob: {}},
	}
	h.policy.ReceiptInterval = 60 * time.Millisecond

	hint := Hint{
		Type:           "receipts.changed",
		UserIDs:        []string{"alice", "bob"},
		ConversationID: "conv-1",
	}

	// First hint is delivered immediately to authorized member Alice, not unauthorized Bob.
	h.deliver(context.Background(), hint)
	select {
	case ev := <-pAlice.queue:
		if ev.Type != "receipts.changed" || ev.ConversationID != "conv-1" {
			t.Fatalf("alice received %#v", ev)
		}
	default:
		t.Fatal("alice did not receive receipts.changed")
	}
	select {
	case ev := <-pBob.queue:
		t.Fatalf("unauthorized bob received %#v", ev)
	default:
	}

	// Another recipient (Carol) reading in the same conversation within the window is NOT blocked by Alice's throttle.
	h.deliver(context.Background(), Hint{
		Type:           "receipts.changed",
		UserIDs:        []string{"carol"},
		ConversationID: "conv-1",
	})
	select {
	case ev := <-pCarol.queue:
		if ev.Type != "receipts.changed" || ev.ConversationID != "conv-1" {
			t.Fatalf("carol received %#v", ev)
		}
	default:
		t.Fatal("carol's receipt hint was blocked by alice's throttle")
	}

	// Second hint to Alice within coalescing interval is suppressed immediately, then delivered as a trailing invalidation.
	h.deliver(context.Background(), hint)
	select {
	case ev := <-pAlice.queue:
		t.Fatalf("coalesced receipts.changed was not suppressed immediately: %#v", ev)
	default:
	}
	select {
	case ev := <-pAlice.queue:
		if ev.Type != "receipts.changed" || ev.ConversationID != "conv-1" {
			t.Fatalf("alice received trailing %#v", ev)
		}
	case <-time.After(300 * time.Millisecond):
		t.Fatal("alice did not receive trailing receipts.changed after throttle window")
	}

	// Presence delivery rechecks SharedWorkspaceMembers and filters out Bob even if UserIDs includes Bob.
	h.deliver(context.Background(), Hint{
		Type:    "presence",
		UserID:  "alice",
		State:   "online",
		UserIDs: []string{"carol", "bob"},
	})
	select {
	case ev := <-pCarol.queue:
		if ev.Type != "presence" || ev.UserID != "alice" || ev.State != "online" {
			t.Fatalf("carol received %#v", ev)
		}
	default:
		t.Fatal("shared workspace member carol did not receive presence")
	}
	select {
	case ev := <-pBob.queue:
		t.Fatalf("non-shared-workspace bob received presence: %#v", ev)
	default:
	}
}

type ttlPresenceEntry struct {
	state     string
	expiresAt time.Time
}

type fakeTTLPresenceStore struct {
	mu      sync.Mutex
	now     func() time.Time
	entries map[string]ttlPresenceEntry
}

func (s *fakeTTLPresenceStore) SaveUserPresence(_ context.Context, userID, state string, ttl time.Duration) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.entries == nil {
		s.entries = make(map[string]ttlPresenceEntry)
	}
	if state == "" || state == "offline" {
		delete(s.entries, userID)
		return nil
	}
	if ttl <= 0 {
		ttl = domain.PresenceStoreTTL
	}
	s.entries[userID] = ttlPresenceEntry{
		state:     state,
		expiresAt: s.now().Add(ttl),
	}
	return nil
}

func (s *fakeTTLPresenceStore) GetUsersPresence(_ context.Context, userIDs []string) (map[string]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	out := make(map[string]string, len(userIDs))
	for _, uid := range userIDs {
		entry, ok := s.entries[uid]
		if !ok {
			continue
		}
		if !now.Before(entry.expiresAt) {
			delete(s.entries, uid)
			continue
		}
		out[uid] = entry.state
	}
	return out, nil
}

func TestPresenceStoreTTLRefreshedWhileConnectedAndAbandonedKeysExpire(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 10, 28, 12, 0, 0, 0, time.UTC)
	var nowMu sync.Mutex
	nowFn := func() time.Time {
		nowMu.Lock()
		defer nowMu.Unlock()
		return now
	}
	advance := func(d time.Duration) {
		nowMu.Lock()
		now = now.Add(d)
		nowMu.Unlock()
	}

	store := &fakeTTLPresenceStore{now: nowFn}
	// Seed an abandoned key in Redis (e.g. from a crashed instance with no live socket).
	_ = store.SaveUserPresence(ctx, "abandoned", "online", domain.PresenceStoreTTL)

	access := &workspacePresenceAccess{
		wsAllowed:       map[string]bool{"alice": true, "bob": true, "abandoned": true},
		wsHumanMembers:  []string{"alice", "bob", "abandoned"},
		sharedMembers:   []string{"alice", "bob", "abandoned"},
		presenceEnabled: true,
	}
	tracker := &domain.PresenceTracker{
		IdleTimeout:     5 * time.Minute,
		OfflineGrace:    30 * time.Second,
		RefreshInterval: 2 * time.Minute,
		Now:             nowFn,
	}
	pAlice := &peer{user: "alice", token: "tok-a", queue: make(chan Hint, 8), done: make(chan struct{})}
	clientsFn := func() []domain.Client { return []domain.Client{pAlice} }

	chatAuth := (&Hub{Chat: access}).App().Chat
	replicaA := &app.StreamApp{
		Chat:          chatAuth,
		Presence:      tracker,
		PresenceStore: store,
		Clients:       clientsFn,
	}
	// replicaB has no local connections in its tracker and relies on PresenceStore (Redis).
	replicaB := &app.StreamApp{
		Chat:          chatAuth,
		Presence:      &domain.PresenceTracker{Now: nowFn},
		PresenceStore: store,
	}

	aliceUser := domain.User{ID: "alice", DisplayName: "Alice", Kind: "human"}
	bobUser := domain.User{ID: "bob", DisplayName: "Bob", Kind: "human"}
	replicaA.ConnectPresence(ctx, clientsFn, pAlice, aliceUser)

	// Transition Alice to idle/away at t + 1m, then keep her connected without further transitions for 24 minutes.
	advance(1 * time.Minute)
	if err := replicaA.ReportPresence(ctx, clientsFn, pAlice, aliceUser, "idle"); err != nil {
		t.Fatal(err)
	}

	// Advance in 2-minute increments past the 10-minute TTL window while SweepPresence runs on replicaA.
	for i := 0; i < 6; i++ {
		advance(2 * time.Minute)
		replicaA.SweepPresence(ctx, clientsFn)
	}
	// Total elapsed time: 13 minutes (> 10m TTL).
	// The abandoned key must have expired from PresenceStore, while live connected Alice remains "away" in PresenceStore.
	items, err := replicaB.WorkspacePresence(ctx, nil, bobUser, "ws-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].UserID != "alice" || items[0].State != "away" {
		t.Fatalf("after 13m: want only connected alice (away) in store, got %#v", items)
	}

	// Disconnect Alice and advance past the 30-second offline grace window.
	clientsFn = func() []domain.Client { return nil }
	replicaA.DisconnectPresence(clientsFn, pAlice)
	advance(31 * time.Second)
	replicaA.SweepPresence(ctx, clientsFn)

	itemsAfterDisconnect, err := replicaB.WorkspacePresence(ctx, nil, bobUser, "ws-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(itemsAfterDisconnect) != 0 {
		t.Fatalf("after disconnect + grace: want 0 presence items, got %#v", itemsAfterDisconnect)
	}
}

func TestProfileUpdatedBroadcastIsolationAndFlagIndependence(t *testing.T) {
	aliceToken := strings.Repeat("a", 64)
	bobToken := strings.Repeat("b", 64)
	carolToken := strings.Repeat("c", 64)

	identity := &testIdentity{sessions: map[string]httpx.User{
		aliceToken: {ID: "alice", DisplayName: "Alice", Kind: "human"},
		bobToken:   {ID: "bob", DisplayName: "Bob", Kind: "human"},
		carolToken: {ID: "carol", DisplayName: "Carol", Kind: "human"},
	}}
	// presenceEnabled = false proves profile.updated is independent of im.presence.publish.
	access := &workspacePresenceAccess{
		wsAllowed:       map[string]bool{"alice": true, "bob": true},
		sharedMembers:   []string{"alice", "bob"},
		presenceEnabled: false,
	}

	h := &Hub{
		Identity: identity,
		Chat:     access,
		Origin:   "https://teamie.example",
	}
	server := httptest.NewServer(h.Routes())
	defer server.Close()
	wsURL := "ws" + strings.TrimPrefix(server.URL, "http") + "/api/v1/ws"

	connect := func(token string) *websocket.Conn {
		t.Helper()
		headers := http.Header{"Origin": {h.Origin}, "Cookie": {httpx.CookieName + "=" + token}}
		c, _, err := websocket.DefaultDialer.Dial(wsURL, headers)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = c.Close() })
		for _, kind := range []string{"ready", "sync.required"} {
			var v map[string]any
			if err = c.ReadJSON(&v); err != nil || v["type"] != kind {
				t.Fatalf("handshake event = %#v, err = %v", v, err)
			}
		}
		return c
	}

	aliceWS := connect(aliceToken)
	bobWS := connect(bobToken)
	carolWS := connect(carolToken)

	// 1. Broadcast populated avatarVersion + status.
	h.deliver(context.Background(), domain.Event{
		Type:          "profile.updated",
		UserID:        "alice",
		DisplayName:   "Alice Updated",
		AvatarVersion: "0123456789abcdef",
		Status: &domain.ProfileStatus{
			Emoji:        "💻",
			Text:         "Deep work",
			Availability: "dnd",
		},
	})

	for name, conn := range map[string]*websocket.Conn{"alice": aliceWS, "bob": bobWS} {
		_ = conn.SetReadDeadline(time.Now().Add(time.Second))
		var ev map[string]any
		if err := conn.ReadJSON(&ev); err != nil {
			t.Fatalf("%s read profile.updated: %v", name, err)
		}
		if ev["type"] != "profile.updated" || ev["userId"] != "alice" || ev["displayName"] != "Alice Updated" || ev["avatarVersion"] != "0123456789abcdef" {
			t.Fatalf("%s frame = %#v", name, ev)
		}
		st, ok := ev["status"].(map[string]any)
		if !ok || st["emoji"] != "💻" || st["text"] != "Deep work" || st["availability"] != "dnd" {
			t.Fatalf("%s status = %#v", name, ev["status"])
		}
	}

	// Outsider Carol must NOT receive Alice's profile update.
	_ = carolWS.SetReadDeadline(time.Now().Add(80 * time.Millisecond))
	var outsider map[string]any
	if err := carolWS.ReadJSON(&outsider); err == nil {
		t.Fatalf("outsider received profile.updated: %#v", outsider)
	}

	// 2. Broadcast cleared avatar ("") and cleared status (nil) -> avatarVersion must still serialize as "".
	h.deliver(context.Background(), domain.Event{
		Type:          "profile.updated",
		UserID:        "alice",
		DisplayName:   "Alice Updated",
		AvatarVersion: "",
		Status:        nil,
	})
	_ = bobWS.SetReadDeadline(time.Now().Add(time.Second))
	var cleared map[string]any
	if err := bobWS.ReadJSON(&cleared); err != nil {
		t.Fatalf("bob read cleared profile.updated: %v", err)
	}
	av, hasAv := cleared["avatarVersion"]
	if !hasAv || av != "" {
		t.Fatalf("expected explicit empty avatarVersion, got %#v", cleared)
	}
	if _, hasStatus := cleared["status"]; hasStatus {
		t.Fatalf("expected nil status omitted, got %#v", cleared)
	}
}
