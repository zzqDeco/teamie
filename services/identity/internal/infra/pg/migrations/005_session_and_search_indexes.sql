-- Schema 5: session lookup and admin human directory trigram search indexes.
-- Install pg_trgm explicitly into public so per-schema test isolation (search_path=test_*)
-- preserves gin_trgm_ops across concurrent test runs.
CREATE EXTENSION IF NOT EXISTS pg_trgm WITH SCHEMA public;

-- Accelerates DeleteAllForUser session revocation during password change/reset.
CREATE INDEX IF NOT EXISTS identity_sessions_user_id_idx
  ON identity_sessions (user_id);

-- Accelerates admin directory ILIKE search over active human accounts via BitmapOr.
CREATE INDEX IF NOT EXISTS identity_users_email_trgm_idx
  ON identity_users
  USING GIN (email public.gin_trgm_ops)
  WHERE kind = 'human' AND enabled AND deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS identity_users_display_name_trgm_idx
  ON identity_users
  USING GIN (display_name public.gin_trgm_ops)
  WHERE kind = 'human' AND enabled AND deleted_at IS NULL;
