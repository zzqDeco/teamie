package redisinfra

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	goredis "github.com/redis/go-redis/v9"
	"teamie/services/push/internal/domain"
)

type memClaimer struct {
	mu      sync.Mutex
	claimed map[string]bool
}

func (c *memClaimer) ClaimMessage(_ context.Context, messageID string, _ time.Duration) (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.claimed[messageID] {
		return false, nil
	}
	c.claimed[messageID] = true
	return true, nil
}

type countingHandler struct {
	count atomic.Int32
}

func (h *countingHandler) HandleMessageHint(_ context.Context, _ domain.PushMessageHint) error {
	h.count.Add(1)
	return nil
}

func TestDispatchClaimedHint_SingleActiveWinnerAcrossConcurrentSlots(t *testing.T) {
	claimer := &memClaimer{claimed: map[string]bool{}}
	handler := &countingHandler{}
	hint := domain.PushMessageHint{
		Type:           "push.message",
		WorkspaceID:    "w1",
		ConversationID: "c1",
		MessageID:      "m-overlap-1",
		SenderID:       "uSender",
		UserIDs:        []string{"u1", "u2"},
	}

	const slots = 16
	var wg sync.WaitGroup
	var winners atomic.Int32
	for i := 0; i < slots; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			claimed, err := DispatchClaimedHint(context.Background(), claimer, handler, hint)
			if err != nil {
				t.Errorf("unexpected error: %v", err)
			}
			if claimed {
				winners.Add(1)
			}
		}()
	}
	wg.Wait()

	if winners.Load() != 1 || handler.count.Load() != 1 {
		t.Fatalf("expected exactly 1 claimed delivery across %d overlapping slots, got winners=%d deliveries=%d",
			slots, winners.Load(), handler.count.Load())
	}

	// Distinct message ID is claimed independently.
	hint2 := hint
	hint2.MessageID = "m-overlap-2"
	claimed, err := DispatchClaimedHint(context.Background(), claimer, handler, hint2)
	if err != nil || !claimed || handler.count.Load() != 2 {
		t.Fatalf("expected second distinct message claimed, got claimed=%v count=%d err=%v", claimed, handler.count.Load(), err)
	}
}

type fakePushRESP2Server struct {
	ln    net.Listener
	mu    sync.Mutex
	keys  map[string]string
	subs  map[net.Conn]string
	subCh chan net.Conn
}

func startFakePushRESP2Server(t *testing.T) *fakePushRESP2Server {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen fake resp2: %v", err)
	}
	s := &fakePushRESP2Server{
		ln:    ln,
		keys:  map[string]string{},
		subs:  map[net.Conn]string{},
		subCh: make(chan net.Conn, 4),
	}
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go s.handleConn(conn)
		}
	}()
	t.Cleanup(func() {
		_ = ln.Close()
		s.mu.Lock()
		for c := range s.subs {
			_ = c.Close()
		}
		s.mu.Unlock()
	})
	return s
}

func readPushRESPArray(r *bufio.Reader) ([]string, error) {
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

func writePushBulk(w io.Writer, s string) {
	_, _ = fmt.Fprintf(w, "$%d\r\n%s\r\n", len(s), s)
}

func (s *fakePushRESP2Server) handleConn(conn net.Conn) {
	defer func() {
		s.mu.Lock()
		delete(s.subs, conn)
		s.mu.Unlock()
		_ = conn.Close()
	}()
	r := bufio.NewReader(conn)
	for {
		args, err := readPushRESPArray(r)
		if err != nil || len(args) == 0 {
			return
		}
		switch strings.ToUpper(args[0]) {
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
			writePushBulk(conn, ch)
			_, _ = io.WriteString(conn, ":1\r\n")
			s.mu.Unlock()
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
			writePushBulk(conn, ch)
			_, _ = io.WriteString(conn, ":0\r\n")
			s.mu.Unlock()
		case "SET":
			if len(args) < 3 {
				_, _ = io.WriteString(conn, "-ERR wrong number of arguments\r\n")
				continue
			}
			nx := false
			for _, tok := range args[3:] {
				if strings.EqualFold(tok, "NX") {
					nx = true
				}
			}
			s.mu.Lock()
			_, exists := s.keys[args[1]]
			if nx && exists {
				s.mu.Unlock()
				_, _ = io.WriteString(conn, "$-1\r\n")
				continue
			}
			s.keys[args[1]] = args[2]
			s.mu.Unlock()
			_, _ = io.WriteString(conn, "+OK\r\n")
		default:
			_, _ = io.WriteString(conn, "+OK\r\n")
		}
	}
}

func (s *fakePushRESP2Server) publish(channel, payload string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for conn, ch := range s.subs {
		if ch != channel {
			continue
		}
		_, _ = io.WriteString(conn, "*3\r\n$7\r\nmessage\r\n")
		writePushBulk(conn, channel)
		writePushBulk(conn, payload)
	}
}

type channelHintHandler struct {
	got     chan domain.PushMessageHint
	blockOn string
	started chan struct{}
	release chan struct{}
	done    atomic.Bool
}

func (h *channelHintHandler) HandleMessageHint(_ context.Context, hint domain.PushMessageHint) error {
	if h.blockOn != "" && hint.MessageID == h.blockOn {
		close(h.started)
		<-h.release
		h.done.Store(true)
	}
	h.got <- hint
	return nil
}

func TestRunSubscriber_NilArgsNoOp(t *testing.T) {
	RunSubscriber(context.Background(), nil, &countingHandler{})
	rdb := goredis.NewClient(&goredis.Options{Addr: "127.0.0.1:1", Protocol: 2})
	t.Cleanup(func() { _ = rdb.Close() })
	RunSubscriber(context.Background(), rdb, nil)
}

func TestRunSubscriber_ClaimsDispatchesDeduplicatesAndDrainsOnCancel(t *testing.T) {
	srv := startFakePushRESP2Server(t)
	rdb := goredis.NewClient(&goredis.Options{
		Addr:     srv.ln.Addr().String(),
		Protocol: 2,
	})
	t.Cleanup(func() { _ = rdb.Close() })

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	handler := &channelHintHandler{
		got:     make(chan domain.PushMessageHint, 8),
		blockOn: "m-sub-drain",
		started: make(chan struct{}),
		release: make(chan struct{}),
	}

	subDone := make(chan struct{})
	go func() {
		defer close(subDone)
		RunSubscriber(ctx, rdb, handler)
	}()

	select {
	case <-srv.subCh:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for push subscriber SUBSCRIBE")
	}

	// Malformed JSON and unrelated hint types are ignored.
	srv.publish(domain.HintChannel, "{bad-json")
	srv.publish(domain.HintChannel, `{"type":"sync.required","conversationId":"c1"}`)

	publishHint := func(id string) {
		raw, _ := json.Marshal(domain.PushMessageHint{
			Type:           "push.message",
			WorkspaceID:    "w1",
			ConversationID: "c1",
			MessageID:      id,
			SenderID:       "uSender",
			UserIDs:        []string{"u1"},
		})
		srv.publish(domain.HintChannel, string(raw))
	}

	// Publish m-sub-1 twice; Redis SET NX claim must allow only one delivery.
	publishHint("m-sub-1")
	select {
	case h := <-handler.got:
		if h.MessageID != "m-sub-1" {
			t.Fatalf("first message = %q, want m-sub-1", h.MessageID)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for first push hint")
	}
	publishHint("m-sub-1")

	// Publish a blocking hint and cancel ctx while it is in-flight to verify graceful drain.
	publishHint("m-sub-drain")
	select {
	case <-handler.started:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for in-flight handler start")
	}

	cancel()
	select {
	case <-subDone:
		t.Fatal("RunSubscriber returned before in-flight delivery completed")
	case <-time.After(50 * time.Millisecond):
	}

	close(handler.release)
	select {
	case <-subDone:
	case <-time.After(3 * time.Second):
		t.Fatal("RunSubscriber did not exit after releasing in-flight delivery")
	}
	if !handler.done.Load() {
		t.Fatal("expected in-flight delivery to complete before shutdown")
	}

	// Verify duplicate m-sub-1 never produced a third delivery.
	gotDrain := false
	for len(handler.got) > 0 {
		h := <-handler.got
		if h.MessageID == "m-sub-drain" {
			gotDrain = true
		} else {
			t.Fatalf("unexpected extra delivery for %q", h.MessageID)
		}
	}
	if !gotDrain {
		t.Fatal("missing delivery record for m-sub-drain")
	}
}
