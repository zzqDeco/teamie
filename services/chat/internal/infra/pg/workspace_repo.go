package pg

import (
	"context"
	"time"

	"teamie/pkg/postgres"
	"teamie/services/chat/internal/domain"
)

func (r *Repository) ListWorkspaces(ctx context.Context, userID string) ([]domain.Workspace, error) {
	rows, err := r.DB.Conn(ctx).Query(ctx, `SELECT w.id,w.name,w.created_by,w.owner_id,w.created_at FROM workspaces w JOIN workspace_members m ON m.workspace_id=w.id WHERE m.user_id=$1 ORDER BY w.created_at,w.id`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Workspace{}
	for rows.Next() {
		var w domain.Workspace
		if err = rows.Scan(&w.ID, &w.Name, &w.CreatedBy, &w.OwnerID, &w.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

func (r *Repository) WorkspaceLock(ctx context.Context, workspaceID, userID string, owner, exclusive bool) error {
	clause := " FOR SHARE OF w"
	if exclusive {
		clause = " FOR UPDATE OF w"
	}
	var role string
	err := r.DB.Conn(ctx).QueryRow(ctx, `SELECT m.role FROM workspaces w JOIN workspace_members m ON m.workspace_id=w.id WHERE w.id=$1 AND m.user_id=$2`+clause, workspaceID, userID).Scan(&role)
	if err != nil {
		return notFound(err)
	}
	if owner && role != "owner" {
		return domain.ErrWorkspaceOwnerRequired()
	}
	return nil
}

func (r *Repository) WorkspaceMemberExists(ctx context.Context, workspaceID, userID string) (bool, error) {
	var yes bool
	err := r.DB.Conn(ctx).QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM workspace_members WHERE workspace_id=$1 AND user_id=$2)", workspaceID, userID).Scan(&yes)
	return yes, err
}

func (r *Repository) LockWorkspaceByIDForUpdate(ctx context.Context, workspaceID string) error {
	_, err := r.DB.Conn(ctx).Exec(ctx, "SELECT id FROM workspaces WHERE id=$1 FOR UPDATE", workspaceID)
	return err
}

func (r *Repository) InsertWorkspace(ctx context.Context, ws domain.Workspace) (time.Time, error) {
	var createdAt time.Time
	err := r.DB.Conn(ctx).QueryRow(ctx, "INSERT INTO workspaces(id,name,created_by,owner_id) VALUES($1,$2,$3,$4) RETURNING created_at", ws.ID, ws.Name, ws.CreatedBy, ws.EffectiveOwnerID()).Scan(&createdAt)
	return createdAt, err
}

func (r *Repository) UpdateWorkspaceName(ctx context.Context, workspaceID, name string) (domain.Workspace, error) {
	var ws domain.Workspace
	err := r.DB.Conn(ctx).QueryRow(ctx, "UPDATE workspaces SET name=$2 WHERE id=$1 RETURNING id,name,created_by,owner_id,created_at", workspaceID, name).Scan(&ws.ID, &ws.Name, &ws.CreatedBy, &ws.OwnerID, &ws.CreatedAt)
	return ws, notFound(err)
}

func (r *Repository) GetWorkspaceMemberWithGrantor(ctx context.Context, workspaceID, userID string) (string, *string, bool, error) {
	var role string
	var grantedBy *string
	err := r.DB.Conn(ctx).QueryRow(ctx, "SELECT role,granted_by FROM workspace_members WHERE workspace_id=$1 AND user_id=$2", workspaceID, userID).Scan(&role, &grantedBy)
	if postgres.IsNoRows(err) {
		return "", nil, false, nil
	}
	if err != nil {
		return "", nil, false, err
	}
	return role, grantedBy, true, nil
}

func (r *Repository) TransferWorkspaceOwner(ctx context.Context, workspaceID, oldOwnerID, newOwnerID string) (domain.Workspace, error) {
	conn := r.DB.Conn(ctx)
	demoteTag, err := conn.Exec(ctx, "UPDATE workspace_members SET role='member' WHERE workspace_id=$1 AND user_id=$2 AND role='owner'", workspaceID, oldOwnerID)
	if err != nil {
		return domain.Workspace{}, err
	}
	if demoteTag.RowsAffected() != 1 {
		return domain.Workspace{}, domain.ErrWorkspaceOwnerRequired()
	}
	promoteTag, err := conn.Exec(ctx, "UPDATE workspace_members SET role='owner' WHERE workspace_id=$1 AND user_id=$2 AND granted_by IS NULL", workspaceID, newOwnerID)
	if err != nil {
		return domain.Workspace{}, err
	}
	if promoteTag.RowsAffected() != 1 {
		return domain.Workspace{}, domain.ErrInvalidOwnerTransfer()
	}
	var ws domain.Workspace
	err = conn.QueryRow(ctx, "UPDATE workspaces SET owner_id=$2 WHERE id=$1 RETURNING id,name,created_by,owner_id,created_at", workspaceID, newOwnerID).Scan(&ws.ID, &ws.Name, &ws.CreatedBy, &ws.OwnerID, &ws.CreatedAt)
	return ws, notFound(err)
}

func (r *Repository) InsertWorkspaceMember(ctx context.Context, workspaceID, userID, role string, grantedBy *string, onConflictDoNothing bool) (bool, error) {
	conn := r.DB.Conn(ctx)
	if grantedBy != nil {
		tag, err := conn.Exec(ctx, "INSERT INTO workspace_members(workspace_id,user_id,role,granted_by) VALUES($1,$2,$3,$4)", workspaceID, userID, role, *grantedBy)
		return tag.RowsAffected() > 0, err
	}
	query := "INSERT INTO workspace_members(workspace_id,user_id,role) VALUES($1,$2,$3)"
	if onConflictDoNothing {
		query += " ON CONFLICT DO NOTHING"
	}
	tag, err := conn.Exec(ctx, query, workspaceID, userID, role)
	return tag.RowsAffected() > 0, err
}

func (r *Repository) ListWorkspaceMembers(ctx context.Context, workspaceID string) ([]domain.Member, error) {
	rows, err := r.DB.Conn(ctx).Query(ctx, "SELECT user_id,role FROM workspace_members WHERE workspace_id=$1 ORDER BY role,user_id", workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Member{}
	for rows.Next() {
		var m domain.Member
		if err = rows.Scan(&m.UserID, &m.Role); err != nil {
			return nil, err
		}
		m.Kind = "human"
		m.DisplayName = m.UserID
		out = append(out, m)
	}
	return out, rows.Err()
}

func (r *Repository) WorkspaceMemberIDs(ctx context.Context, workspaceID string) ([]string, error) {
	return r.ConversationRecipients(ctx, domain.Conversation{WorkspaceID: workspaceID, Type: "channel"})
}

func (r *Repository) InsertWorkspaceInvite(ctx context.Context, codeHash, workspaceID, createdBy string, expiresAt time.Time) error {
	_, err := r.DB.Conn(ctx).Exec(ctx, "INSERT INTO workspace_invites(code_hash,workspace_id,created_by,expires_at) VALUES($1,$2,$3,$4)", codeHash, workspaceID, createdBy, expiresAt)
	return err
}

func (r *Repository) FindValidInvite(ctx context.Context, codeHash string) (domain.Workspace, time.Time, error) {
	var ws domain.Workspace
	var expiry time.Time
	err := r.DB.Conn(ctx).QueryRow(ctx, `SELECT w.id,w.name,i.expires_at FROM workspace_invites i JOIN workspaces w ON w.id=i.workspace_id WHERE i.code_hash=$1 AND i.expires_at>now()`, codeHash).Scan(&ws.ID, &ws.Name, &expiry)
	return ws, expiry, notFound(err)
}

func (r *Repository) LockValidInviteWorkspace(ctx context.Context, codeHash string) (domain.Workspace, error) {
	var ws domain.Workspace
	err := r.DB.Conn(ctx).QueryRow(ctx, `SELECT w.id,w.name,w.created_by,w.owner_id,w.created_at FROM workspace_invites i JOIN workspaces w ON w.id=i.workspace_id WHERE i.code_hash=$1 AND i.expires_at>now() FOR UPDATE OF w`, codeHash).Scan(&ws.ID, &ws.Name, &ws.CreatedBy, &ws.OwnerID, &ws.CreatedAt)
	return ws, notFound(err)
}

func (r *Repository) GetWorkspaceMemberRole(ctx context.Context, workspaceID, userID string) (string, bool, error) {
	var role string
	err := r.DB.Conn(ctx).QueryRow(ctx, "SELECT role FROM workspace_members WHERE workspace_id=$1 AND user_id=$2", workspaceID, userID).Scan(&role)
	if postgres.IsNoRows(err) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return role, true, nil
}

func (r *Repository) GetWorkspaceRoleAndOwner(ctx context.Context, workspaceID, userID string) (string, string, bool, error) {
	var ownerID, role string
	err := r.DB.Conn(ctx).QueryRow(
		ctx,
		"SELECT w.owner_id,m.role FROM workspaces w JOIN workspace_members m ON m.workspace_id=w.id WHERE w.id=$1 AND m.user_id=$2",
		workspaceID, userID,
	).Scan(&ownerID, &role)
	if postgres.IsNoRows(err) {
		return "", "", false, nil
	}
	if err != nil {
		return "", "", false, err
	}
	return ownerID, role, true, nil
}

func (r *Repository) FindMemberAndDelegatedIDs(ctx context.Context, workspaceID, targetUserID string) ([]string, error) {
	rows, err := r.DB.Conn(ctx).Query(ctx, "SELECT user_id FROM workspace_members WHERE workspace_id=$1 AND(user_id=$2 OR granted_by=$2)", workspaceID, targetUserID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	removed := []string{}
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			return nil, err
		}
		removed = append(removed, id)
	}
	return removed, rows.Err()
}

func (r *Repository) DeleteConversationMembersInWorkspace(ctx context.Context, workspaceID string, userIDs []string) ([]domain.PinnedConversationRef, error) {
	conn := r.DB.Conn(ctx)
	if _, err := conn.Exec(ctx, "DELETE FROM conversation_notification_levels nl USING conversations c WHERE nl.conversation_id=c.id AND c.workspace_id=$1 AND nl.user_id=ANY($2)", workspaceID, userIDs); err != nil {
		return nil, err
	}
	// Workspace removal revokes every conversation in it: private saved items,
	// personal conversation pins, and manual unread markers are deleted with access.
	if _, err := conn.Exec(ctx, "DELETE FROM saved_messages s USING conversations c WHERE s.conversation_id=c.id AND c.workspace_id=$1 AND s.user_id=ANY($2)", workspaceID, userIDs); err != nil {
		return nil, err
	}
	rows, err := conn.Query(ctx, "DELETE FROM user_pinned_conversations p USING conversations c WHERE p.conversation_id=c.id AND c.workspace_id=$1 AND p.user_id=ANY($2) RETURNING p.user_id,p.conversation_id", workspaceID, userIDs)
	if err != nil {
		return nil, err
	}
	var unpinned []domain.PinnedConversationRef
	for rows.Next() {
		var ref domain.PinnedConversationRef
		if scanErr := rows.Scan(&ref.UserID, &ref.ConversationID); scanErr != nil {
			rows.Close()
			return nil, scanErr
		}
		unpinned = append(unpinned, ref)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return nil, err
	}
	if _, err := conn.Exec(ctx, "UPDATE read_cursors r SET manual_unread_seq=NULL FROM conversations c WHERE r.conversation_id=c.id AND c.workspace_id=$1 AND r.user_id=ANY($2) AND r.manual_unread_seq IS NOT NULL", workspaceID, userIDs); err != nil {
		return nil, err
	}
	_, err = conn.Exec(ctx, "DELETE FROM conversation_members cm USING conversations c WHERE cm.conversation_id=c.id AND c.workspace_id=$1 AND cm.user_id=ANY($2)", workspaceID, userIDs)
	return unpinned, err
}

func (r *Repository) DeleteWorkspaceMembers(ctx context.Context, workspaceID string, userIDs []string) error {
	_, err := r.DB.Conn(ctx).Exec(ctx, "DELETE FROM workspace_members WHERE workspace_id=$1 AND user_id=ANY($2)", workspaceID, userIDs)
	return err
}

func (r *Repository) SharedWorkspaceMemberIDs(ctx context.Context, userID string) ([]string, error) {
	rows, err := r.DB.Conn(ctx).Query(ctx, "SELECT DISTINCT wm2.user_id FROM workspace_members wm1 JOIN workspace_members wm2 ON wm1.workspace_id=wm2.workspace_id WHERE wm1.user_id=$1 ORDER BY wm2.user_id", userID)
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

func (r *Repository) ParticipantWorkspaces(ctx context.Context, userID string) ([]string, error) {
	rows, err := r.DB.Conn(ctx).Query(ctx, "SELECT workspace_id FROM workspace_members WHERE user_id=$1 ORDER BY workspace_id", userID)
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

func (r *Repository) EnsureAndLockPrincipalRevision(ctx context.Context, principalID string) (int64, error) {
	conn := r.DB.Conn(ctx)
	if _, err := conn.Exec(ctx, "INSERT INTO principal_membership_revisions(principal_id,revision) VALUES($1,0) ON CONFLICT DO NOTHING", principalID); err != nil {
		return 0, err
	}
	var oldRevision int64
	err := conn.QueryRow(ctx, "SELECT revision FROM principal_membership_revisions WHERE principal_id=$1 FOR UPDATE", principalID).Scan(&oldRevision)
	return oldRevision, err
}

func (r *Repository) UpdatePrincipalRevision(ctx context.Context, principalID string, revision int64) error {
	_, err := r.DB.Conn(ctx).Exec(ctx, "UPDATE principal_membership_revisions SET revision=$2 WHERE principal_id=$1", principalID, revision)
	return err
}
