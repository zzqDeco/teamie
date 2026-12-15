import { Fragment, memo, useCallback, useEffect, useRef, useState } from "react";
import type { FormEvent, RefObject } from "react";
import { Check, CornerUpLeft, MoreHorizontal, SmilePlus } from "lucide-react";
import { api, ApiError, userAvatarUrl } from "@teamie/api-client";
import type { Conversation, Member, Mention, Message } from "@teamie/api-client";
import { chatStore, isUserMentioned } from "./store";
import { errorText } from "./errors";
import { toast } from "./toast";
import type { LocalMessage } from "./store";
import { ReactionPicker } from "./chat/reaction-picker";
import { MentionInput } from "./mentions";
import { MessageAttachments, StagedMessageAttachments } from "./attachments";
import { MessageBody } from "./markdown";
import { Avatar, BadgePill, Button, date, IconButton, Notice, time } from "./ui";
import { formatDateTime } from "./format-datetime";
import { ReactionChips } from "./chat/reaction-chips";
import { MessageSendStatus } from "./chat/message-send-status";
import { MessageActionSheet } from "./chat/message-action-sheet";
import { CollapsibleMessageBody } from "./chat/collapsible-body";
import { useLongPress } from "./chat/long-press";
import { messagePreviewText } from "./chat/plain-preview";
import { recordRecentReaction } from "./chat/emoji-recent";
import { prefersEnterToSend } from "./chat/keyboard-source";
import "./styles/reactions.css";
import "./styles/timeline.css";
import { AgentAvatar, AgentBadge } from "./agent-ui";
import { ICON } from "./icons";
import {
  UserProfileModal,
  UserStatusBadge,
} from "./profile/user-profile-popover";
import {
  ForwardedMessageCard,
  markMessageAsUnread,
  MessageCollaborationActions,
  MessageCollaborationIndicators,
  toggleMessagePin,
} from "./chat/collaboration-ui";
import { ForwardedBundleCard } from "./chat/forwarded-bundle-card";
import { MessageOverflowMenu } from "./chat/message-overflow-menu";
import {
  ConversationBanners,
  ConversationEmptyStart,
  ConversationHeader,
  copyToClipboard,
  emptyMembers,
  messageGrouping,
  messageLink,
  OwnMessageReadReceipt,
  RetractMessageModal,
  useMessageActions,
} from "./chat/conversation-chrome";
export {
  ConversationBanners,
  ConversationEmptyStart,
  ConversationHeader,
  messageGrouping,
  messageLink,
  RetractMessageModal,
  useMessageActions,
};

export const MessageItem = memo(function MessageItem({
  message, showDate, compact, showOwner = true, previousId, nextId, replyTarget: target,
  workspaceId, conversationId, conversationType = "channel", userId, agentOwnerName,
  mentionMembers, allMembers = emptyMembers, mentionsEnabled, canEdit, canRetract,
  canReact = false, canViewReceipts = false, canForward = true, canPin = true, canSave = true,
  canMarkUnread = true, isPinned = false, isSaved = false, allowBroadcastMentions = false,
  allowHereMention = true, isLatestOwn = false, senderReadSeq = 0, showUnreadDivider,
  isRovingTarget, highlighted, actionsOpen, editing, editBody, editMentions, actionBusy, actionError,
  selectMode = false, isSelected = false, onToggleSelect, onStartSelect,
  inputRef, setFocusedMessageId, setActionMessageId, focusMessage, locate, onEditSubmit,
  setEditBody, setEditMentions, setEditing, startEdit, onReply, onForward, onRetractRequest,
}: {
  message: LocalMessage; showDate: boolean; compact: boolean;
  /** Show 「由 X 创建」 for an Agent sender (first head of that sender's run). */
  showOwner?: boolean; previousId?: string; nextId?: string;
  /** Resolved reply target (reconciled cached/store/view versions). */
  replyTarget?: LocalMessage;
  workspaceId: string; conversationId: string; conversationType?: Conversation["type"];
  userId: string; agentOwnerName?: string; mentionMembers: Member[]; allMembers?: Member[];
  mentionsEnabled: boolean; canEdit: boolean; canRetract: boolean;
  canReact?: boolean; canViewReceipts?: boolean; canForward?: boolean; canPin?: boolean;
  canSave?: boolean; canMarkUnread?: boolean; isPinned?: boolean; isSaved?: boolean;
  allowBroadcastMentions?: boolean; allowHereMention?: boolean; isLatestOwn?: boolean;
  senderReadSeq?: number; showUnreadDivider: boolean; isRovingTarget: boolean;
  highlighted: boolean; actionsOpen: boolean;
  /** The message being edited, only when it is this row. */
  editing: Message | null; editBody: string; editMentions: Mention[];
  actionBusy: boolean; actionError: string;
  selectMode?: boolean; isSelected?: boolean;
  onToggleSelect?: (message: LocalMessage) => void;
  onStartSelect?: (message: LocalMessage) => void;
  inputRef: RefObject<HTMLTextAreaElement | null>;
  setFocusedMessageId: (id: string) => void;
  setActionMessageId: (value: string | ((current: string) => string)) => void;
  focusMessage: (id: string) => void; locate: (id: string) => Promise<void>;
  onEditSubmit: (event: FormEvent) => Promise<void>; setEditBody: (value: string) => void;
  setEditMentions: (mentions: Mention[]) => void; setEditing: (message: Message | null) => void;
  startEdit: (message: Message) => void; onReply: (messageId: string) => void;
  onForward?: (message: Message) => void; onRetractRequest: (message: Message) => void;
}) {
  const actionTabIndex = isRovingTarget || actionsOpen ? 0 : -1;
  const [pickerOpen, setPickerOpen] = useState(false);
  const [overflowOpen, setOverflowOpen] = useState(false);
  const [reactionBusy, setReactionBusy] = useState(false);
  const [sheetOpen, setSheetOpen] = useState(false);
  const [profileOpen, setProfileOpen] = useState(false);
  const isOwn = message.senderId === userId;
  const senderMember =
    message.senderKind === "human"
      ? allMembers.find((member) => member.userId === message.senderId)
      : undefined;
  const senderAvatarUrl = userAvatarUrl(
    message.senderId,
    senderMember?.avatarVersion,
  );
  // Rows addressed to me (mention, addressed broadcast, or reply to my message).
  const mentionedMe =
    !isOwn && !message.retractedAt && isUserMentioned(message.mentions, userId);
  const repliedToMe =
    !isOwn &&
    !message.retractedAt &&
    !!target &&
    !target.retractedAt &&
    target.senderId === userId;
  const relevantToMe = mentionedMe || repliedToMe;
  const canOpenSheet = !selectMode && !message.retractedAt && !message.status && editing?.id !== message.id;
  const selectable = !message.retractedAt && !message.status;
  const canMultiSelect = Boolean((canForward || canSave) && onStartSelect && selectable);
  const longPress = useLongPress<HTMLElement>(() => setSheetOpen(true), {
    enabled: canOpenSheet,
    // Interactive children keep their own touch behaviour (links, chips, buttons).
    ignore: (el) => !!el.closest("a, button, input, textarea, [role='dialog'], .message-reactions"),
  });
  const pickerWrapRef = useRef<HTMLDivElement>(null);
  const editInputRef = useRef<HTMLTextAreaElement>(null);
  const closePicker = useCallback(() => setPickerOpen(false), []);
  const isEditingMessage = editing?.id === message.id;

  useEffect(() => {
    if (isEditingMessage) editInputRef.current?.focus();
  }, [isEditingMessage]);

  async function toggleReaction(emoji: string) {
    if (reactionBusy || message.retractedAt || message.status) {
      return;
    }
    const existing = message.reactions?.find((item) => item.emoji === emoji);
    const reactedByMe = !!existing?.userIds.includes(userId);
    if (!reactedByMe && !canReact) {
      return;
    }
    setPickerOpen(false);
    const scope = chatStore.reactionScope(conversationId);
    if (!scope) return;
    setReactionBusy(true);
    try {
      const result = reactedByMe
        ? await api.deleteReaction(conversationId, message.id, emoji)
        : await api.putReaction(conversationId, message.id, emoji);
      if (chatStore.reactionScopeCurrent(scope)) {
        chatStore.setReactions(conversationId, message.id, result.reactions, result.reactionsVersion, scope);
        if (!reactedByMe) recordRecentReaction(userId, emoji);
      }
    } catch (e) {
      if (chatStore.reactionScopeCurrent(scope))
        toast.error(
          e instanceof ApiError && e.code === "reaction_limit"
            ? "每条消息最多 20 种表情回应，请选择已有的表情。"
            : `${reactedByMe ? "取消表情回应" : "表情回应"}失败：${errorText(e)}`,
        );
    } finally {
      setReactionBusy(false);
    }
  }

  async function copy(text: string, success: string) {
    try {
      await copyToClipboard(text);
      toast.success(success);
    } catch {
      toast.error("无法访问剪贴板，请手动选择内容复制。");
    }
  }
  const senderElId = `message-sender-${message.id}`;
  const timeElId = `message-time-${message.id}`;
  return (
    <Fragment>
      {showDate && (
        <div className="date-divider" role="separator" aria-label={date(message.createdAt)}>
          <span>{date(message.createdAt)}</span>
        </div>
      )}
      {showUnreadDivider && (
        <div className="unread-divider" role="separator" aria-label="以下是新消息">
          <span>以下是新消息</span>
        </div>
      )}
      <article
        id={`message-${message.id}`}
        aria-labelledby={`${senderElId} ${timeElId}`}
        data-seq={message.status ? undefined : message.seq}
        data-own={isOwn ? "true" : undefined}
        tabIndex={isRovingTarget ? 0 : -1}
        {...longPress}
        onFocus={(event) => {
          if (event.currentTarget.contains(event.target as Node)) {
            setFocusedMessageId(message.id);
            setActionMessageId((current) =>
              current && current !== message.id ? "" : current,
            );
          }
        }}
        onKeyDown={(event) => {
          if ((event.target as HTMLElement | null)?.closest('[role="dialog"], [role="alertdialog"]')) return;
          const tag = (event.target as HTMLElement | null)?.tagName;
          if (tag === "INPUT" || tag === "TEXTAREA") return;
          if (
            (event.key === "ArrowUp" || event.key === "ArrowDown") &&
            !event.shiftKey &&
            !event.altKey &&
            !event.metaKey &&
            !event.ctrlKey
          ) {
            event.preventDefault();
            const next = event.key === "ArrowUp" ? previousId : nextId;
            if (next) {
              setActionMessageId("");
              setFocusedMessageId(next);
              focusMessage(next);
            }
            return;
          }
          if (
            event.key === "Enter" &&
            event.target === event.currentTarget &&
            !message.retractedAt &&
            !message.status &&
            editing?.id !== message.id
          ) {
            event.preventDefault();
            setActionMessageId((current) =>
              current === message.id ? "" : message.id,
            );
            return;
          }
          if (event.key === "Escape") {
            event.preventDefault();
            event.stopPropagation();
            setPickerOpen(false);
            setOverflowOpen(false);
            setActionMessageId("");
            inputRef.current?.focus();
          }
        }}
        className={`message ${highlighted ? "located" : ""} ${compact ? "compact" : ""} ${relevantToMe ? "relevant-to-me" : ""} ${message.status || ""} ${message.retractedAt ? "retracted" : ""} ${actionsOpen || pickerOpen || overflowOpen ? "actions-open" : ""} ${sheetOpen ? "sheet-open" : ""} ${selectMode ? "selecting" : ""} ${isSelected ? "is-selected" : ""}`}
        onClick={(event) => {
          if (!selectMode || !selectable) return;
          if ((event.target as HTMLElement | null)?.closest("a, button:not(:disabled), input, textarea")) return;
          onToggleSelect?.(message);
        }}
      >
        {selectMode && (
          <button
            type="button"
            role="checkbox"
            aria-checked={isSelected}
            aria-label={isSelected ? `取消选择 ${message.senderName} 的消息` : `选择 ${message.senderName} 的消息`}
            disabled={!selectable}
            className={`message-select-box${isSelected ? " checked" : ""}`}
            onClick={(event) => {
              event.stopPropagation();
              onToggleSelect?.(message);
            }}
          >
            {isSelected && <Check size={ICON.xs} aria-hidden="true" />}
          </button>
        )}
        <div className="message-avatar">
          {!compact ? (
            message.senderKind === "agent" ? (
              <AgentAvatar seed={message.senderId} />
            ) : (
              <button
                type="button"
                className="avatar-trigger-btn"
                aria-label={`查看 ${message.senderName} 的资料`}
                onClick={() => setProfileOpen(true)}
              >
                <Avatar
                  name={message.senderName}
                  seed={message.senderId}
                  avatarUrl={senderAvatarUrl}
                />
              </button>
            )
          ) : (
            <time
              id={timeElId}
              className="compact-time"
              dateTime={message.createdAt}
              title={formatDateTime(message.createdAt, "full")}
            >
              {time(message.createdAt)}
            </time>
          )}
        </div>
        <div className="message-content">
          {!compact ? (
            <div className="message-meta">
              <b id={senderElId}>
                {message.senderKind === "agent" ? (
                  message.senderName
                ) : (
                  <button
                    type="button"
                    className="sender-name-btn"
                    onClick={() => setProfileOpen(true)}
                  >
                    {message.senderName}
                  </button>
                )}
              </b>
              {message.senderKind === "human" && (
                <UserStatusBadge status={senderMember?.status} compact />
              )}
              {message.senderKind === "agent" && (
                <AgentBadge ownerName={agentOwnerName} compact={!showOwner} />
              )}
              {isOwn && <span className="you-label">你</span>}
              <time
                id={timeElId}
                dateTime={message.createdAt}
                title={formatDateTime(message.createdAt, "full")}
              >
                {time(message.createdAt)}
              </time>
              <MessageCollaborationIndicators
                isPinned={isPinned}
                isSaved={isSaved}
              />
              {repliedToMe && (
                <BadgePill tone="brand">
                  <CornerUpLeft size={ICON.xs} aria-hidden="true" />
                  回复你
                </BadgePill>
              )}
            </div>
          ) : (
            <>
              <span id={senderElId} className="sr-only">
                {message.senderName}
              </span>
              {(isPinned || isSaved || repliedToMe) && (
                <div className="message-meta">
                  <MessageCollaborationIndicators
                    isPinned={isPinned}
                    isSaved={isSaved}
                  />
                  {repliedToMe && (
                    <BadgePill tone="brand">
                      <CornerUpLeft size={ICON.xs} aria-hidden="true" />
                      回复你
                    </BadgePill>
                  )}
                </div>
              )}
            </>
          )}
          {!message.retractedAt && message.forwarded && (
            <ForwardedMessageCard
              forwarded={message.forwarded}
              conversationId={conversationId}
              workspaceId={workspaceId}
              userId={userId}
              onLocateMessage={(mid) => void locate(mid)}
            />
          )}
          {!message.retractedAt && message.forwardedBundle && (
            <ForwardedBundleCard
              conversationId={conversationId}
              messageId={message.id}
              bundle={message.forwardedBundle}
              userId={userId}
              disabled={selectMode}
            />
          )}
          {message.replyToId && (
            <button
              className="message-reply"
              onClick={() => void locate(message.replyToId!)}
            >
              <CornerUpLeft size={ICON.xs} />
              <b>{target?.senderName || "较早的消息"}</b>
              <span>
                {target?.retractedAt
                  ? "消息已撤回"
                  : messagePreviewText(target, "引用了一条较早的消息")}
              </span>
            </button>
          )}
          {isEditingMessage ? (
            <form className="edit-message" onSubmit={onEditSubmit}>
              <MentionInput
                inputRef={editInputRef}
                value={editBody}
                mentions={editMentions}
                onChange={(value, mentions) => {
                  setEditBody(value);
                  setEditMentions(mentions);
                }}
                members={mentionMembers}
                enabled={mentionsEnabled}
                allowBroadcastMentions={allowBroadcastMentions}
                allowHereMention={allowHereMention}
                currentUserId={userId}
                required={!editing.attachments?.length}
                aria-label="编辑消息内容"
                onKeyDown={(e) => {
                  if (e.key === "Escape") {
                    setEditing(null);
                    inputRef.current?.focus();
                  } else if (e.key === "Enter" && prefersEnterToSend(e)) {
                    e.preventDefault();
                    e.currentTarget.form?.requestSubmit();
                  }
                }}
              />
              <Notice kind="error">{actionError}</Notice>
              <div>
                <span>修改后会显示「已编辑」</span>
                <Button
                  type="button"
                  variant="secondary"
                  size="sm"
                  onClick={() => setEditing(null)}
                >
                  取消
                </Button>
                <Button
                  type="submit"
                  size="sm"
                  busy={actionBusy}
                  disabled={!editBody.trim() && !editing.attachments?.length}
                >
                  保存修改
                </Button>
              </div>
            </form>
          ) : (
            <CollapsibleMessageBody
              contentKey={`${message.retractedAt ? "retracted" : message.body}\u0000${message.editedAt || ""}`}
            >
              {message.retractedAt ? (
                "这条消息已撤回"
              ) : (
                <MessageBody
                  body={message.body}
                  mentions={message.mentions}
                  userId={userId}
                />
              )}
              {message.editedAt && !message.retractedAt && (
                <span className="edited-label">（已编辑）</span>
              )}
            </CollapsibleMessageBody>
          )}
          {!message.retractedAt && !!message.attachments?.length && (
            <MessageAttachments
              conversationId={conversationId}
              attachments={message.attachments}
            />
          )}
          {!message.retractedAt && !!message.stagedAttachments?.length && (
            <StagedMessageAttachments items={message.stagedAttachments} />
          )}
          {!message.retractedAt && !!message.reactions?.length && (
            <ReactionChips
              reactions={message.reactions}
              userId={userId}
              members={allMembers}
              canReact={canReact}
              busy={reactionBusy}
              onToggle={(emoji) => void toggleReaction(emoji)}
            />
          )}
          {!message.retractedAt &&
            !message.status &&
            message.senderId === userId &&
            canViewReceipts && (
              <OwnMessageReadReceipt
                conversationId={conversationId}
                conversationType={conversationType}
                seq={message.seq}
                userId={userId}
                senderReadSeq={senderReadSeq}
                allMembers={allMembers}
                isLatestOwn={isLatestOwn}
              />
            )}
          <MessageSendStatus
            message={message}
            conversationId={conversationId}
            inputRef={inputRef}
          />
        </div>
        {!selectMode &&
          !message.retractedAt &&
          !message.status &&
          editing?.id !== message.id && (
            <Fragment>
              <IconButton
                label={`消息操作：${message.senderName}`}
                className="message-more-button"
                tabIndex={actionTabIndex}
                aria-expanded={actionsOpen || sheetOpen}
                onClick={() => {
                  const preferSheet =
                    typeof window !== "undefined" &&
                    typeof window.matchMedia === "function" &&
                    window.matchMedia("(hover: none), (pointer: coarse), (max-width: 780px)")
                      .matches;
                  if (preferSheet && canOpenSheet) {
                    setActionMessageId("");
                    setSheetOpen(true);
                    return;
                  }
                  setActionMessageId(actionsOpen ? "" : message.id);
                }}
              >
                <MoreHorizontal size={ICON.md} />
              </IconButton>
              <div className="message-actions">
                {canReact && (
                  <div className="reaction-picker-wrap" ref={pickerWrapRef}>
                    <IconButton
                      label="添加表情回应"
                      tabIndex={actionTabIndex}
                      aria-expanded={pickerOpen}
                      aria-haspopup="dialog"
                      disabled={reactionBusy}
                      onClick={() => {
                        setOverflowOpen(false);
                        setPickerOpen((open) => !open);
                      }}
                    >
                      <SmilePlus size={ICON.sm} />
                    </IconButton>
                    {pickerOpen && (
                      <ReactionPicker
                        anchorRef={pickerWrapRef}
                        reactions={message.reactions}
                        userId={userId}
                        onSelect={(emoji) => void toggleReaction(emoji)}
                        onClose={closePicker}
                      />
                    )}
                  </div>
                )}
                <IconButton
                  label={`回复 ${message.senderName}`}
                  tabIndex={actionTabIndex}
                  onClick={() => onReply(message.id)}
                >
                  <CornerUpLeft size={ICON.sm} />
                </IconButton>
                <MessageCollaborationActions
                  conversationId={conversationId}
                  message={message}
                  actionTabIndex={actionTabIndex}
                  isSaved={isSaved}
                  canForward={canForward && Boolean(onForward)}
                  canSave={canSave}
                  onForward={(msg) => onForward?.(msg)}
                />
                <MessageOverflowMenu
                  open={overflowOpen}
                  onOpenChange={(next) => {
                    if (next) setPickerOpen(false);
                    setOverflowOpen(next);
                  }}
                  tabIndex={actionTabIndex}
                  canPin={canPin}
                  isPinned={isPinned}
                  canMarkUnread={canMarkUnread}
                  canMultiSelect={canMultiSelect}
                  hasBody={!!message.body}
                  canEdit={isOwn && canEdit}
                  canRetract={isOwn && canRetract}
                  onTogglePin={() =>
                    void toggleMessagePin(conversationId, message, isPinned)
                  }
                  onMarkUnread={() =>
                    void markMessageAsUnread(conversationId, message)
                  }
                  onMultiSelect={() => onStartSelect?.(message)}
                  onCopyText={() => void copy(message.body, "已复制消息文本")}
                  onCopyLink={() =>
                    void copy(
                      messageLink(workspaceId, conversationId, message.id),
                      "已复制消息链接",
                    )
                  }
                  onEdit={() => startEdit(message)}
                  onRetract={() => onRetractRequest(message)}
                />
              </div>
            </Fragment>
          )}
        {sheetOpen && canOpenSheet && (
          <MessageActionSheet
            conversationId={conversationId}
            message={message}
            userId={userId}
            permissions={{
              canReact,
              canForward: canForward && Boolean(onForward),
              canMultiSelect,
              canPin,
              canSave,
              canMarkUnread,
              canEdit,
              canRetract,
              isPinned,
              isSaved,
              isOwn,
            }}
            onClose={() => setSheetOpen(false)}
            onReact={(emoji) => void toggleReaction(emoji)}
            onReply={() => onReply(message.id)}
            onForward={() => onForward?.(message)}
            onMultiSelect={() => onStartSelect?.(message)}
            onCopyText={() => void copy(message.body, "已复制消息文本")}
            onCopyLink={() =>
              void copy(messageLink(workspaceId, conversationId, message.id), "已复制消息链接")
            }
            onEdit={() => startEdit(message)}
            onRetract={() => onRetractRequest(message)}
          />
        )}
      </article>
      {profileOpen && (
        <UserProfileModal
          member={senderMember || { userId: message.senderId, displayName: message.senderName, kind: "human", role: "member" }}
          isSelf={isOwn}
          onClose={() => setProfileOpen(false)}
        />
      )}
    </Fragment>
  );
});

