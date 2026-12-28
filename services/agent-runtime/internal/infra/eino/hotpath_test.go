package eino

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	"github.com/google/uuid"
)

func TestMeasureContextWithDeferredMatchesRequestUnmarshalBitForBit(t *testing.T) {
	msgs := []*schema.AgenticMessage{
		schema.SystemAgenticMessage("System prompt"),
		schema.UserAgenticMessage("Hello world"),
		{
			Role: schema.AgenticRoleTypeAssistant,
			ContentBlocks: []*schema.ContentBlock{
				schema.NewContentBlock(&schema.Reasoning{Text: "step 1"}),
				schema.NewContentBlock(&schema.AssistantGenText{Text: "Thinking..."}),
			},
		},
	}
	tools := []*schema.ToolInfo{
		{Name: "im_send_message", Desc: "Send message to IM"},
	}
	deferred := []*schema.ToolInfo{
		{Name: "mcp__board__move", Desc: "Make a board move"},
	}
	output := 1024
	opts := &model.Options{
		MaxTokens:         &output,
		Tools:             tools,
		DeferredTools:     deferred,
		AgenticToolChoice: &schema.AgenticToolChoice{Type: schema.ToolChoiceAllowed},
	}
	req, err := agenticRequest(msgs, opts, true, 4096)
	if err != nil {
		t.Fatalf("agenticRequest: %v", err)
	}
	want, err := measureContextRequest(req)
	if err != nil {
		t.Fatalf("measureContextRequest: %v", err)
	}
	got, err := measureContextWithDeferred(msgs, tools, deferred, output, true, 4096)
	if err != nil {
		t.Fatalf("measureContextWithDeferred: %v", err)
	}
	if got != want {
		t.Fatalf("measurement mismatch: got %+v want %+v", got, want)
	}

	// Verify longContextTail v7 fast path matches exact measureContext cut index.
	units := make([][]*schema.AgenticMessage, 0, 12)
	for i := 0; i < 12; i++ {
		units = append(units, []*schema.AgenticMessage{
			schema.UserAgenticMessage(fmt.Sprintf("unit %d %s", i, strings.Repeat("a", 80))),
		})
	}
	p := &ContextPipeline{cfg: ContextPipelineConfig{Budget: ContextBudgetSnapshot{Version: 7, OutputReserveTokens: 512}}}
	limit := 180
	gotIdx, _ := p.longContextTail(units, limit)
	wantIdx := len(units) - 1
	for i := len(units) - 1; i >= 0; i-- {
		m, mErr := p.cfg.Budget.measureContext(flattenContextUnits(units[i:]), nil, 512, false)
		if mErr == nil && m.EstimatedTokens <= limit {
			wantIdx = i
		} else if i < len(units)-1 {
			break
		}
	}
	if gotIdx != wantIdx {
		t.Fatalf("longContextTail v7 cut index mismatch: got %d want %d", gotIdx, wantIdx)
	}
}

func TestIdleIngestSkipsBootstrapWhenNoEventsOrTrackedPresence(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	agentID := uuid.NewString()
	lease, err := s.Acquire(ctx, agentID, "idle-owner")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Release(ctx, lease)

	var bootstrapCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/sync":
			_ = json.NewEncoder(w).Encode(map[string]any{"events": []any{}, "cursor": "0", "hasMore": false})
		case "/api/v1/bootstrap":
			bootstrapCalls.Add(1)
			_ = json.NewEncoder(w).Encode(Bootstrap{Conversations: []Conversation{}, SyncCursor: "0"})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	e := &Engine{Store: s, Identity: &fixtureIdentity{}}
	imc := &IM{BaseURL: srv.URL, ServiceKey: "k", AgentID: agentID, Identity: e.Identity}
	presence := newConversationPresenceState(time.Minute, nil)

	for i := 0; i < 3; i++ {
		inputs, ingestErr := e.ingestWithPresence(ctx, imc, lease, presence)
		if ingestErr != nil {
			t.Fatalf("idle ingest %d: %v", i, ingestErr)
		}
		if len(inputs) != 0 {
			t.Fatalf("expected 0 inputs, got %d", len(inputs))
		}
	}
	if got := bootstrapCalls.Load(); got != 0 {
		t.Fatalf("expected 0 /api/v1/bootstrap calls for idle agent with no tracked presence, got %d", got)
	}
}
