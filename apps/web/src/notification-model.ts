import type { AttentionItem, AttentionUnreadDTO, Conversation, Mention, Message, NotificationLevel } from "@teamie/api-client";

export type NotificationProjection = {
  byConversation: Record<string, number>;
  stale: boolean;
};

export function isUserMentioned(
  mentions: ReadonlyArray<Mention> | undefined,
  userId: string,
): boolean {
  if (!userId || !mentions?.length) return false;
  return mentions.some(
    (m) =>
      ((m.kind === "user" || !m.kind) && m.userId === userId) ||
      (m.kind === "all" && (!m.recipientIds || m.recipientIds.includes(userId))) ||
      (m.kind === "here" && Boolean(m.recipientIds?.includes(userId))),
  );
}

export function effectiveNotificationLevel(conversation?: Pick<Conversation, "notificationLevel"> | null): NotificationLevel {
  const level = conversation?.notificationLevel;
  return level === "mentions" || level === "none" ? level : "all";
}

export function isRelevantMessage(conversation: Conversation, message: Message, userId: string, parent?: Message): boolean {
  if (message.senderId === userId || message.retractedAt) return false;
  return conversation.type !== "channel" || Boolean(
    isUserMentioned(message.mentions, userId) ||
    (parent && parent.id === message.replyToId && parent.conversationId === message.conversationId && parent.senderId === userId && !parent.retractedAt),
  );
}

export type ConversationUnreadSummary = {
  level: NotificationLevel;
  muted: boolean;
  rawUnread: number;
  mentionUnread: number;
  hasUnread: boolean;
  badgeCount: number;
  badgePrefix: string;
  contributesToWorkspaceDot: boolean;
  contributesToUrgentCount: number;
  contributesToChannelUnreadDot: boolean;
  projectionKnown: boolean;
  projectionStale: boolean;
};

export function ordinaryUnreadCount(
  conversation: Conversation & { unreadCount?: number },
): number {
  const manualSeq =
    conversation.manualUnreadSeq && conversation.manualUnreadSeq > 0
      ? conversation.manualUnreadSeq
      : 0;
  const manualUnread =
    manualSeq > 0 ? Math.max(1, conversation.lastSeq - manualSeq + 1) : 0;
  if (typeof conversation.readSeq === "number") {
    return Math.max(0, conversation.lastSeq - conversation.readSeq, manualUnread);
  }
  const explicitUnread =
    typeof conversation.unreadCount === "number"
      ? Math.max(0, conversation.unreadCount)
      : 0;
  return Math.max(0, manualUnread, explicitUnread);
}

export function summarizeConversationUnread(
  conversation: Conversation,
  snapshot: {
    notificationProjection?: NotificationProjection;
    manualUnreadByConversation?: Record<string, number>;
  },
  _userId: string,
  projection?: ReadonlyArray<AttentionUnreadDTO | AttentionItem>,
): ConversationUnreadSummary {
  const fallbackManual = snapshot.manualUnreadByConversation?.[conversation.id];
  const effective =
    !conversation.manualUnreadSeq &&
    typeof fallbackManual === "number" &&
    fallbackManual > 0
      ? { ...conversation, manualUnreadSeq: fallbackManual }
      : conversation;
  const level = effectiveNotificationLevel(effective);
  const manualSeq =
    effective.manualUnreadSeq && effective.manualUnreadSeq > 0
      ? effective.manualUnreadSeq
      : 0;
  const hasManual = manualSeq > 0;
  const rawUnread = ordinaryUnreadCount(effective);
  const cursorUnread =
    typeof effective.readSeq === "number"
      ? Math.max(0, effective.lastSeq - effective.readSeq)
      : rawUnread;
  const supplied = projection?.find(
    (item): item is AttentionUnreadDTO =>
      "unreadCount" in item && item.conversationId === effective.id,
  );
  const count =
    supplied?.unreadCount ??
    snapshot.notificationProjection?.byConversation[effective.id];
  const mentionUnread = cursorUnread === 0 ? 0 : Math.max(0, count ?? 0);
  const relevantUnread =
    effective.type === "channel" ? mentionUnread : rawUnread;
  const muted = level === "none";
  const hasUnread =
    hasManual ||
    (!muted && (level === "all" ? rawUnread > 0 : relevantUnread > 0));
  const badgeCount =
    hasManual && effective.type !== "channel"
      ? rawUnread
      : muted
        ? 0
        : relevantUnread;
  return {
    level,
    muted,
    rawUnread,
    mentionUnread,
    hasUnread,
    badgeCount,
    badgePrefix: effective.type === "channel" && badgeCount > 0 ? "@ " : "",
    contributesToWorkspaceDot: hasUnread,
    contributesToUrgentCount: muted ? 0 : relevantUnread,
    contributesToChannelUnreadDot:
      !muted &&
      effective.type === "channel" &&
      (hasManual || (level === "all" && rawUnread > 0)),
    projectionKnown: cursorUnread === 0 || count !== undefined,
    projectionStale: !supplied && Boolean(snapshot.notificationProjection?.stale),
  };
}

// Reaction changes and preference changes do not invalidate the quantity projection.
export function notificationInputsChanged(
  before: { userId: string; conversations: Record<string, Conversation>; messages: Record<string, Message[]> },
  after: { userId: string; conversations: Record<string, Conversation>; messages: Record<string, Message[]> },
): boolean {
  if (before.userId !== after.userId) return true;
  const ids = Object.keys(after.conversations);
  if (Object.keys(before.conversations).length !== ids.length) return true;
  for (const id of ids) {
    const a = before.conversations[id], b = after.conversations[id];
    if (!a || a.workspaceId !== b.workspaceId || a.lastSeq !== b.lastSeq || a.readSeq !== b.readSeq || a.manualUnreadSeq !== b.manualUnreadSeq || a.memberIds.join("\0") !== b.memberIds.join("\0")) return true;
  }
  for (const id of new Set([...Object.keys(before.messages), ...Object.keys(after.messages)])) {
    const a = before.messages[id], b = after.messages[id];
    if (a === b) continue;
    if (!a || !b || a.length !== b.length) return true;
    for (let i = 0; i < a.length; i++) {
      const x = a[i], y = b[i];
      if (x.id !== y.id || x.seq !== y.seq || x.senderId !== y.senderId || x.body !== y.body || x.replyToId !== y.replyToId || x.editedAt !== y.editedAt || x.retractedAt !== y.retractedAt || JSON.stringify(x.mentions) !== JSON.stringify(y.mentions)) return true;
    }
  }
  return false;
}

export function sameAttentionProjection(
  current: { byConversation: Record<string, number>; stale: boolean } | undefined,
  nextByConversation: Record<string, number>,
): boolean {
  if (!current || current.stale) return false;
  const curKeys = Object.keys(current.byConversation);
  const nextKeys = Object.keys(nextByConversation);
  if (curKeys.length !== nextKeys.length) return false;
  for (const id of nextKeys) {
    if (current.byConversation[id] !== nextByConversation[id]) return false;
  }
  return true;
}
