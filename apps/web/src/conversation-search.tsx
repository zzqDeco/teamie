import { useEffect, useMemo, useRef, useState } from "react";
import type { KeyboardEvent } from "react";
import { LoaderCircle, Search } from "lucide-react";
import { api } from "@teamie/api-client";
import type {
  GlobalSearchOptions,
  Member,
  MessagePage,
  SearchFileType,
} from "@teamie/api-client";
import { useChat, useChatState } from "./chat";
import { errorText } from "./errors";
import { chatStore, reconcileMessages } from "./store";
import { Button, IconButton, Modal, Notice, Tabs } from "./ui";
import { ICON } from "./icons";
import { isComposingKey } from "./mentions";
import { ConversationSearchFilters } from "./search/conversation-search-filters";
import type { ConversationSenderOption } from "./search/conversation-search-filters";
import {
  ConversationSearchResultItem,
  matchesMessageBody,
  matchingAttachments,
} from "./search/conversation-search-item";
import {
  isInvertedDateTimeRange,
  isoDateTimeBoundary,
  presetStartIso,
} from "./search/search-filters-util";
import type { DatePreset } from "./search/search-filters-util";
import "./styles/conversation-search.css";

type SearchResult = MessagePage & {
  key: string;
  cursor?: string;
  frozenAfter?: string;
  frozenBefore?: string;
  usedGlobalApi: boolean;
  error: string;
  loadingMore: boolean;
};
type SearchMode = "messages" | "files";
type RememberedSearch = {
  query: string;
  mode: SearchMode;
  senderId: string;
  datePreset: DatePreset;
  customAfter: string;
  customBefore: string;
  fileType: "" | SearchFileType;
};

// Last keyword/mode per account and conversation, in memory only. The whole
// map is dropped whenever the signed-in account changes (or signs out), so a
// keyword typed by one account is never offered to another.
const remembered = new Map<string, RememberedSearch>();
let rememberedUser = chatStore.getSnapshot().userId;
chatStore.subscribe(() => {
  const userId = chatStore.getSnapshot().userId;
  if (userId === rememberedUser) return;
  rememberedUser = userId;
  remembered.clear();
});
const memoryKey = (userId: string, conversationId: string) =>
  `${userId}\u0000${conversationId}`;

export function ConversationSearch({
  conversationId,
  onClose,
  onLocate,
}: {
  conversationId: string;
  onClose: () => void;
  onLocate: (messageId: string) => void;
}) {
  const chat = useChat();
  const snapshot = useChatState();
  // The account this dialog was opened for; keywords are only remembered
  // while that account is still the signed-in one.
  const [owner] = useState(() => chatStore.getSnapshot().userId);
  const [restored] = useState(() =>
    owner ? remembered.get(memoryKey(owner, conversationId)) : undefined,
  );
  const [query, setQuery] = useState(restored?.query ?? "");
  const [mode, setMode] = useState<SearchMode>(restored?.mode ?? "messages");
  const [senderId, setSenderId] = useState(restored?.senderId ?? "");
  const [datePreset, setDatePreset] = useState<DatePreset>(
    restored?.datePreset ?? "any",
  );
  const [customAfter, setCustomAfter] = useState(restored?.customAfter ?? "");
  const [customBefore, setCustomBefore] = useState(
    restored?.customBefore ?? "",
  );
  const [fileType, setFileType] = useState<"" | SearchFileType>(
    restored?.fileType ?? "",
  );
  const [workspaceMembers, setWorkspaceMembers] = useState<Member[]>([]);
  const [revision, setRevision] = useState(0);
  const [result, setResult] = useState<SearchResult | null>(null);
  const input = useRef<HTMLInputElement>(null);
  const list = useRef<HTMLOListElement>(null);
  const selectRestored = useRef(!!restored?.query);
  const requests = useRef(new Set<AbortController>());
  const sequence = useRef(0);
  const generation = chatStore.generation;
  const conversation = snapshot.conversations[conversationId];
  const workspaceId = conversation?.workspaceId || "";
  const workspaceKnown = Boolean(
    workspaceId && chat.data?.workspaces?.some((w) => w.id === workspaceId),
  );

  useEffect(() => {
    if (!workspaceKnown) {
      setWorkspaceMembers([]);
      return;
    }
    let active = true;
    void api
      .members(workspaceId)
      .then((res) => {
        if (active) setWorkspaceMembers(res.members || []);
      })
      .catch(() => {});
    return () => {
      active = false;
    };
  }, [workspaceId, workspaceKnown]);

  const term = query.trim();
  const valid = Array.from(term).length <= 200;
  const invertedCustomDates =
    datePreset === "custom" &&
    isInvertedDateTimeRange(customAfter, "", customBefore, "");
  const hasTimeFilter =
    datePreset === "today" ||
    datePreset === "7d" ||
    datePreset === "30d" ||
    (datePreset === "custom" && Boolean(customAfter || customBefore));
  const hasAdvancedFilter = Boolean(senderId || fileType || hasTimeFilter);
  const hasAnyFilter = Boolean(senderId || fileType || datePreset !== "any");
  const enabled =
    valid &&
    !invertedCustomDates &&
    (mode === "files" || Boolean(term) || hasAdvancedFilter);
  const key = JSON.stringify([
    conversationId,
    generation,
    mode,
    term,
    senderId,
    fileType,
    datePreset,
    datePreset === "custom" ? customAfter : "",
    datePreset === "custom" ? customBefore : "",
    revision,
  ]);
  const page = result?.key === key ? result : null;
  const pending = enabled && !page;
  const options = {
    q: term,
    ...(mode === "files" ? { content: "files" as const } : {}),
  };

  const senderOptions = useMemo(() => {
    const map = new Map<string, ConversationSenderOption>();
    const allowedIds =
      conversation &&
      conversation.type !== "channel" &&
      conversation.memberIds.length > 0
        ? new Set(conversation.memberIds)
        : null;
    for (const member of workspaceMembers) {
      if (allowedIds && !allowedIds.has(member.userId)) continue;
      map.set(member.userId, {
        userId: member.userId,
        displayName: member.displayName,
        kind: member.kind,
      });
    }
    for (const msg of [
      ...(snapshot.messages[conversationId] || []),
      ...(page?.messages || []),
    ]) {
      if (!msg.senderId || map.has(msg.senderId)) continue;
      map.set(msg.senderId, {
        userId: msg.senderId,
        displayName: msg.senderName || msg.senderId,
        kind: msg.senderKind,
      });
    }
    return [...map.values()].sort((a, b) =>
      a.displayName.localeCompare(b.displayName, "zh-Hans-CN"),
    );
  }, [conversation, conversationId, page?.messages, snapshot.messages, workspaceMembers]);

  useEffect(() => {
    input.current?.focus();
    if (selectRestored.current) input.current?.select();
    selectRestored.current = false;
  }, [mode]);
  useEffect(() => {
    if (!owner || chatStore.getSnapshot().userId !== owner) return;
    const entry = memoryKey(owner, conversationId);
    if (
      query.trim() ||
      mode !== "messages" ||
      senderId ||
      fileType ||
      datePreset !== "any"
    ) {
      remembered.set(entry, {
        query,
        mode,
        senderId,
        datePreset,
        customAfter,
        customBefore,
        fileType,
      });
    } else {
      remembered.delete(entry);
    }
  }, [
    owner,
    conversationId,
    query,
    mode,
    senderId,
    datePreset,
    customAfter,
    customBefore,
    fileType,
  ]);
  useEffect(() => {
    const operation = ++sequence.current;
    const activeRequests = requests.current;
    const controller = new AbortController();
    const current = () =>
      !controller.signal.aborted &&
      generation === chatStore.generation &&
      operation === sequence.current;
    const timer = enabled
      ? setTimeout(
          () => {
            activeRequests.add(controller);
            if (!hasAdvancedFilter) {
              void api
                .searchMessages(
                  conversationId,
                  {
                    q: term,
                    ...(mode === "files" ? { content: "files" as const } : {}),
                  },
                  controller.signal,
                )
                .then((response) => {
                  if (current())
                    setResult({
                      ...response,
                      key,
                      usedGlobalApi: false,
                      error: "",
                      loadingMore: false,
                    });
                })
                .catch((error) => {
                  if (current())
                    setResult({
                      key,
                      messages: [],
                      hasMore: false,
                      usedGlobalApi: false,
                      loadingMore: false,
                      error: errorText(error),
                    });
                })
                .finally(() => activeRequests.delete(controller));
              return;
            }
            const frozenAfter =
              datePreset === "today" ||
              datePreset === "7d" ||
              datePreset === "30d"
                ? presetStartIso(datePreset)
                : datePreset === "custom"
                  ? isoDateTimeBoundary(customAfter, "", false)
                  : undefined;
            const frozenBefore =
              datePreset === "custom"
                ? isoDateTimeBoundary(customBefore, "", true)
                : undefined;
            const reqOptions: GlobalSearchOptions = {
              conversationId,
              limit: 20,
            };
            if (term) reqOptions.q = term;
            if (senderId) reqOptions.senderId = senderId;
            if (fileType) reqOptions.fileType = fileType;
            else if (mode === "files") reqOptions.hasFiles = true;
            if (frozenAfter) reqOptions.after = frozenAfter;
            if (frozenBefore) reqOptions.before = frozenBefore;
            void api
              .searchGlobalMessages(reqOptions, controller.signal)
              .then((response) => {
                if (current()) {
                  setResult({
                    key,
                    messages: response.items.map((it) => it.message),
                    hasMore: Boolean(response.cursor),
                    cursor: response.cursor,
                    frozenAfter,
                    frozenBefore,
                    usedGlobalApi: true,
                    error: "",
                    loadingMore: false,
                  });
                }
              })
              .catch((error) => {
                if (current()) {
                  setResult({
                    key,
                    messages: [],
                    hasMore: false,
                    frozenAfter,
                    frozenBefore,
                    usedGlobalApi: true,
                    loadingMore: false,
                    error: errorText(error),
                  });
                }
              })
              .finally(() => activeRequests.delete(controller));
          },
          term ? 250 : 0,
        )
      : undefined;
    return () => {
      clearTimeout(timer);
      controller.abort();
      activeRequests.forEach((request) => request.abort());
      activeRequests.clear();
    };
  }, [
    conversationId,
    customAfter,
    customBefore,
    datePreset,
    enabled,
    fileType,
    generation,
    hasAdvancedFilter,
    key,
    mode,
    senderId,
    term,
  ]);

  async function more() {
    if (!page?.hasMore || page.loadingMore || !page.messages.length) return;
    const operation = sequence.current;
    const controller = new AbortController();
    const current = () =>
      !controller.signal.aborted &&
      generation === chatStore.generation &&
      operation === sequence.current;
    requests.current.add(controller);
    setResult({ ...page, error: "", loadingMore: true });
    try {
      if (page.usedGlobalApi) {
        const reqOptions: GlobalSearchOptions = {
          conversationId,
          limit: 20,
          cursor: page.cursor,
        };
        if (term) reqOptions.q = term;
        if (senderId) reqOptions.senderId = senderId;
        if (fileType) reqOptions.fileType = fileType;
        else if (mode === "files") reqOptions.hasFiles = true;
        if (page.frozenAfter) reqOptions.after = page.frozenAfter;
        if (page.frozenBefore) reqOptions.before = page.frozenBefore;
        const response = await api.searchGlobalMessages(
          reqOptions,
          controller.signal,
        );
        if (current())
          setResult((old) =>
            old?.key === key
              ? {
                  ...old,
                  messages: reconcileMessages(
                    old.messages,
                    response.items.map((it) => it.message),
                  ),
                  hasMore: Boolean(response.cursor),
                  cursor: response.cursor,
                  loadingMore: false,
                }
              : old,
          );
      } else {
        const response = await api.searchMessages(
          conversationId,
          { ...options, beforeSeq: page.messages[0].seq },
          controller.signal,
        );
        if (current())
          setResult((old) =>
            old?.key === key
              ? {
                  ...old,
                  messages: reconcileMessages(old.messages, response.messages),
                  hasMore: response.hasMore,
                  loadingMore: false,
                }
              : old,
          );
      }
    } catch (error) {
      if (current())
        setResult((old) =>
          old?.key === key
            ? { ...old, error: errorText(error), loadingMore: false }
            : old,
        );
    } finally {
      requests.current.delete(controller);
    }
  }

  // Arrow keys move focus between result buttons ("定位"/"查看消息"); Enter
  // activates the focused button natively. ArrowUp on the first result
  // returns to the search box.
  function resultButtons() {
    return Array.from(
      list.current?.querySelectorAll<HTMLButtonElement>("[data-search-result]") ||
        [],
    );
  }
  function onInputKey(event: KeyboardEvent<HTMLInputElement>) {
    if (isComposingKey(event)) {
      if (event.key === "Enter") event.preventDefault();
      return;
    }
    if (event.key !== "ArrowDown") return;
    const first = resultButtons()[0];
    if (!first) return;
    event.preventDefault();
    first.focus();
  }
  function onResultKey(event: KeyboardEvent<HTMLButtonElement>) {
    const buttons = resultButtons();
    const index = buttons.indexOf(event.target as HTMLButtonElement);
    if (index < 0) return;
    const target =
      event.key === "ArrowDown"
        ? buttons[Math.min(index + 1, buttons.length - 1)]
        : event.key === "ArrowUp"
          ? index === 0
            ? input.current
            : buttons[index - 1]
          : event.key === "Home"
            ? buttons[0]
            : event.key === "End"
              ? buttons[buttons.length - 1]
              : undefined;
    if (!target) return;
    event.preventDefault();
    target.focus();
  }

  // Search pages stay local. Only matching cached versions can update them, so
  // locating/searching history cannot pollute the normal timeline or read cursor.
  const termLower = term.toLowerCase();
  const pageById = new Map((page?.messages || []).map((p) => [p.id, p]));
  const messages = page
    ? reconcileMessages(
        page.messages,
        (snapshot.messages[conversationId] || []).filter((m) =>
          pageById.has(m.id),
        ),
      )
        .map((message) => {
          if (message.retractedAt) return message;
          const fromPage = pageById.get(message.id);
          if (!fromPage) return message;
          const needsForwarded = !message.forwarded && Boolean(fromPage.forwarded);
          const needsBundle =
            !message.forwardedBundle && Boolean(fromPage.forwardedBundle);
          if (!needsForwarded && !needsBundle) return message;
          return {
            ...message,
            ...(needsForwarded ? { forwarded: fromPage.forwarded } : {}),
            ...(needsBundle ? { forwardedBundle: fromPage.forwardedBundle } : {}),
          };
        })
        .filter((message) => {
          if (message.retractedAt) return false;
          if (senderId && message.senderId !== senderId) return false;
          const fromPage = pageById.get(message.id);
          const hasServerBundleFiles =
            Boolean(message.forwardedBundle) &&
            (message.forwardedBundle?.attachmentCount || 0) > 0 &&
            Boolean(fromPage?.forwardedBundle);
          if (mode === "files") {
            return (
              matchingAttachments(message, termLower, fileType).length > 0 ||
              hasServerBundleFiles
            );
          }
          // Merged-forward items live outside the lightweight DTO and are immutable
          // until retracted, so preserve server-confirmed bundle hits unless the
          // match came solely from a comment that was subsequently edited away.
          const serverBundleMatch =
            Boolean(message.forwardedBundle) &&
            Boolean(fromPage?.forwardedBundle) &&
            (message.body === fromPage?.body ||
              !fromPage?.body.toLowerCase().includes(termLower));
          if (fileType) {
            const hasMatchingFile =
              matchingAttachments(message, "", fileType).length > 0 ||
              hasServerBundleFiles;
            if (!hasMatchingFile) return false;
            return (
              !termLower ||
              matchesMessageBody(message, termLower) ||
              serverBundleMatch ||
              hasServerBundleFiles ||
              matchingAttachments(message, termLower, fileType).length > 0
            );
          }
          return !termLower
            ? hasAdvancedFilter
            : matchesMessageBody(message, termLower) || serverBundleMatch;
        })
        .reverse()
    : [];
  return (
    <Modal title="搜索会话" onClose={onClose} className="conversation-search">
      <Tabs
        mode="group"
        className="search-modes"
        ariaLabel="搜索范围"
        value={mode}
        onChange={setMode}
        items={[
          { value: "messages", label: "消息" },
          { value: "files", label: "文件" },
        ]}
      />
      <form
        className="search-form"
        role="search"
        onSubmit={(event) => {
          event.preventDefault();
          if (enabled) setRevision((old) => old + 1);
        }}
      >
        <input
          ref={input}
          type="search"
          aria-label={mode === "files" ? "搜索文件名" : "搜索消息"}
          placeholder={mode === "files" ? "搜索文件名" : "搜索消息"}
          value={query}
          onChange={(event) => setQuery(event.target.value)}
          onKeyDown={onInputKey}
        />
        <IconButton type="submit" label="搜索" disabled={!enabled}>
          {pending ? (
            <LoaderCircle size={ICON.lg} className="spin" />
          ) : (
            <Search size={ICON.lg} />
          )}
        </IconButton>
      </form>
      <ConversationSearchFilters
        senders={senderOptions}
        senderId={senderId}
        datePreset={datePreset}
        customAfter={customAfter}
        customBefore={customBefore}
        fileType={fileType}
        hasActiveFilters={hasAnyFilter}
        onSenderChange={setSenderId}
        onDatePresetChange={(next) => {
          setDatePreset(next);
          if (next !== "custom") {
            setCustomAfter("");
            setCustomBefore("");
          }
        }}
        onCustomAfterChange={setCustomAfter}
        onCustomBeforeChange={setCustomBefore}
        onFileTypeChange={setFileType}
        onReset={() => {
          setSenderId("");
          setDatePreset("any");
          setCustomAfter("");
          setCustomBefore("");
          setFileType("");
        }}
      />
      {!valid && <Notice kind="error">关键词最多 200 个字符</Notice>}
      {invertedCustomDates && (
        <Notice kind="error">起始日期不能晚于结束日期</Notice>
      )}
      <div className="search-results" aria-busy={pending}>
        {pending && (
          <p className="search-empty" role="status">
            正在查找…
          </p>
        )}
        {!term && mode === "messages" && !hasAdvancedFilter && (
          <p className="search-empty">输入关键词或选择筛选条件搜索</p>
        )}
        {page?.error && <Notice kind="error">{page.error}</Notice>}
        {page && !page.error && !messages.length && (
          <p className="search-empty" role="status">
            {mode === "files" ? "没有找到文件" : "没有找到消息"}
          </p>
        )}
        <ol
          ref={list}
          className="search-result-list"
          aria-label="搜索结果"
        >
          {messages.map((message) => (
            <ConversationSearchResultItem
              key={message.id}
              conversationId={conversationId}
              message={message}
              mode={mode}
              term={term}
              termLower={termLower}
              fileType={fileType}
              onLocate={onLocate}
              onResultKey={onResultKey}
            />
          ))}
        </ol>
        {page?.hasMore && (
          <Button
            variant="secondary"
            className="search-more"
            busy={page.loadingMore}
            onClick={() => void more()}
          >
            加载更多
          </Button>
        )}
        {page?.error && !page.hasMore && (
          <Button
            variant="secondary"
            className="search-more"
            onClick={() => setRevision((old) => old + 1)}
          >
            重试
          </Button>
        )}
      </div>
    </Modal>
  );
}
