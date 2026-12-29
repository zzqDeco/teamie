import {
  useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, useSyncExternalStore,
} from "react";
import type { DragEvent, FormEvent } from "react";
import { ArrowDown, ArrowUp, LoaderCircle } from "lucide-react";
import { defaultAttachmentLimits, isWorkspaceOwner as isWsOwner } from "@teamie/api-client";
import type { Conversation, Member, Mention, Message } from "@teamie/api-client";
import { useAttachmentDraft } from "./attachments";
import { useAuth } from "./auth";
import { useChat } from "./chat";
import { useAllConversationsWhen, useConversationChatSlice } from "./chat/use-chat-slice";
import { chatStore, isUserMentioned, pinMessageId, reconcileMessages } from "./store";
import type { LocalMessage } from "./store";
import { projectReactionList } from "./reactions";
import { MessageBody } from "./markdown";
export { MessageBody };
import { Notice } from "./ui";
import { toast } from "./toast";
import { QuickSwitcher } from "./quick-switcher";
import { ICON } from "./icons";
import {
  clearComposerDrafts, composerDraftEpoch, conversationName, extendHistoryBoundary,
  readComposerDraft, subscribeDrafts, useComposerReply, writeComposerDraft,
} from "./composer-drafts";
import type { ComposerDraft } from "./composer-drafts";
export { clearComposerDrafts, conversationName, extendHistoryBoundary };
import {
  ConversationBanners, ConversationEmptyStart, ConversationHeader,
  MessageItem, messageGrouping, RetractMessageModal, useMessageActions,
} from "./message-item";
import {
  ForwardMessageModal, ManualUnreadBanner, PinnedMessagesBar,
} from "./chat/collaboration-ui";
import { BatchForwardModal } from "./chat/batch-forward-modal";
import { MultiSelectBar } from "./chat/multi-select-bar";
import { useMessageSelection } from "./chat/use-message-selection";
import { MessageComposer } from "./message-composer";
import { ArchivedChannelBanner } from "./workspace-management-modals";
import type { ChannelLifecycleAction } from "./workspace-management-modals";
import { useConversationReceiptsSync } from "./engagement-store";
import { useConversationReadTracking } from "./chat/conversation-read-tracking";
import { useConversationContextLoader } from "./chat/conversation-context-loader";
import type { LocatedScrollState } from "./chat/conversation-context-loader";
import { useHistoryPaging } from "./chat/use-history-paging";
import { useLiveMessageAnnouncement } from "./chat/use-live-announcement";
import { JumpLatestButton, LocatedNewMessagesPill } from "./chat/timeline-pills";
import { extractDroppedFiles } from "./chat/attachment-intake";
import { preferredScrollBehavior } from "./a11y";

/** How long a located (deep-linked/searched) message stays highlighted. */
export const LOCATED_HIGHLIGHT_MS = 2500;

const noMembers: Member[] = [];
const noMentions: Mention[] = [];

export function ConversationView({
  conversation, members, onMembers, membersOpen, galleryOpen = false, onGallery, appsOpen = false, onApps, onMenu, onOpenSearch,
  initialMessageId = "", onClearMessageTarget, isWorkspaceOwner, onInvite, onEditConversation, onChannelAction,
}: {
  conversation: Conversation; members: Member[]; onMembers: () => void;
  membersOpen: boolean; galleryOpen?: boolean; onGallery?: () => void; appsOpen?: boolean; onApps?: () => void; onMenu: () => void; onOpenSearch?: () => void; initialMessageId?: string;
  onClearMessageTarget?: () => void; isWorkspaceOwner?: boolean; onInvite?: () => void;
  onEditConversation?: () => void; onChannelAction?: (action: ChannelLifecycleAction) => void;
}) {
  const { user } = useAuth();
  const { data, syncError, sync, sendTyping, connection, offlineMode } = useChat();
  const isOffline = offlineMode || connection === "offline";
  const attachmentLimits = data?.attachmentLimits || defaultAttachmentLimits;
  const attachments = useAttachmentDraft(conversation.id, attachmentLimits, isOffline);
  const uploadsEnabled = !!data?.capabilities["im.attachments.upload"];
  const attachmentBlocked =
    attachments.blocked || (attachments.files.length > 0 && !uploadsEnabled);
  const slice = useConversationChatSlice(conversation.id);
  const allMessages = slice.allMessages;
  const storeConv = slice.liveConversation;
  const manualUnreadSeq =
    slice.manualUnreadSeq ||
    storeConv?.manualUnreadSeq ||
    conversation.manualUnreadSeq;
  const hasManualUnread = Boolean(manualUnreadSeq && manualUnreadSeq > 0);
  const actualReadSeq = Math.max(conversation.readSeq, storeConv?.readSeq ?? 0);
  const readSeq = hasManualUnread
    ? Math.min(actualReadSeq, Math.max(0, manualUnreadSeq! - 1))
    : actualReadSeq;
  const authoritative = data
    ? data.conversations.find((c) => c.id === conversation.id) || conversation
    : undefined;
  const [entry, setEntry] = useState<{ readSeq: number; lastSeq: number } | null>(null);
  const [anchorPending, setAnchorPending] = useState(false);
  if (!entry && authoritative) {
    const frozen = {
      readSeq: Math.max(authoritative.readSeq, readSeq),
      lastSeq: Math.max(authoritative.lastSeq, conversation.lastSeq),
    };
    setEntry(frozen);
    setAnchorPending(!initialMessageId && frozen.lastSeq > frozen.readSeq);
  }
  const [latestLoaded, setLatestLoaded] = useState(false);
  const [unreadContext, setUnreadContext] = useState(false);
  const fetchedLatest = useRef(false);
  const skipNextFetchLatest = useRef<string | null>(null);
  const locatedScrollSettled = useRef<LocatedScrollState | null>(null);
  const [located, setLocated] = useState<LocalMessage[] | null>(null);
  const [resolvedTargets, setResolvedTargets] = useState<Record<string, Message>>({});
  const conversationReactions = slice.conversationReactions;
  const messages = useMemo(() => {
    const ids = located ? new Set(located.map((l) => l.id)) : null;
    const base = !located
      ? allMessages
      : reconcileMessages(located, allMessages.filter((m) => ids!.has(m.id)));
    return conversationReactions
      ? projectReactionList(base, { [conversation.id]: conversationReactions })
      : base;
  }, [located, allMessages, conversation.id, conversationReactions]);
  const [highlightId, setHighlightId] = useState("");
  const [focusedMessageId, setFocusedMessageId] = useState("");
  const [locating, setLocating] = useState(false);
  const [searchOpen, setSearchOpen] = useState(false);
  const [forwardingMessage, setForwardingMessage] = useState<Message | null>(null);
  const [batchForwardMode, setBatchForwardMode] = useState<"merged" | "individual" | null>(null);
  const [draggingFiles, setDraggingFiles] = useState(false);
  const selection = useMessageSelection(conversation.id, messages, batchForwardMode !== null);
  useEffect(() => { setBatchForwardMode(null); }, [conversation.id]);
  const closeSearch = useCallback(() => setSearchOpen(false), []);
  const navigation = useRef(0);
  const historyBefore = useRef<{ seq: number; generation: number } | null>(null);
  const acknowledgement = useRef<{
    id: string; seq: number; generation: number; operation: number;
  } | null>(null);
  // Composer text is owned by MessageComposer; the view subscribes only to the
  // reply reference and the draft epoch so keystrokes never re-render it.
  const replyToId = useSyncExternalStore(
    subscribeDrafts,
    useCallback(() => readComposerDraft(conversation.id).replyToId, [conversation.id]),
  );
  const draftEpoch = useSyncExternalStore(
    subscribeDrafts,
    useCallback(() => composerDraftEpoch(conversation.id), [conversation.id]),
  );
  const updateComposerDraft = useCallback((patch: Partial<ComposerDraft>) => {
    writeComposerDraft(conversation.id, { ...readComposerDraft(conversation.id), ...patch });
  }, [conversation.id]);
  const mentionMembers = useMemo(
    () => members.filter((member) => conversation.memberIds.includes(member.userId)),
    [members, conversation.memberIds],
  );
  const mentionsEnabled = !!data?.capabilities["im.message.mentions"];
  const name = conversationName(conversation, user!.id, members);
  const {
    actionMessageId, setActionMessageId, editing, setEditing, editBody, setEditBody,
    editMentions, setEditMentions, retracting, actionBusy, actionError,
    startEdit, edit, retract, closeRetract, requestRetract,
  } = useMessageActions(conversation.id);
  const [loading, setLoading] = useState(
      () => !(chatStore.getSnapshot().messages[conversation.id] || []).some((m) => !m.status),
    ),
    [hasMore, setHasMore] = useState(false),
    [loadingOlder, setLoadingOlder] = useState(false),
    [loadingNewer, setLoadingNewer] = useState(false),
    [error, setError] = useState("");
  const [atBottom, setAtBottom] = useState(true),
    [visible, setVisible] = useState(document.visibilityState === "visible");
  const scrollRef = useRef<HTMLDivElement>(null),
    contentRef = useRef<HTMLDivElement>(null),
    inputRef = useRef<HTMLTextAreaElement>(null),
    initialScroll = useRef(true),
    lastRead = useRef(readSeq);
  const userId = user!.id;
  const generation = chatStore.generation;
  const canReadConversation = slice.userId === userId && !!storeConv;
  const { reply, replyError } = useComposerReply({
    conversationId: conversation.id, initialMessageId, replyToId, userId,
    canReadConversation, allMessages, located,
  });

  useEffect(() => () => { navigation.current++; }, [conversation.id]);
  useEffect(() => {
    setDraggingFiles(false);
  }, [conversation.id, uploadsEnabled]);
  const { fetchLatest, focusMessage, loadUnreadContext, returnToLatest, locate } =
    useConversationContextLoader({
      conversation, messages, located, readSeq, initialMessageId, onClearMessageTarget, visible,
      membersOpen: membersOpen || galleryOpen || appsOpen, offlineMode, highlightId, setHighlightId,
      setEntry, setAnchorPending, setHasMore, setLatestLoaded, setLocated, setUnreadContext,
      setLocating, setLoadingOlder, setLoadingNewer, setAtBottom, setLoading, setError,
      setResolvedTargets, fetchedLatestRef: fetchedLatest, skipNextFetchLatestRef: skipNextFetchLatest,
      locatedScrollSettledRef: locatedScrollSettled, acknowledgementRef: acknowledgement,
      historyBeforeRef: historyBefore, initialScrollRef: initialScroll, navigationRef: navigation, scrollRef,
    });
  const latest = messages.filter((m) => !m.status).at(-1)?.seq || 0;
  const storeLatestSeq = allMessages.reduce((max, m) => (m.status ? max : Math.max(max, m.seq)), 0);
  const currentLastSeq = Math.max(
    conversation.lastSeq,
    storeConv?.lastSeq ?? 0,
    latest,
    storeLatestSeq,
  );
  const [leftBottomSeq, setLeftBottomSeq] = useState(readSeq);
  const focusedConversationRef = useRef("");
  useEffect(() => {
    if (
      loading ||
      initialMessageId ||
      located ||
      locating ||
      focusedConversationRef.current === conversation.id
    )
      return;
    focusedConversationRef.current = conversation.id;
    if (
      !window.matchMedia?.("(pointer: coarse)").matches &&
      !inputRef.current?.closest("[inert]") &&
      !document.querySelector(".modal-backdrop")
    ) {
      inputRef.current?.focus({ preventScroll: true });
    }
  }, [conversation.id, initialMessageId, loading, located, locating]);
  const tailId = messages.at(-1)?.id;
  const firstUnread = hasManualUnread
    ? messages.find((m) => !m.status && m.seq > readSeq)?.id
    : entry && entry.lastSeq > entry.readSeq
      ? messages.find(
          (m) => !m.status && m.seq > entry.readSeq && m.seq <= entry.lastSeq && m.senderId !== userId,
        )?.id
      : undefined;
  const nextUnreadSeq = readSeq + 1;
  const unreadBeforeWindow =
    latestLoaded && !located && !locating && conversation.lastSeq > readSeq &&
    !messages.some((m) => !m.status && m.seq === nextUnreadSeq) &&
    messages.some((m) => !m.status && m.seq > nextUnreadSeq);

  const { scheduleSeen, markLatestRead, resetReadFailures } = useConversationReadTracking({
    conversation,
    messages,
    located,
    unreadContext,
    searchOpen,
    visible,
    setVisible,
    loading,
    atBottom,
    setAtBottom,
    locating,
    anchorPending,
    setAnchorPending,
    firstUnread,
    latestLoaded,
    tailId,
    readSeq,
    latest,
    generation,
    highlightId,
    membersOpen: membersOpen || galleryOpen || appsOpen,
    scrollRef,
    contentRef,
    initialScrollRef: initialScroll,
    acknowledgementRef: acknowledgement,
    navigationRef: navigation,
    lastReadRef: lastRead,
    setError,
  });
  const { older, newer, sentinelRef, bottomSentinelRef, retryError } = useHistoryPaging({
    conversation, messages, located, unreadContext, latestLoaded, latest, currentLastSeq,
    hasMore, loading, locating, loadingOlder, setLoadingOlder, loadingNewer, setLoadingNewer,
    setHasMore, setLatestLoaded, setLocated, setUnreadContext, setAnchorPending, setAtBottom, setHighlightId,
    initialMessageId, onClearMessageTarget, onRetryFallback: fetchLatest, error, setError,
    historyBeforeRef: historyBefore, navigationRef: navigation, initialScrollRef: initialScroll,
    fetchedLatestRef: fetchedLatest, skipNextFetchLatestRef: skipNextFetchLatest,
    locatedScrollSettledRef: locatedScrollSettled, scrollRef,
  });
  // The located highlight fades after ~2.5s of visibility; highlightId itself
  // stays (it still drives focus restoration and the explicit read call).
  const [fadedHighlight, setFadedHighlight] = useState("");
  if (fadedHighlight && fadedHighlight !== highlightId) setFadedHighlight("");
  useEffect(() => {
    if (!highlightId || !visible) return;
    const timer = setTimeout(() => setFadedHighlight(highlightId), LOCATED_HIGHLIGHT_MS);
    return () => clearTimeout(timer);
  }, [highlightId, visible]);
  // New messages that reach the latest timeline while reading a located context.
  const [locatedBaseline, setLocatedBaseline] = useState<number | null>(null);
  if (located && locatedBaseline === null) setLocatedBaseline(storeLatestSeq);
  if (!located && locatedBaseline !== null) setLocatedBaseline(null);
  const locatedNewCount =
    located && locatedBaseline !== null
      ? allMessages.filter(
          (m) => !m.status && m.seq > locatedBaseline && m.senderId !== userId && !m.retractedAt,
        ).length
      : 0;
  const isArchived = Boolean(conversation.archivedAt);
  const canEdit = Boolean(data?.capabilities["im.message.edit"]) && !isArchived;
  const canRetract = Boolean(data?.capabilities["im.message.retract"]) && !isArchived;
  const canReact = Boolean(data?.capabilities["im.reactions.create"]) && !isArchived;
  const canViewReceipts = Boolean(data?.capabilities["im.read_receipts.view"]);
  const canConfigureNotifications = Boolean(data?.capabilities["im.notifications.configure"]);
  const presenceEnabled = Boolean(data?.capabilities["im.presence.publish"]);
  const canForward = data?.capabilities["im.messages.forward"] !== false;
  const canPin = data?.capabilities["im.messages.pin"] !== false && !isArchived;
  const canSave = data?.capabilities["im.messages.save"] !== false;
  const canMarkUnread = data?.capabilities["im.unread.mark"] !== false;
  const canUseChannelBroadcast =
    isWorkspaceOwner ??
    (isWsOwner(data?.workspaces.find((w) => w.id === conversation.workspaceId), userId) ||
      members.some((m) => m.userId === userId && m.role === "owner"));
  const allowBroadcastMentions =
    data?.capabilities["im.mentions.broadcast"] !== false &&
    conversation.type !== "direct" &&
    (conversation as { kind?: string }).kind !== "dm" &&
    (conversation.type !== "channel" || Boolean(canUseChannelBroadcast));
  const conversationPins = slice.pins;
  const pinnedIdSet = useMemo(() => new Set(conversationPins.map((p) => pinMessageId(p))), [conversationPins]);
  const savedIdSet = useMemo(() => new Set(slice.savedIds), [slice.savedIds]);
  const forwardConversations = useAllConversationsWhen(Boolean(forwardingMessage || batchForwardMode));
  const latestOwnMessageId = useMemo(() => {
    for (let i = messages.length - 1; i >= 0; i--) {
      const m = messages[i];
      if (!m.status && !m.retractedAt && m.senderId === userId) {
        return m.id;
      }
    }
    return "";
  }, [messages, userId]);
  useConversationReceiptsSync(conversation.id, canViewReceipts, !!latestOwnMessageId);
  // Stable handlers keep memoized rows from re-rendering when unrelated view
  // state changes; the refs always hold the latest closures.
  const locateRef = useRef(locate);
  const editRef = useRef(edit);
  useLayoutEffect(() => {
    locateRef.current = locate;
    editRef.current = edit;
  });
  const locateStable = useCallback((id: string) => locateRef.current(id), []);
  const submitEdit = useCallback((event: FormEvent) => editRef.current(event), []);
  const replyToMessage = useCallback((id: string) => {
    setActionMessageId("");
    updateComposerDraft({ replyToId: id });
    inputRef.current?.focus();
  }, [setActionMessageId, updateComposerDraft]);
  const clearReply = useCallback(
    () => updateComposerDraft({ replyToId: "" }),
    [updateComposerDraft],
  );
  // Grouping and reply targets derive from neighbours/other rows; computing
  // them once per message list (with id maps) keeps each row's props primitive
  // or referentially stable and avoids an O(n²) reply lookup.
  const rows = useMemo(() => {
    const firstById = (list: LocalMessage[]) => {
      const map = new Map<string, LocalMessage>();
      for (const m of list) if (!map.has(m.id)) map.set(m.id, m);
      return map;
    };
    const storeById = firstById(allMessages);
    const viewById = messages === allMessages ? storeById : firstById(messages);
    return messages.map((message, index) => {
      let replyTarget: LocalMessage | undefined;
      if (message.replyToId) {
        const candidates: LocalMessage[] = [];
        const cachedTarget = resolvedTargets[message.replyToId];
        if (cachedTarget && cachedTarget.conversationId === conversation.id)
          candidates.push(cachedTarget);
        const storeTarget = storeById.get(message.replyToId);
        if (storeTarget) candidates.push(storeTarget);
        const viewTarget = viewById.get(message.replyToId);
        if (viewTarget) candidates.push(viewTarget);
        replyTarget = candidates.length
          ? reconcileMessages([candidates[0]], candidates.slice(1))[0]
          : undefined;
      }
      return {
        ...messageGrouping(message, messages[index - 1], message.id === firstUnread),
        previousId: messages[index - 1]?.id,
        nextId: messages[index + 1]?.id,
        replyTarget,
      };
    });
  }, [allMessages, conversation.id, firstUnread, messages, resolvedTargets]);
  const unreadBaselineSeq = Math.max(readSeq, leftBottomSeq);
  const unreadWhileScrolledUp = useMemo(
    () =>
      messages.filter(
        (m) =>
          !m.status &&
          !m.retractedAt &&
          m.seq > unreadBaselineSeq &&
          m.senderId !== userId,
      ),
    [messages, unreadBaselineSeq, userId],
  );
  const jumpUnreadCount =
    unreadWhileScrolledUp.length +
    Math.max(0, currentLastSeq - Math.max(latest, unreadBaselineSeq));
  const hasUnreadMention = useMemo(
    () =>
      messages.some((m, index) => {
        if (m.status || m.retractedAt || m.seq <= unreadBaselineSeq || m.senderId === userId)
          return false;
        if (isUserMentioned(m.mentions, userId)) return true;
        const target = rows[index]?.replyTarget;
        return !!target && !target.retractedAt && target.senderId === userId;
      }),
    [messages, rows, unreadBaselineSeq, userId],
  );
  const hasFileTransfer = (event: DragEvent<HTMLElement>) =>
    Array.from(event.dataTransfer?.types || []).includes("Files") ||
    (event.dataTransfer?.files?.length ?? 0) > 0;
  const agentOwners = useMemo(() => {
    const owners = new Map<string, string | undefined>();
    for (const member of members)
      if (!owners.has(member.userId)) owners.set(member.userId, member.ownerName);
    return owners;
  }, [members]);
  const rovingMessageId =
    (focusedMessageId && messages.some((m) => m.id === focusedMessageId) ? focusedMessageId : undefined) ||
    (highlightId && messages.some((m) => m.id === highlightId) ? highlightId : undefined) ||
    messages.at(-1)?.id ||
    "";
  const liveAnnouncement = useLiveMessageAnnouncement({
    conversationId: conversation.id, messages, userId, loading, locating, located: !!located,
  });

  const dropBlocked = isArchived || !uploadsEnabled || attachments.files.length >= attachmentLimits.maxFilesPerMessage;
  const dropLabel = isArchived ? "此频道已归档，无法上传文件" : !uploadsEnabled ? "文件上传已关闭" : attachments.files.length >= attachmentLimits.maxFilesPerMessage ? `已达每条消息 ${attachmentLimits.maxFilesPerMessage} 个文件上限` : "释放文件以上传到当前对话";
  return (
    <section
      className="conversation-view"
      aria-label={name}
      onDragEnter={(event) => {
        if (isArchived || !hasFileTransfer(event)) return;
        event.preventDefault();
        setDraggingFiles(true);
      }}
      onDragOver={(event) => {
        if (isArchived || !hasFileTransfer(event)) return;
        event.preventDefault();
        if (event.dataTransfer) event.dataTransfer.dropEffect = dropBlocked ? "none" : "copy";
        if (!draggingFiles) setDraggingFiles(true);
      }}
      onDragLeave={(event) => {
        const next = event.relatedTarget as Node | null;
        if (next && event.currentTarget.contains(next)) return;
        setDraggingFiles(false);
      }}
      onDrop={(event) => {
        setDraggingFiles(false);
        if (isArchived || !hasFileTransfer(event)) return;
        event.preventDefault();
        if (!uploadsEnabled) { toast.error("文件上传已关闭"); return; }
        const { files, rejectedDirectories } = extractDroppedFiles(event.dataTransfer);
        if (rejectedDirectories > 0 && files.length === 0) { toast.error("暂不支持直接拖入文件夹"); return; }
        if (rejectedDirectories > 0) toast.info(`已忽略 ${rejectedDirectories} 个文件夹，仅上传文件`);
        if (files.length > 0) {
          attachments.add(files);
          inputRef.current?.focus({ preventScroll: true });
        }
      }}
    >
      {draggingFiles && (
        <div className={`conversation-drop-overlay${dropBlocked ? " blocked" : ""}`} role="region" aria-label={dropLabel}>
          <span>{dropLabel}</span>
        </div>
      )}
      <ConversationHeader
        conversation={conversation} name={name} membersOpen={membersOpen}
        galleryOpen={galleryOpen} onGallery={onGallery} appsOpen={appsOpen} onApps={onApps}
        onMenu={onMenu} onSearchOpen={() => (onOpenSearch ? onOpenSearch() : setSearchOpen(true))} onMembers={onMembers}
        members={mentionMembers} userId={userId}
        canConfigureNotifications={canConfigureNotifications} presenceEnabled={presenceEnabled}
        canEditMeta={(conversation.type === "channel" && Boolean(canUseChannelBroadcast)) || (conversation.type === "group" && Boolean(conversation.canManageMembers))}
        canManageChannel={conversation.type === "channel" && Boolean(canUseChannelBroadcast)}
        onEditConversation={onEditConversation} onChannelAction={onChannelAction}
      />
      <PinnedMessagesBar
        conversationId={conversation.id}
        pins={conversationPins}
        canPin={canPin}
        onLocate={(id) => void locate(id)}
      />
      {hasManualUnread && (
        <ManualUnreadBanner
          unreadCount={Math.max(1, currentLastSeq - readSeq)}
          onMarkRead={markLatestRead}
        />
      )}
      {!onOpenSearch && searchOpen && (
        <QuickSwitcher
          key={`${user!.id}:${conversation.id}`}
          workspaces={data?.workspaces || []}
          conversations={data?.conversations || [conversation]}
          currentWorkspaceId={conversation.workspaceId}
          initialWorkspaceId={conversation.workspaceId}
          initialConversationId={conversation.id}
          members={mentionMembers}
          userId={userId}
          recentConversationIds={[]}
          onSelect={() => setSearchOpen(false)}
          onLocate={(id) => {
            const token = chatStore.generation;
            const operation = navigation.current;
            setSearchOpen(false);
            requestAnimationFrame(() => {
              if (token === chatStore.generation && operation === navigation.current)
                void locate(id);
            });
          }}
          onClose={closeSearch}
        />
      )}
      <ConversationBanners
        syncError={syncError} onSync={sync} located={!!located} locating={locating}
        onReturnToLatest={returnToLatest} unreadBeforeWindow={unreadBeforeWindow}
        unreadCount={conversation.lastSeq - readSeq}
        onJumpFirstUnread={() => void loadUnreadContext()} onMarkLatestRead={markLatestRead}
      />
      <div
        className="message-scroll"
        ref={scrollRef}
        role="log"
        aria-live="off"
        aria-label="消息历史"
        aria-busy={loading || loadingOlder || loadingNewer || undefined}
        onScroll={(event) => {
          const el = event.currentTarget;
          const bottom = !located && el.scrollHeight - el.scrollTop - el.clientHeight < 80;
          if (atBottom || bottom) {
            setLeftBottomSeq((prev) => Math.max(prev, readSeq, currentLastSeq));
          }
          setAtBottom(bottom);
          resetReadFailures();
          scheduleSeen();
        }}
      >
        <div className="message-scroll-content" ref={contentRef}>
          {!loading && !messages.length && !error && (
            <ConversationEmptyStart
              conversation={conversation} name={name}
              isWorkspaceOwner={isWorkspaceOwner} onInvite={onInvite}
            />
          )}
          <div ref={sentinelRef} className="history-sentinel" aria-hidden="true" />
          {hasMore && (
            <button className="load-earlier" onClick={() => void older()} disabled={loadingOlder || loadingNewer} aria-busy={loadingOlder}>
              {loadingOlder ? <LoaderCircle size={ICON.xs} className="spin" /> : <ArrowUp size={ICON.xs} />}{" "}
              加载更早的消息
            </button>
          )}
          {loading && (
            <div className="message-loading">
              <LoaderCircle size={ICON.md} className="spin" />
              加载消息…
            </div>
          )}
          {error && (
            <div className="message-error">
              <Notice kind="error">{error}</Notice>
              <button onClick={retryError}>重新加载</button>
            </div>
          )}
          {messages.map((message, index) => {
            const row = rows[index];
            const isEditing = editing?.id === message.id;
            return (
              <MessageItem
                key={message.id} message={message}
                showDate={row.showDate} compact={row.compact} showOwner={row.showOwner}
                previousId={row.previousId} nextId={row.nextId} replyTarget={row.replyTarget}
                workspaceId={conversation.workspaceId} conversationId={conversation.id}
                conversationType={conversation.type} userId={userId}
                agentOwnerName={message.senderKind === "agent" ? agentOwners.get(message.senderId) : undefined}
                mentionMembers={isEditing ? mentionMembers : noMembers}
                allMembers={mentionMembers} mentionsEnabled={mentionsEnabled}
                canEdit={canEdit} canRetract={canRetract} canReact={canReact}
                canViewReceipts={canViewReceipts} canForward={canForward} canPin={canPin}
                canSave={canSave} canMarkUnread={canMarkUnread}
                isPinned={pinnedIdSet.has(message.id)} isSaved={savedIdSet.has(message.id)}
                allowBroadcastMentions={allowBroadcastMentions} allowHereMention={presenceEnabled}
                isLatestOwn={message.id === latestOwnMessageId}
                senderReadSeq={message.senderId === userId ? readSeq : 0}
                showUnreadDivider={message.id === firstUnread && (hasManualUnread || (entry?.readSeq ?? 0) > 0)}
                isRovingTarget={message.id === rovingMessageId}
                highlighted={highlightId === message.id && fadedHighlight !== highlightId}
                actionsOpen={actionMessageId === message.id}
                editing={isEditing ? editing : null} editBody={isEditing ? editBody : ""}
                editMentions={isEditing ? editMentions : noMentions}
                actionBusy={isEditing && actionBusy} actionError={isEditing ? actionError : ""}
                inputRef={inputRef} setFocusedMessageId={setFocusedMessageId}
                setActionMessageId={setActionMessageId} focusMessage={focusMessage}
                locate={locateStable} onEditSubmit={submitEdit} setEditBody={setEditBody}
                setEditMentions={setEditMentions} setEditing={setEditing} startEdit={startEdit}
                onReply={replyToMessage} onForward={setForwardingMessage} onRetractRequest={requestRetract}
                selectMode={selection.active} isSelected={selection.selectedIds.has(message.id)}
                onToggleSelect={selection.toggle} onStartSelect={selection.enter}
              />
            );
          })}
          {located && latest < currentLastSeq && (
            <button
              className="load-earlier load-later"
              onClick={() => void newer()}
              disabled={loadingNewer || loadingOlder || locating}
              aria-busy={loadingNewer}
            >
              {loadingNewer ? <LoaderCircle size={ICON.xs} className="spin" /> : <ArrowDown size={ICON.xs} />}{" "}
              加载后续消息
            </button>
          )}
          <div ref={bottomSentinelRef} className="history-sentinel" data-history-sentinel="bottom" aria-hidden="true" />
          <div className="message-end" />
        </div>
      </div>
      <div className="sr-only" data-message-live-announcer="">
        <div role="status" aria-live="polite" aria-atomic="true">{liveAnnouncement.slot === 0 ? liveAnnouncement.text : ""}</div>
        <div role="status" aria-live="polite" aria-atomic="true">{liveAnnouncement.slot === 1 ? liveAnnouncement.text : ""}</div>
      </div>
      {!atBottom && !located && !locating && !selection.active && (
        <JumpLatestButton
          unreadCount={jumpUnreadCount}
          hasMention={hasUnreadMention}
          onJump={() => {
            setLeftBottomSeq((prev) => Math.max(prev, readSeq, currentLastSeq));
            setAtBottom(true);
            scrollRef.current?.scrollTo({ top: scrollRef.current.scrollHeight, behavior: preferredScrollBehavior() });
          }}
        />
      )}
      {located && !locating && locatedNewCount > 0 && !selection.active && (
        <LocatedNewMessagesPill count={locatedNewCount} onReturn={returnToLatest} />
      )}
      {selection.active ? (
        <MultiSelectBar
          conversationId={conversation.id}
          selectedMessages={selection.selectedMessages}
          canForward={canForward}
          canSave={canSave}
          onForwardMerged={() => setBatchForwardMode("merged")}
          onForwardIndividual={() => setBatchForwardMode("individual")}
          onClear={selection.clear}
          onCancel={() => { setBatchForwardMode(null); selection.exit(); }}
        />
      ) : isArchived ? (
        <ArchivedChannelBanner
          canUnarchive={Boolean(canUseChannelBroadcast)}
          onUnarchive={onChannelAction ? () => onChannelAction("unarchive") : undefined}
        />
      ) : (
        <MessageComposer
          key={`${conversation.id}\u0000${draftEpoch}`} draftEpoch={draftEpoch}
          conversation={conversation} user={user!} name={name}
          replyToId={replyToId} reply={reply} replyError={replyError}
          attachments={attachments} attachmentLimits={attachmentLimits}
          uploadsEnabled={uploadsEnabled} attachmentBlocked={attachmentBlocked}
          mentionMembers={mentionMembers} mentionsEnabled={mentionsEnabled}
          allowBroadcastMentions={allowBroadcastMentions}
          showBroadcastOnEmptyQuery={Boolean(data?.capabilities["im.mentions.broadcast"])}
          allowHereMention={presenceEnabled}
          inputRef={inputRef} editing={editing}
          located={!!located} latestLoaded={latestLoaded} latest={latest}
          canEdit={canEdit} offline={isOffline} messages={messages} sendTyping={sendTyping}
          onClearReply={clearReply} onStartEdit={startEdit}
          onSent={() => { if (located) returnToLatest(); setAtBottom(true); }}
        />
      )}
      {retracting && (
        <RetractMessageModal
          retracting={retracting} actionError={actionError} actionBusy={actionBusy}
          onClose={closeRetract} onConfirm={() => void retract()}
        />
      )}
      {forwardingMessage && (
        <ForwardMessageModal
          message={forwardingMessage}
          currentConversation={conversation}
          conversations={forwardConversations.length > 0 ? forwardConversations : data?.conversations || [conversation]}
          members={members} userId={userId} mentionsEnabled={mentionsEnabled}
          allowBroadcastMentions={data?.capabilities["im.mentions.broadcast"] !== false}
          isWorkspaceOwner={Boolean(canUseChannelBroadcast)} allowHereMention={presenceEnabled}
          onClose={() => setForwardingMessage(null)}
        />
      )}
      {batchForwardMode && selection.selectedMessages.length > 0 && (
        <BatchForwardModal
          initialMode={batchForwardMode}
          messages={selection.selectedMessages}
          currentConversation={conversation}
          conversations={forwardConversations.length > 0 ? forwardConversations : data?.conversations || [conversation]}
          members={members} userId={userId} mentionsEnabled={mentionsEnabled}
          allowBroadcastMentions={data?.capabilities["im.mentions.broadcast"] !== false}
          isWorkspaceOwner={Boolean(canUseChannelBroadcast)} allowHereMention={presenceEnabled}
          onClose={() => setBatchForwardMode(null)}
          onComplete={() => { setBatchForwardMode(null); selection.exit(); }}
        />
      )}
    </section>
  );
}


