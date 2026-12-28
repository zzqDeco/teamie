package eino

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"go.uber.org/zap"
	"sort"
	"sync"
	"teamie/pkg/observability"
	"teamie/services/agent-runtime/internal/domain"
	"time"
)

// UnreadConversationSummary describes unread activity in a non-active conversation.
type UnreadConversationSummary struct {
	WorkspaceID    string `json:"workspaceId"`
	ConversationID string `json:"conversationId"`
	Name           string `json:"name,omitempty"`
	Type           string `json:"type,omitempty"`
	UnreadCount    int    `json:"unreadCount"`
	MentionCount   int    `json:"mentionCount,omitempty"`
	LastSeq        int64  `json:"lastSeq,omitempty"`
}

// UnreadDigestBody is the JSON payload stored in Input.Body for TEAMIE_UNREAD_DIGEST inputs.
type UnreadDigestBody struct {
	ActiveConversationID string                      `json:"activeConversationId"`
	UnreadConversations  []UnreadConversationSummary `json:"unreadConversations"`
}

type presenceInitSnapshot struct {
	WorkspaceID         string `json:"workspaceId,omitempty"`
	ConversationID      string `json:"conversationId,omitempty"`
	ConvType            string `json:"convType,omitempty"`
	MarketplaceDisabled bool   `json:"marketplaceDisabled,omitempty"`
}

type persistedUnreadEntry struct {
	WorkspaceID    string `json:"workspaceId"`
	ConversationID string `json:"conversationId"`
	Name           string `json:"name,omitempty"`
	ConvType       string `json:"convType,omitempty"`
	UnreadCount    int    `json:"unreadCount"`
	MentionCount   int    `json:"mentionCount,omitempty"`
	LastSeq        int64  `json:"lastSeq,omitempty"`
	Dirty          bool   `json:"dirty,omitempty"`
}

type persistedPresenceCheckpoint struct {
	ActiveWorkspaceID    string                 `json:"activeWorkspaceId,omitempty"`
	ActiveConversationID string                 `json:"activeConversationId,omitempty"`
	ActiveConvType       string                 `json:"activeConvType,omitempty"`
	Unread               []persistedUnreadEntry `json:"unread,omitempty"`
	FirstDirtyAt         string                 `json:"firstDirtyAt,omitempty"`
	LastDigestAt         string                 `json:"lastDigestAt,omitempty"`
}

func presenceCheckpointID(agentID string) string {
	return "presence:" + agentID
}

func (p *conversationPresenceState) Restore(ctx context.Context, store *Store, lease *Lease) error {
	if p == nil || store == nil || store.DB == nil || lease == nil || lease.AgentID == "" {
		return nil
	}
	raw, _, ok, err := store.DB.GetCheckpoint(ctx, presenceCheckpointID(lease.AgentID))
	if err != nil || !ok || len(raw) == 0 {
		return err
	}
	var cp persistedPresenceCheckpoint
	if err := json.Unmarshal(raw, &cp); err != nil {
		return nil
	}
	p.mu.Lock()
	p.activeWorkspaceID = cp.ActiveWorkspaceID
	p.activeConversationID = cp.ActiveConversationID
	p.activeConvType = cp.ActiveConvType
	p.unread = make(map[string]*unreadConversationEntry, len(cp.Unread))
	for _, item := range cp.Unread {
		if !domain.ValidUUID(item.ConversationID) || item.UnreadCount <= 0 {
			continue
		}
		p.unread[item.ConversationID] = &unreadConversationEntry{
			workspaceID:    item.WorkspaceID,
			conversationID: item.ConversationID,
			name:           item.Name,
			convType:       item.ConvType,
			unreadCount:    item.UnreadCount,
			mentionCount:   item.MentionCount,
			lastSeq:        item.LastSeq,
			dirty:          item.Dirty,
		}
	}
	if cp.FirstDirtyAt != "" {
		if t, err := time.Parse(time.RFC3339Nano, cp.FirstDirtyAt); err == nil {
			p.firstDirtyAt = t
		}
	}
	if cp.LastDigestAt != "" {
		if t, err := time.Parse(time.RFC3339Nano, cp.LastDigestAt); err == nil {
			p.lastDigestAt = t
		}
	}
	p.mu.Unlock()
	return nil
}

func (p *conversationPresenceState) Persist(ctx context.Context, store *Store, lease *Lease) error {
	if p == nil || store == nil || store.DB == nil || lease == nil || lease.AgentID == "" {
		return nil
	}
	// Order snapshot creation through the durable write. The state mutex alone
	// cannot prevent an older snapshot from overwriting a newer checkpoint after
	// ingestion has advanced its IM cursor under the same worker lease.
	p.persistMu.Lock()
	defer p.persistMu.Unlock()
	p.mu.Lock()
	cp := persistedPresenceCheckpoint{
		ActiveWorkspaceID:    p.activeWorkspaceID,
		ActiveConversationID: p.activeConversationID,
		ActiveConvType:       p.activeConvType,
		Unread:               make([]persistedUnreadEntry, 0, len(p.unread)),
	}
	for _, entry := range p.unread {
		if entry.unreadCount <= 0 {
			continue
		}
		cp.Unread = append(cp.Unread, persistedUnreadEntry{
			WorkspaceID:    entry.workspaceID,
			ConversationID: entry.conversationID,
			Name:           entry.name,
			ConvType:       entry.convType,
			UnreadCount:    entry.unreadCount,
			MentionCount:   entry.mentionCount,
			LastSeq:        entry.lastSeq,
			Dirty:          entry.dirty,
		})
	}
	sort.Slice(cp.Unread, func(i, j int) bool {
		return cp.Unread[i].ConversationID < cp.Unread[j].ConversationID
	})
	if !p.firstDirtyAt.IsZero() {
		cp.FirstDirtyAt = p.firstDirtyAt.UTC().Format(time.RFC3339Nano)
	}
	if !p.lastDigestAt.IsZero() {
		cp.LastDigestAt = p.lastDigestAt.UTC().Format(time.RFC3339Nano)
	}
	p.mu.Unlock()
	raw, err := json.Marshal(cp)
	if err != nil {
		return err
	}
	return store.DB.SetCheckpoint(ctx, lease, presenceCheckpointID(lease.AgentID), raw, json.RawMessage(`{"version":1}`))
}

type unreadConversationEntry struct {
	workspaceID    string
	conversationID string
	name           string
	convType       string
	unreadCount    int
	mentionCount   int
	lastSeq        int64
	dirty          bool
}

type conversationPresenceState struct {
	persistMu            sync.Mutex
	mu                   sync.Mutex
	activeWorkspaceID    string
	activeConversationID string
	activeConvType       string
	unread               map[string]*unreadConversationEntry
	firstDirtyAt         time.Time
	lastDigestAt         time.Time
	lastReconciledAt     time.Time
	digestInterval       time.Duration
	onChange             func()
}

func newConversationPresenceState(interval time.Duration, onChange func()) *conversationPresenceState {
	if interval <= 0 {
		interval = defaultUnreadDigestInterval
	}
	return &conversationPresenceState{
		unread:         map[string]*unreadConversationEntry{},
		digestInterval: interval,
		onChange:       onChange,
	}
}

func (p *conversationPresenceState) setOnChange(fn func()) {
	if p == nil {
		return
	}
	p.mu.Lock()
	p.onChange = fn
	p.mu.Unlock()
}

func (p *conversationPresenceState) notifyChange() {
	if p == nil {
		return
	}
	p.mu.Lock()
	fn := p.onChange
	p.mu.Unlock()
	if fn != nil {
		fn()
	}
}

func (p *conversationPresenceState) Active() (string, string, string) {
	if p == nil {
		return "", "", ""
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.activeWorkspaceID, p.activeConversationID, p.activeConvType
}

func (p *conversationPresenceState) ActiveConversationID() string {
	_, convID, _ := p.Active()
	return convID
}

func (p *conversationPresenceState) HasTrackedState() bool {
	if p == nil {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.activeConversationID != "" || len(p.unread) > 0
}

func (p *conversationPresenceState) ShouldReconcileIdle(now time.Time, interval time.Duration) bool {
	if p == nil {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.lastReconciledAt.IsZero() || now.Sub(p.lastReconciledAt) >= interval
}

func (p *conversationPresenceState) MarkReconciled(now time.Time) {
	if p == nil {
		return
	}
	p.mu.Lock()
	p.lastReconciledAt = now
	p.mu.Unlock()
}

func (p *conversationPresenceState) Enter(workspaceID, conversationID, convType string) {
	if p == nil {
		return
	}
	p.mu.Lock()
	changed := p.activeWorkspaceID != workspaceID || p.activeConversationID != conversationID || p.activeConvType != convType
	p.activeWorkspaceID = workspaceID
	p.activeConversationID = conversationID
	p.activeConvType = convType
	delete(p.unread, conversationID)
	hasDirty := false
	for _, entry := range p.unread {
		if entry.dirty && entry.unreadCount > 0 {
			hasDirty = true
			break
		}
	}
	if !hasDirty {
		p.firstDirtyAt = time.Time{}
	}
	fn := p.onChange
	p.mu.Unlock()
	if changed && fn != nil {
		fn()
	}
}

func (p *conversationPresenceState) Leave() {
	if p == nil {
		return
	}
	p.mu.Lock()
	changed := p.activeConversationID != "" || p.activeWorkspaceID != "" || p.activeConvType != ""
	p.activeWorkspaceID = ""
	p.activeConversationID = ""
	p.activeConvType = ""
	fn := p.onChange
	p.mu.Unlock()
	if changed && fn != nil {
		fn()
	}
}

func (p *conversationPresenceState) RecordUnread(workspaceID string, conv Conversation, m *Message, agentID string, now time.Time, broadcastAddressed ...bool) {
	if p == nil || m == nil || !domain.ValidUUID(conv.ID) {
		return
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	wsID := workspaceID
	if wsID == "" {
		wsID = conv.WorkspaceID
	}
	resolvedBroadcast := len(broadcastAddressed) > 0 && broadcastAddressed[0]
	mentioned := domain.MentionsAddressAgent(m.Mentions, agentID, resolvedBroadcast)
	p.mu.Lock()
	defer p.mu.Unlock()
	entry, ok := p.unread[conv.ID]
	if !ok {
		entry = &unreadConversationEntry{
			workspaceID:    wsID,
			conversationID: conv.ID,
			name:           conv.Name,
			convType:       conv.Type,
		}
		p.unread[conv.ID] = entry
	} else {
		if entry.workspaceID == "" && wsID != "" {
			entry.workspaceID = wsID
		}
		if conv.Name != "" {
			entry.name = conv.Name
		}
		if conv.Type != "" {
			entry.convType = conv.Type
		}
	}
	if m.Seq > 0 && m.Seq <= entry.lastSeq {
		return
	}
	entry.unreadCount++
	if mentioned {
		entry.mentionCount++
	}
	if m.Seq > entry.lastSeq {
		entry.lastSeq = m.Seq
	}
	entry.dirty = true
	if p.firstDirtyAt.IsZero() {
		p.firstDirtyAt = now
	}
}

// ReconcileUnread drops revoked sources before composing another digest. Leaving
// one revoked conversation in the buffer would reject every other source in it.
func (p *conversationPresenceState) ReconcileUnread(conversations []Conversation) bool {
	allowed := make(map[string]string, len(conversations))
	for _, c := range conversations {
		allowed[c.ID] = c.WorkspaceID
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	changed, dirty := false, false
	if p.activeConversationID != "" {
		if ws, ok := allowed[p.activeConversationID]; !ok || (p.activeWorkspaceID != "" && ws != p.activeWorkspaceID) {
			p.activeWorkspaceID = ""
			p.activeConversationID = ""
			p.activeConvType = ""
			changed = true
		}
	}
	for id, entry := range p.unread {
		if ws, ok := allowed[id]; !ok || ws != entry.workspaceID {
			delete(p.unread, id)
			changed = true
			continue
		}
		dirty = dirty || entry.dirty && entry.unreadCount > 0
	}
	if changed {
		// An already queued digest may contain the removed source and fail its
		// later ACL check. Re-announce surviving unread conversations separately.
		for _, entry := range p.unread {
			entry.dirty = entry.unreadCount > 0
			dirty = dirty || entry.dirty
		}
		if dirty && p.firstDirtyAt.IsZero() {
			p.firstDirtyAt = time.Now().UTC()
		}
	}
	if !dirty {
		p.firstDirtyAt = time.Time{}
	}
	return changed
}

func (p *conversationPresenceState) EnrichConversation(c Conversation) Conversation {
	if p == nil {
		return c
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.activeConversationID != "" && c.ID == p.activeConversationID {
		c.Active = true
	}
	if entry, ok := p.unread[c.ID]; ok && entry.unreadCount > 0 {
		c.UnreadCount = entry.unreadCount
		c.MentionCount = entry.mentionCount
		c.LastSeq = entry.lastSeq
	}
	return c
}

func (p *conversationPresenceState) FlushDueDigest(ctx context.Context, store *Store, lease *Lease, now time.Time) (bool, error) {
	if p == nil || store == nil || store.DB == nil || lease == nil {
		return false, nil
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}

	p.mu.Lock()
	hasDirty := false
	for _, entry := range p.unread {
		if entry.dirty && entry.unreadCount > 0 && domain.ValidUUID(entry.workspaceID) && domain.ValidUUID(entry.conversationID) {
			hasDirty = true
			break
		}
	}
	if !hasDirty {
		p.firstDirtyAt = time.Time{}
		p.mu.Unlock()
		return false, nil
	}
	dueAt := p.firstDirtyAt.Add(p.digestInterval)
	if !p.lastDigestAt.IsZero() {
		if nextAfterLast := p.lastDigestAt.Add(p.digestInterval); nextAfterLast.After(dueAt) {
			dueAt = nextAfterLast
		}
	}
	if now.Before(dueAt) {
		p.mu.Unlock()
		return false, nil
	}

	activeConvID := p.activeConversationID
	summaries := make([]UnreadConversationSummary, 0, len(p.unread))
	snapCounts := make(map[string]int, len(p.unread))
	for _, entry := range p.unread {
		if entry.unreadCount <= 0 || !domain.ValidUUID(entry.workspaceID) || !domain.ValidUUID(entry.conversationID) {
			continue
		}
		summaries = append(summaries, UnreadConversationSummary{
			WorkspaceID:    entry.workspaceID,
			ConversationID: entry.conversationID,
			Name:           entry.name,
			Type:           entry.convType,
			UnreadCount:    entry.unreadCount,
			MentionCount:   entry.mentionCount,
			LastSeq:        entry.lastSeq,
		})
		snapCounts[entry.conversationID] = entry.unreadCount
	}
	p.mu.Unlock()

	if len(summaries) == 0 {
		return false, nil
	}
	sort.Slice(summaries, func(i, j int) bool {
		return summaries[i].ConversationID < summaries[j].ConversationID
	})
	sourceRefs := make([]InputSource, 0, len(summaries))
	for _, item := range summaries {
		sourceRefs = append(sourceRefs, InputSource{
			WorkspaceID:    item.WorkspaceID,
			ConversationID: item.ConversationID,
		})
	}
	bodyBytes, err := json.Marshal(UnreadDigestBody{
		ActiveConversationID: activeConvID,
		UnreadConversations:  summaries,
	})
	if err != nil {
		return false, err
	}
	bodyStr := string(bodyBytes)

	notifID := "unread-digest:" + uuid.NewString()
	inserted, err := store.Repo().PersistUnreadDigestInput(ctx, lease, notifID, bodyStr, now.Format(time.RFC3339Nano), sourceRefs)
	if err != nil {
		return false, err
	}

	p.mu.Lock()
	stillDirty := false
	for convID, entry := range p.unread {
		if flushedCount, ok := snapCounts[convID]; ok && entry.unreadCount <= flushedCount {
			entry.dirty = false
		}
		if entry.dirty && entry.unreadCount > 0 {
			stillDirty = true
		}
	}
	if stillDirty {
		p.firstDirtyAt = now
	} else {
		p.firstDirtyAt = time.Time{}
	}
	p.lastDigestAt = now
	p.mu.Unlock()
	_ = p.Persist(ctx, store, lease)

	if inserted {
		observability.L(ctx).Info(
			"Agent unread digest persisted",
			zap.String("event.action", "agent-unread-digest-persisted"),
			zap.String("custom.agent.id", lease.AgentID),
			zap.Int("custom.im.unread_conversation_count", len(summaries)),
		)
	}
	return inserted, nil
}

func (e *Engine) authorizeUnreadDigestInput(ctx context.Context, imc *IM, _ *Lease, in Input) error {
	if len(in.SourceRefs) == 0 {
		return errContextUnavailable
	}
	// Already-persisted unread digests advanced the IM sync cursor and may belong
	// to an in-flight Run whose frozen presence_snapshot/v1 survives flag toggles;
	// authorize against live IM conversation membership rather than current write flags.
	var body UnreadDigestBody
	if err := json.Unmarshal([]byte(in.Body), &body); err != nil || len(body.UnreadConversations) == 0 {
		return errContextUnavailable
	}
	b, err := imc.Bootstrap(ctx)
	if err != nil {
		var api *APIError
		if errors.As(err, &api) && api.Status >= 400 && api.Status < 500 {
			return errContextUnavailable
		}
		return err
	}
	convWorkspaces := make(map[string]string, len(b.Conversations))
	for _, c := range b.Conversations {
		convWorkspaces[c.ID] = c.WorkspaceID
	}
	for _, ref := range in.SourceRefs {
		if !domain.ValidUUID(ref.ConversationID) {
			return errContextUnavailable
		}
		wsID, ok := convWorkspaces[ref.ConversationID]
		if !ok || (ref.WorkspaceID != "" && wsID != ref.WorkspaceID) {
			return errContextUnavailable
		}
	}
	return nil
}
