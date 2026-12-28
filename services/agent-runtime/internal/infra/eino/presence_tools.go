package eino

import (
	"context"
	"encoding/json"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/components/tool/utils"
	"net/http"
	"net/url"
	"strconv"
)

const nativePresenceOnlyGuidance = `

Conversation Presence & Unread Digest:
- You reside in at most ONE active conversation at a time (activeConversationId, across group, channel, and direct conversations).
- Messages in your current activeConversationId arrive immediately as TEAMIE_NEW_MESSAGE envelopes and advance your IM read cursor.
- Messages in all other conversations (or while activeConversationId is empty) do NOT interrupt immediately and do NOT mark you as read; instead they coalesce into a 1-minute TEAMIE_UNREAD_DIGEST envelope containing activeConversationId and unreadConversations (workspaceId, conversationId, name, type, unreadCount, mentionCount, lastSeq).
- You may stay focused on your current active conversation and defer reading other conversations in TEAMIE_UNREAD_DIGEST until ready. Whenever you want to proactively check global unread counts without waiting for the 1-minute digest, call im_list_conversations.
- To enter or switch to any group, channel, or direct conversation, call im_enter_conversation with conversationId (which loads recent messages, advances your IM read cursor there, and sets activeConversationId). Call im_leave_conversation when you want to leave the active conversation without entering another.
- im_send_message requires conversationId to match your current activeConversationId (otherwise it returns not_in_conversation); call im_enter_conversation first before speaking in a conversation.`

const presenceAndMarketplaceGuidance = `

Conversation Presence, Unread Digest & Dynamic Group Marketplace Apps:
- You reside in at most ONE active conversation at a time (activeConversationId, across group, channel, and direct conversations).
- Messages in your current activeConversationId arrive immediately as TEAMIE_NEW_MESSAGE envelopes and advance your IM read cursor.
- Messages in all other conversations (or while activeConversationId is empty) do NOT interrupt immediately and do NOT mark you as read; instead they coalesce into a 1-minute TEAMIE_UNREAD_DIGEST envelope containing activeConversationId and unreadConversations (workspaceId, conversationId, name, type, unreadCount, mentionCount, lastSeq).
- You may stay focused on your current active conversation and defer reading other conversations in TEAMIE_UNREAD_DIGEST until ready. Whenever you want to proactively check global unread counts without waiting for the 1-minute digest, call im_list_conversations.
- To enter or switch to any group, channel, or direct conversation, call im_enter_conversation with conversationId (which loads recent messages, advances your IM read cursor there, and sets activeConversationId). Call im_leave_conversation when you want to leave the active conversation without entering another.
- im_send_message requires conversationId to match your current activeConversationId (otherwise it returns not_in_conversation); call im_enter_conversation first before speaking in a conversation.
- When your activeConversationId is a group conversation with installed Marketplace apps, Runtime dynamically mounts that group's mcp__<slug>__<tool> tools on the very next model step of the same Turn and maintains live TEAMIE_APP_NOTIFICATION delivery for that active group only. Switching to another conversation or calling im_leave_conversation automatically unmounts previous group MCP tools and closes its notification stream.
- Each MCP tool authenticates with a short-lived symmetric Context Token (userId, displayName, workspaceId, conversationId, appId). If an MCP tool returns mcp_result_unknown, its side effect may already have occurred; inspect app state with a read tool before deciding what remains rather than repeating the action.`

type enterConversationArgs struct {
	ConversationID string `json:"conversationId" jsonschema:"required,description=Target group, channel, or direct conversationId to enter and make your active conversation"`
	Limit          int    `json:"limit,omitempty" jsonschema:"description=Number of recent messages to fetch upon entering (1 to 50, default 20)"`
}

type leaveConversationArgs struct{}

type enterConversationResult struct {
	ActiveConversationID string    `json:"activeConversationId"`
	WorkspaceID          string    `json:"workspaceId"`
	Type                 string    `json:"type"`
	Name                 string    `json:"name,omitempty"`
	Messages             []Message `json:"messages"`
	HasMore              bool      `json:"hasMore"`
	NextBeforeSeq        int64     `json:"nextBeforeSeq,omitempty"`
}

func (t *Tools) initRunPresence(ctx context.Context, run *Run) (bool, error) {
	if t == nil || t.Store == nil || t.Store.DB == nil || run == nil {
		return false, nil
	}
	if run.resume != nil {
		return t.restoreCheckpointPresence(ctx, run)
	}
	rawSnap, found, err := t.Store.DB.ReadObservation(ctx, run.ID, presenceInitObservationCallID, presenceInitObservationKind)
	if err != nil {
		return false, err
	}
	if found {
		var snap presenceInitSnapshot
		if err := json.Unmarshal(rawSnap, &snap); err != nil {
			return false, ErrReplayConflict
		}
		run.setPresenceEnabled(true)
		run.setMarketplaceDisabled(snap.MarketplaceDisabled)
		run.setActiveConversation(snap.WorkspaceID, snap.ConversationID, snap.ConvType)
		return true, nil
	}
	existingModels, err := t.Store.DB.ListModelCallResponses(ctx, run.ID)
	if err != nil {
		return false, err
	}
	if len(existingModels) > 0 {
		return false, nil
	}
	if t.Presence == nil || (t.FlagsFile != "" && !presenceFlagEnabled(t.FlagsFile)) {
		return false, nil
	}
	marketplaceDisabled := t.FlagsFile != "" && !runtimeFlag(t.FlagsFile, "im.marketplace.enabled")
	wsID, convID, convType := t.Presence.Active()
	snapBytes, err := json.Marshal(presenceInitSnapshot{
		WorkspaceID:         wsID,
		ConversationID:      convID,
		ConvType:            convType,
		MarketplaceDisabled: marketplaceDisabled,
	})
	if err != nil {
		return false, err
	}
	if err := t.Store.DB.SaveObservation(ctx, t.Lease, run.ID, presenceInitObservationCallID, presenceInitObservationKind, snapBytes); err != nil {
		return false, err
	}
	run.setPresenceEnabled(true)
	run.setMarketplaceDisabled(marketplaceDisabled)
	run.setActiveConversation(wsID, convID, convType)
	return true, nil
}

func (t *Tools) presenceEnforced(run *Run) bool {
	if run != nil && run.isPresenceEnabled() {
		return true
	}
	return t != nil && t.Presence != nil
}

func (t *Tools) activeConversation(run *Run) (string, string, string) {
	if run != nil && run.isPresenceEnabled() {
		return run.activeConversation()
	}
	if t != nil && t.Presence != nil {
		return t.Presence.Active()
	}
	return "", "", ""
}

func (t *Tools) checkSendPresence(run *Run, conversationID string) *Observation {
	if !t.presenceEnforced(run) {
		return nil
	}
	_, activeConvID, _ := t.activeConversation(run)
	if activeConvID != conversationID {
		return &Observation{OK: false, Error: "not_in_conversation"}
	}
	return nil
}

func (t *Tools) applyEnterConversation(ctx context.Context, run *Run, workspaceID, conversationID, convType string) {
	if run != nil {
		run.setActiveConversation(workspaceID, conversationID, convType)
		run.setMCPTools(nil)
	}
	if t != nil && t.Presence != nil {
		t.Presence.Enter(workspaceID, conversationID, convType)
		_ = t.Presence.Persist(ctx, t.Store, t.Lease)
	}
}

func (t *Tools) applyLeaveConversation(ctx context.Context, run *Run) {
	if run != nil {
		run.setActiveConversation("", "", "")
		run.setMCPTools(nil)
	}
	if t != nil && t.Presence != nil {
		t.Presence.Leave()
		_ = t.Presence.Persist(ctx, t.Store, t.Lease)
	}
}

func (t *Tools) restoreReplayConversation(ctx context.Context, run *Run, workspaceID, conversationID, convType string) {
	if run != nil {
		run.setActiveConversation(workspaceID, conversationID, convType)
		run.setMCPTools(nil)
	}
	if t != nil && t.Presence != nil {
		t.Presence.restoreActive(workspaceID, conversationID, convType)
		_ = t.Presence.Persist(ctx, t.Store, t.Lease)
	}
}

func (t *Tools) applyReplayPresence(ctx context.Context, run *Run, name string, cached []byte) {
	if !t.presenceEnforced(run) {
		return
	}
	switch name {
	case "im_enter_conversation":
		var receipt struct {
			Data enterConversationResult `json:"data"`
		}
		if json.Unmarshal(cached, &receipt) == nil && validUUID(receipt.Data.ActiveConversationID) {
			t.restoreReplayConversation(ctx, run, receipt.Data.WorkspaceID, receipt.Data.ActiveConversationID, receipt.Data.Type)
		}
	case "im_leave_conversation":
		t.restoreReplayConversation(ctx, run, "", "", "")
	case "im_open_direct_conversation", "im_create_group_conversation":
		var receipt struct {
			Data Conversation `json:"data"`
		}
		if json.Unmarshal(cached, &receipt) == nil && validUUID(receipt.Data.ID) {
			convType := receipt.Data.Type
			if convType == "" {
				if name == "im_open_direct_conversation" {
					convType = "direct"
				} else {
					convType = "group"
				}
			}
			t.restoreReplayConversation(ctx, run, receipt.Data.WorkspaceID, receipt.Data.ID, convType)
		}
	}
}

// BuildPresenceTools constructs im_enter_conversation and im_leave_conversation for unified
// conversation presence across group, channel, and direct conversations.
func (t *Tools) BuildPresenceTools() ([]tool.BaseTool, error) {
	enterTool, err := utils.InferTool(
		"im_enter_conversation",
		"Enter a group, channel, or direct conversation as your single active conversation, load its recent messages, advance your IM read cursor there, and (when entering a group with installed Marketplace apps) dynamically mount its mcp__<slug>__<tool> tools for the next step of this Turn.",
		func(ctx context.Context, args *enterConversationArgs) (*Observation, error) {
			run, err := CurrentRun(ctx)
			if err != nil {
				return nil, err
			}
			return t.execute(ctx, "im_enter_conversation", args, func(ctx context.Context, _ string) (*Observation, error) {
				if args == nil || !validUUID(args.ConversationID) || args.Limit < 0 || args.Limit > 50 {
					return &Observation{Error: "invalid_arguments"}, nil
				}
				limit := args.Limit
				if limit == 0 {
					limit = 20
				}
				b, err := t.IM.Bootstrap(ctx)
				if err != nil {
					return observeError(err), nil
				}
				var target *Conversation
				for i := range b.Conversations {
					if b.Conversations[i].ID == args.ConversationID {
						target = &b.Conversations[i]
						break
					}
				}
				if target == nil || !validUUID(target.WorkspaceID) {
					return &Observation{Error: "conversation_not_found"}, nil
				}
				q := url.Values{
					"limit":     {strconv.Itoa(limit)},
					"beforeSeq": {"0"},
				}
				var page struct {
					Messages []Message `json:"messages"`
					HasMore  bool      `json:"hasMore"`
				}
				if err := t.IM.Call(ctx, http.MethodGet, "/api/v1/conversations/"+url.PathEscape(target.ID)+"/messages?"+q.Encode(), nil, &page); err != nil {
					return observeError(err), nil
				}
				outMsgs, cursor, more := historyPage(page.Messages, page.HasMore, "")
				var maxSeq int64
				for _, m := range page.Messages {
					if m.Seq > maxSeq {
						maxSeq = m.Seq
					}
				}
				if maxSeq > 0 {
					_ = t.IM.MarkRead(ctx, target.ID, maxSeq)
				}
				t.applyEnterConversation(ctx, run, target.WorkspaceID, target.ID, target.Type)
				return &Observation{
					OK: true,
					Data: enterConversationResult{
						ActiveConversationID: target.ID,
						WorkspaceID:          target.WorkspaceID,
						Type:                 target.Type,
						Name:                 target.Name,
						Messages:             outMsgs,
						HasMore:              more,
						NextBeforeSeq:        cursor,
					},
				}, nil
			})
		},
		utils.WithMarshalOutput(marshalObservation),
	)
	if err != nil {
		return nil, err
	}

	leaveTool, err := utils.InferTool(
		"im_leave_conversation",
		"Leave your current active conversation so no conversation is active, unmounting any active group Marketplace MCP tools and closing its live notification stream.",
		func(ctx context.Context, args *leaveConversationArgs) (*Observation, error) {
			run, err := CurrentRun(ctx)
			if err != nil {
				return nil, err
			}
			if args == nil {
				args = &leaveConversationArgs{}
			}
			return t.execute(ctx, "im_leave_conversation", args, func(execCtx context.Context, _ string) (*Observation, error) {
				t.applyLeaveConversation(execCtx, run)
				return &Observation{
					OK:   true,
					Data: map[string]any{"activeConversationId": ""},
				}, nil
			})
		},
		utils.WithMarshalOutput(marshalObservation),
	)
	if err != nil {
		return nil, err
	}

	return []tool.BaseTool{enterTool, leaveTool}, nil
}
