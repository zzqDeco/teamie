import { useCallback, useRef, useSyncExternalStore } from "react";
import type { Conversation } from "@teamie/api-client";
import type { ReactionState } from "../reactions";
import { chatStore } from "../store";
import type { LocalMessage, PinnedMessage } from "../store";

const EMPTY_MESSAGES: LocalMessage[] = [];
const EMPTY_PINS: PinnedMessage[] = [];
const EMPTY_SAVED: string[] = [];
const EMPTY_CONVERSATIONS: Conversation[] = [];

export type ConversationChatSlice = {
  userId: string;
  liveConversation: Conversation | undefined;
  allMessages: LocalMessage[];
  manualUnreadSeq: number | undefined;
  conversationReactions: Record<string, ReactionState> | undefined;
  pins: PinnedMessage[];
  savedIds: string[];
};

/**
 * Subscribes only to the ChatSnapshot slices belonging to `conversationId` so
 * messages, reactions, pins, or read updates in other conversations never
 * re-render ConversationView or defeat React.memo(MessageItem).
 */
export function useConversationChatSlice(
  conversationId: string,
): ConversationChatSlice {
  const cacheRef = useRef<ConversationChatSlice | null>(null);
  const getSlice = useCallback((): ConversationChatSlice => {
    const snap = chatStore.getSnapshot();
    const next: ConversationChatSlice = {
      userId: snap.userId,
      liveConversation: snap.conversations[conversationId],
      allMessages: snap.messages[conversationId] ?? EMPTY_MESSAGES,
      manualUnreadSeq: snap.manualUnreadByConversation?.[conversationId],
      conversationReactions: snap.reactionStates?.[conversationId],
      pins: snap.pinsByConversation?.[conversationId] ?? EMPTY_PINS,
      savedIds: snap.savedByConversation?.[conversationId] ?? EMPTY_SAVED,
    };
    const prev = cacheRef.current;
    if (
      prev &&
      Object.is(prev.userId, next.userId) &&
      Object.is(prev.liveConversation, next.liveConversation) &&
      Object.is(prev.allMessages, next.allMessages) &&
      Object.is(prev.manualUnreadSeq, next.manualUnreadSeq) &&
      Object.is(prev.conversationReactions, next.conversationReactions) &&
      Object.is(prev.pins, next.pins) &&
      Object.is(prev.savedIds, next.savedIds)
    ) {
      return prev;
    }
    cacheRef.current = next;
    return next;
  }, [conversationId]);
  return useSyncExternalStore(chatStore.subscribe, getSlice);
}

/**
 * Returns all authorized conversations from chatStore only when `enabled` is
 * true (e.g. while a forward picker modal is open), returning a stable empty
 * array without re-rendering when closed.
 */
export function useAllConversationsWhen(enabled: boolean): Conversation[] {
  const ref = useRef<{ map: Record<string, Conversation> | null; list: Conversation[] }>({
    map: null,
    list: EMPTY_CONVERSATIONS,
  });
  const getList = useCallback((): Conversation[] => {
    if (!enabled) return EMPTY_CONVERSATIONS;
    const map = chatStore.getSnapshot().conversations;
    if (ref.current.map === map) return ref.current.list;
    const list = Object.values(map);
    ref.current = { map, list };
    return list;
  }, [enabled]);
  return useSyncExternalStore(chatStore.subscribe, getList);
}

export type AttentionScope = {
  userId: string;
  generation: number;
  access: string;
  epoch: number;
  enabled: boolean;
};

export function useAttentionScopeSlice(userId: string): AttentionScope {
  const cacheRef = useRef<AttentionScope | null>(null);
  const getScope = useCallback((): AttentionScope => {
    const snap = chatStore.getSnapshot();
    const next: AttentionScope = {
      userId,
      generation: chatStore.generation,
      access: Object.keys(snap.conversations).sort().join("|"),
      epoch: chatStore.notificationEpoch,
      enabled: snap.userId === userId,
    };
    const prev = cacheRef.current;
    if (
      prev &&
      prev.userId === next.userId &&
      prev.generation === next.generation &&
      prev.access === next.access &&
      prev.epoch === next.epoch &&
      prev.enabled === next.enabled
    ) {
      return prev;
    }
    cacheRef.current = next;
    return next;
  }, [userId]);
  return useSyncExternalStore(chatStore.subscribe, getScope);
}
