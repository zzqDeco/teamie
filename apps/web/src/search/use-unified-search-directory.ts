import { useContext, useMemo, useState } from "react";
import {
  QueryClient,
  QueryClientContext,
  useQueries,
} from "@tanstack/react-query";
import { api } from "@teamie/api-client";
import type { Conversation, Member, Workspace } from "@teamie/api-client";
import { conversationName } from "../composer-drafts";
import { enrichParticipants } from "../participants";
import type { Participant } from "../participants";
import { chatStore, compareTimestampsDesc } from "../store";
import type { ChatSnapshot } from "../store";
import { buildPageItems } from "../shell/quick-switcher-items";
import type { QuickItem } from "../shell/quick-switcher-items";
import type { PinyinConverter } from "../shell/pinyin-match";

export function useUnifiedSearchDirectory({
  workspaces,
  conversations,
  snapshot,
  currentWorkspaceId,
  filterWorkspaceId,
  filterConversationId,
  senderId,
  senderFilterText,
  filtersOpen,
  discoveryAllowed,
  members,
  userId,
  recentConversationIds,
  isPlatformAdmin,
  toPinyin,
}: {
  workspaces: Workspace[];
  conversations: Conversation[];
  snapshot: ChatSnapshot;
  currentWorkspaceId?: string;
  filterWorkspaceId: string;
  filterConversationId: string;
  senderId: string;
  senderFilterText: string;
  filtersOpen: boolean;
  discoveryAllowed?: boolean;
  members: Member[];
  userId: string;
  recentConversationIds: string[];
  isPlatformAdmin: boolean;
  toPinyin: PinyinConverter | null;
}) {
  const contextClient = useContext(QueryClientContext);
  const [fallbackClient] = useState(() =>
    !contextClient && typeof QueryClient === "function"
      ? new QueryClient({ defaultOptions: { queries: { retry: false } } })
      : undefined,
  );
  const queryClient = contextClient ?? fallbackClient;

  const workspaceMap = useMemo(
    () => new Map(workspaces.map((w) => [w.id, w])),
    [workspaces],
  );
  const targetWorkspace =
    (currentWorkspaceId ? workspaceMap.get(currentWorkspaceId) : undefined) ||
    workspaces[0];

  const workspacesNeedingMembers = new Set(
    conversations
      .filter((c) => c.type !== "channel" && !c.name.trim())
      .map((c) => c.workspaceId),
  );
  const shouldFetchMembers = (spaceId: string) =>
    Boolean(contextClient) &&
    (workspacesNeedingMembers.has(spaceId) ||
      (filtersOpen && (!filterWorkspaceId || spaceId === filterWorkspaceId)));

  const memberQueries = useQueries(
    {
      queries: workspaces.map((space) => ({
        queryKey: ["members", userId, space.id],
        queryFn: () => api.members(space.id),
        enabled: shouldFetchMembers(space.id),
        staleTime: 60_000,
        retry: false,
      })),
    },
    queryClient,
  );
  const agentQueries = useQueries(
    {
      queries: workspaces.map((space) => ({
        queryKey: ["workspaceAgents", userId, space.id],
        queryFn: () => api.workspaceAgents(space.id),
        enabled: Boolean(discoveryAllowed && shouldFetchMembers(space.id)),
        staleTime: 30_000,
        retry: false,
      })),
    },
    queryClient,
  );

  const membersByWorkspace = new Map<string, Participant[]>();
  const agentLoadingByWorkspace = new Map<string, boolean>();
  const senderOptionsMap = new Map<string, Participant>();
  const avatarByUserId: Record<string, string> = {};
  for (const m of members) {
    if (m.avatarVersion && !avatarByUserId[m.userId]) {
      avatarByUserId[m.userId] = m.avatarVersion;
    }
  }
  workspaces.forEach((space, index) => {
    const memberQuery = memberQueries[index];
    const agentQuery = agentQueries[index];
    agentLoadingByWorkspace.set(
      space.id,
      Boolean(
        discoveryAllowed &&
          workspacesNeedingMembers.has(space.id) &&
          agentQuery?.isPending,
      ),
    );
    const loaded = memberQuery?.data?.members;
    const rawMembers =
      loaded ||
      (space.id === currentWorkspaceId
        ? members
        : !workspacesNeedingMembers.has(space.id) || !memberQuery?.isPending
          ? []
          : undefined);
    if (rawMembers) {
      const loadedAgents = discoveryAllowed
        ? agentQuery?.data?.agents || []
        : [];
      const enriched = enrichParticipants(rawMembers, loadedAgents);
      const merged =
        space.id === currentWorkspaceId && members.length
          ? [
              ...enriched,
              ...members.filter(
                (m) => !enriched.some((rm) => rm.userId === m.userId),
              ),
            ]
          : enriched;
      membersByWorkspace.set(space.id, merged);
      for (const participant of merged) {
        if (participant.avatarVersion && !avatarByUserId[participant.userId]) {
          avatarByUserId[participant.userId] = participant.avatarVersion;
        }
        if (!filterWorkspaceId || space.id === filterWorkspaceId) {
          if (!senderOptionsMap.has(participant.userId)) {
            senderOptionsMap.set(participant.userId, participant);
          }
        }
      }
    }
  });
  if (workspaces.length === 0) {
    for (const m of members) {
      if (!senderOptionsMap.has(m.userId)) {
        senderOptionsMap.set(m.userId, m);
      }
    }
  }

  const authorizedConvMap = new Map<string, Conversation>();
  const sourceConvs = chatStore.hasAuthoritativeConversations
    ? Object.values(snapshot.conversations)
    : conversations;
  for (const c of sourceConvs) {
    if (workspaceMap.size === 0 || workspaceMap.has(c.workspaceId)) {
      authorizedConvMap.set(c.id, c);
    }
  }
  const allAuthorizedConversations = [...authorizedConvMap.values()].sort(
    (a, b) => compareTimestampsDesc(a.updatedAt, b.updatedAt),
  );

  const effectiveWorkspaceId =
    filterWorkspaceId && workspaceMap.has(filterWorkspaceId)
      ? filterWorkspaceId
      : "";
  const scopedConversations = effectiveWorkspaceId
    ? allAuthorizedConversations.filter(
        (c) => c.workspaceId === effectiveWorkspaceId,
      )
    : allAuthorizedConversations;
  const effectiveConversation = filterConversationId
    ? scopedConversations.find((c) => c.id === filterConversationId) ||
      authorizedConvMap.get(filterConversationId)
    : undefined;
  const effectiveConversationId = effectiveConversation?.id || "";
  const activeConvLabel = effectiveConversation
    ? conversationName(
        effectiveConversation,
        userId,
        membersByWorkspace.get(effectiveConversation.workspaceId) || members,
      )
    : "";

  const scopedSenderPool = (() => {
    if (!effectiveConversation) return [...senderOptionsMap.values()];
    const wsMembers =
      membersByWorkspace.get(effectiveConversation.workspaceId) ||
      (effectiveConversation.workspaceId === currentWorkspaceId
        ? members
        : [...senderOptionsMap.values()]);
    if (
      effectiveConversation.type !== "channel" &&
      effectiveConversation.memberIds.length > 0
    ) {
      const allowed = new Set(effectiveConversation.memberIds);
      return wsMembers.filter((member) => allowed.has(member.userId));
    }
    return wsMembers;
  })();

  const allSenders = [...scopedSenderPool].sort((a, b) =>
    a.displayName.localeCompare(b.displayName, "zh-Hans-CN"),
  );
  const selectedSender = senderId
    ? allSenders.find((member) => member.userId === senderId)
    : undefined;
  const senderNeedle = senderFilterText.trim().toLowerCase();
  const senderCompact = senderNeedle.replace(/\s+/gu, "");
  const filteredSenders = senderNeedle
    ? [
        ...(selectedSender ? [selectedSender] : []),
        ...allSenders.filter((member) => {
          if (selectedSender && member.userId === selectedSender.userId) {
            return false;
          }
          if (member.displayName.toLowerCase().includes(senderNeedle)) {
            return true;
          }
          const forms = toPinyin?.(member.displayName);
          return Boolean(
            forms &&
              (forms.full.includes(senderCompact) ||
                forms.initials.includes(senderCompact)),
          );
        }),
      ]
    : allSenders;

  const recentOrder = new Map(
    recentConversationIds.map((id, index) => [id, index]),
  );
  const sortedConversations = [...conversations]
    .filter((c) => {
      if (!workspaceMap.has(c.workspaceId)) return false;
      if (c.type !== "channel" && !c.name.trim()) {
        const wsMembers = membersByWorkspace.get(c.workspaceId);
        if (!wsMembers) return false;
        const otherIds = c.memberIds.filter((id) => id !== userId);
        const resolved =
          otherIds.length === 0 ||
          otherIds.some((id) => wsMembers.some((m) => m.userId === id));
        if (!resolved && agentLoadingByWorkspace.get(c.workspaceId)) {
          return false;
        }
      }
      return true;
    })
    .sort((a, b) => {
      const rankA = recentOrder.get(a.id) ?? Number.MAX_SAFE_INTEGER;
      const rankB = recentOrder.get(b.id) ?? Number.MAX_SAFE_INTEGER;
      if (rankA !== rankB) return rankA - rankB;
      return compareTimestampsDesc(a.updatedAt, b.updatedAt);
    });

  const conversationItems: QuickItem[] = sortedConversations.map((c) => ({
    id: `conv:${c.id}`,
    label: conversationName(
      c,
      userId,
      membersByWorkspace.get(c.workspaceId) || [],
    ),
    subtitle: workspaceMap.get(c.workspaceId)?.name || "工作空间",
    path: `/app/w/${c.workspaceId}/c/${c.id}`,
    kind: c.type,
    conversation: c,
  }));
  const workspaceItems: QuickItem[] = workspaces.map((space) => ({
    id: `ws:${space.id}`,
    label: space.name,
    subtitle: "工作空间",
    path: `/app/w/${space.id}`,
    kind: "workspace",
  }));
  const pageItems = buildPageItems({
    workspace: targetWorkspace,
    isPlatformAdmin,
  });

  return {
    workspaceMap,
    membersByWorkspace,
    avatarByUserId,
    authorizedConvMap,
    scopedConversations,
    effectiveWorkspaceId,
    effectiveConversation,
    effectiveConversationId,
    activeConvLabel,
    allSenders,
    filteredSenders,
    conversationItems,
    workspaceItems,
    pageItems,
  };
}
