package redisinfra

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
	"teamie/pkg/httpx"
	"teamie/services/realtime/internal/domain"
)

type fakeRESP2Server struct {
	ln       net.Listener
	mu       sync.Mutex
	kv       map[string]string
	subs     map[net.Conn]string
	subCount atomic.Int32
	subCh    chan net.Conn
	closed   chan struct{}
}

func startFakeRESP2Server(t *testing.T) *fakeRESP2Server {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen fake resp2: %v", err)
	}
	s := &fakeRESP2Server{
		ln:     ln,
		kv:     map[string]string{},
		subs:   map[net.Conn]string{},
		subCh:  make(chan net.Conn, 8),
		closed: make(chan struct{}),
	}
	go s.acceptLoop()
	t.Cleanup(func() {
		close(s.closed)
		_ = ln.Close()
		s.mu.Lock()
		for c := range s.subs {
			_ = c.Close()
		}
		s.mu.Unlock()
	})
	return s
}

func (s *fakeRESP2Server) addr() string { return s.ln.Addr().String() }

func (s *fakeRESP2Server) acceptLoop() {
	for {
		conn, err := s.ln.Accept()
		if err != nil {
			return
		}
		go s.handleConn(conn)
	}
}

func readRESPArray(r *bufio.Reader) ([]string, error) {
	line, err := r.ReadString('\n')
	if err != nil {
		return nil, err
	}
	line = strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
	if len(line) == 0 || line[0] != '*' {
		return nil, fmt.Errorf("unexpected resp line %q", line)
	}
	n, err := strconv.Atoi(line[1:])
	if err != nil {
		return nil, err
	}
	args := make([]string, 0, n)
	for i := 0; i < n; i++ {
		hdr, err := r.ReadString('\n')
		if err != nil {
			return nil, err
		}
		hdr = strings.TrimSuffix(strings.TrimSuffix(hdr, "\n"), "\r")
		if len(hdr) == 0 || hdr[0] != '$' {
			return nil, fmt.Errorf("unexpected bulk hdr %q", hdr)
		}
		size, err := strconv.Atoi(hdr[1:])
		if err != nil {
			return nil, err
		}
		buf := make([]byte, size+2)
		if _, err := io.ReadFull(r, buf); err != nil {
			return nil, err
		}
		args = append(args, string(buf[:size]))
	}
	return args, nil
}

func writeBulk(w io.Writer, s string) {
	_, _ = fmt.Fprintf(w, "$%d\r\n%s\r\n", len(s), s)
}

func (s *fakeRESP2Server) handleConn(conn net.Conn) {
	defer func() {
		s.mu.Lock()
		delete(s.subs, conn)
		s.mu.Unlock()
		_ = conn.Close()
	}()
	r := bufio.NewReader(conn)
	for {
		args, err := readRESPArray(r)
		if err != nil || len(args) == 0 {
			return
		}
		cmd := strings.ToUpper(args[0])
		switch cmd {
		case "PING":
			s.mu.Lock()
			_, isSub := s.subs[conn]
			s.mu.Unlock()
			if isSub {
				_, _ = io.WriteString(conn, "*2\r\n$4\r\npong\r\n$0\r\n\r\n")
			} else {
				_, _ = io.WriteString(conn, "+PONG\r\n")
			}
		case "HELLO":
			_, _ = io.WriteString(conn, "*4\r\n$6\r\nserver\r\n$5\r\nredis\r\n$5\r\nproto\r\n:2\r\n")
		case "CLIENT":
			_, _ = io.WriteString(conn, "+OK\r\n")
		case "SUBSCRIBE":
			if len(args) < 2 {
				continue
			}
			ch := args[1]
			s.mu.Lock()
			s.subs[conn] = ch
			_, _ = io.WriteString(conn, "*3\r\n$9\r\nsubscribe\r\n")
			writeBulk(conn, ch)
			_, _ = io.WriteString(conn, ":1\r\n")
			s.mu.Unlock()
			s.subCount.Add(1)
			select {
			case s.subCh <- conn:
			default:
			}
		case "UNSUBSCRIBE":
			ch := ""
			if len(args) > 1 {
				ch = args[1]
			}
			s.mu.Lock()
			delete(s.subs, conn)
			_, _ = io.WriteString(conn, "*3\r\n$11\r\nunsubscribe\r\n")
			writeBulk(conn, ch)
			_, _ = io.WriteString(conn, ":0\r\n")
			s.mu.Unlock()
		case "SET":
			if len(args) >= 3 {
				s.mu.Lock()
				s.kv[args[1]] = args[2]
				s.mu.Unlock()
			}
			_, _ = io.WriteString(conn, "+OK\r\n")
		case "DEL":
			deleted := 0
			s.mu.Lock()
			for _, k := range args[1:] {
				if _, ok := s.kv[k]; ok {
					delete(s.kv, k)
					deleted++
				}
			}
			s.mu.Unlock()
			_, _ = fmt.Fprintf(conn, ":%d\r\n", deleted)
		case "MGET":
			s.mu.Lock()
			_, _ = fmt.Fprintf(conn, "*%d\r\n", len(args)-1)
			for _, k := range args[1:] {
				if v, ok := s.kv[k]; ok {
					writeBulk(conn, v)
				} else {
					_, _ = io.WriteString(conn, "$-1\r\n")
				}
			}
			s.mu.Unlock()
		case "PUBLISH":
			if len(args) >= 3 {
				delivered := s.publish(args[1], args[2])
				_, _ = fmt.Fprintf(conn, ":%d\r\n", delivered)
			} else {
				_, _ = io.WriteString(conn, ":0\r\n")
			}
		default:
			_, _ = io.WriteString(conn, "+OK\r\n")
		}
	}
}

func (s *fakeRESP2Server) publish(channel, payload string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	delivered := 0
	for conn, ch := range s.subs {
		if ch != channel {
			continue
		}
		_, _ = io.WriteString(conn, "*3\r\n$7\r\nmessage\r\n")
		writeBulk(conn, channel)
		writeBulk(conn, payload)
		delivered++
	}
	return delivered
}

func (s *fakeRESP2Server) waitSubscribe(t *testing.T) net.Conn {
	t.Helper()
	select {
	case conn := <-s.subCh:
		return conn
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for SUBSCRIBE")
		return nil
	}
}

type recordingDeliverer struct {
	mu    sync.Mutex
	hints []domain.Hint
	ch    chan domain.Hint
}

func (d *recordingDeliverer) Deliver(_ context.Context, _ []domain.Client, hint domain.Hint) {
	d.mu.Lock()
	d.hints = append(d.hints, hint)
	d.mu.Unlock()
	d.ch <- hint
}

func TestRunSubscriber_NilClientNoOp(t *testing.T) {
	closed := false
	RunSubscriber(context.Background(), nil, &recordingDeliverer{ch: make(chan domain.Hint, 1)}, nil, func() {
		closed = true
	})
	if closed {
		t.Fatal("nil client should return immediately without calling closeAll")
	}
}

func TestRunSubscriber_DeliversValidHintsFiltersInvalidAndReconnects(t *testing.T) {
	srv := startFakeRESP2Server(t)
	rdb := redis.NewClient(&redis.Options{
		Addr:     srv.addr(),
		Protocol: 2,
	})
	t.Cleanup(func() { _ = rdb.Close() })

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	deliverer := &recordingDeliverer{ch: make(chan domain.Hint, 16)}
	var closeAllCalls atomic.Int32
	done := make(chan struct{})
	go func() {
		defer close(done)
		RunSubscriber(ctx, rdb, deliverer, func() []domain.Client { return nil }, func() {
			closeAllCalls.Add(1)
		})
	}()

	firstSubConn := srv.waitSubscribe(t)

	// Invalid JSON and unknown hint types are dropped silently.
	srv.publish(domain.HintChannel, "{not-valid-json")
	srv.publish(domain.HintChannel, `{"type":"push.message","conversationId":"c1"}`)

	validTypes := []string{
		"sync.required",
		"typing",
		"receipts.changed",
		"presence",
		"announcement.published",
		"profile.updated",
	}
	for _, typ := range validTypes {
		raw, _ := json.Marshal(domain.Hint{Type: typ, ConversationID: "c1", UserID: "u1"})
		srv.publish(domain.HintChannel, string(raw))
	}

	got := make([]string, 0, len(validTypes))
	deadline := time.After(3 * time.Second)
	for len(got) < len(validTypes) {
		select {
		case h := <-deliverer.ch:
			got = append(got, h.Type)
		case <-deadline:
			t.Fatalf("received %d/%d hints (%v) before timeout", len(got), len(validTypes), got)
		}
	}
	for i, want := range validTypes {
		if got[i] != want {
			t.Fatalf("hint[%d] = %q, want %q (all=%v)", i, got[i], want, got)
		}
	}

	// Simulate an abrupt Redis TCP disconnect; subscriber reconnects and delivers new hints.
	_ = firstSubConn.Close()
	srv.waitSubscribe(t)
	if err := (RedisBus{Client: rdb}).Publish(ctx, domain.HintChannel, []byte(`{"type":"sync.required","conversationId":"c-after-reconnect"}`)); err != nil {
		t.Fatalf("publish after reconnect: %v", err)
	}
	select {
	case h := <-deliverer.ch:
		if h.Type != "sync.required" || h.ConversationID != "c-after-reconnect" {
			t.Fatalf("unexpected post-reconnect hint: %+v", h)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for hint after Redis reconnect")
	}

	// Context cancellation stops RunSubscriber and invokes closeAll.
	cancel()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("RunSubscriber did not exit after context cancellation")
	}
	if closeAllCalls.Load() != 1 {
		t.Fatalf("closeAll called %d times, want 1", closeAllCalls.Load())
	}
}

func TestRedisPresenceStore_SaveGetAndDelete(t *testing.T) {
	srv := startFakeRESP2Server(t)
	rdb := redis.NewClient(&redis.Options{
		Addr:     srv.addr(),
		Protocol: 2,
	})
	t.Cleanup(func() { _ = rdb.Close() })

	store := RedisPresenceStore{Client: rdb}
	ctx := context.Background()

	if err := store.SaveUserPresence(ctx, "u1", "online", 0); err != nil {
		t.Fatalf("SaveUserPresence online: %v", err)
	}
	if err := store.SaveUserPresence(ctx, "u2", "away", 2*time.Minute); err != nil {
		t.Fatalf("SaveUserPresence away: %v", err)
	}
	if err := store.SaveUserPresence(ctx, "u3", "bogus", time.Minute); err != nil {
		t.Fatalf("SaveUserPresence bogus: %v", err)
	}

	got, err := store.GetUsersPresence(ctx, []string{"u1", "u2", "u3", "u4"})
	if err != nil {
		t.Fatalf("GetUsersPresence: %v", err)
	}
	if len(got) != 2 || got["u1"] != "online" || got["u2"] != "away" {
		t.Fatalf("GetUsersPresence = %+v, want {u1:online, u2:away}", got)
	}

	if err := store.SaveUserPresence(ctx, "u1", "offline", 0); err != nil {
		t.Fatalf("SaveUserPresence offline: %v", err)
	}
	got, err = store.GetUsersPresence(ctx, []string{"u1", "u2"})
	if err != nil {
		t.Fatalf("GetUsersPresence after offline: %v", err)
	}
	if len(got) != 1 || got["u2"] != "away" {
		t.Fatalf("GetUsersPresence after offline = %+v, want {u2:away}", got)
	}
}

func TestFlagsProvider_DefaultsAndFile(t *testing.T) {
	nilProvider := FlagsProvider{}
	if !nilProvider.TypingPublishEnabled() || !nilProvider.PresencePublishEnabled() || !nilProvider.ReadReceiptsViewEnabled() {
		t.Fatal("nil FlagsProvider should default to enabled")
	}

	path := filepath.Join(t.TempDir(), "flags.json")
	if err := os.WriteFile(path, []byte(`{"revision":"t1","flags":{"im.typing.publish":false,"im.presence.publish":true,"im.read_receipts.view":false}}`), 0o600); err != nil {
		t.Fatalf("write flags: %v", err)
	}
	fp := FlagsProvider{Flags: &httpx.Flags{Path: path}}
	if fp.TypingPublishEnabled() {
		t.Fatal("expected im.typing.publish=false")
	}
	if !fp.PresencePublishEnabled() {
		t.Fatal("expected im.presence.publish=true")
	}
	if fp.ReadReceiptsViewEnabled() {
		t.Fatal("expected im.read_receipts.view=false")
	}
}
