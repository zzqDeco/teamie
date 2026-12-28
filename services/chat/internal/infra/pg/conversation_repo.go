package pg

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"teamie/pkg/postgres"
	"teamie/services/chat/internal/domain"
)

func (r *Repository) ListAuthorizedConversationIDs(ctx context.Context, userID, workspaceID string) ([]string, error) {
	rows, err := r.DB.Conn(ctx).Query(ctx, `SELECT c.id FROM conversations c JOIN workspace_members wm ON wm.workspace_id=c.workspace_id WHERE wm.user_id=$1 AND ($2='' OR c.workspace_id=$2) AND (c.type='channel' OR EXISTS(SELECT 1 FROM conversation_members cm WHERE cm.conversation_id=c.id AND cm.user_id=$1)) ORDER BY c.updated_at,c.id`, userID, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := []string{}
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func (r *Repository) ListAuthorizedConversations(ctx context.Context, userID, workspaceID string) ([]domain.Conversation, error) {
	conn := r.DB.Conn(ctx)
	var (
		rows pgx.Rows
		err  error
	)
	if workspaceID == "" {
		rows, err = conn.Query(ctx, `SELECT c.id,c.workspace_id,c.type,c.name,c.topic,c.archived_at,COALESCE(c.archived_by,''),c.last_seq,COALESCE(r.seq,0),COALESCE(r.manual_unread_seq,0),c.updated_at,COALESCE(c.created_by,''),wm.role,COALESCE(nl.level,'all'),upc.pinned_at
			FROM conversations c
			JOIN workspace_members wm ON wm.workspace_id=c.workspace_id AND wm.user_id=$1
			LEFT JOIN read_cursors r ON r.conversation_id=c.id AND r.user_id=$1
			LEFT JOIN conversation_notification_levels nl ON nl.conversation_id=c.id AND nl.user_id=$1
			LEFT JOIN user_pinned_conversations upc ON upc.conversation_id=c.id AND upc.user_id=$1
			WHERE (c.type='channel' OR EXISTS(SELECT 1 FROM conversation_members cm WHERE cm.conversation_id=c.id AND cm.user_id=$1))
			ORDER BY c.updated_at,c.id`, userID)
	} else {
		rows, err = conn.Query(ctx, `SELECT c.id,c.workspace_id,c.type,c.name,c.topic,c.archived_at,COALESCE(c.archived_by,''),c.last_seq,COALESCE(r.seq,0),COALESCE(r.manual_unread_seq,0),c.updated_at,COALESCE(c.created_by,''),wm.role,COALESCE(nl.level,'all'),upc.pinned_at
			FROM conversations c
			JOIN workspace_members wm ON wm.workspace_id=c.workspace_id AND wm.user_id=$1
			LEFT JOIN read_cursors r ON r.conversation_id=c.id AND r.user_id=$1
			LEFT JOIN conversation_notification_levels nl ON nl.conversation_id=c.id AND nl.user_id=$1
			LEFT JOIN user_pinned_conversations upc ON upc.conversation_id=c.id AND upc.user_id=$1
			WHERE c.workspace_id=$2 AND (c.type='channel' OR EXISTS(SELECT 1 FROM conversation_members cm WHERE cm.conversation_id=c.id AND cm.user_id=$1))
			ORDER BY c.updated_at,c.id`, userID, workspaceID)
	}
	if err != nil {
		return nil, err
	}
	convs := []domain.Conversation{}
	channelWorkspaces := map[string]struct{}{}
	nonChannelIDs := []string{}
	for rows.Next() {
		var c domain.Conversation
		var role string
		if err = rows.Scan(&c.ID, &c.WorkspaceID, &c.Type, &c.Name, &c.Topic, &c.ArchivedAt, &c.ArchivedBy, &c.LastSeq, &c.ReadSeq, &c.ManualUnreadSeq, &c.UpdatedAt, &c.CreatedBy, &role, &c.NotificationLevel, &c.PinnedAt); err != nil {
			rows.Close()
			return nil, err
		}
		c.CanManageMembers = c.Type == "group" && (c.CreatedBy == userID || role == "owner")
		c.MemberIDs = []string{}
		if c.Type == "channel" {
			channelWorkspaces[c.WorkspaceID] = struct{}{}
		} else {
			nonChannelIDs = append(nonChannelIDs, c.ID)
		}
		convs = append(convs, c)
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	if len(convs) == 0 {
		return convs, nil
	}

	wsMembers := map[string][]string{}
	if len(channelWorkspaces) > 0 {
		wsIDs := make([]string, 0, len(channelWorkspaces))
		for id := range channelWorkspaces {
			wsIDs = append(wsIDs, id)
		}
		wsRows, wsErr := conn.Query(ctx, `SELECT workspace_id,user_id FROM workspace_members WHERE workspace_id=ANY($1::text[]) ORDER BY workspace_id,user_id`, wsIDs)
		if wsErr != nil {
			return nil, wsErr
		}
		for wsRows.Next() {
			var wsID, uid string
			if wsErr = wsRows.Scan(&wsID, &uid); wsErr != nil {
				wsRows.Close()
				return nil, wsErr
			}
			wsMembers[wsID] = append(wsMembers[wsID], uid)
		}
		if wsErr = wsRows.Err(); wsErr != nil {
			wsRows.Close()
			return nil, wsErr
		}
		wsRows.Close()
	}

	convMembers := map[string][]string{}
	if len(nonChannelIDs) > 0 {
		cmRows, cmErr := conn.Query(ctx, `SELECT cm.conversation_id,wm.user_id
			FROM conversation_members cm
			JOIN conversations c ON c.id=cm.conversation_id
			JOIN workspace_members wm ON wm.workspace_id=c.workspace_id AND wm.user_id=cm.user_id
			WHERE cm.conversation_id=ANY($1::text[])
			ORDER BY cm.conversation_id,wm.user_id`, nonChannelIDs)
		if cmErr != nil {
			return nil, cmErr
		}
		for cmRows.Next() {
			var convID, uid string
			if cmErr = cmRows.Scan(&convID, &uid); cmErr != nil {
				cmRows.Close()
				return nil, cmErr
			}
			convMembers[convID] = append(convMembers[convID], uid)
		}
		if cmErr = cmRows.Err(); cmErr != nil {
			cmRows.Close()
			return nil, cmErr
		}
		cmRows.Close()
	}

	for i := range convs {
		if convs[i].Type == "channel" {
			if m := wsMembers[convs[i].WorkspaceID]; len(m) > 0 {
				convs[i].MemberIDs = append([]string(nil), m...)
			}
		} else if m := convMembers[convs[i].ID]; len(m) > 0 {
			convs[i].MemberIDs = m
		}
	}
	return convs, nil
}

func (r *Repository) ConversationAccess(ctx context.Context, conversationID, userID string) (domain.Conversation, error) {
	var c domain.Conversation
	var role string
	conn := r.DB.Conn(ctx)
	err := conn.QueryRow(ctx, `SELECT c.id,c.workspace_id,c.type,c.name,c.topic,c.archived_at,COALESCE(c.archived_by,''),c.last_seq,COALESCE(r.seq,0),COALESCE(r.manual_unread_seq,0),c.updated_at,COALESCE(c.created_by,''),wm.role,COALESCE(nl.level,'all'),upc.pinned_at FROM conversations c JOIN workspace_members wm ON wm.workspace_id=c.workspace_id AND wm.user_id=$2 LEFT JOIN read_cursors r ON r.conversation_id=c.id AND r.user_id=$2 LEFT JOIN conversation_notification_levels nl ON nl.conversation_id=c.id AND nl.user_id=$2 LEFT JOIN user_pinned_conversations upc ON upc.conversation_id=c.id AND upc.user_id=$2 WHERE c.id=$1 AND (c.type='channel' OR EXISTS(SELECT 1 FROM conversation_members cm WHERE cm.conversation_id=c.id AND cm.user_id=$2))`, conversationID, userID).Scan(&c.ID, &c.WorkspaceID, &c.Type, &c.Name, &c.Topic, &c.ArchivedAt, &c.ArchivedBy, &c.LastSeq, &c.ReadSeq, &c.ManualUnreadSeq, &c.UpdatedAt, &c.CreatedBy, &role, &c.NotificationLevel, &c.PinnedAt)
	if err != nil {
		return c, notFound(err)
	}
	c.CanManageMembers = c.Type == "group" && (c.CreatedBy == userID || role == "owner")
	c.MemberIDs, err = r.ConversationRecipients(ctx, c)
	return c, err
}

func (r *Repository) GetConversationScope(ctx context.Context, conversationID, userID string) (string, string, string, bool, error) {
	var workspaceID, workspaceOwnerID, convType string
	err := r.DB.Conn(ctx).QueryRow(
		ctx,
		`SELECT c.workspace_id,w.owner_id,c.type `+
			`FROM conversations c `+
			`JOIN workspaces w ON w.id=c.workspace_id `+
			`JOIN workspace_members wm ON wm.workspace_id=c.workspace_id AND wm.user_id=$2 `+
			`WHERE c.id=$1 AND (c.type='channel' OR EXISTS(SELECT 1 FROM conversation_members cm WHERE cm.conversation_id=c.id AND cm.user_id=$2))`,
		conversationID, userID,
	).Scan(&workspaceID, &workspaceOwnerID, &convType)
	if postgres.IsNoRows(err) {
		return "", "", "", false, nil
	}
	if err != nil {
		return "", "", "", false, err
	}
	return workspaceID, workspaceOwnerID, convType, true, nil
}

func (r *Repository) ConversationRecipients(ctx context.Context, c domain.Conversation) ([]string, error) {
	rows, err := r.DB.Conn(ctx).Query(ctx, `SELECT wm.user_id FROM workspace_members wm WHERE wm.workspace_id=$1 AND ($2='channel' OR EXISTS(SELECT 1 FROM conversation_members cm WHERE cm.conversation_id=$3 AND cm.user_id=wm.user_id)) ORDER BY wm.user_id`, c.WorkspaceID, c.Type, c.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := []string{}
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func (r *Repository) GetConversationWorkspaceID(ctx context.Context, conversationID string) (string, error) {
	var ws string
	err := r.DB.Conn(ctx).QueryRow(ctx, "SELECT workspace_id FROM conversations WHERE id=$1", conversationID).Scan(&ws)
	return ws, notFound(err)
}

func (r *Repository) LockConversation(ctx context.Context, conversationID, userID string) (domain.Conversation, error) {
	ws, err := r.GetConversationWorkspaceID(ctx, conversationID)
	if err != nil {
		return domain.Conversation{}, err
	}
	if err = r.WorkspaceLock(ctx, ws, userID, false, false); err != nil {
		return domain.Conversation{}, err
	}
	if _, err = r.DB.Conn(ctx).Exec(ctx, "SELECT id FROM conversations WHERE id=$1 FOR UPDATE", conversationID); err != nil {
		return domain.Conversation{}, err
	}
	return r.ConversationAccess(ctx, conversationID, userID)
}

func (r *Repository) LockConversationForShare(ctx context.Context, conversationID string) error {
	var id string
	err := r.DB.Conn(ctx).QueryRow(ctx, "SELECT id FROM conversations WHERE id=$1 FOR SHARE", conversationID).Scan(&id)
	return notFound(err)
}

func (r *Repository) LockConversationForUpdate(ctx context.Context, conversationID string) error {
	var id string
	err := r.DB.Conn(ctx).QueryRow(ctx, "SELECT id FROM conversations WHERE id=$1 FOR UPDATE", conversationID).Scan(&id)
	return notFound(err)
}

func (r *Repository) FindDirectConversationByPairKey(ctx context.Context, workspaceID, pairKey string) (string, bool, error) {
	var existing string
	err := r.DB.Conn(ctx).QueryRow(ctx, "SELECT id FROM conversations WHERE workspace_id=$1 AND pair_key=$2", workspaceID, pairKey).Scan(&existing)
	if postgres.IsNoRows(err) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return existing, true, nil
}

func (r *Repository) InsertConversation(ctx context.Context, c domain.Conversation, pairKey string) (time.Time, error) {
	var updatedAt time.Time
	err := r.DB.Conn(ctx).QueryRow(ctx, "INSERT INTO conversations(id,workspace_id,type,name,topic,pair_key,created_by) VALUES($1,$2,$3,$4,$5,NULLIF($6,''),$7) RETURNING updated_at", c.ID, c.WorkspaceID, c.Type, c.Name, c.Topic, pairKey, c.CreatedBy).Scan(&updatedAt)
	return updatedAt, err
}

func (r *Repository) UpdateConversationMeta(ctx context.Context, conversationID string, name, topic *string) (bool, error) {
	tag, err := r.DB.Conn(ctx).Exec(
		ctx,
		"UPDATE conversations SET name=COALESCE($2,name),topic=COALESCE($3,topic) WHERE id=$1 AND (name IS DISTINCT FROM COALESCE($2,name) OR topic IS DISTINCT FROM COALESCE($3,topic))",
		conversationID, name, topic,
	)
	return tag.RowsAffected() > 0, err
}

func (r *Repository) SetConversationArchived(ctx context.Context, conversationID string, archived bool, actorID string) (bool, error) {
	if archived {
		tag, err := r.DB.Conn(ctx).Exec(
			ctx,
			"UPDATE conversations SET archived_at=now(),archived_by=$2 WHERE id=$1 AND archived_at IS NULL",
			conversationID, actorID,
		)
		return tag.RowsAffected() > 0, err
	}
	tag, err := r.DB.Conn(ctx).Exec(
		ctx,
		"UPDATE conversations SET archived_at=NULL,archived_by=NULL WHERE id=$1 AND archived_at IS NOT NULL",
		conversationID,
	)
	return tag.RowsAffected() > 0, err
}

func (r *Repository) CountActiveChannels(ctx context.Context, workspaceID string) (int, error) {
	var count int
	err := r.DB.Conn(ctx).QueryRow(ctx, "SELECT count(*) FROM conversations WHERE workspace_id=$1 AND type='channel' AND archived_at IS NULL", workspaceID).Scan(&count)
	return count, err
}

func (r *Repository) InsertConversationMember(ctx context.Context, conversationID, userID string, onConflictDoNothing bool) (bool, error) {
	query := "INSERT INTO conversation_members(conversation_id,user_id) VALUES($1,$2)"
	if onConflictDoNothing {
		query += " ON CONFLICT DO NOTHING"
	}
	tag, err := r.DB.Conn(ctx).Exec(ctx, query, conversationID, userID)
	return tag.RowsAffected() > 0, err
}

func (r *Repository) DeleteConversationMember(ctx context.Context, conversationID, userID string) (bool, error) {
	conn := r.DB.Conn(ctx)
	if _, err := conn.Exec(ctx, "DELETE FROM conversation_notification_levels WHERE conversation_id=$1 AND user_id=$2", conversationID, userID); err != nil {
		return false, err
	}
	// Access loss deletes private saved items, personal pinned conversations,
	// and the manual unread marker; regaining access never restores them.
	if _, err := conn.Exec(ctx, "DELETE FROM saved_messages WHERE conversation_id=$1 AND user_id=$2", conversationID, userID); err != nil {
		return false, err
	}
	pinTag, err := conn.Exec(ctx, "DELETE FROM user_pinned_conversations WHERE conversation_id=$1 AND user_id=$2", conversationID, userID)
	if err != nil {
		return false, err
	}
	if _, err := conn.Exec(ctx, "UPDATE read_cursors SET manual_unread_seq=NULL WHERE conversation_id=$1 AND user_id=$2 AND manual_unread_seq IS NOT NULL", conversationID, userID); err != nil {
		return false, err
	}
	_, err = conn.Exec(ctx, "DELETE FROM conversation_members WHERE conversation_id=$1 AND user_id=$2", conversationID, userID)
	return pinTag.RowsAffected() > 0, err
}

func (r *Repository) DeleteConversationCascade(ctx context.Context, conversationID string) error {
	conn := r.DB.Conn(ctx)
	if _, err := conn.Exec(ctx, "DELETE FROM attachments WHERE conversation_id=$1", conversationID); err != nil {
		return err
	}
	if _, err := conn.Exec(ctx, "DELETE FROM messages WHERE conversation_id=$1", conversationID); err != nil {
		return err
	}
	if _, err := conn.Exec(ctx, "DELETE FROM read_cursors WHERE conversation_id=$1", conversationID); err != nil {
		return err
	}
	if _, err := conn.Exec(ctx, "DELETE FROM conversation_members WHERE conversation_id=$1", conversationID); err != nil {
		return err
	}
	_, err := conn.Exec(ctx, "DELETE FROM conversations WHERE id=$1", conversationID)
	return err
}

func (r *Repository) LockConversationWithActorRole(ctx context.Context, conversationID, actorID string) (domain.Conversation, string, error) {
	var c domain.Conversation
	var role string
	err := r.DB.Conn(ctx).QueryRow(ctx, "SELECT c.id,c.workspace_id,c.type,c.name,c.topic,c.archived_at,COALESCE(c.archived_by,''),COALESCE(c.created_by,''),c.last_seq,c.updated_at,wm.role FROM conversations c JOIN workspace_members wm ON wm.workspace_id=c.workspace_id AND wm.user_id=$2 WHERE c.id=$1 FOR UPDATE OF c", conversationID, actorID).Scan(&c.ID, &c.WorkspaceID, &c.Type, &c.Name, &c.Topic, &c.ArchivedAt, &c.ArchivedBy, &c.CreatedBy, &c.LastSeq, &c.UpdatedAt, &role)
	return c, role, notFound(err)
}

func (r *Repository) CountConversationMembersAndCheckTarget(ctx context.Context, conversationID, targetUserID string) (int, bool, error) {
	var members int
	var present bool
	err := r.DB.Conn(ctx).QueryRow(ctx, "SELECT count(*),COALESCE(bool_or(user_id=$2),false) FROM conversation_members WHERE conversation_id=$1", conversationID, targetUserID).Scan(&members, &present)
	return members, present, err
}

func (r *Repository) IncrementConversationSeq(ctx context.Context, conversationID string) (int64, error) {
	var seq int64
	err := r.DB.Conn(ctx).QueryRow(ctx, "UPDATE conversations SET last_seq=last_seq+1,updated_at=now() WHERE id=$1 RETURNING last_seq", conversationID).Scan(&seq)
	return seq, err
}

func (r *Repository) UpsertReadCursor(ctx context.Context, conversationID, userID string, seq int64) error {
	_, err := r.DB.Conn(ctx).Exec(ctx, "INSERT INTO read_cursors(conversation_id,user_id,seq) VALUES($1,$2,$3) ON CONFLICT(conversation_id,user_id) DO UPDATE SET seq=GREATEST(read_cursors.seq,excluded.seq)", conversationID, userID, seq)
	return err
}

// SetManualUnread replaces the caller's marker without moving the read cursor.
func (r *Repository) SetManualUnread(ctx context.Context, conversationID, userID string, seq int64) error {
	_, err := r.DB.Conn(ctx).Exec(ctx, "INSERT INTO read_cursors(conversation_id,user_id,seq,manual_unread_seq) VALUES($1,$2,0,$3) ON CONFLICT(conversation_id,user_id) DO UPDATE SET manual_unread_seq=excluded.manual_unread_seq", conversationID, userID, seq)
	return err
}

func (r *Repository) ClearManualUnread(ctx context.Context, conversationID, userID string) (bool, error) {
	tag, err := r.DB.Conn(ctx).Exec(ctx, "UPDATE read_cursors SET manual_unread_seq=NULL WHERE conversation_id=$1 AND user_id=$2 AND manual_unread_seq IS NOT NULL", conversationID, userID)
	return tag.RowsAffected() > 0, err
}

func (r *Repository) SetNotificationLevel(ctx context.Context, conversationID, userID, level string) (bool, error) {
	conn := r.DB.Conn(ctx)
	var current string
	err := conn.QueryRow(ctx, "SELECT COALESCE((SELECT level FROM conversation_notification_levels WHERE conversation_id=$1 AND user_id=$2),'all')", conversationID, userID).Scan(&current)
	if err != nil {
		return false, err
	}
	if current == level {
		return false, nil
	}
	if level == "all" {
		_, err = conn.Exec(ctx, "DELETE FROM conversation_notification_levels WHERE conversation_id=$1 AND user_id=$2", conversationID, userID)
	} else {
		_, err = conn.Exec(ctx, "INSERT INTO conversation_notification_levels(conversation_id,user_id,level,updated_at) VALUES($1,$2,$3,now()) ON CONFLICT(conversation_id,user_id) DO UPDATE SET level=excluded.level,updated_at=now()", conversationID, userID, level)
	}
	return err == nil, err
}

func (r *Repository) FindPinnedConversation(ctx context.Context, userID, conversationID string) (time.Time, bool, error) {
	var pinnedAt time.Time
	err := r.DB.Conn(ctx).QueryRow(ctx, "SELECT pinned_at FROM user_pinned_conversations WHERE user_id=$1 AND conversation_id=$2", userID, conversationID).Scan(&pinnedAt)
	if postgres.IsNoRows(err) {
		return time.Time{}, false, nil
	}
	return pinnedAt, err == nil, err
}

func (r *Repository) CountPinnedConversations(ctx context.Context, userID string) (int, error) {
	var n int
	err := r.DB.Conn(ctx).QueryRow(ctx, "SELECT count(*) FROM user_pinned_conversations WHERE user_id=$1", userID).Scan(&n)
	return n, err
}

func (r *Repository) InsertPinnedConversation(ctx context.Context, userID, conversationID string) (time.Time, error) {
	var pinnedAt time.Time
	err := r.DB.Conn(ctx).QueryRow(ctx, "INSERT INTO user_pinned_conversations(user_id,conversation_id) VALUES($1,$2) RETURNING pinned_at", userID, conversationID).Scan(&pinnedAt)
	return pinnedAt, err
}

func (r *Repository) DeletePinnedConversation(ctx context.Context, userID, conversationID string) (bool, error) {
	tag, err := r.DB.Conn(ctx).Exec(ctx, "DELETE FROM user_pinned_conversations WHERE user_id=$1 AND conversation_id=$2", userID, conversationID)
	return tag.RowsAffected() > 0, err
}

func (r *Repository) QueryReadReceipts(ctx context.Context, c domain.Conversation, callerUserID string) (domain.ReadReceipts, error) {
	eligible := make([]string, 0, len(c.MemberIDs))
	for _, id := range c.MemberIDs {
		if id != callerUserID {
			eligible = append(eligible, id)
		}
	}
	cursors := make(map[string]int64, len(eligible))
	if len(eligible) > 0 {
		rows, err := r.DB.Conn(ctx).Query(ctx, "SELECT user_id,seq FROM read_cursors WHERE conversation_id=$1 AND user_id=ANY($2::text[])", c.ID, eligible)
		if err != nil {
			return domain.ReadReceipts{}, err
		}
		defer rows.Close()
		for rows.Next() {
			var uid string
			var seq int64
			if err = rows.Scan(&uid, &seq); err != nil {
				return domain.ReadReceipts{}, err
			}
			if seq > c.LastSeq {
				seq = c.LastSeq
			}
			if seq < 0 {
				seq = 0
			}
			cursors[uid] = seq
		}
		if err = rows.Err(); err != nil {
			return domain.ReadReceipts{}, err
		}
	}
	countBySeq := make(map[int64]int64)
	var members []domain.MemberReadReceipt
	if c.Type == "direct" || c.Type == "group" {
		members = make([]domain.MemberReadReceipt, 0, len(eligible))
	}
	for _, uid := range eligible {
		seq := cursors[uid]
		countBySeq[seq]++
		if c.Type == "direct" || c.Type == "group" {
			members = append(members, domain.MemberReadReceipt{UserID: uid, ReadSeq: seq})
		}
	}
	seqCounts := make([]domain.ReadSeqCount, 0, len(countBySeq))
	for seq, count := range countBySeq {
		seqCounts = append(seqCounts, domain.ReadSeqCount{ReadSeq: seq, Count: count})
	}
	sort.Slice(seqCounts, func(i, j int) bool {
		return seqCounts[i].ReadSeq > seqCounts[j].ReadSeq
	})
	return domain.ReadReceipts{
		ConversationID: c.ID,
		EligibleCount:  int64(len(eligible)),
		ReadSeqCounts:  seqCounts,
		Members:        members,
	}, nil
}

func (r *Repository) EnqueueOutboxHint(ctx context.Context, payload any) error {
	b, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	_, err = r.DB.Conn(ctx).Exec(ctx, "INSERT INTO outbox(payload) VALUES($1)", b)
	return err
}

func (r *Repository) SyncHead(ctx context.Context, userID string) (int64, error) {
	var n int64
	err := r.DB.Conn(ctx).QueryRow(ctx, "SELECT COALESCE((SELECT last_id FROM sync_heads WHERE user_id=$1),0)", userID).Scan(&n)
	return n, err
}

func (r *Repository) EnsureAndLockSyncHeads(ctx context.Context, userIDs []string) error {
	unique := domain.NormalizedIDs(userIDs)
	if len(unique) == 0 {
		return nil
	}
	conn := r.DB.Conn(ctx)
	if _, err := conn.Exec(ctx, "INSERT INTO sync_heads(user_id) SELECT u FROM unnest($1::text[]) AS u ORDER BY u ON CONFLICT DO NOTHING", unique); err != nil {
		return err
	}
	_, err := conn.Exec(ctx, "SELECT user_id FROM sync_heads WHERE user_id=ANY($1::text[]) ORDER BY user_id FOR UPDATE", unique)
	return err
}

// Fanout acquires sorted sync_head updates so fanout is atomic and deadlock-free across overlapping audiences.
func (r *Repository) Fanout(ctx context.Context, ids []string, event domain.Event) error {
	unique := domain.NormalizedIDs(ids)
	if len(unique) == 0 {
		return nil
	}
	conn := r.DB.Conn(ctx)
	event.CreatedAt = time.Now().UTC()
	if _, err := conn.Exec(ctx, "INSERT INTO sync_heads(user_id) SELECT u FROM unnest($1::text[]) AS u ORDER BY u ON CONFLICT DO NOTHING", unique); err != nil {
		return err
	}
	rows, err := conn.Query(ctx, "WITH locked AS (SELECT user_id FROM sync_heads WHERE user_id=ANY($1::text[]) ORDER BY user_id FOR UPDATE) UPDATE sync_heads h SET last_id=h.last_id+1 FROM locked WHERE h.user_id=locked.user_id RETURNING h.user_id,h.last_id", unique)
	if err != nil {
		return err
	}
	cursors := make(map[string]int64, len(unique))
	for rows.Next() {
		var uid string
		var cursor int64
		if err = rows.Scan(&uid, &cursor); err != nil {
			rows.Close()
			return err
		}
		cursors[uid] = cursor
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()

	type recipientConvState struct {
		role              string
		readSeq           int64
		manualUnreadSeq   int64
		notificationLevel string
		pinnedAt          *time.Time
	}
	var baseConv domain.Conversation
	var recipientStates map[string]recipientConvState
	baseConvID := ""
	if event.Conversation != nil {
		baseConvID = event.Conversation.ID
		err = conn.QueryRow(ctx, `SELECT id,workspace_id,type,name,topic,archived_at,COALESCE(archived_by,''),last_seq,updated_at,COALESCE(created_by,'') FROM conversations WHERE id=$1`, baseConvID).Scan(
			&baseConv.ID, &baseConv.WorkspaceID, &baseConv.Type, &baseConv.Name, &baseConv.Topic, &baseConv.ArchivedAt, &baseConv.ArchivedBy, &baseConv.LastSeq, &baseConv.UpdatedAt, &baseConv.CreatedBy,
		)
		if err != nil {
			return notFound(err)
		}
		baseConv.MemberIDs, err = r.ConversationRecipients(ctx, baseConv)
		if err != nil {
			return err
		}
		stateRows, stateErr := conn.Query(ctx, `SELECT wm.user_id,wm.role,COALESCE(r.seq,0),COALESCE(r.manual_unread_seq,0),COALESCE(nl.level,'all'),upc.pinned_at
			FROM workspace_members wm
			LEFT JOIN read_cursors r ON r.conversation_id=$1 AND r.user_id=wm.user_id
			LEFT JOIN conversation_notification_levels nl ON nl.conversation_id=$1 AND nl.user_id=wm.user_id
			LEFT JOIN user_pinned_conversations upc ON upc.conversation_id=$1 AND upc.user_id=wm.user_id
			WHERE wm.workspace_id=$2 AND wm.user_id=ANY($3::text[])
			  AND ($4='channel' OR EXISTS(SELECT 1 FROM conversation_members cm WHERE cm.conversation_id=$1 AND cm.user_id=wm.user_id))`,
			baseConv.ID, baseConv.WorkspaceID, unique, baseConv.Type,
		)
		if stateErr != nil {
			return stateErr
		}
		recipientStates = make(map[string]recipientConvState, len(unique))
		for stateRows.Next() {
			var uid string
			var st recipientConvState
			if stateErr = stateRows.Scan(&uid, &st.role, &st.readSeq, &st.manualUnreadSeq, &st.notificationLevel, &st.pinnedAt); stateErr != nil {
				stateRows.Close()
				return stateErr
			}
			recipientStates[uid] = st
		}
		if stateErr = stateRows.Err(); stateErr != nil {
			stateRows.Close()
			return stateErr
		}
		stateRows.Close()
	}
	eventIDs := make([]int64, len(unique))
	payloads := make([]string, len(unique))
	for i, id := range unique {
		cursor := cursors[id]
		ev := event
		if baseConvID != "" {
			st, ok := recipientStates[id]
			if !ok {
				return domain.ErrNotFound()
			}
			c := baseConv
			c.ReadSeq = st.readSeq
			c.ManualUnreadSeq = st.manualUnreadSeq
			c.NotificationLevel = st.notificationLevel
			c.PinnedAt = st.pinnedAt
			c.CanManageMembers = c.Type == "group" && (c.CreatedBy == id || st.role == "owner")
			ev.Conversation = &c
		}
		ev.ID = strconv.FormatInt(cursor, 10)
		b, err := json.Marshal(ev)
		if err != nil {
			return err
		}
		eventIDs[i] = cursor
		payloads[i] = string(b)
	}
	if _, err = conn.Exec(ctx, "INSERT INTO sync_events(user_id,id,workspace_id,conversation_id,payload) SELECT u,seq,NULLIF($3,''),NULLIF($4,''),p::jsonb FROM unnest($1::text[],$2::bigint[],$5::text[]) AS t(u,seq,p)", unique, eventIDs, event.WorkspaceID, event.ConversationID, payloads); err != nil {
		return err
	}
	b, err := json.Marshal(map[string]any{"type": "sync.required", "userIds": unique})
	if err != nil {
		return err
	}
	_, err = conn.Exec(ctx, "INSERT INTO outbox(payload) VALUES($1)", b)
	return err
}

func (r *Repository) QuerySyncEvents(ctx context.Context, userID string, afterID, upToID int64, limit int) ([]domain.Event, int64, error) {
	rows, err := r.DB.Conn(ctx).Query(ctx, `SELECT e.id,e.payload,m.retracted_at,COALESCE(m.reactions_version,0),(e.payload->>'type'='membership.changed' OR (EXISTS(SELECT 1 FROM workspace_members wm WHERE wm.workspace_id=e.workspace_id AND wm.user_id=$1) AND (e.conversation_id IS NULL OR EXISTS(SELECT 1 FROM conversations c WHERE c.id=e.conversation_id AND (c.type='channel' OR EXISTS(SELECT 1 FROM conversation_members cm WHERE cm.conversation_id=c.id AND cm.user_id=$1)))))) AS allowed FROM sync_events e LEFT JOIN messages m ON m.id=COALESCE(e.payload#>>'{message,id}',e.payload->>'messageId') WHERE e.user_id=$1 AND e.id>$2 AND e.id<=$3 ORDER BY e.id LIMIT $4`, userID, afterID, upToID, limit)
	if err != nil {
		return nil, afterID, err
	}
	defer rows.Close()
	out := []domain.Event{}
	n := afterID
	scanned := 0
	for rows.Next() {
		scanned++
		var id int64
		var b []byte
		var allowed bool
		var retractedAt *time.Time
		var reactionsVersion int64
		if err = rows.Scan(&id, &b, &retractedAt, &reactionsVersion, &allowed); err != nil {
			return nil, afterID, err
		}
		n = id
		if !allowed {
			continue
		}
		var ev domain.Event
		if err = json.Unmarshal(b, &ev); err != nil {
			return nil, afterID, fmt.Errorf("decode persisted event: %w", err)
		}
		if retractedAt != nil {
			if ev.Message != nil {
				ev.Message.Body = ""
				ev.Message.Attachments = nil
				ev.Message.Mentions = nil
				ev.Message.Forwarded = nil
				ev.Message.ForwardedBundle = nil
				ev.Message.Reactions = nil
				ev.Message.RetractedAt = retractedAt
				ev.Message.ReactionsVersion = reactionsVersion
			}
			if ev.Type == "reaction.updated" {
				ev.Reactions = nil
				ev.ReactionsVersion = reactionsVersion
			}
		}
		out = append(out, ev)
	}
	if err = rows.Err(); err != nil {
		return nil, afterID, err
	}
	if scanned < limit && n < upToID {
		n = upToID
	}
	return out, n, nil
}

// PruneExpiredSyncEvents removes a bounded batch of sync_events older than 30 days
// strictly below each user's current sync_heads.last_id so head watermarks remain intact.
func (r *Repository) PruneExpiredSyncEvents(ctx context.Context) (int64, error) {
	tag, err := r.DB.Conn(ctx).Exec(ctx, `WITH expired AS (
		SELECT e.user_id,e.id
		FROM sync_events e
		JOIN sync_heads h ON h.user_id=e.user_id
		WHERE e.created_at<now()-interval '30 days'
		  AND e.id<h.last_id
		ORDER BY e.created_at
		LIMIT 1000
		FOR UPDATE OF e SKIP LOCKED
	)
	DELETE FROM sync_events s
	USING expired x
	WHERE s.user_id=x.user_id AND s.id=x.id`)
	return tag.RowsAffected(), err
}
