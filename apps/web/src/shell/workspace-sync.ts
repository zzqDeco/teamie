import type { QueryClient } from "@tanstack/react-query";
import type { Bootstrap, Conversation, SyncEvent } from "@teamie/api-client";
import { saveOfflineBootstrap } from "../pwa/offline-cache";
import { compareTimestampsDesc } from "../store";

function eventAtOrBeforeCursor(eventId: string, cursor: string): boolean {
  try {
    return BigInt(eventId) <= BigInt(cursor);
  } catch {
    return false;
  }
}

export function filterMembershipRefreshedEvents(
  events: ReadonlyArray<SyncEvent>,
  allowedIds: ReadonlySet<string>,
  refreshedCursor: string,
): SyncEvent[] {
  return events.filter((event) => {
    const id =
      event.conversationId ||
      event.message?.conversationId ||
      event.conversation?.id;
    if (id && !allowedIds.has(id)) return false;
    // The refreshed bootstrap snapshot already includes personal pin state up to
    // refreshedCursor; skip superseded pin events so a historical pin before
    // revocation + re-addition cannot overwrite the fresh snapshot.
    if (
      event.type === "conversation.pinned" &&
      refreshedCursor &&
      eventAtOrBeforeCursor(event.id, refreshedCursor)
    ) {
      return false;
    }
    return true;
  });
}

export function applyWorkspaceUpdatedEvents(
  client: QueryClient,
  userId: string,
  events: ReadonlyArray<SyncEvent>,
) {
  const updated = events
    .filter((event) => event.type === "workspace.updated" && event.workspace)
    .map((event) => event.workspace!);
  if (updated.length === 0) return;
  const byId = new Map(updated.map((ws) => [ws.id, ws]));
  const next = client.setQueryData<Bootstrap>(["bootstrap", userId], (prev) => {
    if (!prev) return prev;
    let changed = false;
    const workspaces = prev.workspaces.map((ws) => {
      const fresh = byId.get(ws.id);
      if (!fresh) return ws;
      changed = true;
      return { ...ws, ...fresh };
    });
    return changed ? { ...prev, workspaces } : prev;
  });
  if (next) saveOfflineBootstrap(next);
}

function comparePinnedDesc(a?: string, b?: string): number {
  const aPinned = Boolean(a);
  const bPinned = Boolean(b);
  if (aPinned !== bPinned) return aPinned ? -1 : 1;
  if (a && b && a !== b) return compareTimestampsDesc(a, b);
  return 0;
}

export function sortWorkspaceChannels(channels: ReadonlyArray<Conversation>): Conversation[] {
  return [...channels].sort((a, b) => {
    const aArchived = a.archivedAt ? 1 : 0;
    const bArchived = b.archivedAt ? 1 : 0;
    if (aArchived !== bArchived) return aArchived - bArchived;
    const pinDiff = comparePinnedDesc(a.pinnedAt, b.pinnedAt);
    if (pinDiff !== 0) return pinDiff;
    return a.name.localeCompare(b.name);
  });
}

export function sortDirectConversations(
  conversations: ReadonlyArray<Conversation>,
  compareUpdatedDesc: (a: string, b: string) => number,
): Conversation[] {
  return [...conversations].sort((a, b) => {
    const pinDiff = comparePinnedDesc(a.pinnedAt, b.pinnedAt);
    if (pinDiff !== 0) return pinDiff;
    return compareUpdatedDesc(a.updatedAt, b.updatedAt);
  });
}
