package eino

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	"strings"
	"sync"
	"sync/atomic"
	"teamie/contracts/gen/agent/hertz_gen/agent/modeltransport"
	"teamie/pkg/observability"
)

type Run struct {
	diagnostic                  *observability.Operation
	toolProfile                 string
	ContextProfile              string
	ContextBudget               json.RawMessage
	ID, Attempt, AgentID        string
	Inputs                      []Input
	resumed                     bool
	Step                        atomic.Int64
	Revision, Generation        int64
	ContextHead, AcceptanceHead int64
	Front                       *frontSlot
	usageState                  usageAnchorState
	resume                      *checkpointMetadata

	presenceMu           sync.Mutex
	presenceEnabled      bool
	marketplaceDisabled  bool
	activeWorkspaceID    string
	activeConversationID string
	activeConvType       string
	mcpTools             map[string]*mcpToolWrapper
}

func (r *Run) setPresenceEnabled(enabled bool) {
	if r == nil {
		return
	}
	r.presenceMu.Lock()
	r.presenceEnabled = enabled
	r.presenceMu.Unlock()
}

func (r *Run) isPresenceEnabled() bool {
	if r == nil {
		return false
	}
	r.presenceMu.Lock()
	defer r.presenceMu.Unlock()
	return r.presenceEnabled
}

func (r *Run) setMarketplaceDisabled(disabled bool) {
	if r == nil {
		return
	}
	r.presenceMu.Lock()
	r.marketplaceDisabled = disabled
	r.presenceMu.Unlock()
}

func (r *Run) isMarketplaceDisabled() bool {
	if r == nil {
		return false
	}
	r.presenceMu.Lock()
	defer r.presenceMu.Unlock()
	return r.marketplaceDisabled
}

func (r *Run) setActiveConversation(workspaceID, conversationID, convType string) {
	if r == nil {
		return
	}
	r.presenceMu.Lock()
	r.activeWorkspaceID = workspaceID
	r.activeConversationID = conversationID
	r.activeConvType = convType
	r.presenceMu.Unlock()
}

func (r *Run) activeConversation() (string, string, string) {
	if r == nil {
		return "", "", ""
	}
	r.presenceMu.Lock()
	defer r.presenceMu.Unlock()
	return r.activeWorkspaceID, r.activeConversationID, r.activeConvType
}

func (r *Run) setMCPTools(tools map[string]*mcpToolWrapper) {
	if r == nil {
		return
	}
	r.presenceMu.Lock()
	r.mcpTools = tools
	r.presenceMu.Unlock()
}

func (r *Run) getMCPTool(name string) *mcpToolWrapper {
	if r == nil {
		return nil
	}
	r.presenceMu.Lock()
	defer r.presenceMu.Unlock()
	if r.mcpTools == nil {
		return nil
	}
	return r.mcpTools[name]
}

func (r *Run) getUsageAnchor() *contextUsageAnchor {
	if r == nil {
		return nil
	}
	return r.usageState.get()
}

func (r *Run) getUsageAnchorForConfig(configID string) *contextUsageAnchor {
	if r == nil {
		return nil
	}
	return r.usageState.getForConfig(configID)
}

func (r *Run) setUsageAnchor(anchor *contextUsageAnchor, onlyIfValid bool) {
	if r == nil {
		return
	}
	r.usageState.set(anchor, onlyIfValid)
}

func (r *Run) clearUsageAnchor() {
	if r == nil {
		return
	}
	r.usageState.clear()
}

func (r *Run) setAdmissionConfig(configID, counterMode string) {
	if r == nil {
		return
	}
	r.usageState.setAdmissionConfig(configID, counterMode)
}

func (r *Run) clearAdmissionConfig() {
	if r == nil {
		return
	}
	r.usageState.clearAdmissionConfig()
}

func (r *Run) consumeAdmissionConfig(preserve bool) (string, string, bool) {
	if r == nil {
		return "", "", false
	}
	return r.usageState.consumeAdmissionConfig(preserve)
}

func (r *Run) clearPendingStepDispatchedAt(step int) {
	if r == nil {
		return
	}
	r.usageState.clearPendingStepDispatchedAt(step)
}

func (r *Run) invalidateUsageAnchor(messages []*schema.AgenticMessage) {
	if r == nil {
		return
	}
	r.usageState.invalidate(messages)
}

func (r *Run) computeRequestUsageAnchor(step int, request []byte, result *schema.AgenticMessage, configID string) *contextUsageAnchor {
	if r == nil || contextProfile(r) != contextProfileV1 || result == nil || result.ResponseMeta == nil || result.ResponseMeta.TokenUsage == nil || result.ResponseMeta.TokenUsage.PromptTokens <= 0 {
		return nil
	}
	budget, err := ParseContextBudgetSnapshot(r.ContextBudget)
	if err != nil || budget.Version < 7 {
		return nil
	}
	configID = strings.TrimSpace(configID)
	if configID == "" {
		if saved, ok := extractUsageAnchor(result); ok {
			configID = saved.ConfigID
		}
	}
	if configID == "" {
		return nil
	}
	var envelope modeltransport.Request
	var messages []*schema.AgenticMessage
	var opts model.Options
	if json.Unmarshal(request, &envelope) != nil || (&schema.HumanReadableSerializer{}).Unmarshal(envelope.Messages, &messages) != nil || json.Unmarshal(envelope.Options, &opts) != nil {
		return nil
	}
	if isSummaryModelOptions(&opts) || len(messages) == 0 || hasEphemeralVisionMessages(messages) {
		return nil
	}
	visibleBytes, prefixHash, err := visibleContextBytes(stripHumanPresenceV3TailAnchors(messages), opts.Tools, opts.DeferredTools, opts.Stop, opts.AgenticToolChoice)
	if err != nil {
		return nil
	}
	localTokens := estimateVisibleTokensV7(visibleBytes)
	promptTokens := result.ResponseMeta.TokenUsage.PromptTokens
	if !validCalibratedTokenBounds(promptTokens, localTokens) {
		return nil
	}
	return &contextUsageAnchor{
		Step:         step,
		ConfigID:     configID,
		MessageCount: len(messages),
		PrefixHash:   prefixHash,
		LocalTokens:  localTokens,
		PromptTokens: promptTokens,
	}
}

func (r *Run) recordModelUsageAnchor(step int, request []byte, result *schema.AgenticMessage, configID string, admission ...requestAdmissionState) {
	if r == nil || result == nil {
		return
	}
	if configID == "" {
		if savedID, ok := extractRecordedModelConfigID(result); ok {
			configID = savedID
		}
	}
	var adm requestAdmissionState
	if len(admission) > 0 {
		adm = admission[0]
	} else if savedAdm, ok := extractRecordedAdmissionMetadata(result); ok {
		adm = savedAdm
	} else {
		adm = requestAdmissionState{ConfigID: strings.TrimSpace(configID), Known: strings.TrimSpace(configID) != ""}
	}
	anchor := r.computeRequestUsageAnchor(step, request, result, configID)
	if anchor == nil {
		if contextProfile(r) == contextProfileV1 {
			if budget, err := ParseContextBudgetSnapshot(r.ContextBudget); err == nil && (budget.Version >= 7 || budget.HumanPresenceV3) {
				attachRecordedStepMetadata(result, step, configID, adm)
			}
		}
		return
	}
	anchor.AdmissionConfigID = strings.TrimSpace(adm.ConfigID)
	anchor.CounterMode = strings.TrimSpace(adm.CounterMode)
	if ts := strings.TrimSpace(adm.DispatchedAt); ts != "" {
		anchor.DispatchedAt = ts
	} else if savedTS, ok := extractRecordedDispatchedAt(result); ok {
		anchor.DispatchedAt = savedTS
	}
	attachUsageAnchor(result, anchor)
	r.setUsageAnchor(anchor, false)
}

func executionID(run *Run) string { return run.ID + ":" + run.Attempt }

type runKey struct{}

func WithRun(ctx context.Context, run *Run) context.Context {
	return context.WithValue(observability.WithFields(ctx, runFields(run)...), runKey{}, run)
}

func CurrentRun(ctx context.Context) (*Run, error) {
	r, ok := ctx.Value(runKey{}).(*Run)
	if !ok {
		return nil, errors.New("missing run context")
	}
	return r, nil
}
