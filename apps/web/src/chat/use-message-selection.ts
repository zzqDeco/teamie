import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import type { Message } from "@teamie/api-client";
import type { LocalMessage } from "../store";
import { toast } from "../toast";

export const MAX_BATCH_SELECT_MESSAGES = 500;
export const MAX_INDIVIDUAL_FORWARD_MESSAGES = 20;

export function isMessageSelectable(message: LocalMessage): boolean {
  return !message.retractedAt && !message.status;
}

export function useMessageSelection(
  conversationId: string,
  messages: readonly LocalMessage[],
  modalOpen: boolean,
) {
  const [active, setActive] = useState(false);
  const [selectedMap, setSelectedMap] = useState<Record<string, Message>>({});
  const prevConversationId = useRef(conversationId);

  // Reset multi-select whenever switching conversations.
  useEffect(() => {
    if (prevConversationId.current !== conversationId) {
      prevConversationId.current = conversationId;
      setActive(false);
      setSelectedMap({});
    }
  }, [conversationId]);

  // Keep selected snapshots fresh and prune any message that gets retracted live.
  useEffect(() => {
    if (!active) return;
    setSelectedMap((prev) => {
      const keys = Object.keys(prev);
      if (keys.length === 0) return prev;
      const byId = new Map(messages.map((m) => [m.id, m]));
      let changed = false;
      const next: Record<string, Message> = {};
      for (const id of keys) {
        const live = byId.get(id);
        if (live) {
          if (!isMessageSelectable(live)) {
            changed = true;
            continue;
          }
          if (live !== prev[id]) changed = true;
          next[id] = live;
        } else {
          next[id] = prev[id];
        }
      }
      return changed ? next : prev;
    });
  }, [active, messages]);

  const exit = useCallback(() => {
    setActive(false);
    setSelectedMap({});
  }, []);

  const clear = useCallback(() => {
    setSelectedMap({});
  }, []);

  const enter = useCallback((message: LocalMessage) => {
    if (!isMessageSelectable(message)) return;
    setActive(true);
    setSelectedMap({ [message.id]: message });
  }, []);

  const toggle = useCallback((message: LocalMessage) => {
    if (!isMessageSelectable(message)) return;
    setSelectedMap((prev) => {
      if (Object.hasOwn(prev, message.id)) {
        const next = { ...prev };
        delete next[message.id];
        return next;
      }
      if (Object.keys(prev).length >= MAX_BATCH_SELECT_MESSAGES) {
        toast.info(`最多可同时选择 ${MAX_BATCH_SELECT_MESSAGES} 条消息`);
        return prev;
      }
      return { ...prev, [message.id]: message };
    });
  }, []);

  useEffect(() => {
    if (!active || modalOpen) return;
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key !== "Escape") return;
      const target = event.target as HTMLElement | null;
      if (target?.closest('[role="dialog"], [role="alertdialog"]')) return;
      event.preventDefault();
      event.stopPropagation();
      exit();
    };
    window.addEventListener("keydown", onKeyDown, true);
    return () => window.removeEventListener("keydown", onKeyDown, true);
  }, [active, modalOpen, exit]);

  const selectedIds = useMemo(() => new Set(Object.keys(selectedMap)), [selectedMap]);

  const selectedMessages = useMemo(
    () =>
      Object.values(selectedMap).sort((a, b) =>
        a.seq !== b.seq ? a.seq - b.seq : a.createdAt.localeCompare(b.createdAt),
      ),
    [selectedMap],
  );

  return {
    active,
    selectedIds,
    selectedMessages,
    count: selectedMessages.length,
    enter,
    toggle,
    clear,
    exit,
  };
}
