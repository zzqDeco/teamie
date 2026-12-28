package eino

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/cloudwego/eino/schema"
	"strings"
	"time"
)

const (
	humanPresenceV3TailAnchorPrefix      = "\n\n[TEAMIE_TURN_ANCHOR_V3]\n"
	humanPresenceV3TailAnchorLine1Prefix = "[当前时间感知] "
	humanPresenceV3TailAnchorLine2Prefix = "[人设与表达锚点] 你是「"
	humanPresenceV3TailAnchorLine2Suffix = "）。请先在普通 assistant 文本中写 1–2 句第一人称「内心OS」（严禁写 1. 2. 官僚自检清单），确需发言时再调 im_send_message 用口语短句自然分泡（非代码场景不用 Markdown 标题/列表/粗体，单行短句末尾不打句号，禁绝客服套话与句尾反问）。"
)

func isValidHumanPresenceV3TailAnchor(candidate string) bool {
	if !strings.HasPrefix(candidate, humanPresenceV3TailAnchorPrefix) {
		return false
	}
	rest := strings.TrimPrefix(candidate, humanPresenceV3TailAnchorPrefix)
	line1, line2, ok := strings.Cut(rest, "\n")
	if !ok || strings.Contains(line2, "\n") {
		return false
	}
	return strings.HasPrefix(line1, humanPresenceV3TailAnchorLine1Prefix) &&
		strings.HasPrefix(line2, humanPresenceV3TailAnchorLine2Prefix) &&
		strings.HasSuffix(line2, humanPresenceV3TailAnchorLine2Suffix)
}

func splitHumanPresenceV3TailAnchor(text string) (string, string, bool) {
	idx := strings.LastIndex(text, humanPresenceV3TailAnchorPrefix)
	if idx < 0 || !isValidHumanPresenceV3TailAnchor(text[idx:]) {
		return text, "", false
	}
	prefix := text[:idx]
	if strings.HasPrefix(text, "TEAMIE_NEW_MESSAGE\n") {
		if !strings.HasSuffix(prefix, "\n"+v3UntrustedBodyEnd) && !strings.HasSuffix(prefix, "\n"+v3UntrustedForwardedEnd) && !strings.HasSuffix(prefix, "\n"+v3UntrustedForwardedBundleEnd) {
			return text, "", false
		}
	}
	return prefix, text[idx:], true
}

func stripHumanPresenceV3TailAnchor(text string) string {
	prefix, _, ok := splitHumanPresenceV3TailAnchor(text)
	if !ok {
		return text
	}
	return prefix
}

func formatStepDispatchUTC(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Truncate(time.Second).Format(time.RFC3339)
}

func extractHumanPresenceV3TailAnchorDispatchedAt(messages []*schema.AgenticMessage) string {
	for i := len(messages) - 1; i >= 0; i-- {
		m := messages[i]
		if m == nil || m.Role != schema.AgenticRoleTypeUser || hasToolResults(m) || isContextSummary(m) || isEphemeralVisionMessage(m) {
			continue
		}
		_, anchor, ok := splitHumanPresenceV3TailAnchor(agenticText(m))
		if !ok {
			return ""
		}
		rest := strings.TrimPrefix(anchor, humanPresenceV3TailAnchorPrefix)
		line1, _, ok := strings.Cut(rest, "\n")
		if !ok {
			return ""
		}
		const utcMarker = " / UTC "
		utcIdx := strings.LastIndex(line1, utcMarker)
		if utcIdx < 0 {
			return ""
		}
		rawUTC := strings.TrimSpace(line1[utcIdx+len(utcMarker):])
		t, err := time.Parse("2006-01-02 15:04:05Z", rawUTC)
		if err != nil {
			return ""
		}
		return t.UTC().Format(time.RFC3339)
	}
	return ""
}

func hasHumanPresenceV3TailAnchor(text string) bool {
	return stripHumanPresenceV3TailAnchor(text) != text
}

func cloneAgenticMessages(messages []*schema.AgenticMessage) []*schema.AgenticMessage {
	if len(messages) == 0 {
		return nil
	}
	out := make([]*schema.AgenticMessage, len(messages))
	for i, m := range messages {
		if m == nil {
			continue
		}
		cp := *m
		if len(m.ContentBlocks) > 0 {
			cp.ContentBlocks = make([]*schema.ContentBlock, len(m.ContentBlocks))
			for j, block := range m.ContentBlocks {
				if block == nil {
					continue
				}
				bcp := *block
				if block.UserInputText != nil {
					ut := *block.UserInputText
					bcp.UserInputText = &ut
				}
				cp.ContentBlocks[j] = &bcp
			}
		}
		out[i] = &cp
	}
	return out
}

func stripHumanPresenceV3TailAnchors(messages []*schema.AgenticMessage) []*schema.AgenticMessage {
	if len(messages) == 0 {
		return messages
	}
	changed := false
	for _, m := range messages {
		if m != nil && m.Role == schema.AgenticRoleTypeUser && !hasToolResults(m) && hasHumanPresenceV3TailAnchor(agenticText(m)) {
			changed = true
			break
		}
	}
	if !changed {
		return messages
	}
	cloned := cloneAgenticMessages(messages)
	for _, m := range cloned {
		if m == nil || m.Role != schema.AgenticRoleTypeUser || hasToolResults(m) {
			continue
		}
		for _, block := range m.ContentBlocks {
			if block != nil && block.UserInputText != nil && hasHumanPresenceV3TailAnchor(block.UserInputText.Text) {
				block.UserInputText.Text = stripHumanPresenceV3TailAnchor(block.UserInputText.Text)
			}
		}
	}
	return cloned
}

var chineseWeekdays = [...]string{"周日", "周一", "周二", "周三", "周四", "周五", "周六"}

func formatDeterministicTurnTimeFeel(rawCreatedAt string) string {
	rawCreatedAt = strings.TrimSpace(rawCreatedAt)
	if rawCreatedAt == "" {
		return "未知时间 (以输入信封 createdAt 为准)"
	}
	t, err := time.Parse(time.RFC3339Nano, rawCreatedAt)
	if err != nil {
		t, err = time.Parse(time.RFC3339, rawCreatedAt)
	}
	if err != nil {
		return sanitizeSingleLineHeaderValue(rawCreatedAt)
	}
	utc8 := time.FixedZone("UTC+8", 8*3600)
	local := t.In(utc8)
	weekday := chineseWeekdays[local.Weekday()]
	return fmt.Sprintf("%s (%s) / UTC %s", local.Format("2006-01-02 15:04"), weekday, t.UTC().Format("2006-01-02 15:04:05Z"))
}

func extractLatestDeterministicCreatedAt(ctx context.Context, messages []*schema.AgenticMessage) string {
	if run, err := CurrentRun(ctx); err == nil && run != nil {
		for i := len(run.Inputs) - 1; i >= 0; i-- {
			if ts := strings.TrimSpace(run.Inputs[i].CreatedAt); ts != "" {
				return ts
			}
		}
	}
	for i := len(messages) - 1; i >= 0; i-- {
		m := messages[i]
		if m == nil || m.Role != schema.AgenticRoleTypeUser || hasToolResults(m) {
			continue
		}
		text := stripHumanPresenceV3TailAnchor(agenticText(m))
		if in, ok := parseNewMessageEnvelope(text); ok && strings.TrimSpace(in.CreatedAt) != "" {
			return strings.TrimSpace(in.CreatedAt)
		}
		for _, marker := range []string{"TEAMIE_TASK_NOTIFICATION ", "TEAMIE_SCHEDULE_WAKEUP ", "TEAMIE_APP_NOTIFICATION ", "TEAMIE_UNREAD_DIGEST ", "TEAMIE_PLATFORM_ANNOUNCEMENT "} {
			if strings.HasPrefix(text, marker) {
				var payload struct {
					CreatedAt string `json:"createdAt"`
				}
				if json.Unmarshal([]byte(strings.TrimPrefix(text, marker)), &payload) == nil && strings.TrimSpace(payload.CreatedAt) != "" {
					return strings.TrimSpace(payload.CreatedAt)
				}
			}
		}
	}
	return ""
}

func extractAgentPersonaFromMessages(cfg ContextPipelineConfig, messages []*schema.AgenticMessage) (string, string) {
	name := strings.TrimSpace(cfg.AgentName)
	desc := strings.TrimSpace(cfg.AgentDescription)
	if name != "" && desc != "" {
		return sanitizeSingleLineHeaderValue(name), sanitizeSingleLineHeaderValue(utf8Prefix(desc, 120))
	}
	for _, m := range messages {
		if m == nil || m.Role != schema.AgenticRoleTypeSystem {
			continue
		}
		sys := agenticText(m)
		if name == "" {
			if idx := strings.Index(sys, "TEAMIE_AGENT_IDENTITY "); idx >= 0 {
				rest := sys[idx+len("TEAMIE_AGENT_IDENTITY "):]
				if nl := strings.IndexByte(rest, '\n'); nl >= 0 {
					rest = rest[:nl]
				}
				var idObj struct {
					DisplayName string `json:"displayName"`
				}
				if json.Unmarshal([]byte(rest), &idObj) == nil && strings.TrimSpace(idObj.DisplayName) != "" {
					name = strings.TrimSpace(idObj.DisplayName)
				}
			}
		}
		if desc == "" {
			if idx := strings.Index(sys, "TEAMIE_AGENT_PERSONA "); idx >= 0 {
				rest := sys[idx+len("TEAMIE_AGENT_PERSONA "):]
				if nl := strings.IndexByte(rest, '\n'); nl >= 0 {
					rest = rest[:nl]
				}
				var pObj struct {
					Description string `json:"description"`
				}
				if json.Unmarshal([]byte(rest), &pObj) == nil && strings.TrimSpace(pObj.Description) != "" {
					desc = strings.TrimSpace(pObj.Description)
				}
			}
		}
	}
	if name == "" {
		name = "Agent"
	}
	return sanitizeSingleLineHeaderValue(name), sanitizeSingleLineHeaderValue(utf8Prefix(desc, 120))
}

func buildHumanPresenceV3TailAnchorAt(ctx context.Context, cfg ContextPipelineConfig, messages []*schema.AgenticMessage, dispatchedAt string) string {
	ts := strings.TrimSpace(dispatchedAt)
	if ts == "" {
		ts = extractLatestDeterministicCreatedAt(ctx, messages)
	}
	timeFeel := formatDeterministicTurnTimeFeel(ts)
	name, desc := extractAgentPersonaFromMessages(cfg, messages)
	personaDesc := "自然真实的平级同事与朋友"
	if desc != "" {
		personaDesc = desc
	}
	return fmt.Sprintf("%s[当前时间感知] %s\n[人设与表达锚点] 你是「%s」（人设：%s）。请先在普通 assistant 文本中写 1–2 句第一人称「内心OS」（严禁写 1. 2. 官僚自检清单），确需发言时再调 im_send_message 用口语短句自然分泡（非代码场景不用 Markdown 标题/列表/粗体，单行短句末尾不打句号，禁绝客服套话与句尾反问）。",
		humanPresenceV3TailAnchorPrefix,
		timeFeel,
		name,
		personaDesc,
	)
}

func buildHumanPresenceV3TailAnchor(ctx context.Context, cfg ContextPipelineConfig, messages []*schema.AgenticMessage) string {
	return buildHumanPresenceV3TailAnchorAt(ctx, cfg, messages, "")
}
