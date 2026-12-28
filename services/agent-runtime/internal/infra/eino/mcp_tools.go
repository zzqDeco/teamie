package eino

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	einomcp "github.com/cloudwego/eino-ext/components/tool/mcp"
	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/schema"
	"github.com/mark3labs/mcp-go/mcp"
	"go.uber.org/zap"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"teamie/pkg/observability"
	"teamie/services/agent-runtime/internal/domain"
	"time"
)

const (
	mcpToolsObservationCallID     = "__mcp_tools__"
	mcpToolsObservationKind       = "mcp_tools_snapshot/v1"
	presenceInitObservationCallID = "__presence_init__"
	presenceInitObservationKind   = "presence_snapshot/v1"
	defaultUnreadDigestInterval   = time.Minute
)

const marketplaceAppGuidance = `

Marketplace Group Apps (MCP Tools & TEAMIE_APP_NOTIFICATION):
- In group conversations with installed Marketplace apps, external MCP tools are exposed as mcp__<slug>__<tool>.
- Each MCP tool is pre-bound to its group conversation and authenticates with a short-lived symmetric Context Token (carrying your userId, displayName, workspaceId, conversationId, and appId).
- If a tool returns mcp_result_unknown, its action may already have completed. Inspect current app state with a read tool before deciding what remains to do; do not repeat the action or claim success without evidence.
- When an installed Marketplace app's MCP server pushes a notification, Runtime delivers a TEAMIE_APP_NOTIFICATION input envelope with body containing appId, slug, appName, method, and params.
- Upon receiving TEAMIE_APP_NOTIFICATION or a group message about an app, inspect the state or invoke the appropriate mcp__<slug>__<tool> tools, and call im_send_message only when you want to speak in the group conversation.`

type imMarketplaceApp struct {
	ID          string `json:"id"`
	Slug        string `json:"slug"`
	Name        string `json:"name"`
	Description string `json:"description"`
	WebURL      string `json:"webUrl"`
	MCPURL      string `json:"mcpUrl"`
	Enabled     bool   `json:"enabled"`
}

type imConversationAppSession struct {
	App       imMarketplaceApp `json:"app"`
	Token     string           `json:"token"`
	ExpiresAt string           `json:"expiresAt"`
}

// AppNotificationBody is the JSON payload stored in Input.Body for TEAMIE_APP_NOTIFICATION inputs.
type AppNotificationBody struct {
	AppID   string          `json:"appId"`
	Slug    string          `json:"slug"`
	AppName string          `json:"appName"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type mcpPinnedToolSpec struct {
	AppID          string           `json:"appId"`
	AppSlug        string           `json:"appSlug"`
	AppName        string           `json:"appName"`
	MCPURL         string           `json:"mcpUrl"`
	WorkspaceID    string           `json:"workspaceId"`
	ConversationID string           `json:"conversationId"`
	ExposedName    string           `json:"exposedName"`
	RemoteName     string           `json:"remoteName"`
	ToolInfo       *schema.ToolInfo `json:"toolInfo"`
}

func (t *Tools) discoverConversationSpecs(ctx context.Context, wsID, convID string, usedNames map[string]struct{}) ([]mcpPinnedToolSpec, error) {
	if !domain.ValidUUID(convID) || t == nil || t.IM == nil || strings.TrimSpace(t.IM.marketplaceBaseURL()) == "" {
		return nil, nil
	}
	if !domain.ValidUUID(wsID) {
		if b, err := t.IM.Bootstrap(ctx); err == nil {
			for _, c := range b.Conversations {
				if c.ID == convID {
					wsID = c.WorkspaceID
					break
				}
			}
		}
	}
	var appsOut struct {
		Apps []imMarketplaceApp `json:"apps"`
	}
	if err := t.IM.CallMarketplace(ctx, http.MethodGet, "/api/v1/conversations/"+url.PathEscape(convID)+"/apps", nil, &appsOut); err != nil {
		var api *APIError
		if errors.As(err, &api) && (api.Status == 400 || api.Status == 403 || api.Status == 404) {
			return nil, nil
		}
		return nil, err
	}
	if len(appsOut.Apps) == 0 {
		return nil, nil
	}
	sort.Slice(appsOut.Apps, func(i, j int) bool {
		if appsOut.Apps[i].Slug != appsOut.Apps[j].Slug {
			return appsOut.Apps[i].Slug < appsOut.Apps[j].Slug
		}
		return appsOut.Apps[i].ID < appsOut.Apps[j].ID
	})
	specs := []mcpPinnedToolSpec{}
	for _, app := range appsOut.Apps {
		if !app.Enabled || strings.TrimSpace(app.MCPURL) == "" {
			continue
		}
		var sessOut imConversationAppSession
		if err := t.IM.CallMarketplace(ctx, http.MethodPost, "/api/v1/conversations/"+url.PathEscape(convID)+"/apps/"+url.PathEscape(app.ID)+"/session", map[string]any{}, &sessOut); err != nil {
			var api *APIError
			if errors.As(err, &api) && (api.Status == 400 || api.Status == 403 || api.Status == 404) {
				continue
			}
			return nil, err
		}
		if sessOut.App.MCPURL == "" {
			sessOut.App = app
		}
		discovered, discoverErr := discoverMCPAppTools(ctx, sessOut)
		if discoverErr != nil {
			observability.L(ctx).Warn(
				"MCP app tool discovery failed",
				zap.String("event.action", "mcp-tool-discovery-failed"),
				zap.String("custom.app.id", observability.ID(app.ID)),
			)
			continue
		}
		for _, item := range discovered {
			exposedName := formatMCPToolName(app.Slug, item.Name, usedNames, convID)
			pinnedInfo := &schema.ToolInfo{
				Name:        exposedName,
				Desc:        fmt.Sprintf("[Marketplace App %q (slug=%s, appId=%s, workspaceId=%s, conversationId=%s)] %s", app.Name, app.Slug, app.ID, wsID, convID, strings.TrimSpace(item.Desc)),
				Extra:       item.Extra,
				ParamsOneOf: item.ParamsOneOf,
			}
			specs = append(specs, mcpPinnedToolSpec{
				AppID:          app.ID,
				AppSlug:        app.Slug,
				AppName:        app.Name,
				MCPURL:         sessOut.App.MCPURL,
				WorkspaceID:    wsID,
				ConversationID: convID,
				ExposedName:    exposedName,
				RemoteName:     item.Name,
				ToolInfo:       pinnedInfo,
			})
		}
	}
	return specs, nil
}

func (t *Tools) discoverOrRestoreConversationMCPTools(ctx context.Context, run *Run, wsID, convID string) ([]*mcpToolWrapper, error) {
	if t == nil || t.Store == nil || t.Store.DB == nil || run == nil || !domain.ValidUUID(convID) {
		return nil, nil
	}
	obsCallID := mcpToolsObservationCallID + ":" + convID
	rawSnap, found, err := t.Store.DB.ReadObservation(ctx, run.ID, obsCallID, mcpToolsObservationKind)
	if err != nil {
		return nil, err
	}
	if found {
		var specs []mcpPinnedToolSpec
		if err := json.Unmarshal(rawSnap, &specs); err != nil {
			return nil, ErrReplayConflict
		}
		out := make([]*mcpToolWrapper, 0, len(specs))
		for _, spec := range specs {
			if spec.ToolInfo == nil || spec.ExposedName == "" {
				return nil, ErrReplayConflict
			}
			out = append(out, &mcpToolWrapper{tools: t, spec: spec})
		}
		return out, nil
	}

	specs := []mcpPinnedToolSpec{}
	if (t.FlagsFile == "" || runtimeFlag(t.FlagsFile, "im.marketplace.enabled")) && t.IM != nil && strings.TrimSpace(t.IM.marketplaceBaseURL()) != "" {
		discovered, err := t.discoverConversationSpecs(ctx, wsID, convID, map[string]struct{}{})
		if err != nil {
			return nil, err
		}
		if len(discovered) > 0 {
			specs = discovered
		}
	}
	snapBytes, err := json.Marshal(specs)
	if err != nil {
		return nil, err
	}
	if err := t.Store.DB.SaveObservation(ctx, t.Lease, run.ID, obsCallID, mcpToolsObservationKind, snapBytes); err != nil {
		return nil, err
	}
	out := make([]*mcpToolWrapper, 0, len(specs))
	for _, spec := range specs {
		out = append(out, &mcpToolWrapper{tools: t, spec: spec})
	}
	return out, nil
}

type mcpDynamicToolMiddleware struct {
	*adk.TypedBaseChatModelAgentMiddleware[*schema.AgenticMessage]
	tools *Tools
}

// NewMCPDynamicToolMiddleware mounts or unmounts the active group conversation's MCP tools
// in state.ToolInfos before every model call within a Turn.
func (t *Tools) NewMCPDynamicToolMiddleware() adk.TypedChatModelAgentMiddleware[*schema.AgenticMessage] {
	return &mcpDynamicToolMiddleware{
		TypedBaseChatModelAgentMiddleware: &adk.TypedBaseChatModelAgentMiddleware[*schema.AgenticMessage]{},
		tools:                             t,
	}
}

func (m *mcpDynamicToolMiddleware) BeforeModelRewriteState(
	ctx context.Context,
	state *adk.TypedChatModelAgentState[*schema.AgenticMessage],
	_ *adk.TypedModelContext[*schema.AgenticMessage],
) (context.Context, *adk.TypedChatModelAgentState[*schema.AgenticMessage], error) {
	if state == nil || m == nil || m.tools == nil {
		return ctx, state, nil
	}
	run, err := CurrentRun(ctx)
	if err != nil || run == nil {
		return ctx, state, nil
	}
	baseInfos := make([]*schema.ToolInfo, 0, len(state.ToolInfos))
	for _, info := range state.ToolInfos {
		if info != nil && strings.HasPrefix(info.Name, "mcp__") {
			continue
		}
		baseInfos = append(baseInfos, info)
	}
	wsID, convID, convType := m.tools.activeConversation(run)
	if convID == "" || convType != "group" {
		run.setMCPTools(nil)
		if len(baseInfos) == len(state.ToolInfos) {
			return ctx, state, nil
		}
		copyState := *state
		copyState.ToolInfos = baseInfos
		return ctx, &copyState, nil
	}
	wrappers, err := m.tools.discoverOrRestoreConversationMCPTools(ctx, run, wsID, convID)
	if err != nil {
		return ctx, nil, err
	}
	toolMap := make(map[string]*mcpToolWrapper, len(wrappers))
	for _, w := range wrappers {
		info, infoErr := w.Info(ctx)
		if infoErr != nil {
			return ctx, nil, infoErr
		}
		if info != nil && info.Name != "" {
			baseInfos = append(baseInfos, info)
			toolMap[info.Name] = w
		}
	}
	run.setMCPTools(toolMap)
	copyState := *state
	copyState.ToolInfos = baseInfos
	return ctx, &copyState, nil
}

// HandleUnknownMCPTool dispatches dynamically mounted mcp__<slug>__<tool> invocations via
// compose.ToolsNodeConfig.UnknownToolsHandler while preserving durable receipts.
func (t *Tools) HandleUnknownMCPTool(ctx context.Context, name, input string) (string, error) {
	run, err := CurrentRun(ctx)
	if err != nil {
		return "", err
	}
	if strings.HasPrefix(name, "mcp__") {
		wsID, convID, convType := t.activeConversation(run)
		if convID != "" && convType == "group" {
			if wrapper := run.getMCPTool(name); wrapper != nil && wrapper.spec.ConversationID == convID && wrapper.spec.WorkspaceID == wsID {
				return wrapper.InvokableRun(ctx, input)
			}
			wrappers, discoverErr := t.discoverOrRestoreConversationMCPTools(ctx, run, wsID, convID)
			if discoverErr == nil {
				toolMap := make(map[string]*mcpToolWrapper, len(wrappers))
				for _, w := range wrappers {
					if w.spec.ExposedName != "" {
						toolMap[w.spec.ExposedName] = w
					}
				}
				run.setMCPTools(toolMap)
				if wrapper := toolMap[name]; wrapper != nil {
					return wrapper.InvokableRun(ctx, input)
				}
			}
		}
	}
	trimmed := strings.TrimSpace(input)
	if trimmed == "" || !json.Valid([]byte(trimmed)) {
		obs, execErr := t.execute(ctx, name, trimmed, func(context.Context, string) (*Observation, error) {
			return &Observation{OK: false, Error: "unknown_tool"}, nil
		})
		if execErr != nil {
			return "", execErr
		}
		return marshalObservation(ctx, obs)
	}
	obs, execErr := t.execute(ctx, name, json.RawMessage(trimmed), func(context.Context, string) (*Observation, error) {
		return &Observation{OK: false, Error: "unknown_tool"}, nil
	})
	if execErr != nil {
		return "", execErr
	}
	return marshalObservation(ctx, obs)
}

// BuildMCPTools discovers or restores the Run-pinned Marketplace MCP tools for any group
// conversations present in the Run's inputs using github.com/cloudwego/eino-ext/components/tool/mcp.
func (t *Tools) BuildMCPTools(ctx context.Context, run *Run) ([]tool.BaseTool, error) {
	if t == nil || t.Store == nil || t.Store.DB == nil || run == nil {
		return nil, nil
	}
	rawSnap, found, err := t.Store.DB.ReadObservation(ctx, run.ID, mcpToolsObservationCallID, mcpToolsObservationKind)
	if err != nil {
		return nil, err
	}
	if found {
		var specs []mcpPinnedToolSpec
		if err := json.Unmarshal(rawSnap, &specs); err != nil {
			return nil, ErrReplayConflict
		}
		out := make([]tool.BaseTool, 0, len(specs))
		for _, spec := range specs {
			if spec.ToolInfo == nil || spec.ExposedName == "" {
				return nil, ErrReplayConflict
			}
			out = append(out, &mcpToolWrapper{tools: t, spec: spec})
		}
		return out, nil
	}

	// Historical or already-started Runs without a pinned MCP snapshot must not
	// acquire new tools on replay.
	existingModels, err := t.Store.DB.ListModelCallResponses(ctx, run.ID)
	if err != nil {
		return nil, err
	}
	if len(existingModels) > 0 {
		return nil, nil
	}

	if t.FlagsFile != "" && !runtimeFlag(t.FlagsFile, "im.marketplace.enabled") {
		return nil, nil
	}
	if t.IM == nil || strings.TrimSpace(t.IM.marketplaceBaseURL()) == "" {
		return nil, nil
	}

	convWorkspaces := map[string]string{}
	convIDs := []string{}
	for _, in := range run.Inputs {
		if domain.ValidUUID(in.ConversationID) {
			if _, exists := convWorkspaces[in.ConversationID]; !exists {
				convWorkspaces[in.ConversationID] = in.WorkspaceID
				convIDs = append(convIDs, in.ConversationID)
			} else if convWorkspaces[in.ConversationID] == "" && in.WorkspaceID != "" {
				convWorkspaces[in.ConversationID] = in.WorkspaceID
			}
		}
	}
	if len(convIDs) == 0 {
		return nil, nil
	}
	sort.Strings(convIDs)

	specs := []mcpPinnedToolSpec{}
	usedNames := map[string]struct{}{}
	for _, convID := range convIDs {
		discovered, err := t.discoverConversationSpecs(ctx, convWorkspaces[convID], convID, usedNames)
		if err != nil {
			return nil, err
		}
		specs = append(specs, discovered...)
	}
	if len(specs) == 0 {
		return nil, nil
	}
	snapBytes, err := json.Marshal(specs)
	if err != nil {
		return nil, err
	}
	if err := t.Store.DB.SaveObservation(ctx, t.Lease, run.ID, mcpToolsObservationCallID, mcpToolsObservationKind, snapBytes); err != nil {
		return nil, err
	}
	out := make([]tool.BaseTool, 0, len(specs))
	for _, spec := range specs {
		out = append(out, &mcpToolWrapper{tools: t, spec: spec})
	}
	return out, nil
}

func discoverMCPAppTools(ctx context.Context, sess imConversationAppSession) ([]*schema.ToolInfo, error) {
	discoverCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	headers := map[string]string{
		"Authorization": "Bearer " + sess.Token,
	}
	cli, err := newMCPHTTPClient(discoverCtx, sess.App.MCPURL, headers)
	if err != nil {
		return nil, err
	}
	defer func() { _ = cli.Close() }()

	if err := cli.Start(discoverCtx); err != nil {
		return nil, err
	}
	if _, err := cli.Initialize(discoverCtx, mcp.InitializeRequest{
		Params: mcp.InitializeParams{
			ProtocolVersion: mcp.LATEST_PROTOCOL_VERSION,
			ClientInfo: mcp.Implementation{
				Name:    "teamie-agent-runtime",
				Version: "1.0.0",
			},
		},
	}); err != nil {
		return nil, err
	}

	einoTools, err := einomcp.GetTools(discoverCtx, &einomcp.Config{
		Cli:           cli,
		CustomHeaders: headers,
	})
	if err != nil {
		return nil, err
	}

	infos := make([]*schema.ToolInfo, 0, len(einoTools))
	for _, bt := range einoTools {
		info, err := bt.Info(discoverCtx)
		if err != nil {
			return nil, err
		}
		if info == nil || strings.TrimSpace(info.Name) == "" {
			continue
		}
		infos = append(infos, info)
	}
	sort.Slice(infos, func(i, j int) bool {
		return infos[i].Name < infos[j].Name
	})
	return infos, nil
}

func sanitizeMCPToolSegment(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	res := strings.Trim(b.String(), "_")
	if res == "" {
		return "tool"
	}
	return res
}

func formatMCPToolName(slug, remoteName string, used map[string]struct{}, convID string) string {
	base := "mcp__" + sanitizeMCPToolSegment(slug) + "__" + sanitizeMCPToolSegment(remoteName)
	if _, exists := used[base]; !exists && len(base) <= 64 {
		used[base] = struct{}{}
		return base
	}
	// Include the original identity, not its lossy normalized spelling or a
	// conversation prefix. Check every candidate, including hash collisions.
	identity, _ := json.Marshal([]string{slug, remoteName, convID})
	for attempt := 0; ; attempt++ {
		suffix := "__" + digest([]byte(fmt.Sprintf("%s/%d", identity, attempt)))[:16]
		candidate := base[:min(len(base), 64-len(suffix))] + suffix
		if _, exists := used[candidate]; !exists {
			used[candidate] = struct{}{}
			return candidate
		}
	}
}

type mcpToolWrapper struct {
	tools *Tools
	spec  mcpPinnedToolSpec
}

func (w *mcpToolWrapper) Info(_ context.Context) (*schema.ToolInfo, error) {
	return w.spec.ToolInfo, nil
}

func (w *mcpToolWrapper) InvokableRun(ctx context.Context, argumentsInJSON string, opts ...tool.Option) (string, error) {
	trimmed := strings.TrimSpace(argumentsInJSON)
	if trimmed == "" {
		trimmed = "{}"
	}
	if !json.Valid([]byte(trimmed)) {
		obs, err := w.tools.execute(ctx, w.spec.ExposedName, trimmed, func(context.Context, string) (*Observation, error) {
			return &Observation{Error: "invalid_arguments"}, nil
		})
		if err != nil {
			return "", err
		}
		return marshalObservation(ctx, obs)
	}

	obs, err := w.tools.execute(ctx, w.spec.ExposedName, json.RawMessage(trimmed), func(execCtx context.Context, requestID string) (*Observation, error) {
		if w.tools.FlagsFile != "" && !runtimeFlag(w.tools.FlagsFile, "im.marketplace.enabled") {
			return &Observation{Error: "feature_disabled"}, nil
		}
		var sessOut imConversationAppSession
		if err := w.tools.IM.CallMarketplace(execCtx, http.MethodPost, "/api/v1/conversations/"+url.PathEscape(w.spec.ConversationID)+"/apps/"+url.PathEscape(w.spec.AppID)+"/session", map[string]any{}, &sessOut); err != nil {
			return observeError(err), nil
		}
		callCtx, cancel := context.WithTimeout(execCtx, 15*time.Second)
		defer cancel()

		headers := map[string]string{
			"Authorization": "Bearer " + sessOut.Token,
		}
		mcpURL := sessOut.App.MCPURL
		if mcpURL == "" {
			mcpURL = w.spec.MCPURL
		}
		cli, err := newMCPHTTPClient(callCtx, mcpURL, headers)
		if err != nil {
			return &Observation{Error: "mcp_unavailable"}, nil
		}
		defer func() { _ = cli.Close() }()

		if err := cli.Start(callCtx); err != nil {
			return &Observation{Error: "mcp_unavailable"}, nil
		}
		if _, err := cli.Initialize(callCtx, mcp.InitializeRequest{
			Params: mcp.InitializeParams{
				ProtocolVersion: mcp.LATEST_PROTOCOL_VERSION,
				ClientInfo: mcp.Implementation{
					Name:    "teamie-agent-runtime",
					Version: "1.0.0",
				},
			},
		}); err != nil {
			return &Observation{Error: "mcp_unavailable"}, nil
		}

		receivedResult := false
		einoTools, err := einomcp.GetTools(callCtx, &einomcp.Config{
			Cli:           cli,
			ToolNameList:  []string{w.spec.RemoteName},
			CustomHeaders: headers,
			ToolCallResultHandler: func(_ context.Context, _ string, result *mcp.CallToolResult) (*mcp.CallToolResult, error) {
				receivedResult = true
				return result, nil
			},
		})
		if err != nil || len(einoTools) == 0 {
			return &Observation{Error: "mcp_tool_not_found"}, nil
		}
		invokable, ok := einoTools[0].(tool.InvokableTool)
		if !ok {
			return &Observation{Error: "mcp_tool_not_found"}, nil
		}
		callOpts := append(append([]tool.Option{}, opts...), einomcp.WithCustomHeaders(map[string]string{
			"Authorization":   headers["Authorization"],
			"Idempotency-Key": requestID,
		}))
		rawOut, err := invokable.InvokableRun(callCtx, trimmed, callOpts...)
		if err != nil {
			code := "mcp_tool_error"
			if !receivedResult {
				code = "mcp_result_unknown"
			}
			return &Observation{
				OK:    false,
				Error: code,
				Data: map[string]any{
					"appId":          w.spec.AppID,
					"slug":           w.spec.AppSlug,
					"workspaceId":    w.spec.WorkspaceID,
					"conversationId": w.spec.ConversationID,
					"tool":           w.spec.RemoteName,
				},
			}, nil
		}
		var parsed any
		if err := json.Unmarshal([]byte(rawOut), &parsed); err != nil {
			parsed = rawOut
		}
		return &Observation{
			OK: true,
			Data: map[string]any{
				"appId":          w.spec.AppID,
				"slug":           w.spec.AppSlug,
				"workspaceId":    w.spec.WorkspaceID,
				"conversationId": w.spec.ConversationID,
				"tool":           w.spec.RemoteName,
				"result":         parsed,
			},
		}, nil
	})
	if err != nil {
		return "", err
	}
	return marshalObservation(ctx, obs)
}

var _ tool.InvokableTool = (*mcpToolWrapper)(nil)
