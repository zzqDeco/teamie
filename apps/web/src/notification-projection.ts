import { api } from "@teamie/api-client";
import { chatStore } from "./store";

let lastFetchScope = "";
let lastFetchEpoch = -1;

export function getLastAttentionFetchMeta() {
  return { scope: lastFetchScope, epoch: lastFetchEpoch };
}

export async function fetchAttentionCount(signal: AbortSignal) {
  const snap = chatStore.getSnapshot();
  const access = Object.keys(snap.conversations).sort().join("|");
  const observed = { userId: snap.userId, generation: chatStore.generation, epoch: chatStore.notificationEpoch };
  lastFetchScope = `${observed.userId}\u0000${observed.generation}\u0000${access}`;
  lastFetchEpoch = observed.epoch;
  const page = await api.attention({ limit: 1 }, signal);
  if (signal.aborted || observed.userId !== chatStore.getSnapshot().userId || observed.generation !== chatStore.generation || observed.epoch !== chatStore.notificationEpoch) {
    throw new DOMException("Obsolete attention request", "AbortError");
  }
  if (page.attentionUnreadByConversation !== undefined && !chatStore.setAttentionProjection(page.attentionUnreadByConversation, observed)) {
    throw new Error("Incomplete attention projection");
  }
  return page;
}
