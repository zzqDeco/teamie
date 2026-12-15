-- Schema 15: single forward-only migration for workspace/channel/group
-- management (owner_id, topic, channel archiving), personal pinned
-- conversations, and merged-forward bundles (lightweight summary + normalized
-- paginated items). It rewrites no existing message, sequence, attachment,
-- receipt, reaction, pin, saved item or announcement data.

-- 1. Workspace ownership: preserve immutable created_by and track mutable owner_id.
ALTER TABLE workspaces ADD COLUMN IF NOT EXISTS owner_id text;
UPDATE workspaces w
SET owner_id = COALESCE(
  (SELECT wm.user_id FROM workspace_members wm
   WHERE wm.workspace_id = w.id AND wm.role = 'owner'
   ORDER BY wm.user_id LIMIT 1),
  w.created_by
)
WHERE w.owner_id IS NULL;
ALTER TABLE workspaces ALTER COLUMN owner_id SET NOT NULL;
CREATE UNIQUE INDEX IF NOT EXISTS workspace_members_single_owner_idx
  ON workspace_members (workspace_id)
  WHERE role = 'owner';

-- 2. Conversation topic and channel archiving (channels only).
ALTER TABLE conversations ADD COLUMN IF NOT EXISTS topic text NOT NULL DEFAULT '';
ALTER TABLE conversations ADD COLUMN IF NOT EXISTS archived_at timestamptz;
ALTER TABLE conversations ADD COLUMN IF NOT EXISTS archived_by text;
ALTER TABLE conversations DROP CONSTRAINT IF EXISTS conversations_channel_archive_check;
ALTER TABLE conversations ADD CONSTRAINT conversations_channel_archive_check
  CHECK (type = 'channel' OR (archived_at IS NULL AND archived_by IS NULL));

-- 3. Personal pinned conversations (distinct from conversation_pins which pins messages).
CREATE TABLE IF NOT EXISTS user_pinned_conversations (
  user_id text NOT NULL,
  conversation_id text NOT NULL REFERENCES conversations(id) ON DELETE CASCADE,
  pinned_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (user_id, conversation_id)
);
CREATE INDEX IF NOT EXISTS user_pinned_conversations_user_idx
  ON user_pinned_conversations (user_id, pinned_at DESC, conversation_id DESC);

-- 4. Merged-forward summary and normalized paginated bundle items.
-- Existing messages_forward_source_pair remains intact for single-message forwards.
ALTER TABLE messages ADD COLUMN IF NOT EXISTS forwarded_bundle jsonb;
ALTER TABLE messages ADD COLUMN IF NOT EXISTS forward_bundle_source_conversation_id text;
ALTER TABLE messages ADD COLUMN IF NOT EXISTS forward_bundle_source_message_ids text[] NOT NULL DEFAULT '{}';
ALTER TABLE messages DROP CONSTRAINT IF EXISTS messages_forward_bundle_source_check;
ALTER TABLE messages ADD CONSTRAINT messages_forward_bundle_source_check
  CHECK (
    (forward_bundle_source_conversation_id IS NULL AND cardinality(forward_bundle_source_message_ids) = 0)
    OR (forward_bundle_source_conversation_id IS NOT NULL AND cardinality(forward_bundle_source_message_ids) BETWEEN 1 AND 500)
  );
ALTER TABLE messages DROP CONSTRAINT IF EXISTS messages_forward_exclusive_check;
ALTER TABLE messages ADD CONSTRAINT messages_forward_exclusive_check
  CHECK (NOT (forward_source_conversation_id IS NOT NULL AND forward_bundle_source_conversation_id IS NOT NULL));

CREATE TABLE IF NOT EXISTS forwarded_bundle_items (
  message_id text NOT NULL REFERENCES messages(id) ON DELETE CASCADE,
  item_index integer NOT NULL CHECK (item_index >= 0),
  source_message_id text NOT NULL,
  sender_id text NOT NULL,
  sender_name text NOT NULL,
  sender_kind text NOT NULL,
  original_created_at timestamptz NOT NULL,
  body text NOT NULL DEFAULT '',
  mentions jsonb NOT NULL DEFAULT '[]'::jsonb,
  attachments jsonb NOT NULL DEFAULT '[]'::jsonb,
  nested_forwarded jsonb,
  nested_bundle jsonb,
  PRIMARY KEY (message_id, item_index)
);
CREATE INDEX IF NOT EXISTS forwarded_bundle_items_body_trgm_idx
  ON forwarded_bundle_items
  USING GIN (lower(body) public.gin_trgm_ops)
  WHERE body <> '';
