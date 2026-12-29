import { useEffect, useMemo, useRef, useState } from "react";
import type { KeyboardEvent } from "react";
import { LoaderCircle, Search, SlidersHorizontal, X } from "lucide-react";
import type {
  AttentionUnreadDTO,
  Conversation,
  Member,
  SearchFileType,
  Workspace,
} from "@teamie/api-client";
import { useChatState } from "./chat";
import { ICON } from "./icons";
import { isComposingKey } from "./mentions";
import { IconButton, Modal, Notice } from "./ui";
import {
  KeyboardShortcutsModal,
  UnifiedSearchJumpGroups,
} from "./shell/quick-switcher-results";
import {
  groupEmptyState,
  groupQueryResults,
  SHORTCUTS_ENTRY,
} from "./shell/quick-switcher-items";
import type { QuickGroup } from "./shell/quick-switcher-items";
import { usePinyin } from "./shell/pinyin-match";
import { conversationUnreadSummary } from "./unread-badge";
import { GlobalSearchFilters } from "./search/global-search-filters";
import {
  UnifiedSearchMessageFooter,
  UnifiedSearchMessageGroup,
} from "./search/global-search-results";
import type { VisibleGlobalSearchHit } from "./search/global-search-results";
import {
  isInvertedDateTimeRange,
  isoDateTimeBoundary,
} from "./search/search-filters-util";
import type { DatePreset } from "./search/search-filters-util";
import { parseSearchQuery } from "./search/search-highlight";
import { useUnifiedSearchDirectory } from "./search/use-unified-search-directory";
import { useUnifiedSearchMessages } from "./search/use-unified-search-messages";
import type { SearchSourceFilter } from "./search/use-unified-search-messages";
export { KeyboardShortcutsModal, SHORTCUTS_ENTRY };
export type { SearchSourceFilter };

type SelectableOption =
  | { kind: "jump"; id: string; path: string }
  | { kind: "message"; id: string; hit: VisibleGlobalSearchHit };

const SOURCE_CHIPS: ReadonlyArray<{
  value: SearchSourceFilter;
  label: string;
}> = [
  { value: "all", label: "全部" },
  { value: "jump", label: "会话与页面" },
  { value: "messages", label: "消息" },
  { value: "files", label: "文件" },
];

export function QuickSwitcher({
  workspaces,
  conversations,
  currentWorkspaceId,
  initialSource = "all",
  initialWorkspaceId = "",
  initialConversationId = "",
  discoveryAllowed,
  members,
  userId,
  recentConversationIds,
  isPlatformAdmin = false,
  attentionProjection,
  onSelect,
  onLocate,
  onClose,
}: {
  workspaces: Workspace[];
  conversations: Conversation[];
  currentWorkspaceId?: string;
  initialSource?: SearchSourceFilter;
  initialWorkspaceId?: string;
  initialConversationId?: string;
  discoveryAllowed?: boolean;
  members: Member[];
  userId: string;
  recentConversationIds: string[];
  /** Human platform administrators also get administrator page entries. */
  isPlatformAdmin?: boolean;
  attentionProjection?: ReadonlyArray<AttentionUnreadDTO>;
  onSelect: (path: string) => void;
  onLocate?: (messageId: string) => void;
  onClose: () => void;
}) {
  const [source, setSource] = useState<SearchSourceFilter>(initialSource);
  const [query, setQuery] = useState("");
  const [filterWorkspaceId, setFilterWorkspaceId] = useState(
    initialWorkspaceId || "",
  );
  const [filterConversationId, setFilterConversationId] = useState(
    initialConversationId || "",
  );
  const [senderId, setSenderId] = useState("");
  const [senderFilterText, setSenderFilterText] = useState("");
  const [datePreset, setDatePreset] = useState<DatePreset>("any");
  const [customAfter, setCustomAfter] = useState("");
  const [customAfterTime, setCustomAfterTime] = useState("");
  const [customBefore, setCustomBefore] = useState("");
  const [customBeforeTime, setCustomBeforeTime] = useState("");
  const [fileType, setFileType] = useState<"" | SearchFileType>("");
  const [hasFiles, setHasFiles] = useState(false);
  const [filtersOpen, setFiltersOpen] = useState(
    initialSource === "messages" || initialSource === "files",
  );
  const [activeId, setActiveId] = useState("");

  const inputRef = useRef<HTMLInputElement>(null);
  const listRef = useRef<HTMLUListElement>(null);
  const snapshot = useChatState();
  const toPinyin = usePinyin();

  useEffect(() => {
    inputRef.current?.focus({ preventScroll: true });
    const onFocusMessages = () => {
      setSource("messages");
      setFiltersOpen(true);
      setActiveId("");
      requestAnimationFrame(() => {
        inputRef.current?.focus({ preventScroll: true });
        inputRef.current?.select();
      });
    };
    window.addEventListener("teamie:focus-unified-search", onFocusMessages);
    return () => {
      window.removeEventListener("teamie:focus-unified-search", onFocusMessages);
    };
  }, []);

  const directory = useUnifiedSearchDirectory({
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
  });
  const {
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
  } = directory;

  const trimmedQuery = query.trim();
  const parsed = useMemo(() => parseSearchQuery(query), [query]);
  const invertedCustomDates =
    datePreset === "custom" &&
    isInvertedDateTimeRange(
      customAfter,
      customAfterTime,
      customBefore,
      customBeforeTime,
    );
  const hasTimeFilter =
    datePreset === "today" ||
    datePreset === "7d" ||
    datePreset === "30d" ||
    (datePreset === "custom" &&
      Boolean(
        isoDateTimeBoundary(customAfter, customAfterTime, false) ||
          isoDateTimeBoundary(customBefore, customBeforeTime, true),
      ));
  const filesOnly = source === "files" || hasFiles || Boolean(fileType);
  const hasMessageOnlyFilter = Boolean(
    senderId || hasFiles || fileType || hasTimeFilter,
  );
  const hasAnyFilter = Boolean(
    effectiveWorkspaceId ||
      effectiveConversationId ||
      senderId ||
      hasFiles ||
      fileType ||
      datePreset !== "any",
  );
  const activeFilterCount =
    (effectiveWorkspaceId ? 1 : 0) +
    (effectiveConversationId ? 1 : 0) +
    (senderId ? 1 : 0) +
    (hasFiles || fileType ? 1 : 0) +
    (datePreset !== "any" ? 1 : 0);

  const hasMessageCriteria =
    parsed.terms.length > 0 ||
    Boolean(senderId) ||
    filesOnly ||
    hasTimeFilter;
  const hasValidationError =
    parsed.tooLong || parsed.tooManyTerms || invertedCustomDates;
  const canSearchMessages =
    source !== "jump" &&
    hasMessageCriteria &&
    !hasValidationError &&
    (workspaces.length > 0 || Boolean(effectiveConversationId));

  const messageSearch = useUnifiedSearchMessages({
    userId,
    currentWorkspaceId,
    trimmedQuery,
    terms: parsed.terms,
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
  });

  const showJump =
    (source === "all" || source === "jump") && !hasMessageOnlyFilter;
  const jumpGroups: QuickGroup[] = !showJump
    ? []
    : trimmedQuery
      ? groupQueryResults({
          conversations: conversationItems,
          workspaces: workspaceItems,
          pages: pageItems,
          query: trimmedQuery,
          toPinyin,
          limitPerGroup: source === "jump" ? Number.MAX_SAFE_INTEGER : 5,
        })
      : effectiveConversationId
        ? []
        : groupEmptyState({
            conversations: conversationItems,
            recentConversationIds,
            workspaces: workspaceItems,
            pages: pageItems,
          });
  const jumpOptions: SelectableOption[] = jumpGroups.flatMap((group) =>
    group.items.map((it) => ({ kind: "jump" as const, id: it.id, path: it.path })),
  );
  const messageOptions: SelectableOption[] = messageSearch.visibleHits.map(
    (hit) => ({ kind: "message" as const, id: hit.optionId, hit }),
  );
  const messagesFirst = Boolean(effectiveConversationId);
  const selectableOptions: SelectableOption[] = messagesFirst
    ? [...messageOptions, ...jumpOptions]
    : [...jumpOptions, ...messageOptions];

  const foundIndex = activeId
    ? selectableOptions.findIndex((item) => item.id === activeId)
    : -1;
  const boundedIndex = foundIndex >= 0 ? foundIndex : 0;
  const activeItemId = selectableOptions[boundedIndex]?.id;

  useEffect(() => {
    const activeOption = listRef.current?.querySelector<HTMLElement>(
      '[role="option"][aria-selected="true"]',
    );
    activeOption?.scrollIntoView?.({ block: "nearest" });
  }, [boundedIndex, activeItemId]);

  function activateMessageHit(hit: VisibleGlobalSearchHit) {
    if (onLocate && hit.item.conversation.id === initialConversationId) {
      onLocate(hit.item.message.id);
      return;
    }
    onSelect(hit.path);
  }

  function handleKeyDown(event: KeyboardEvent<HTMLInputElement>) {
    if (isComposingKey(event)) return;
    if (event.key === "ArrowDown") {
      event.preventDefault();
      if (selectableOptions.length) {
        setActiveId((currentId) => {
          const currentIndex = currentId
            ? selectableOptions.findIndex((item) => item.id === currentId)
            : -1;
          const base = currentIndex >= 0 ? currentIndex : 0;
          return (
            selectableOptions[(base + 1) % selectableOptions.length]?.id || ""
          );
        });
      }
      return;
    }
    if (event.key === "ArrowUp") {
      event.preventDefault();
      if (selectableOptions.length) {
        setActiveId((currentId) => {
          const currentIndex = currentId
            ? selectableOptions.findIndex((item) => item.id === currentId)
            : -1;
          const base = currentIndex >= 0 ? currentIndex : 0;
          return (
            selectableOptions[
              (base - 1 + selectableOptions.length) % selectableOptions.length
            ]?.id || ""
          );
        });
      }
      return;
    }
    if (event.key === "Enter" && selectableOptions[boundedIndex]) {
      event.preventDefault();
      const target = selectableOptions[boundedIndex];
      if (target.kind === "jump") onSelect(target.path);
      else activateMessageHit(target.hit);
    }
  }

  function resetFilters() {
    setFilterWorkspaceId("");
    setFilterConversationId("");
    setSenderId("");
    setSenderFilterText("");
    setDatePreset("any");
    setCustomAfter("");
    setCustomAfterTime("");
    setCustomBefore("");
    setCustomBeforeTime("");
    setFileType("");
    setHasFiles(false);
    setActiveId("");
  }

  const messageGroupLabel = effectiveConversationId
    ? filesOnly
      ? `当前对话文件 · ${activeConvLabel}`
      : `当前对话消息 · ${activeConvLabel}`
    : filesOnly
      ? "文件"
      : "消息";

  const messageGroupElement = canSearchMessages ? (
    <UnifiedSearchMessageGroup
      groupId="messages"
      groupLabel={messageGroupLabel}
      pending={messageSearch.pending}
      filesOnly={filesOnly}
      items={messageSearch.visibleHits}
      terms={parsed.terms}
      activeItemId={activeItemId}
      avatarByUserId={avatarByUserId}
      setActiveId={setActiveId}
      onSelectHit={activateMessageHit}
    />
  ) : null;

  const jumpGroupsElement = jumpGroups.length ? (
    <UnifiedSearchJumpGroups
      groups={jumpGroups}
      activeItemId={activeItemId}
      setActiveId={setActiveId}
      onSelect={onSelect}
      summaryOf={(conversation) =>
        conversationUnreadSummary(
          conversation,
          snapshot,
          userId,
          attentionProjection,
        )
      }
    />
  ) : null;

  const hasListboxItems =
    jumpOptions.length > 0 || messageSearch.visibleHits.length > 0;

  return (
    <Modal className="unified-search-modal" title="搜索" onClose={onClose}>
      <div className="quick-switcher">
        <div className="quick-switcher-input">
          {messageSearch.pending ? (
            <LoaderCircle size={ICON.md} className="spin" aria-hidden="true" />
          ) : (
            <Search size={ICON.md} aria-hidden="true" />
          )}
          <input
            ref={inputRef}
            type="search"
            role="combobox"
            aria-expanded={hasListboxItems}
            aria-autocomplete="list"
            aria-controls="quick-switcher-listbox"
            aria-activedescendant={
              activeItemId ? `quick-switcher-opt-${activeItemId}` : undefined
            }
            data-autofocus
            value={query}
            onChange={(event) => {
              setQuery(event.target.value);
              setActiveId("");
            }}
            onKeyDown={handleKeyDown}
            placeholder={
              effectiveConversation
                ? `在 ${activeConvLabel} 中搜索消息或文件…`
                : '搜索会话、成员、页面、消息或文件（支持空格多词与"短语"）'
            }
            aria-label="搜索会话、页面、消息或文件"
          />
          {query && (
            <IconButton
              label="清空搜索词"
              onClick={() => {
                setQuery("");
                setActiveId("");
                inputRef.current?.focus();
              }}
            >
              <X size={ICON.sm} />
            </IconButton>
          )}
        </div>

        <div className="unified-search-toolbar">
          <div
            className="unified-search-sources"
            role="group"
            aria-label="搜索来源"
          >
            {SOURCE_CHIPS.map((chip) => {
              const pressed = source === chip.value;
              return (
                <button
                  key={chip.value}
                  type="button"
                  className={`unified-search-chip${pressed ? " active" : ""}`}
                  aria-pressed={pressed}
                  onClick={() => {
                    setSource(chip.value);
                    setActiveId("");
                    inputRef.current?.focus({ preventScroll: true });
                  }}
                >
                  {chip.label}
                </button>
              );
            })}
          </div>
          <div className="unified-search-toolbar-end">
            {effectiveConversation && (
              <button
                type="button"
                className="unified-search-scope-pill"
                aria-label={`对话：${activeConvLabel}，点击移除限制`}
                onClick={() => {
                  setFilterConversationId("");
                  if (
                    initialConversationId &&
                    filterWorkspaceId === initialWorkspaceId
                  ) {
                    setFilterWorkspaceId("");
                  }
                  setActiveId("");
                  inputRef.current?.focus({ preventScroll: true });
                }}
              >
                <span>对话：{activeConvLabel}</span>
                <X size={ICON.xs} aria-hidden="true" />
              </button>
            )}
            {source !== "jump" && (
              <button
                type="button"
                className={`unified-search-filter-toggle${filtersOpen || hasAnyFilter ? " active" : ""}`}
                aria-expanded={filtersOpen}
                onClick={() => setFiltersOpen((open) => !open)}
              >
                <SlidersHorizontal size={ICON.xs} aria-hidden="true" />
                <span>
                  筛选{activeFilterCount > 0 ? ` (${activeFilterCount})` : ""}
                </span>
              </button>
            )}
          </div>
        </div>

        {source !== "jump" && filtersOpen && (
          <GlobalSearchFilters
            workspaces={workspaces}
            workspaceMap={workspaceMap}
            scopedConversations={scopedConversations}
            membersByWorkspace={membersByWorkspace}
            allSenders={allSenders}
            filteredSenders={filteredSenders}
            userId={userId}
            effectiveWorkspaceId={effectiveWorkspaceId}
            effectiveConversationId={effectiveConversationId}
            senderId={senderId}
            senderFilterText={senderFilterText}
            hasFiles={filesOnly}
            fileType={fileType}
            datePreset={datePreset}
            customAfter={customAfter}
            customAfterTime={customAfterTime}
            customBefore={customBefore}
            customBeforeTime={customBeforeTime}
            hasAnyFilter={hasAnyFilter}
            onWorkspaceChange={(nextWs) => {
              setSenderFilterText("");
              setFilterWorkspaceId(nextWs);
              setFilterConversationId("");
              setSenderId("");
              setActiveId("");
            }}
            onConversationChange={(nextConv) => {
              setFilterConversationId(nextConv);
              setActiveId("");
            }}
            onSenderFilterTextChange={setSenderFilterText}
            onSenderChange={(nextSender) => {
              setSenderId(nextSender);
              setActiveId("");
            }}
            onDatePresetChange={(nextPreset) => {
              setDatePreset(nextPreset);
              if (nextPreset !== "custom") {
                setCustomAfter("");
                setCustomAfterTime("");
                setCustomBefore("");
                setCustomBeforeTime("");
              }
              setActiveId("");
            }}
            onCustomAfterChange={(nextAfter) => {
              setDatePreset("custom");
              setCustomAfter(nextAfter);
              if (!nextAfter) setCustomAfterTime("");
              setActiveId("");
            }}
            onCustomAfterTimeChange={(nextTime) => {
              setDatePreset("custom");
              setCustomAfterTime(nextTime);
              setActiveId("");
            }}
            onCustomBeforeChange={(nextBefore) => {
              setDatePreset("custom");
              setCustomBefore(nextBefore);
              if (!nextBefore) setCustomBeforeTime("");
              setActiveId("");
            }}
            onCustomBeforeTimeChange={(nextTime) => {
              setDatePreset("custom");
              setCustomBeforeTime(nextTime);
              setActiveId("");
            }}
            onFileTypeChange={(nextFileType) => {
              setFileType(nextFileType);
              setHasFiles(false);
              setActiveId("");
            }}
            onToggleHasFiles={() => {
              if (source === "files") {
                setSource("messages");
                setHasFiles(false);
                setFileType("");
              } else if (hasFiles || fileType) {
                setHasFiles(false);
                setFileType("");
              } else {
                setHasFiles(true);
              }
              setActiveId("");
            }}
            onReset={resetFilters}
          />
        )}

        {parsed.tooLong && (
          <Notice kind="error">搜索关键词最多 200 个字符</Notice>
        )}
        {parsed.tooManyTerms && (
          <Notice kind="error">单次搜索最多支持 8 个独立关键词</Notice>
        )}
        {invertedCustomDates && (
          <Notice kind="error">起始时间不能晚于结束时间</Notice>
        )}

        <div className="unified-search-body" aria-busy={messageSearch.pending}>
          {hasListboxItems && (
            <ul
              id="quick-switcher-listbox"
              ref={listRef}
              className="quick-switcher-list"
              role="listbox"
              aria-label="搜索结果"
            >
              {messagesFirst ? (
                <>
                  {messageGroupElement}
                  {jumpGroupsElement}
                </>
              ) : (
                <>
                  {jumpGroupsElement}
                  {messageGroupElement}
                </>
              )}
            </ul>
          )}

          {canSearchMessages ? (
            <UnifiedSearchMessageFooter
              pending={messageSearch.pending}
              error={messageSearch.error}
              hasMore={messageSearch.hasMore}
              loadingMore={messageSearch.loadingMore}
              hasHits={messageSearch.visibleHits.length > 0}
              hasOtherSourceHits={jumpOptions.length > 0}
              filesOnly={filesOnly}
              onLoadMore={() => void messageSearch.loadMore()}
              onRetry={messageSearch.retry}
            />
          ) : !hasListboxItems ? (
            <div className="quick-switcher-empty" role="status">
              {effectiveConversation
                ? `在「${activeConvLabel}」中输入关键词搜索消息，或切换至「文件」查看附件`
                : source === "messages"
                  ? "输入关键词，或展开筛选按发送人、时间、附件类型检索消息"
                  : trimmedQuery
                    ? "没有匹配的对话、页面或消息"
                    : "输入关键词搜索会话、页面、消息或文件"}
            </div>
          ) : null}
        </div>
      </div>
    </Modal>
  );
}
