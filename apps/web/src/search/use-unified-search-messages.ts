import { useEffect, useRef, useState } from "react";
import { api } from "@teamie/api-client";
import type {
  Conversation,
  GlobalSearchItem,
  GlobalSearchOptions,
  Member,
  SearchFileType,
  Workspace,
} from "@teamie/api-client";
import { conversationName } from "../composer-drafts";
import { errorText } from "../errors";
import type { Participant } from "../participants";
import { chatStore, reconcileMessages } from "../store";
import type { ChatSnapshot } from "../store";
import type { VisibleGlobalSearchHit } from "./global-search-results";
import { isoDateTimeBoundary, presetStartIso } from "./search-filters-util";
import type { DatePreset } from "./search-filters-util";
import { matchesSearchTerms } from "./search-highlight";

export type SearchSourceFilter = "all" | "jump" | "messages" | "files";

type SearchPageState = {
  key: string;
  items: GlobalSearchItem[];
  cursor?: string;
  frozenAfter?: string;
  frozenBefore?: string;
  error: string;
  loadingMore: boolean;
};

export function useUnifiedSearchMessages({
  userId,
  currentWorkspaceId,
  trimmedQuery,
  terms,
  canSearchMessages,
  effectiveWorkspaceId,
  effectiveConversationId,
  senderId,
  filesOnly,
  fileType,
  datePreset,
  customAfter,
  customAfterTime,
  customBefore,
  customBeforeTime,
  snapshot,
  workspaceMap,
  authorizedConvMap,
  membersByWorkspace,
  members,
}: {
  userId: string;
  currentWorkspaceId?: string;
  trimmedQuery: string;
  terms: string[];
  canSearchMessages: boolean;
  effectiveWorkspaceId: string;
  effectiveConversationId: string;
  senderId: string;
  filesOnly: boolean;
  fileType: "" | SearchFileType;
  datePreset: DatePreset;
  customAfter: string;
  customAfterTime: string;
  customBefore: string;
  customBeforeTime: string;
  snapshot: ChatSnapshot;
  workspaceMap: Map<string, Workspace>;
  authorizedConvMap: Map<string, Conversation>;
  membersByWorkspace: Map<string, Participant[]>;
  members: Member[];
}) {
  const [searchResult, setSearchResult] = useState<SearchPageState | null>(null);
  const [retryNonce, setRetryNonce] = useState(0);
  const requests = useRef(new Set<AbortController>());
  const sequence = useRef(0);
  const generation = chatStore.generation;

  const searchKey = JSON.stringify([
    userId,
    generation,
    trimmedQuery,
    effectiveWorkspaceId,
    effectiveConversationId,
    senderId,
    filesOnly,
    fileType,
    datePreset,
    datePreset === "custom" ? customAfter : "",
    datePreset === "custom" ? customAfterTime : "",
    datePreset === "custom" ? customBefore : "",
    datePreset === "custom" ? customBeforeTime : "",
    retryNonce,
  ]);
  const currentSearchPage =
    searchResult?.key === searchKey ? searchResult : null;
  const pending = canSearchMessages && !currentSearchPage;

  function buildRequestOptions(
    frozenAfter?: string,
    frozenBefore?: string,
    cursor?: string,
  ): GlobalSearchOptions {
    const options: GlobalSearchOptions = { limit: 20 };
    if (trimmedQuery) options.q = trimmedQuery;
    if (effectiveWorkspaceId) options.workspaceId = effectiveWorkspaceId;
    if (effectiveConversationId) options.conversationId = effectiveConversationId;
    if (senderId) options.senderId = senderId;
    if (fileType) options.fileType = fileType;
    else if (filesOnly) options.hasFiles = true;
    if (frozenAfter) options.after = frozenAfter;
    if (frozenBefore) options.before = frozenBefore;
    if (cursor) options.cursor = cursor;
    return options;
  }

  useEffect(() => {
    const operation = ++sequence.current;
    const activeRequests = requests.current;
    const controller = new AbortController();
    const isCurrent = () =>
      !controller.signal.aborted &&
      generation === chatStore.generation &&
      operation === sequence.current;

    if (!canSearchMessages) {
      return () => {
        controller.abort();
      };
    }

    const delay = trimmedQuery ? 250 : 0;
    const timer = setTimeout(() => {
      const frozenAfter =
        datePreset === "today" || datePreset === "7d" || datePreset === "30d"
          ? presetStartIso(datePreset)
          : datePreset === "custom"
            ? isoDateTimeBoundary(customAfter, customAfterTime, false)
            : undefined;
      const frozenBefore =
        datePreset === "custom"
          ? isoDateTimeBoundary(customBefore, customBeforeTime, true)
          : undefined;
      const requestOptions: GlobalSearchOptions = { limit: 20 };
      if (trimmedQuery) requestOptions.q = trimmedQuery;
      if (effectiveWorkspaceId) requestOptions.workspaceId = effectiveWorkspaceId;
      if (effectiveConversationId) {
        requestOptions.conversationId = effectiveConversationId;
      }
      if (senderId) requestOptions.senderId = senderId;
      if (fileType) requestOptions.fileType = fileType;
      else if (filesOnly) requestOptions.hasFiles = true;
      if (frozenAfter) requestOptions.after = frozenAfter;
      if (frozenBefore) requestOptions.before = frozenBefore;

      activeRequests.add(controller);
      void api
        .searchGlobalMessages(requestOptions, controller.signal)
        .then((response) => {
          if (isCurrent()) {
            setSearchResult({
              key: searchKey,
              items: response.items,
              cursor: response.cursor,
              frozenAfter,
              frozenBefore,
              error: "",
              loadingMore: false,
            });
          }
        })
        .catch((error) => {
          if (isCurrent()) {
            setSearchResult({
              key: searchKey,
              items: [],
              frozenAfter,
              frozenBefore,
              error: errorText(error),
              loadingMore: false,
            });
          }
        })
        .finally(() => activeRequests.delete(controller));
    }, delay);

    return () => {
      clearTimeout(timer);
      controller.abort();
      activeRequests.forEach((req) => req.abort());
      activeRequests.clear();
    };
  }, [
    canSearchMessages,
    customAfter,
    customAfterTime,
    customBefore,
    customBeforeTime,
    datePreset,
    effectiveConversationId,
    effectiveWorkspaceId,
    fileType,
    filesOnly,
    generation,
    retryNonce,
    searchKey,
    senderId,
    trimmedQuery,
  ]);

  async function loadMore() {
    if (!currentSearchPage?.cursor || currentSearchPage.loadingMore) return;
    const operation = sequence.current;
    const controller = new AbortController();
    const isCurrent = () =>
      !controller.signal.aborted &&
      generation === chatStore.generation &&
      operation === sequence.current;
    requests.current.add(controller);
    setSearchResult({ ...currentSearchPage, error: "", loadingMore: true });
    try {
      const response = await api.searchGlobalMessages(
        buildRequestOptions(
          currentSearchPage.frozenAfter,
          currentSearchPage.frozenBefore,
          currentSearchPage.cursor,
        ),
        controller.signal,
      );
      if (isCurrent()) {
        setSearchResult((old) => {
          if (!old || old.key !== searchKey) return old;
          const seen = new Set(old.items.map((it) => it.message.id));
          return {
            ...old,
            items: [
              ...old.items,
              ...response.items.filter((it) => !seen.has(it.message.id)),
            ],
            cursor: response.cursor,
            loadingMore: false,
          };
        });
      }
    } catch (error) {
      if (isCurrent()) {
        setSearchResult((old) =>
          old?.key === searchKey
            ? { ...old, error: errorText(error), loadingMore: false }
            : old,
        );
      }
    } finally {
      requests.current.delete(controller);
    }
  }

  function retry() {
    setSearchResult(null);
    setRetryNonce((n) => n + 1);
  }

  const enforceMembership =
    chatStore.hasAuthoritativeConversations ||
    Object.keys(snapshot.conversations).length > 0;
  const visibleHits: VisibleGlobalSearchHit[] = [];
  if (canSearchMessages && currentSearchPage) {
    for (const rawItem of currentSearchPage.items) {
      if (
        effectiveWorkspaceId &&
        rawItem.conversation.workspaceId !== effectiveWorkspaceId
      ) {
        continue;
      }
      if (
        effectiveConversationId &&
        rawItem.conversation.id !== effectiveConversationId
      ) {
        continue;
      }
      if (
        workspaceMap.size > 0 &&
        !workspaceMap.has(rawItem.conversation.workspaceId)
      ) {
        continue;
      }
      const liveConv = authorizedConvMap.get(rawItem.conversation.id);
      if (!liveConv && enforceMembership) continue;
      if (liveConv && liveConv.workspaceId !== rawItem.conversation.workspaceId) {
        continue;
      }
      const cached = (snapshot.messages[rawItem.conversation.id] || []).filter(
        (m) => m.id === rawItem.message.id,
      );
      const [reconciled] = reconcileMessages([rawItem.message], cached);
      if (!reconciled || reconciled.retractedAt) continue;
      const message = {
        ...reconciled,
        ...(!reconciled.forwarded && rawItem.message.forwarded
          ? { forwarded: rawItem.message.forwarded }
          : {}),
        ...(!reconciled.forwardedBundle && rawItem.message.forwardedBundle
          ? { forwardedBundle: rawItem.message.forwardedBundle }
          : {}),
      };
      if (
        message.body !== rawItem.message.body &&
        !message.forwardedBundle &&
        !matchesSearchTerms(message, terms, filesOnly)
      ) {
        continue;
      }
      const wsMembers =
        membersByWorkspace.get(rawItem.conversation.workspaceId) ||
        (rawItem.conversation.workspaceId === currentWorkspaceId ? members : []);
      const convForName: Conversation = liveConv || {
        id: rawItem.conversation.id,
        workspaceId: rawItem.conversation.workspaceId,
        type: rawItem.conversation.type,
        name: rawItem.conversation.name,
        memberIds: [],
        lastSeq: message.seq,
        readSeq: 0,
        updatedAt: message.createdAt,
      };
      visibleHits.push({
        optionId: `msg:${message.id}`,
        item: {
          ...rawItem,
          workspaceName:
            rawItem.workspaceName ||
            workspaceMap.get(rawItem.conversation.workspaceId)?.name ||
            "工作空间",
          message,
        },
        conversationLabel: conversationName(convForName, userId, wsMembers),
        path: `/app/w/${encodeURIComponent(rawItem.conversation.workspaceId)}/c/${encodeURIComponent(rawItem.conversation.id)}?message=${encodeURIComponent(message.id)}`,
      });
    }
  }

  return {
    visibleHits,
    pending,
    error: currentSearchPage?.error || "",
    hasMore: Boolean(currentSearchPage?.cursor),
    loadingMore: Boolean(currentSearchPage?.loadingMore),
    loadMore,
    retry,
  };
}
