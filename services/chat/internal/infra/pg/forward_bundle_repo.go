package pg

import (
	"context"
	"encoding/json"
	"time"

	"teamie/services/chat/internal/domain"
)

func (r *Repository) GetMessagesByIDsOrdered(ctx context.Context, conversationID string, messageIDs []string) ([]domain.Message, error) {
	rows, err := r.DB.Conn(ctx).Query(ctx, "SELECT "+messageColumns+" FROM messages WHERE conversation_id=$1 AND id=ANY($2::text[]) ORDER BY seq ASC", conversationID, messageIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.Message, 0, len(messageIDs))
	for rows.Next() {
		m, scanErr := scanMessage(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// CopyForwardAttachmentsBatch copies source attachments and their thumbnails
// server-side into target-conversation rows linked to targetMessageID in two
// batched SQL statements. Zero binary file bytes enter the Go process.
func (r *Repository) CopyForwardAttachmentsBatch(
	ctx context.Context,
	sourceConversationID, targetConversationID, targetMessageID, forwarderID string,
	sources []domain.ForwardAttachmentCopySource,
) (map[string]domain.Attachment, error) {
	out := make(map[string]domain.Attachment, len(sources))
	if len(sources) == 0 {
		return out, nil
	}
	newIDs := make([]string, len(sources))
	srcAttIDs := make([]string, len(sources))
	srcMsgIDs := make([]string, len(sources))
	for i, src := range sources {
		newIDs[i] = domain.NewID()
		srcAttIDs[i] = src.Attachment.ID
		srcMsgIDs[i] = src.SourceMessageID
	}
	conn := r.DB.Conn(ctx)
	rows, err := conn.Query(ctx, `
INSERT INTO attachments(id,conversation_id,uploader_id,message_id,filename,media_type,size_bytes,sha256,content,copied_from,image_width,image_height)
SELECT t.new_id,$1,$2,$3,a.filename,a.media_type,a.size_bytes,a.sha256,a.content,a.id,a.image_width,a.image_height
FROM unnest($4::text[],$5::text[],$6::text[]) AS t(new_id,src_att_id,src_msg_id)
JOIN attachments a ON a.id=t.src_att_id AND a.conversation_id=$7 AND a.message_id=t.src_msg_id
RETURNING id,copied_from,filename,media_type,size_bytes,sha256,image_width,image_height`,
		targetConversationID, forwarderID, targetMessageID, newIDs, srcAttIDs, srcMsgIDs, sourceConversationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var copied domain.Attachment
		var copiedFrom string
		var width, height *int
		if scanErr := rows.Scan(&copied.ID, &copiedFrom, &copied.Filename, &copied.MediaType, &copied.SizeBytes, &copied.SHA256, &width, &height); scanErr != nil {
			return nil, scanErr
		}
		if width != nil && height != nil {
			copied.Image = &domain.AttachmentImage{Width: *width, Height: *height}
		}
		out[copiedFrom] = copied
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	if len(out) != len(sources) {
		return nil, domain.ErrNotFound()
	}
	if _, err = conn.Exec(ctx, `
INSERT INTO attachment_thumbnails(attachment_id,media_type,content)
SELECT t.new_id,th.media_type,th.content
FROM unnest($1::text[],$2::text[]) AS t(new_id,src_att_id)
JOIN attachment_thumbnails th ON th.attachment_id=t.src_att_id`,
		newIDs, srcAttIDs); err != nil {
		return nil, err
	}
	return out, nil
}

func (r *Repository) SetMessageForwardedBundle(ctx context.Context, messageID string, summary domain.ForwardedBundleSummary, items []domain.ForwardedBundleItem) error {
	conn := r.DB.Conn(ctx)
	if _, err := conn.Exec(ctx, "UPDATE messages SET forwarded_bundle=$2 WHERE id=$1", messageID, summary); err != nil {
		return err
	}
	if len(items) == 0 {
		return nil
	}
	indices := make([]int32, len(items))
	sourceMsgIDs := make([]string, len(items))
	senderIDs := make([]string, len(items))
	senderNames := make([]string, len(items))
	senderKinds := make([]string, len(items))
	createdAts := make([]time.Time, len(items))
	bodies := make([]string, len(items))
	mentionsJSON := make([]string, len(items))
	attachmentsJSON := make([]string, len(items))
	nestedForwardedJSON := make([]*string, len(items))
	nestedBundleJSON := make([]*string, len(items))
	for i, it := range items {
		indices[i] = int32(it.ItemIndex)
		sourceMsgIDs[i] = it.SourceMessageID
		senderIDs[i] = it.SenderID
		senderNames[i] = it.SenderName
		senderKinds[i] = it.SenderKind
		createdAts[i] = it.CreatedAt.UTC()
		bodies[i] = it.Body
		m := it.Mentions
		if m == nil {
			m = []domain.Mention{}
		}
		mb, err := json.Marshal(m)
		if err != nil {
			return err
		}
		mentionsJSON[i] = string(mb)
		a := it.Attachments
		if a == nil {
			a = []domain.Attachment{}
		}
		ab, err := json.Marshal(a)
		if err != nil {
			return err
		}
		attachmentsJSON[i] = string(ab)
		if it.Forwarded != nil {
			fb, err := json.Marshal(it.Forwarded)
			if err != nil {
				return err
			}
			s := string(fb)
			nestedForwardedJSON[i] = &s
		}
		if it.ForwardedBundle != nil {
			bb, err := json.Marshal(it.ForwardedBundle)
			if err != nil {
				return err
			}
			s := string(bb)
			nestedBundleJSON[i] = &s
		}
	}
	_, err := conn.Exec(ctx, `
INSERT INTO forwarded_bundle_items(
  message_id,item_index,source_message_id,sender_id,sender_name,sender_kind,original_created_at,body,mentions,attachments,nested_forwarded,nested_bundle
)
SELECT $1,t.idx,t.src_mid,t.sid,t.sname,t.skind,t.cat,t.body,t.mentions::jsonb,t.atts::jsonb,t.nf::jsonb,t.nb::jsonb
FROM unnest(
  $2::integer[],$3::text[],$4::text[],$5::text[],$6::text[],$7::timestamptz[],$8::text[],$9::text[],$10::text[],$11::text[],$12::text[]
) AS t(idx,src_mid,sid,sname,skind,cat,body,mentions,atts,nf,nb)`,
		messageID, indices, sourceMsgIDs, senderIDs, senderNames, senderKinds, createdAts, bodies, mentionsJSON, attachmentsJSON, nestedForwardedJSON, nestedBundleJSON)
	return err
}

func scanForwardedBundleItems(rows interface {
	Next() bool
	Scan(dest ...any) error
	Err() error
}) ([]domain.ForwardedBundleItem, error) {
	out := []domain.ForwardedBundleItem{}
	for rows.Next() {
		var it domain.ForwardedBundleItem
		if err := rows.Scan(
			&it.ItemIndex,
			&it.SourceMessageID,
			&it.SenderID,
			&it.SenderName,
			&it.SenderKind,
			&it.CreatedAt,
			&it.Body,
			&it.Mentions,
			&it.Attachments,
			&it.Forwarded,
			&it.ForwardedBundle,
		); err != nil {
			return nil, err
		}
		it.CreatedAt = it.CreatedAt.UTC()
		if len(it.Mentions) == 0 {
			it.Mentions = nil
		}
		if len(it.Attachments) == 0 {
			it.Attachments = nil
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

func (r *Repository) ListForwardedBundleItems(ctx context.Context, messageID string, afterIndex int64, limit int) ([]domain.ForwardedBundleItem, bool, error) {
	rows, err := r.DB.Conn(ctx).Query(ctx, `
SELECT item_index,source_message_id,sender_id,sender_name,sender_kind,original_created_at,body,mentions,attachments,nested_forwarded,nested_bundle
FROM forwarded_bundle_items
WHERE message_id=$1 AND item_index>$2
ORDER BY item_index ASC
LIMIT $3`, messageID, afterIndex, limit+1)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	items, err := scanForwardedBundleItems(rows)
	if err != nil {
		return nil, false, err
	}
	hasMore := len(items) > limit
	if hasMore {
		items = items[:limit]
	}
	return items, hasMore, nil
}

func (r *Repository) ListAllForwardedBundleItems(ctx context.Context, messageID string) ([]domain.ForwardedBundleItem, error) {
	rows, err := r.DB.Conn(ctx).Query(ctx, `
SELECT item_index,source_message_id,sender_id,sender_name,sender_kind,original_created_at,body,mentions,attachments,nested_forwarded,nested_bundle
FROM forwarded_bundle_items
WHERE message_id=$1
ORDER BY item_index ASC`, messageID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanForwardedBundleItems(rows)
}

func (r *Repository) FindSavedIDs(ctx context.Context, userID string, messageIDs []string) ([]string, error) {
	return r.lockIDs(ctx, "SELECT message_id FROM saved_messages WHERE user_id=$1 AND message_id=ANY($2::text[])", userID, messageIDs)
}

func (r *Repository) InsertSavedBatch(ctx context.Context, userID, conversationID string, messageIDs []string) ([]domain.SavedMarker, error) {
	if len(messageIDs) == 0 {
		return []domain.SavedMarker{}, nil
	}
	rows, err := r.DB.Conn(ctx).Query(ctx, `
INSERT INTO saved_messages(user_id,conversation_id,message_id)
SELECT $1,$2,mid FROM unnest($3::text[]) AS mid
ON CONFLICT (user_id,message_id) DO NOTHING
RETURNING conversation_id,message_id,saved_at`, userID, conversationID, messageIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.SavedMarker, 0, len(messageIDs))
	for rows.Next() {
		var m domain.SavedMarker
		if scanErr := rows.Scan(&m.ConversationID, &m.MessageID, &m.SavedAt); scanErr != nil {
			return nil, scanErr
		}
		m.SavedAt = m.SavedAt.UTC()
		out = append(out, m)
	}
	return out, rows.Err()
}
