package domain

import (
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	MaxMergedForwardMessages        = 500
	MaxMergedForwardAttachments     = 200
	MaxMergedForwardAttachmentBytes = 64 * 1024 * 1024
	MergedForwardPreviewItems       = 4
	MergedForwardPreviewRunes       = 160
	MaxBatchSaveMessages            = 500
)

// ForwardBatchSource names up to 500 source messages from one conversation to
// combine into a single structured merged-forward message.
type ForwardBatchSource struct {
	ConversationID string   `json:"conversationId"`
	MessageIDs     []string `json:"messageIds"`
}

// ForwardedBundlePreviewItem is one compact preview row displayed inline on the
// timeline card (at most 4 rows per bundle).
type ForwardedBundlePreviewItem struct {
	SenderName string `json:"senderName"`
	SenderKind string `json:"senderKind"`
	Preview    string `json:"preview"`
}

// ForwardedBundleSummary is the lightweight immutable metadata embedded on
// MessageDTO and sync events so timelines never carry 500 full records inline.
type ForwardedBundleSummary struct {
	Title                  string                       `json:"title"`
	SourceConversationID   string                       `json:"sourceConversationId"`
	SourceConversationType string                       `json:"sourceConversationType"`
	ItemCount              int64                        `json:"itemCount"`
	Preview                []ForwardedBundlePreviewItem `json:"preview"`
	AttachmentCount        int64                        `json:"attachmentCount,omitempty"`
}

// ForwardedBundleItem is one immutable historical message inside a merged-forward
// bundle, stored in forwarded_bundle_items and served via paginated reads.
type ForwardedBundleItem struct {
	ItemIndex       int64                   `json:"itemIndex"`
	SourceMessageID string                  `json:"sourceMessageId"`
	SenderID        string                  `json:"senderId"`
	SenderName      string                  `json:"senderName"`
	SenderKind      string                  `json:"senderKind"`
	CreatedAt       time.Time               `json:"createdAt"`
	Body            string                  `json:"body"`
	Mentions        []Mention               `json:"mentions,omitempty"`
	Attachments     []Attachment            `json:"attachments,omitempty"`
	Forwarded       *ForwardedSnapshot      `json:"forwarded,omitempty"`
	ForwardedBundle *ForwardedBundleSummary `json:"forwardedBundle,omitempty"`
}

// ForwardedBundlePage is one paginated slice of items from a merged-forward message.
type ForwardedBundlePage struct {
	Summary        ForwardedBundleSummary
	Items          []ForwardedBundleItem
	HasMore        bool
	NextAfterIndex *int64
}

// ForwardAttachmentCopySource identifies one source attachment row to copy
// server-side into a target merged-forward message.
type ForwardAttachmentCopySource struct {
	SourceMessageID string
	Attachment      Attachment
}

// BatchSaveResult summarizes an atomic batch save call.
type BatchSaveResult struct {
	Saved        []SavedMarker
	SavedCount   int64
	SkippedCount int64
}

func ErrForwardAttachmentLimit() error {
	return Err(400, "forward_attachment_limit", "A merged forward supports at most 200 files and 64 MiB total")
}

func ErrInvalidBatchSave() error {
	return Err(400, "invalid_query", "Choose 1 to 500 unique messages to save")
}

func ValidateForwardBatchSource(src *ForwardBatchSource) error {
	if src == nil {
		return nil
	}
	if !BoundedString(src.ConversationID, 1, 128) || strings.ContainsRune(src.ConversationID, 0) {
		return ErrInvalidForward()
	}
	if len(src.MessageIDs) < 1 || len(src.MessageIDs) > MaxMergedForwardMessages {
		return ErrInvalidForward()
	}
	seen := make(map[string]struct{}, len(src.MessageIDs))
	for _, id := range src.MessageIDs {
		if !BoundedString(id, 1, 128) || strings.ContainsRune(id, 0) {
			return ErrInvalidForward()
		}
		if _, dup := seen[id]; dup {
			return ErrInvalidForward()
		}
		seen[id] = struct{}{}
	}
	return nil
}

func SameForwardBatchSource(a, b *ForwardBatchSource) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a.ConversationID == b.ConversationID && slices.Equal(a.MessageIDs, b.MessageIDs)
}

func ValidateBatchSaveMessageIDs(ids []string) error {
	if len(ids) < 1 || len(ids) > MaxBatchSaveMessages {
		return ErrInvalidBatchSave()
	}
	seen := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		if !BoundedString(id, 1, 128) || strings.ContainsRune(id, 0) {
			return ErrInvalidBatchSave()
		}
		if _, dup := seen[id]; dup {
			return ErrInvalidBatchSave()
		}
		seen[id] = struct{}{}
	}
	return nil
}

func BuildBundleTitle(conv Conversation, directNames []string) string {
	switch conv.Type {
	case "channel":
		name := strings.TrimSpace(conv.Name)
		if name == "" {
			return "频道聊天记录"
		}
		return "#" + name + " 的聊天记录"
	case "group":
		name := strings.TrimSpace(conv.Name)
		if name == "" {
			return "小组聊天记录"
		}
		return name + " 的聊天记录"
	default:
		clean := make([]string, 0, len(directNames))
		for _, n := range directNames {
			if t := strings.TrimSpace(n); t != "" {
				clean = append(clean, t)
			}
		}
		if len(clean) >= 2 {
			return clean[0] + " 与 " + clean[1] + " 的聊天记录"
		}
		if len(clean) == 1 {
			return clean[0] + " 的聊天记录"
		}
		return "私信聊天记录"
	}
}

func truncatePreviewText(raw string, maxRunes int) string {
	collapsed := strings.Join(strings.Fields(raw), " ")
	if collapsed == "" {
		return ""
	}
	if utf8.RuneCountInString(collapsed) <= maxRunes {
		return collapsed
	}
	runes := []rune(collapsed)
	return string(runes[:maxRunes-1]) + "…"
}

func BuildBundlePreviewLine(item ForwardedBundleItem) string {
	if text := truncatePreviewText(item.Body, MergedForwardPreviewRunes); text != "" {
		return text
	}
	if len(item.Attachments) > 0 {
		allImages := true
		for _, att := range item.Attachments {
			if att.Image == nil && !strings.HasPrefix(strings.ToLower(att.MediaType), "image/") {
				allImages = false
				break
			}
		}
		if allImages {
			if len(item.Attachments) == 1 {
				return "[图片]"
			}
			return "[" + strconv.Itoa(len(item.Attachments)) + " 张图片]"
		}
		if len(item.Attachments) == 1 {
			return "[文件] " + truncatePreviewText(item.Attachments[0].Filename, 60)
		}
		return "[" + strconv.Itoa(len(item.Attachments)) + " 个文件]"
	}
	if item.Forwarded != nil {
		return "[转发自 " + item.Forwarded.SenderName + "]"
	}
	if item.ForwardedBundle != nil {
		return "[聊天记录] " + truncatePreviewText(item.ForwardedBundle.Title, 60)
	}
	return "[消息]"
}

func BuildBundleSummary(title, sourceConvID, sourceConvType string, items []ForwardedBundleItem, totalAttachments int64) ForwardedBundleSummary {
	limit := len(items)
	if limit > MergedForwardPreviewItems {
		limit = MergedForwardPreviewItems
	}
	preview := make([]ForwardedBundlePreviewItem, 0, limit)
	for i := 0; i < limit; i++ {
		preview = append(preview, ForwardedBundlePreviewItem{
			SenderName: items[i].SenderName,
			SenderKind: items[i].SenderKind,
			Preview:    BuildBundlePreviewLine(items[i]),
		})
	}
	return ForwardedBundleSummary{
		Title:                  title,
		SourceConversationID:   sourceConvID,
		SourceConversationType: sourceConvType,
		ItemCount:              int64(len(items)),
		Preview:                preview,
		AttachmentCount:        totalAttachments,
	}
}
