import type { QueryClient } from "@tanstack/react-query";
import type { Bootstrap, Conversation, SyncEvent } from "@teamie/api-client";
import { saveOfflineBootstrap } from "../pwa/offline-cache";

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
  if (a && b && a !== b) return b.localeCompare(a);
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
