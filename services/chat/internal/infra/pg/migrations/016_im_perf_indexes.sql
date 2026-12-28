-- Schema 16: hot-path indexes for workspace membership, conversation listing,
-- message attachment/reply joins, filename & bundle-title trigram search, and sync_events retention.
CREATE INDEX IF NOT EXISTS workspace_members_user_idx
  ON workspace_members (user_id, workspace_id);

CREATE INDEX IF NOT EXISTS conversations_workspace_updated_idx
  ON conversations (workspace_id, updated_at DESC, id DESC);

CREATE INDEX IF NOT EXISTS attachments_message_id_idx
  ON attachments (message_id)
  WHERE message_id IS NOT NULL;

CREATE INDEX IF NOT EXISTS messages_reply_to_id_idx
  ON messages (conversation_id, reply_to_id)
  WHERE reply_to_id IS NOT NULL AND retracted_at IS NULL;

CREATE INDEX IF NOT EXISTS attachments_filename_trgm_idx
  ON attachments
  USING GIN (lower(filename) public.gin_trgm_ops)
  WHERE message_id IS NOT NULL;

CREATE INDEX IF NOT EXISTS messages_bundle_title_trgm_idx
  ON messages
  USING GIN ((forwarded_bundle->>'title') public.gin_trgm_ops)
  WHERE retracted_at IS NULL AND forwarded_bundle IS NOT NULL;

CREATE INDEX IF NOT EXISTS sync_events_created_at_idx
  ON sync_events (created_at);
