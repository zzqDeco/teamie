ALTER TABLE identity_users
  ADD COLUMN IF NOT EXISTS avatar_version text NOT NULL DEFAULT '',
  ADD COLUMN IF NOT EXISTS status_emoji text NOT NULL DEFAULT '',
  ADD COLUMN IF NOT EXISTS status_text text NOT NULL DEFAULT '',
  ADD COLUMN IF NOT EXISTS status_expires_at timestamptz,
  ADD COLUMN IF NOT EXISTS availability text NOT NULL DEFAULT 'auto' CHECK (availability IN ('auto', 'busy', 'dnd'));

CREATE TABLE IF NOT EXISTS identity_user_avatars (
  user_id text PRIMARY KEY REFERENCES identity_users(id) ON DELETE CASCADE,
  version text NOT NULL,
  media_type text NOT NULL CHECK (media_type IN ('image/jpeg', 'image/png')),
  content bytea NOT NULL CHECK (octet_length(content) BETWEEN 1 AND 131072),
  updated_at timestamptz NOT NULL DEFAULT now()
);
