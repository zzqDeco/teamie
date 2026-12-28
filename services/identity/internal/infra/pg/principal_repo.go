package pg

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"teamie/pkg/postgres"
	"teamie/services/identity/internal/domain"
)

// --- UserRepository & PrincipalRepository ---

func (r *Repository) AnyUserExists(ctx context.Context) (bool, error) {
	var exists bool
	err := r.DB.Conn(ctx).QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM identity_users)").Scan(&exists)
	return exists, err
}

func (r *Repository) CreateHuman(ctx context.Context, u domain.User, passwordHash string) (time.Time, error) {
	var createdAt time.Time
	err := r.DB.Conn(ctx).QueryRow(ctx,
		"INSERT INTO identity_users(id,email,display_name,password_hash,platform_role) VALUES($1,$2,$3,$4,$5) RETURNING created_at",
		u.ID, u.Email, u.DisplayName, passwordHash, u.PlatformRole,
	).Scan(&createdAt)
	if err != nil {
		if postgres.IsUniqueViolation(err) {
			return time.Time{}, domain.ErrEmailInUse()
		}
		return time.Time{}, err
	}
	return createdAt, nil
}

func (r *Repository) FindHumanForLogin(ctx context.Context, email string) (domain.User, string, bool, error) {
	var u domain.User
	var emoji, text, availability string
	var expiresAt *time.Time
	var hash string
	err := r.DB.Conn(ctx).QueryRow(ctx,
		"SELECT id,email,display_name,kind,platform_role,created_at,avatar_version,status_emoji,status_text,status_expires_at,availability,password_hash FROM identity_users WHERE email=$1 AND kind='human' AND enabled AND deleted_at IS NULL",
		email,
	).Scan(&u.ID, &u.Email, &u.DisplayName, &u.Kind, &u.PlatformRole, &u.CreatedAt, &u.AvatarVersion, &emoji, &text, &expiresAt, &availability, &hash)
	if postgres.IsNoRows(err) {
		return domain.User{}, "", false, nil
	}
	if err != nil {
		return domain.User{}, "", false, err
	}
	u.Status = domain.EffectiveUserStatus(emoji, text, availability, expiresAt, time.Now().UTC())
	return u, hash, true, nil
}

func (r *Repository) LockHumanForShare(ctx context.Context, userID string) (string, bool, error) {
	var currentHash string
	err := r.DB.Conn(ctx).QueryRow(ctx,
		"SELECT password_hash FROM identity_users WHERE id=$1 AND kind='human' AND enabled AND deleted_at IS NULL FOR SHARE",
		userID,
	).Scan(&currentHash)
	if postgres.IsNoRows(err) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return currentHash, true, nil
}

func (r *Repository) LockHumanForUpdate(ctx context.Context, userID string) (string, bool, error) {
	var currentHash string
	err := r.DB.Conn(ctx).QueryRow(ctx,
		"SELECT password_hash FROM identity_users WHERE id=$1 AND kind='human' AND enabled AND deleted_at IS NULL FOR UPDATE",
		userID,
	).Scan(&currentHash)
	if postgres.IsNoRows(err) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return currentHash, true, nil
}

func (r *Repository) LockHumanByEmailForUpdate(ctx context.Context, email string) (string, bool, error) {
	var userID string
	err := r.DB.Conn(ctx).QueryRow(ctx,
		"SELECT id FROM identity_users WHERE email=$1 AND kind='human' AND enabled AND deleted_at IS NULL FOR UPDATE",
		email,
	).Scan(&userID)
	if postgres.IsNoRows(err) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return userID, true, nil
}

func (r *Repository) LockUsersForAdminReset(ctx context.Context, adminID, targetID string) (adminFound, adminEnabled bool, adminKind, adminRole string, targetFound bool, err error) {
	rows, err := r.DB.Conn(ctx).Query(ctx, `SELECT id,kind,platform_role,enabled,deleted_at IS NOT NULL
		FROM identity_users WHERE id=ANY($1) ORDER BY id FOR UPDATE`, []string{adminID, targetID})
	if err != nil {
		return false, false, "", "", false, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, kind, role string
		var enabled, deleted bool
		if scanErr := rows.Scan(&id, &kind, &role, &enabled, &deleted); scanErr != nil {
			return false, false, "", "", false, scanErr
		}
		if id == adminID {
			adminFound, adminEnabled, adminRole, adminKind = true, enabled && !deleted, role, kind
		}
		if id == targetID && kind == "human" && enabled && !deleted {
			targetFound = true
		}
	}
	if err = rows.Err(); err != nil {
		return false, false, "", "", false, err
	}
	return adminFound, adminEnabled, adminKind, adminRole, targetFound, nil
}

func (r *Repository) GetPrincipalAuthState(ctx context.Context, userID string) (found, active bool, kind, role string, err error) {
	err = r.DB.Conn(ctx).QueryRow(ctx,
		"SELECT kind,platform_role,(enabled AND deleted_at IS NULL) FROM identity_users WHERE id=$1",
		userID,
	).Scan(&kind, &role, &active)
	if postgres.IsNoRows(err) {
		return false, false, "", "", nil
	}
	if err != nil {
		return false, false, "", "", err
	}
	return true, active, kind, role, nil
}

func (r *Repository) GetActiveHumanPasswordHash(ctx context.Context, userID string) (string, bool, error) {
	var currentHash string
	err := r.DB.Conn(ctx).QueryRow(ctx,
		"SELECT password_hash FROM identity_users WHERE id=$1 AND kind='human' AND enabled AND deleted_at IS NULL",
		userID,
	).Scan(&currentHash)
	if postgres.IsNoRows(err) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return currentHash, true, nil
}

func (r *Repository) GetActiveHumanPlatformRole(ctx context.Context, userID string) (string, bool, error) {
	var role string
	err := r.DB.Conn(ctx).QueryRow(ctx,
		"SELECT platform_role FROM identity_users WHERE id=$1 AND kind='human' AND enabled AND deleted_at IS NULL",
		userID,
	).Scan(&role)
	if postgres.IsNoRows(err) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return role, true, nil
}

func (r *Repository) UpdateDisplayName(ctx context.Context, userID, displayName string) (domain.User, error) {
	var u domain.User
	var emoji, text, availability string
	var expiresAt *time.Time
	err := r.DB.Conn(ctx).QueryRow(ctx,
		"UPDATE identity_users SET display_name=$2 WHERE id=$1 RETURNING id,email,display_name,kind,platform_role,created_at,avatar_version,status_emoji,status_text,status_expires_at,availability",
		userID, displayName,
	).Scan(&u.ID, &u.Email, &u.DisplayName, &u.Kind, &u.PlatformRole, &u.CreatedAt, &u.AvatarVersion, &emoji, &text, &expiresAt, &availability)
	if err != nil {
		return domain.User{}, err
	}
	u.Status = domain.EffectiveUserStatus(emoji, text, availability, expiresAt, time.Now().UTC())
	return u, nil
}

func (r *Repository) UpdateStatus(ctx context.Context, userID string, status domain.UserStatus) (domain.User, error) {
	var u domain.User
	var emoji, text, availability string
	var expiresAt *time.Time
	err := r.DB.Conn(ctx).QueryRow(ctx,
		"UPDATE identity_users SET status_emoji=$2,status_text=$3,status_expires_at=$4,availability=$5 WHERE id=$1 AND kind='human' AND enabled AND deleted_at IS NULL RETURNING id,email,display_name,kind,platform_role,created_at,avatar_version,status_emoji,status_text,status_expires_at,availability",
		userID, status.Emoji, status.Text, status.ExpiresAt, status.Availability,
	).Scan(&u.ID, &u.Email, &u.DisplayName, &u.Kind, &u.PlatformRole, &u.CreatedAt, &u.AvatarVersion, &emoji, &text, &expiresAt, &availability)
	if postgres.IsNoRows(err) {
		return domain.User{}, domain.ErrUserNotFound()
	}
	if err != nil {
		return domain.User{}, err
	}
	u.Status = domain.EffectiveUserStatus(emoji, text, availability, expiresAt, time.Now().UTC())
	return u, nil
}

func (r *Repository) SetAvatar(ctx context.Context, userID, version, mediaType string, content []byte) (domain.User, error) {
	conn := r.DB.Conn(ctx)
	var u domain.User
	var emoji, text, availability string
	var expiresAt *time.Time
	err := conn.QueryRow(ctx,
		"UPDATE identity_users SET avatar_version=$2 WHERE id=$1 AND kind='human' AND enabled AND deleted_at IS NULL RETURNING id,email,display_name,kind,platform_role,created_at,avatar_version,status_emoji,status_text,status_expires_at,availability",
		userID, version,
	).Scan(&u.ID, &u.Email, &u.DisplayName, &u.Kind, &u.PlatformRole, &u.CreatedAt, &u.AvatarVersion, &emoji, &text, &expiresAt, &availability)
	if postgres.IsNoRows(err) {
		return domain.User{}, domain.ErrUserNotFound()
	}
	if err != nil {
		return domain.User{}, err
	}
	if _, err := conn.Exec(ctx,
		`INSERT INTO identity_user_avatars(user_id,version,media_type,content,updated_at)
		 VALUES($1,$2,$3,$4,now())
		 ON CONFLICT(user_id) DO UPDATE SET version=excluded.version,media_type=excluded.media_type,content=excluded.content,updated_at=now()`,
		userID, version, mediaType, content,
	); err != nil {
		return domain.User{}, err
	}
	u.Status = domain.EffectiveUserStatus(emoji, text, availability, expiresAt, time.Now().UTC())
	return u, nil
}

func (r *Repository) DeleteAvatar(ctx context.Context, userID string) (domain.User, error) {
	conn := r.DB.Conn(ctx)
	var u domain.User
	var emoji, text, availability string
	var expiresAt *time.Time
	err := conn.QueryRow(ctx,
		"UPDATE identity_users SET avatar_version='' WHERE id=$1 AND kind='human' AND enabled AND deleted_at IS NULL RETURNING id,email,display_name,kind,platform_role,created_at,avatar_version,status_emoji,status_text,status_expires_at,availability",
		userID,
	).Scan(&u.ID, &u.Email, &u.DisplayName, &u.Kind, &u.PlatformRole, &u.CreatedAt, &u.AvatarVersion, &emoji, &text, &expiresAt, &availability)
	if postgres.IsNoRows(err) {
		return domain.User{}, domain.ErrUserNotFound()
	}
	if err != nil {
		return domain.User{}, err
	}
	if _, err := conn.Exec(ctx, "DELETE FROM identity_user_avatars WHERE user_id=$1", userID); err != nil {
		return domain.User{}, err
	}
	u.Status = domain.EffectiveUserStatus(emoji, text, availability, expiresAt, time.Now().UTC())
	return u, nil
}

func (r *Repository) GetAvatar(ctx context.Context, userID string) (domain.UserAvatar, bool, error) {
	var av domain.UserAvatar
	err := r.DB.Conn(ctx).QueryRow(ctx,
		`SELECT a.user_id,a.version,a.media_type,a.content,a.updated_at
		 FROM identity_user_avatars a
		 JOIN identity_users u ON u.id=a.user_id
		 WHERE a.user_id=$1 AND u.avatar_version<>'' AND u.enabled AND u.deleted_at IS NULL`,
		userID,
	).Scan(&av.UserID, &av.Version, &av.MediaType, &av.Content, &av.UpdatedAt)
	if postgres.IsNoRows(err) {
		return domain.UserAvatar{}, false, nil
	}
	if err != nil {
		return domain.UserAvatar{}, false, err
	}
	return av, true, nil
}

func (r *Repository) GetAvatarVersion(ctx context.Context, userID string) (string, bool, error) {
	var version string
	err := r.DB.Conn(ctx).QueryRow(ctx,
		`SELECT u.avatar_version
		 FROM identity_users u
		 WHERE u.id=$1 AND u.avatar_version<>'' AND u.enabled AND u.deleted_at IS NULL
		   AND EXISTS(SELECT 1 FROM identity_user_avatars a WHERE a.user_id=u.id)`,
		userID,
	).Scan(&version)
	if postgres.IsNoRows(err) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return version, true, nil
}

func (r *Repository) UpdatePasswordHash(ctx context.Context, userID, passwordHash string) error {
	_, err := r.DB.Conn(ctx).Exec(ctx, "UPDATE identity_users SET password_hash=$2 WHERE id=$1", userID, passwordHash)
	return err
}

func (r *Repository) FindByIDs(ctx context.Context, ids []string) ([]domain.User, error) {
	users, _, err := r.FindByIDsWithActive(ctx, ids)
	return users, err
}

func (r *Repository) FindByIDsWithActive(ctx context.Context, ids []string) ([]domain.User, map[string]bool, error) {
	users := []domain.User{}
	active := make(map[string]bool, len(ids))
	if len(ids) == 0 {
		return users, active, nil
	}
	rows, err := r.DB.Conn(ctx).Query(ctx,
		"SELECT id,COALESCE(email,''),display_name,kind,platform_role,created_at,avatar_version,status_emoji,status_text,status_expires_at,availability,(enabled AND deleted_at IS NULL) FROM identity_users WHERE id=ANY($1)",
		ids,
	)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	now := time.Now().UTC()
	for rows.Next() {
		var u domain.User
		var emoji, text, availability string
		var expiresAt *time.Time
		var isActive bool
		if err = rows.Scan(&u.ID, &u.Email, &u.DisplayName, &u.Kind, &u.PlatformRole, &u.CreatedAt, &u.AvatarVersion, &emoji, &text, &expiresAt, &availability, &isActive); err != nil {
			return nil, nil, err
		}
		u.Status = domain.EffectiveUserStatus(emoji, text, availability, expiresAt, now)
		users = append(users, u)
		active[u.ID] = isActive
	}
	return users, active, rows.Err()
}

func (r *Repository) ListAdminHumans(ctx context.Context, afterID, query, likePattern string, limit int) ([]domain.User, error) {
	users := []domain.User{}
	var (
		rows pgx.Rows
		err  error
	)
	if query == "" {
		rows, err = r.DB.Conn(ctx).Query(ctx, `SELECT id,email,display_name,kind,platform_role,created_at,avatar_version,status_emoji,status_text,status_expires_at,availability
			FROM identity_users WHERE kind='human' AND enabled AND deleted_at IS NULL AND id>$1
			ORDER BY id LIMIT $2`, afterID, limit)
	} else {
		rows, err = r.DB.Conn(ctx).Query(ctx, `SELECT id,email,display_name,kind,platform_role,created_at,avatar_version,status_emoji,status_text,status_expires_at,availability
			FROM identity_users WHERE kind='human' AND enabled AND deleted_at IS NULL AND id>$1
			AND (email ILIKE $2 ESCAPE '\' OR display_name ILIKE $2 ESCAPE '\')
			ORDER BY id LIMIT $3`, afterID, likePattern, limit)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	now := time.Now().UTC()
	for rows.Next() {
		var u domain.User
		var emoji, text, availability string
		var expiresAt *time.Time
		if err = rows.Scan(&u.ID, &u.Email, &u.DisplayName, &u.Kind, &u.PlatformRole, &u.CreatedAt, &u.AvatarVersion, &emoji, &text, &expiresAt, &availability); err != nil {
			return nil, err
		}
		u.Status = domain.EffectiveUserStatus(emoji, text, availability, expiresAt, now)
		users = append(users, u)
	}
	return users, rows.Err()
}

func (r *Repository) LockPrincipalForUpdate(ctx context.Context, id string) (domain.User, bool, *time.Time, int64, bool, error) {
	var u domain.User
	var oldEnabled bool
	var deletedAt *time.Time
	var oldRevision int64
	err := r.DB.Conn(ctx).QueryRow(ctx,
		"SELECT id,COALESCE(email,''),display_name,kind,platform_role,created_at,enabled,deleted_at,principal_revision FROM identity_users WHERE id=$1 FOR UPDATE",
		id,
	).Scan(&u.ID, &u.Email, &u.DisplayName, &u.Kind, &u.PlatformRole, &u.CreatedAt, &oldEnabled, &deletedAt, &oldRevision)
	if postgres.IsNoRows(err) {
		return domain.User{}, false, nil, 0, false, nil
	}
	if err != nil {
		return domain.User{}, false, nil, 0, false, err
	}
	return u, oldEnabled, deletedAt, oldRevision, true, nil
}

func (r *Repository) CreateAgentPrincipal(ctx context.Context, id, name, kind string, enabled, deleted bool, revision int64) (time.Time, error) {
	var createdAt time.Time
	err := r.DB.Conn(ctx).QueryRow(ctx,
		"INSERT INTO identity_users(id,email,display_name,kind,password_hash,platform_role,enabled,deleted_at,principal_revision) VALUES($1,NULL,$2,$3,NULL,'user',$4,CASE WHEN $5 THEN now() ELSE NULL END,$6) RETURNING created_at",
		id, name, kind, enabled, deleted, revision,
	).Scan(&createdAt)
	return createdAt, err
}

func (r *Repository) UpdateAgentPrincipal(ctx context.Context, id, name string, enabled, deleted bool, revision int64) error {
	_, err := r.DB.Conn(ctx).Exec(ctx,
		"UPDATE identity_users SET display_name=$2,enabled=$3,deleted_at=CASE WHEN $4 THEN COALESCE(deleted_at,now()) ELSE NULL END,principal_revision=$5 WHERE id=$1",
		id, name, enabled, deleted, revision,
	)
	return err
}

func (r *Repository) DeletePrincipalTokens(ctx context.Context, principalID string) error {
	_, err := r.DB.Conn(ctx).Exec(ctx, "DELETE FROM principal_tokens WHERE principal_id=$1", principalID)
	return err
}

func (r *Repository) LockAgentEnabled(ctx context.Context, id string) (bool, bool, error) {
	var enabled bool
	err := r.DB.Conn(ctx).QueryRow(ctx,
		"SELECT enabled AND deleted_at IS NULL FROM identity_users WHERE id=$1 AND kind='agent' FOR UPDATE",
		id,
	).Scan(&enabled)
	if postgres.IsNoRows(err) {
		return false, false, nil
	}
	if err != nil {
		return false, false, err
	}
	return enabled, true, nil
}

func (r *Repository) UpsertPrincipalToken(ctx context.Context, principalID, tokenHash string, expiresAt time.Time) error {
	_, err := r.DB.Conn(ctx).Exec(ctx,
		"INSERT INTO principal_tokens(principal_id,token_hash,expires_at) VALUES($1,$2,$3) ON CONFLICT(principal_id) DO UPDATE SET token_hash=excluded.token_hash,expires_at=excluded.expires_at,created_at=now()",
		principalID, tokenHash, expiresAt,
	)
	return err
}

func (r *Repository) FindActiveAgentByTokenHash(ctx context.Context, tokenHash string) (domain.User, bool, error) {
	var u domain.User
	err := r.DB.Conn(ctx).QueryRow(ctx,
		"SELECT u.id,COALESCE(u.email,''),u.display_name,u.kind,u.platform_role,u.created_at FROM principal_tokens t JOIN identity_users u ON u.id=t.principal_id WHERE t.token_hash=$1 AND t.expires_at>now() AND u.kind='agent' AND u.enabled AND u.deleted_at IS NULL",
		tokenHash,
	).Scan(&u.ID, &u.Email, &u.DisplayName, &u.Kind, &u.PlatformRole, &u.CreatedAt)
	if postgres.IsNoRows(err) {
		return domain.User{}, false, nil
	}
	if err != nil {
		return domain.User{}, false, err
	}
	return u, true, nil
}
