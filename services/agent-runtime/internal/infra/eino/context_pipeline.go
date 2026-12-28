package eino

import (
	"context"
	"encoding/json"
	"errors"
	"go.uber.org/zap"
	"slices"
	"strings"
	"teamie/pkg/observability"
	"time"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/adk/middlewares/reduction"
	"github.com/cloudwego/eino/adk/middlewares/summarization"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
)

type ContextPipelineConfig struct {
	Model             model.AgenticModel
	Budget            ContextBudgetSnapshot
	Backend           reduction.Backend
	ArchivePath       func(context.Context, string, string, string) (string, error)
	ArchiveToolPath   func(context.Context, string, *reduction.ToolDetail, string) (string, error)
	ArchiveTranscript func(context.Context, []*schema.AgenticMessage) (string, error)
	AgentName         string
	AgentDescription  string
	Clock             func() time.Time
	LoadVisionImage   func(context.Context, *Run, string) (*savedVisionImagePayload, error)
}

type contextSummarizer interface {
	Summarize(context.Context, *adk.TypedChatModelAgentState[*schema.AgenticMessage]) ([]*schema.AgenticMessage, error)
}

type modelConfigIDProvider interface {
	CurrentModelConfigID(context.Context) (string, bool)
}

type modelAdmissionStateProvider interface {
	CurrentModelAdmissionState(context.Context) (string, string, bool, error)
}

type modelStepDispatchProvider interface {
	RecordedModelStepDispatchedAt(context.Context) (string, bool, error)
}

type ContextPipeline struct {
	*adk.TypedBaseChatModelAgentMiddleware[*schema.AgenticMessage]
	cfg           ContextPipelineConfig
	summary       adk.TypedChatModelAgentMiddleware[*schema.AgenticMessage]
	fallbackUsage usageAnchorState
}

func (p *ContextPipeline) usageState(ctx context.Context) *usageAnchorState {
	if run, err := CurrentRun(ctx); err == nil && run != nil {
		return &run.usageState
	}
	return &p.fallbackUsage
}

type admissionContextState struct {
	ConfigID    string
	CounterMode string
}

type admissionConfigKey struct{}

func withAdmissionState(ctx context.Context, configID, counterMode string) context.Context {
	return context.WithValue(ctx, admissionConfigKey{}, admissionContextState{
		ConfigID:    strings.TrimSpace(configID),
		CounterMode: strings.TrimSpace(counterMode),
	})
}

func admissionStateFromContext(ctx context.Context) (admissionContextState, bool) {
	if ctx == nil {
		return admissionContextState{}, false
	}
	st, ok := ctx.Value(admissionConfigKey{}).(admissionContextState)
	return st, ok
}

func (p *ContextPipeline) currentModelAdmissionState(ctx context.Context) (string, string, bool, error) {
	if st, ok := admissionStateFromContext(ctx); ok {
		return st.ConfigID, st.CounterMode, st.ConfigID != "", nil
	}
	if provider, ok := p.cfg.Model.(modelAdmissionStateProvider); ok && provider != nil {
		return provider.CurrentModelAdmissionState(ctx)
	}
	if provider, ok := p.cfg.Model.(modelConfigIDProvider); ok && provider != nil {
		id, has := provider.CurrentModelConfigID(ctx)
		return id, "", has, nil
	}
	return "", "", false, nil
}

func (p *ContextPipeline) currentModelConfigID(ctx context.Context) (string, bool) {
	id, _, has, err := p.currentModelAdmissionState(ctx)
	if err != nil {
		return "", false
	}
	return id, has
}

func (p *ContextPipeline) getAnchor(ctx context.Context) *contextUsageAnchor {
	if st, ok := admissionStateFromContext(ctx); ok {
		if st.CounterMode == "local" {
			return nil
		}
		return p.usageState(ctx).getForConfig(st.ConfigID)
	}
	configID, _ := p.currentModelConfigID(ctx)
	return p.usageState(ctx).getForConfig(configID)
}

func (p *ContextPipeline) clearCurrentAnchor(ctx context.Context) {
	p.usageState(ctx).clear()
}

func (p *ContextPipeline) seedAnchorFromHistory(ctx context.Context, messages []*schema.AgenticMessage, tools []*schema.ToolInfo, deferred ...[]*schema.ToolInfo) {
	if p.cfg.Budget.Version < 7 {
		return
	}
	state := p.usageState(ctx)
	currentConfigID, hasConfig := p.currentModelConfigID(ctx)
	allDeferred := flattenToolInfos(deferred)
	lastIdx := -1
	for i := len(messages) - 1; i >= 0; i-- {
		msg := messages[i]
		if msg == nil || msg.Role != schema.AgenticRoleTypeAssistant {
			continue
		}
		if msg.ResponseMeta != nil && msg.ResponseMeta.TokenUsage != nil && msg.ResponseMeta.TokenUsage.PromptTokens > 0 {
			lastIdx = i
			break
		}
		if _, ok := extractUsageAnchor(msg); ok {
			lastIdx = i
			break
		}
	}
	if lastIdx <= 0 {
		state.clear()
		return
	}
	assistantMsg := messages[lastIdx]
	if assistantMsg.ResponseMeta == nil || assistantMsg.ResponseMeta.TokenUsage == nil || assistantMsg.ResponseMeta.TokenUsage.PromptTokens <= 0 {
		clearMessageUsageAnchor(assistantMsg)
		state.clear()
		return
	}
	savedAnchor, ok := extractUsageAnchor(assistantMsg)
	if !ok || !hasConfig || currentConfigID == "" || savedAnchor.ConfigID != currentConfigID {
		state.clear()
		return
	}
	prefix := stripHumanPresenceV3TailAnchors(messages[:lastIdx])
	visibleBytes, prefixHash, err := visibleContextBytes(prefix, tools, allDeferred, nil, &schema.AgenticToolChoice{Type: schema.ToolChoiceAllowed})
	if err != nil || lastIdx != savedAnchor.MessageCount || prefixHash != savedAnchor.PrefixHash || estimateVisibleTokensV7(visibleBytes) != savedAnchor.LocalTokens || assistantMsg.ResponseMeta.TokenUsage.PromptTokens != savedAnchor.PromptTokens {
		clearMessageUsageAnchor(assistantMsg)
		p.invalidateAnchor(ctx, messages)
		return
	}
	if state.isInvalidated(prefixHash) {
		clearMessageUsageAnchor(assistantMsg)
		state.clear()
		return
	}
	step := savedAnchor.Step
	if step <= 0 {
		if run, err := CurrentRun(ctx); err == nil && run != nil {
			step = int(run.Step.Load())
		}
	}
	anchor := &contextUsageAnchor{
		Step:         step,
		ConfigID:     savedAnchor.ConfigID,
		MessageCount: savedAnchor.MessageCount,
		PrefixHash:   savedAnchor.PrefixHash,
		LocalTokens:  savedAnchor.LocalTokens,
		PromptTokens: savedAnchor.PromptTokens,
	}
	state.set(anchor, true)
}

func (p *ContextPipeline) invalidateAnchor(ctx context.Context, messages []*schema.AgenticMessage) {
	p.usageState(ctx).invalidate(messages)
}

func (p *ContextPipeline) measureMainContext(ctx context.Context, messages []*schema.AgenticMessage, tools []*schema.ToolInfo, deferred ...[]*schema.ToolInfo) (ContextMeasurement, error) {
	return p.cfg.Budget.measureCalibratedContext(p.getAnchor(ctx), messages, tools, p.cfg.Budget.OutputReserveTokens, false, deferred...)
}

func NewContextPipeline(ctx context.Context, cfg ContextPipelineConfig) (*ContextPipeline, error) {
	raw, err := json.Marshal(cfg.Budget)
	if err != nil {
		return nil, err
	}
	if _, err = ParseContextBudgetSnapshot(raw); err != nil {
		return nil, err
	}
	if cfg.Model == nil || cfg.Backend == nil || cfg.ArchivePath == nil || cfg.ArchiveTranscript == nil {
		return nil, errors.New("incomplete context pipeline")
	}
	p := &ContextPipeline{TypedBaseChatModelAgentMiddleware: &adk.TypedBaseChatModelAgentMiddleware[*schema.AgenticMessage]{}, cfg: cfg}
	failovers := 1
	summaryByteLimit := 32768
	if cfg.Budget.Version >= 6 {
		summaryByteLimit = cfg.Budget.SummaryOutputTokens * 16
	}
	p.summary, err = summarization.NewTyped(ctx, &summarization.TypedConfig[*schema.AgenticMessage]{
		Model: cfg.Model, ModelOptions: []model.Option{model.WithMaxTokens(cfg.Budget.SummaryOutputTokens), model.WithAgenticToolChoice(&schema.AgenticToolChoice{Type: schema.ToolChoiceForbidden})},
		UserInstruction: contextSummaryInstruction(cfg.Budget),
		GenModelInput:   p.summaryInput,
		Finalize: func(_ context.Context, _ []*schema.AgenticMessage, msg *schema.AgenticMessage) ([]*schema.AgenticMessage, error) {
			text := strings.TrimSpace(agenticText(msg))
			if msg == nil || text == "" || hasToolCalls(msg) || hasToolResults(msg) || len(text) > summaryByteLimit {
				return nil, errors.New("invalid_context_summary")
			}
			return []*schema.AgenticMessage{schema.UserAgenticMessage(text)}, nil
		},
		Failover: &summarization.TypedFailoverConfig[*schema.AgenticMessage]{MaxRetries: &failovers, ShouldFailover: retryEmptyLengthSummary},
		CustomFormatContextManagementInstruction: func(context.Context) string {
			return contextManagementInstruction(cfg.Budget)
		},
	})
	return p, err
}

func (p *ContextPipeline) BeforeAgent(ctx context.Context, runCtx *adk.ChatModelAgentContext[*schema.AgenticMessage]) (context.Context, *adk.ChatModelAgentContext[*schema.AgenticMessage], error) {
	return p.summary.BeforeAgent(ctx, runCtx)
}

func (p *ContextPipeline) nowUTC() time.Time {
	if p != nil && p.cfg.Clock != nil {
		return p.cfg.Clock().UTC()
	}
	return time.Now().UTC()
}

func (p *ContextPipeline) resolveStepDispatchedAt(ctx context.Context, clean []*schema.AgenticMessage) (string, error) {
	if provider, ok := p.cfg.Model.(modelStepDispatchProvider); ok && provider != nil {
		ts, recorded, err := provider.RecordedModelStepDispatchedAt(ctx)
		if err != nil {
			return "", err
		}
		if recorded {
			if ts != "" {
				return ts, nil
			}
			return extractLatestDeterministicCreatedAt(ctx, clean), nil
		}
	}
	nextStep := 1
	if run, err := CurrentRun(ctx); err == nil && run != nil {
		nextStep = int(run.Step.Load()) + 1
	}
	state := p.usageState(ctx)
	if ts, ok := state.pendingStepDispatchedAt(nextStep); ok {
		return ts, nil
	}
	ts := formatStepDispatchUTC(p.nowUTC())
	if ts == "" {
		ts = extractLatestDeterministicCreatedAt(ctx, clean)
	}
	if ts != "" {
		state.setPendingStepDispatchedAt(nextStep, ts)
	}
	return ts, nil
}

func (p *ContextPipeline) prepareModelInput(ctx context.Context, messages []*schema.AgenticMessage) ([]*schema.AgenticMessage, error) {
	if p == nil || !p.cfg.Budget.HumanPresenceV3 || len(messages) == 0 {
		return messages, nil
	}
	clean := stripHumanPresenceV3TailAnchors(stripEphemeralVisionMessages(messages))
	targetIdx := -1
	for i := len(clean) - 1; i >= 0; i-- {
		msg := clean[i]
		if msg != nil && msg.Role == schema.AgenticRoleTypeUser && !hasToolResults(msg) && !isContextSummary(msg) {
			targetIdx = i
			break
		}
	}
	if targetIdx < 0 {
		return clean, nil
	}
	dispatchedAt, err := p.resolveStepDispatchedAt(ctx, clean)
	if err != nil {
		return nil, err
	}
	out := cloneAgenticMessages(clean)
	anchor := buildHumanPresenceV3TailAnchorAt(ctx, p.cfg, clean, dispatchedAt)
	appended := false
	for _, block := range out[targetIdx].ContentBlocks {
		if block != nil && block.UserInputText != nil {
			block.UserInputText.Text += anchor
			appended = true
			break
		}
	}
	if !appended {
		out[targetIdx] = schema.UserAgenticMessage(agenticText(out[targetIdx]) + anchor)
	}
	return out, nil
}

func (p *ContextPipeline) PrepareModelInput(ctx context.Context, messages []*schema.AgenticMessage) []*schema.AgenticMessage {
	prepared, err := p.prepareModelInput(ctx, messages)
	if err != nil {
		return stripHumanPresenceV3TailAnchors(messages)
	}
	return prepared
}

func (p *ContextPipeline) appendVisionIfFits(ctx context.Context, messages []*schema.AgenticMessage, tools, deferred []*schema.ToolInfo) ([]*schema.AgenticMessage, error) {
	if p == nil || !p.cfg.Budget.Vision || p.cfg.LoadVisionImage == nil || len(messages) == 0 {
		return messages, nil
	}
	for maxImages := maxVisionImagesPerTurn; maxImages >= 1; maxImages-- {
		visionMsg, err := hydrateCurrentTurnVisionMessage(ctx, messages, p.cfg.LoadVisionImage, maxImages)
		if err != nil {
			return nil, err
		}
		if visionMsg == nil {
			return messages, nil
		}
		candidate := append(append([]*schema.AgenticMessage(nil), messages...), visionMsg)
		if p.cfg.Budget.InputTokenLimit <= 0 {
			return candidate, nil
		}
		m, mErr := p.measureMainContext(ctx, candidate, tools, deferred)
		if mErr == nil && p.cfg.Budget.fits(m) {
			return candidate, nil
		}
	}
	return messages, nil
}

func (p *ContextPipeline) applyTailAnchorIfFits(ctx context.Context, state *adk.TypedChatModelAgentState[*schema.AgenticMessage]) (*adk.TypedChatModelAgentState[*schema.AgenticMessage], error) {
	if p == nil || state == nil || len(state.Messages) == 0 {
		return state, nil
	}
	nextMessages := state.Messages
	if p.cfg.Budget.HumanPresenceV3 {
		anchored, err := p.prepareModelInput(ctx, nextMessages)
		if err != nil {
			return nil, err
		}
		if p.cfg.Budget.InputTokenLimit <= 0 {
			nextMessages = anchored
		} else if m, err := p.measureMainContext(ctx, anchored, state.ToolInfos, state.DeferredToolInfos); err == nil && p.cfg.Budget.fits(m) {
			nextMessages = anchored
		}
	}
	withVision, err := p.appendVisionIfFits(ctx, nextMessages, state.ToolInfos, state.DeferredToolInfos)
	if err != nil {
		return nil, err
	}
	if len(withVision) == len(state.Messages) && !p.cfg.Budget.HumanPresenceV3 {
		return state, nil
	}
	out := *state
	out.Messages = withVision
	return &out, nil
}

func (p *ContextPipeline) BeforeModelRewriteState(ctx context.Context, state *adk.TypedChatModelAgentState[*schema.AgenticMessage], mc *adk.TypedModelContext[*schema.AgenticMessage]) (context.Context, *adk.TypedChatModelAgentState[*schema.AgenticMessage], error) {
	copyState := *state
	copyState.Messages = stripHumanPresenceV3TailAnchors(stripEphemeralVisionMessages(state.Messages))
	copyState.ToolInfos = contextToolInfos(state.ToolInfos, p.cfg.Budget)
	copyState.DeferredToolInfos = contextToolInfos(state.DeferredToolInfos, p.cfg.Budget)
	state = &copyState
	usageState := p.usageState(ctx)
	var configID, recordedMode string
	if p.cfg.Budget.Version >= 7 {
		var err error
		configID, recordedMode, _, err = p.currentModelAdmissionState(ctx)
		if err != nil {
			usageState.clearAdmissionConfig()
			return ctx, nil, err
		}
	}
	rewriteCtx := withAdmissionState(ctx, configID, recordedMode)
	p.seedAnchorFromHistory(rewriteCtx, state.Messages, state.ToolInfos, state.DeferredToolInfos)
	if p.cfg.Budget.Version >= 7 {
		entryMode := "local"
		if p.getAnchor(rewriteCtx) != nil {
			entryMode = "usage_delta"
		}
		usageState.setAdmissionConfig(configID, entryMode)
	}
	names := []string{}
	for _, tool := range state.ToolInfos {
		names = append(names, tool.Name)
	}
	for _, tool := range state.DeferredToolInfos {
		names = append(names, tool.Name)
	}
	for _, msg := range state.Messages {
		if msg != nil {
			for _, block := range msg.ContentBlocks {
				if block != nil && block.FunctionToolCall != nil {
					names = append(names, block.FunctionToolCall.Name)
				}
			}
		}
	}
	r, obs, err := p.reducerWithObservation(rewriteCtx, names, state.DeferredToolInfos)
	if err != nil {
		usageState.clearAdmissionConfig()
		return ctx, nil, err
	}
	_, reduced, err := r.BeforeModelRewriteState(rewriteCtx, state, mc)
	if err != nil {
		usageState.clearAdmissionConfig()
		return ctx, nil, err
	}
	var m ContextMeasurement
	if p.cfg.Budget.Version >= 7 && obs != nil && obs.hasFirst && !obs.didClear &&
		slices.Equal(reduced.Messages, state.Messages) &&
		slices.Equal(reduced.ToolInfos, state.ToolInfos) &&
		slices.Equal(reduced.DeferredToolInfos, state.DeferredToolInfos) {
		m = obs.firstMeasurement
	} else {
		m, err = p.measureMainContext(rewriteCtx, reduced.Messages, reduced.ToolInfos, reduced.DeferredToolInfos)
		if err != nil {
			usageState.clearAdmissionConfig()
			return ctx, nil, err
		}
	}
	reason := p.cfg.Budget.compactionReason(m, false)
	observability.L(ctx).Info("Context measured", append([]zap.Field{zap.String("event.action", "context-measured"), zap.Bool("custom.context.should_compact", reason != "")}, p.cfg.Budget.measurementLogFields(m, reason)...)...)
	if !p.cfg.Budget.shouldCompact(m) {
		anchoredState, aErr := p.applyTailAnchorIfFits(rewriteCtx, reduced)
		if aErr != nil {
			usageState.clearAdmissionConfig()
			return ctx, nil, aErr
		}
		return ctx, anchoredState, nil
	}
	msgs, err := p.compactStage(rewriteCtx, reduced.Messages, reduced.ToolInfos, false, reduced.DeferredToolInfos)
	if err != nil {
		usageState.clearAdmissionConfig()
		return ctx, nil, err
	}
	out := *reduced
	out.Messages = msgs
	if err = emitContextReplacement(ctx, msgs, "context_compacted_v1"); err != nil {
		usageState.clearAdmissionConfig()
		return ctx, nil, err
	}
	p.commitCompaction(rewriteCtx, reduced.Messages, msgs)
	anchoredState, aErr := p.applyTailAnchorIfFits(rewriteCtx, &out)
	if aErr != nil {
		usageState.clearAdmissionConfig()
		return ctx, nil, aErr
	}
	return ctx, anchoredState, nil
}

func (p *ContextPipeline) RetryConfig() *adk.TypedModelRetryConfig[*schema.AgenticMessage] {
	return &adk.TypedModelRetryConfig[*schema.AgenticMessage]{MaxRetries: 2, BackoffFunc: func(context.Context, int) time.Duration { return 0 }, ShouldRetry: func(ctx context.Context, retry *adk.TypedRetryContext[*schema.AgenticMessage]) *adk.TypedRetryDecision[*schema.AgenticMessage] {
		if decision := p.retryIncompleteOutput(retry); decision != nil {
			return decision
		}
		var failure *ModelError
		if !errors.As(retry.Err, &failure) || !isContextOverflow(failure.Code) {
			return nil
		}
		if retry.RetryAttempt > 2 || (retry.OutputMessage != nil && len(retry.OutputMessage.ContentBlocks) > 0) {
			return nil
		}
		opts := model.GetCommonOptions(nil, retry.Options...)
		usageState := p.usageState(ctx)
		var configID, recordedMode string
		if p.cfg.Budget.Version >= 7 {
			var err error
			configID, recordedMode, _, err = p.currentModelAdmissionState(ctx)
			if err != nil {
				usageState.clearAdmissionConfig()
				return &adk.TypedRetryDecision[*schema.AgenticMessage]{RewriteError: err}
			}
		}
		retryCtx := withAdmissionState(ctx, configID, recordedMode)
		if p.cfg.Budget.Version >= 7 {
			entryMode := "local"
			if p.getAnchor(retryCtx) != nil {
				entryMode = "usage_delta"
			}
			usageState.setAdmissionConfig(configID, entryMode)
		}
		cleanRetryInputs := stripHumanPresenceV3TailAnchors(stripEphemeralVisionMessages(retry.InputMessages))
		msgs, err := p.compactStage(retryCtx, cleanRetryInputs, opts.Tools, true, opts.DeferredTools)
		if err != nil {
			usageState.clearAdmissionConfig()
			return &adk.TypedRetryDecision[*schema.AgenticMessage]{RewriteError: err}
		}
		before, err := p.cfg.Budget.measureContext(cleanRetryInputs, opts.Tools, p.cfg.Budget.OutputReserveTokens, false, opts.DeferredTools)
		if err != nil {
			usageState.clearAdmissionConfig()
			return &adk.TypedRetryDecision[*schema.AgenticMessage]{RewriteError: err}
		}
		after, err := p.cfg.Budget.measureContext(msgs, opts.Tools, p.cfg.Budget.OutputReserveTokens, false, opts.DeferredTools)
		if err != nil {
			usageState.clearAdmissionConfig()
			return &adk.TypedRetryDecision[*schema.AgenticMessage]{RewriteError: err}
		}
		if !p.cfg.Budget.fits(after) || (after.EstimatedTokens >= before.EstimatedTokens && after.TransportBytes >= before.TransportBytes) {
			usageState.clearAdmissionConfig()
			return &adk.TypedRetryDecision[*schema.AgenticMessage]{RewriteError: &ModelError{Code: "context_unrecoverable"}}
		}
		if err = emitContextReplacement(ctx, msgs, "context_overflow_recovered_v1"); err != nil {
			usageState.clearAdmissionConfig()
			return &adk.TypedRetryDecision[*schema.AgenticMessage]{RewriteError: err}
		}
		p.commitCompaction(retryCtx, cleanRetryInputs, msgs)
		modified := msgs
		if p.cfg.Budget.HumanPresenceV3 {
			anchored, aErr := p.prepareModelInput(retryCtx, msgs)
			if aErr != nil {
				usageState.clearAdmissionConfig()
				return &adk.TypedRetryDecision[*schema.AgenticMessage]{RewriteError: aErr}
			}
			if m, mErr := p.cfg.Budget.measureContext(anchored, opts.Tools, p.cfg.Budget.OutputReserveTokens, false, opts.DeferredTools); mErr == nil && p.cfg.Budget.fits(m) {
				modified = anchored
			}
		}
		persistModified := true
		if p.cfg.Budget.Vision && p.cfg.LoadVisionImage != nil {
			withVision, vErr := p.appendVisionIfFits(retryCtx, modified, opts.Tools, opts.DeferredTools)
			if vErr != nil {
				usageState.clearAdmissionConfig()
				return &adk.TypedRetryDecision[*schema.AgenticMessage]{RewriteError: vErr}
			}
			if len(withVision) != len(modified) {
				modified = withVision
				// emitContextReplacement already durably saved the compacted non-vision messages;
				// keep PersistModifiedInputMessages false so ephemeral base64 images never enter runtime_session_events.
				persistModified = false
			}
		}
		return &adk.TypedRetryDecision[*schema.AgenticMessage]{Retry: true, ModifiedInputMessages: modified, PersistModifiedInputMessages: persistModified, RejectReason: "context_overflow"}
	}}
}

func emitContextReplacement(ctx context.Context, messages []*schema.AgenticMessage, reason string) error {
	start := 0
	for start < len(messages) && messages[start] != nil && messages[start].Role == schema.AgenticRoleTypeSystem {
		start++
	}
	msgs := messages[start:]
	return adk.TypedSendEvent(ctx, &adk.TypedAgentEvent[*schema.AgenticMessage]{SessionEventVariant: &adk.SessionEventVariant[*schema.AgenticMessage]{Event: &adk.SessionEvent[*schema.AgenticMessage]{Kind: adk.SessionEventMessagesReplaced, Extra: map[string]any{"_eino_reason": reason}, MessagesReplaced: &msgs}}})
}

// A complete assistant/tool round is indivisible, including multiple results.
// Ordinary messages are one unit; malformed/incomplete rounds stay together.
func contextUnits(messages []*schema.AgenticMessage) [][]*schema.AgenticMessage {
	out := [][]*schema.AgenticMessage{}
	for i := 0; i < len(messages); {
		end := i + 1
		msg := messages[i]
		if msg != nil && msg.Role == schema.AgenticRoleTypeAssistant && hasToolCalls(msg) {
			for end < len(messages) && messages[end] != nil && hasToolResults(messages[end]) {
				end++
			}
		}
		out = append(out, messages[i:end])
		i = end
	}
	return out
}

func isContextRequest(msg *schema.AgenticMessage) bool {
	if msg == nil || msg.Role != schema.AgenticRoleTypeUser || hasToolResults(msg) || isContextSummary(msg) || isEphemeralVisionMessage(msg) {
		return false
	}
	if msg.Extra["teamie_context_data"] == contextProfileV1 {
		request, _ := msg.Extra["teamie_context_request"].(bool)
		return request
	}
	return true
}
func isContextSummary(msg *schema.AgenticMessage) bool {
	return msg != nil && msg.Role == schema.AgenticRoleTypeUser && msg.Extra["teamie_context_summary"] == contextProfileV1
}

func (p *ContextPipeline) partition(messages []*schema.AgenticMessage, force bool) (systems, prefix, tail []*schema.AgenticMessage) {
	start := 0
	for start < len(messages) && messages[start] != nil && messages[start].Role == schema.AgenticRoleTypeSystem {
		start++
	}
	systems = messages[:start]
	units := contextUnits(messages[start:])
	if len(units) == 0 {
		return
	}
	limit := p.cfg.Budget.TailTokenLimit
	if force {
		limit /= 2
		m, err := p.cfg.Budget.measureContext(messages[start:], nil, p.cfg.Budget.OutputReserveTokens, false)
		if err == nil {
			limit = min(limit, m.EstimatedTokens/2)
		}
	}
	cut := len(units)
	if p.cfg.Budget.Version >= 6 {
		cut, tail = p.longContextTail(units, limit)
	}
	for p.cfg.Budget.Version < 6 && cut > 0 {
		candidate := append(append([]*schema.AgenticMessage{}, units[cut-1]...), tail...)
		m, err := p.cfg.Budget.measureContext(candidate, nil, p.cfg.Budget.OutputReserveTokens, false)
		if len(tail) > 0 && (err != nil || m.EstimatedTokens > limit) {
			break
		}
		tail = candidate
		cut--
	}
	for _, unit := range units[:cut] {
		prefix = append(prefix, unit...)
	}
	// Preserve the latest actual input independently of the number of tool
	// messages since it. A long task can therefore compact earlier rounds.
	for _, msg := range tail {
		if isContextRequest(msg) {
			return
		}
	}
	for i := len(prefix) - 1; i >= 0; i-- {
		if isContextRequest(prefix[i]) {
			tail = append([]*schema.AgenticMessage{prefix[i]}, tail...)
			prefix = append(append([]*schema.AgenticMessage{}, prefix[:i]...), prefix[i+1:]...)
			break
		}
	}
	return
}

func contextSourceValue(sources []InputSource) any {
	raw, _ := json.Marshal(sources)
	var value any
	_ = json.Unmarshal(raw, &value)
	return value
}

func contextSources(messages []*schema.AgenticMessage) []InputSource {
	refs := []InputSource{}
	seen := map[string]bool{}
	appendRef := func(ref InputSource) {
		key := ref.WorkspaceID + "/" + ref.ConversationID + "/" + ref.MessageID + "/" + ref.EventID
		if ref.ConversationID != "" && ref.MessageID != "" && !seen[key] {
			seen[key] = true
			refs = append(refs, ref)
		}
	}
	for _, msg := range messages {
		if isContextSummary(msg) || (msg != nil && msg.Role == schema.AgenticRoleTypeUser && msg.Extra["teamie_context_data"] == contextProfileV1) {
			raw, _ := json.Marshal(msg.Extra["teamie_context_sources"])
			var prev []InputSource
			if json.Unmarshal(raw, &prev) == nil {
				for _, ref := range prev {
					appendRef(ref)
				}
			}
			continue
		}
		if msg == nil || msg.Role != schema.AgenticRoleTypeUser || hasToolResults(msg) {
			continue
		}
		text := stripHumanPresenceV3TailAnchor(agenticText(msg))
		if strings.HasPrefix(text, "TEAMIE_NEW_MESSAGE\n") {
			if in, ok := parseV3NewMessageEnvelope(text); ok {
				sources, _ := inputSources([]Input{in})
				for _, ref := range sources {
					appendRef(ref)
				}
			}
			continue
		}
		for _, marker := range []string{"TEAMIE_NEW_MESSAGE ", "TEAMIE_TASK_NOTIFICATION ", "TEAMIE_SCHEDULE_WAKEUP ", "TEAMIE_APP_NOTIFICATION ", "TEAMIE_UNREAD_DIGEST ", "TEAMIE_PLATFORM_ANNOUNCEMENT "} {
			if strings.HasPrefix(text, marker) {
				var in Input
				if json.Unmarshal([]byte(strings.TrimPrefix(text, marker)), &in) == nil {
					sources, _ := inputSources([]Input{in})
					for _, ref := range sources {
						appendRef(ref)
					}
				}
				break
			}
		}
	}
	if len(refs) > 32 {
		refs = refs[len(refs)-32:]
	}
	return refs
}
