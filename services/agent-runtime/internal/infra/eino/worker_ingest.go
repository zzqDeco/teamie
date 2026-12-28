package eino

import (
	"context"
	"go.uber.org/zap"
	"net/http"
	"teamie/pkg/observability"
	"teamie/services/agent-runtime/internal/domain"
	"time"
)

func (e *Engine) ingest(ctx context.Context, imc *IM, l *Lease) (committed []Input, failure error) {
	return e.ingestWithPresenceAndAuth(ctx, imc, leaseOrNil(l), nil, nil)
}

func leaseOrNil(l *Lease) *Lease { return l }

func (e *Engine) ingestWithPresence(ctx context.Context, imc *IM, l *Lease, presence *conversationPresenceState) (committed []Input, failure error) {
	return e.ingestWithPresenceAndAuth(ctx, imc, l, presence, nil)
}

func (e *Engine) resolveBroadcastAddressed(ctx context.Context, imc *IM, l *Lease, authorize func(context.Context) error, m *Message) (bool, error) {
	if m == nil {
		return false, nil
	}
	addressed := domain.HasAllBroadcastTo(m.Mentions, l.AgentID)
	if domain.HasHereBroadcast(m.Mentions) {
		if authorize != nil {
			if err := authorize(ctx); err != nil {
				return false, err
			}
		}
		if err := e.Store.CheckLease(ctx, l); err != nil {
			return false, err
		}
		hereAddressed, err := imc.HereMentionAddressed(ctx, m.ID)
		if err != nil {
			return false, err
		}
		if hereAddressed {
			addressed = true
		}
	}
	return addressed, nil
}

func (e *Engine) ingestWithPresenceAndAuth(ctx context.Context, imc *IM, l *Lease, presence *conversationPresenceState, authorize func(context.Context) error) (committed []Input, failure error) {
	ctx, operation := observability.Begin(ctx, "agent-input-ingest", zap.String("custom.agent.id", l.AgentID))
	defer func() { operation.EndQuiet(failure) }()
	cursor, err := e.Store.Cursor(ctx, l)
	if err != nil {
		return nil, err
	}
	var page struct {
		Events []struct {
			ID             string   `json:"id"`
			Type           string   `json:"type"`
			WorkspaceID    string   `json:"workspaceId"`
			ConversationID string   `json:"conversationId"`
			Message        *Message `json:"message"`
		} `json:"events"`
		Cursor  string `json:"cursor"`
		HasMore bool   `json:"hasMore"`
	}
	if err = imc.Call(ctx, http.MethodGet, "/api/v1/sync?limit=32&cursor="+cursor, nil, &page); err != nil {
		return nil, err
	}
	inputs := []Input{}
	var bootstrap *Bootstrap
	ensureBootstrap := func() (*Bootstrap, error) {
		if bootstrap != nil {
			return bootstrap, nil
		}
		b, bErr := imc.Bootstrap(ctx)
		if bErr != nil {
			return nil, bErr
		}
		bootstrap = b
		return bootstrap, nil
	}
	activeConvID := ""
	if presence != nil {
		activeConvID = presence.ActiveConversationID()
	}
	type pendingUnread struct {
		workspaceID        string
		conv               Conversation
		message            *Message
		broadcastAddressed bool
	}
	var pendingUnreads []pendingUnread
	for _, event := range page.Events {
		m := event.Message
		if event.Type != "message.created" || m == nil || m.SenderID == l.AgentID || m.RetractedAt != nil || (m.Body == "" && len(m.Attachments) == 0 && m.Forwarded == nil && m.ForwardedBundle == nil) {
			continue
		}
		broadcastAddressed, bcastErr := e.resolveBroadcastAddressed(ctx, imc, l, authorize, m)
		if bcastErr != nil {
			return nil, bcastErr
		}
		if presence != nil && event.ConversationID != activeConvID {
			b, bErr := ensureBootstrap()
			if bErr != nil {
				return nil, bErr
			}
			var convMeta *Conversation
			for i := range b.Conversations {
				if b.Conversations[i].ID == event.ConversationID {
					convMeta = &b.Conversations[i]
					break
				}
			}
			ws := event.WorkspaceID
			if convMeta != nil && ws == "" {
				ws = convMeta.WorkspaceID
			}
			if convMeta != nil && ws != "" {
				pendingUnreads = append(pendingUnreads, pendingUnread{
					workspaceID:        ws,
					conv:               *convMeta,
					message:            m,
					broadcastAddressed: broadcastAddressed,
				})
			}
			continue
		}
		ws := event.WorkspaceID
		if ws == "" {
			b, bErr := ensureBootstrap()
			if bErr != nil {
				return nil, bErr
			}
			for _, c := range b.Conversations {
				if c.ID == event.ConversationID {
					ws = c.WorkspaceID
					break
				}
			}
		}
		inputs = append(inputs, Input{
			EventID:            event.ID,
			WorkspaceID:        ws,
			ConversationID:     event.ConversationID,
			MessageID:          m.ID,
			SenderID:           m.SenderID,
			SenderName:         m.SenderName,
			SenderKind:         m.SenderKind,
			Body:               m.Body,
			Attachments:        m.Attachments,
			Mentions:           m.Mentions,
			ReplyToID:          m.ReplyToID,
			Forwarded:          m.Forwarded,
			ForwardedBundle:    m.ForwardedBundle,
			BroadcastAddressed: broadcastAddressed,
			Seq:                m.Seq,
			CreatedAt:          m.CreatedAt,
		})
	}
	now := time.Now().UTC()
	cursorAdvanced := page.Cursor != "" && page.Cursor != cursor
	unreadUpdated := false
	if presence != nil {
		if bootstrap == nil && presence.HasTrackedState() && (len(page.Events) > 0 || cursorAdvanced || presence.ShouldReconcileIdle(now, 30*time.Second)) {
			if _, bErr := ensureBootstrap(); bErr != nil {
				return nil, bErr
			}
		}
		if bootstrap != nil {
			unreadUpdated = presence.ReconcileUnread(bootstrap.Conversations)
			presence.MarkReconciled(now)
			for _, u := range pendingUnreads {
				presence.RecordUnread(u.workspaceID, u.conv, u.message, l.AgentID, now, u.broadcastAddressed)
				unreadUpdated = true
			}
		}
	}
	if unreadUpdated {
		if err = presence.Persist(ctx, e.Store, l); err != nil {
			return nil, err
		}
	}
	if len(inputs) == 0 && !cursorAdvanced {
		if err = e.Store.CheckLease(ctx, l); err != nil {
			return nil, err
		}
		return inputs, nil
	}
	if err = e.Store.Ingest(ctx, l, page.Cursor, inputs); err != nil {
		return nil, err
	}
	for _, input := range inputs {
		observability.L(ctx).Info("Agent input persisted", zap.String("event.action", "agent-input-persisted"), zap.String("custom.agent.id", l.AgentID), zap.String("custom.input.event_id", input.EventID), zap.String("custom.im.message_id", input.MessageID), zap.String("custom.im.conversation_id", input.ConversationID))
	}
	return inputs, nil
}
