import { useEffect, useId, useRef, useState } from "react";
import {
  Archive,
  ArchiveRestore,
  AtSign,
  Bell,
  BellOff,
  Blocks,
  Check,
  Hash,
  Images,
  MessageCircle,
  MoreHorizontal,
  Pencil,
  Pin,
  PinOff,
  Search,
  Trash2,
  Users,
} from "lucide-react";
import { api } from "@teamie/api-client";
import type { Conversation, NotificationLevel } from "@teamie/api-client";
import { errorText } from "../errors";
import { chatStore, effectiveNotificationLevel } from "../store";
import {
  formatPresenceLabel,
  presenceClassName,
  useUserPresence,
} from "../engagement-store";
import { IconButton } from "../ui";
import { ICON } from "../icons";
import { toast } from "../toast";
import { AgentAvailability } from "../agent-ui";
import type { Participant } from "../participants";
import { MobileNavButton } from "../shell/page-header";
import { handleRovingKeys } from "./roving-keys";
import { useConversationOpenAppCount } from "../marketplace/app-tabs-state";
import { toggleConversationPin } from "../workspace-management-modals";

const NOTIFICATION_LEVEL_OPTIONS: ReadonlyArray<{
  value: NotificationLevel;
  label: string;
  description: string;
}> = [
  {
    value: "all",
    label: "全部消息",
    description: "显示全部未读，提醒相关消息",
  },
  {
    value: "mentions",
    label: "相关消息",
    description: "私信、小组、@提及与回复",
  },
  {
    value: "none",
    label: "静音",
    description: "隐藏未读徽标、工作空间红点与桌面通知",
  },
];

function notificationLevelLabel(level: NotificationLevel): string {
  if (level === "mentions") return "相关消息";
  if (level === "none") return "静音";
  return "全部消息";
}

function useCompactHeader() {
  const [compact, setCompact] = useState(() =>
    typeof window !== "undefined" && typeof window.matchMedia === "function"
      ? window.matchMedia("(max-width: 780px)").matches
      : false,
  );
  useEffect(() => {
    if (
      typeof window === "undefined" ||
      typeof window.matchMedia !== "function"
    ) {
      return;
    }
    const mq = window.matchMedia("(max-width: 780px)");
    const update = () => setCompact(mq.matches);
    update();
    mq.addEventListener?.("change", update);
    return () => mq.removeEventListener?.("change", update);
  }, []);
  return compact;
}

export function ConversationHeader({
  conversation,
  name,
  membersOpen,
  galleryOpen = false,
  appsOpen = false,
  openAppsCount,
  onMenu,
  onSearchOpen,
  onGallery,
  onMembers,
  onApps,
  members,
  userId,
  canConfigureNotifications = false,
  presenceEnabled = false,
  canEditMeta = false,
  canManageChannel = false,
  onEditConversation,
  onChannelAction,
}: {
  conversation: Conversation;
  name: string;
  membersOpen: boolean;
  galleryOpen?: boolean;
  appsOpen?: boolean;
  openAppsCount?: number;
  onMenu: () => void;
  onSearchOpen: () => void;
  onGallery?: () => void;
  onMembers: () => void;
  onApps?: () => void;
  members?: Participant[];
  userId?: string;
  canConfigureNotifications?: boolean;
  presenceEnabled?: boolean;
  canEditMeta?: boolean;
  canManageChannel?: boolean;
  onEditConversation?: () => void;
  onChannelAction?: (action: "archive" | "unarchive" | "delete") => void;
}) {
  const compactHeader = useCompactHeader();
  const [notifOpen, setNotifOpen] = useState(false);
  const [moreOpen, setMoreOpen] = useState(false);
  const [notifBusy, setNotifBusy] = useState(false);
  const notifWrapRef = useRef<HTMLDivElement>(null);
  const moreWrapRef = useRef<HTMLDivElement>(null);
  const appsBadgeId = useId();
  const contextOpenAppsCount = useConversationOpenAppCount(conversation.id);
  const runningAppsCount = openAppsCount ?? contextOpenAppsCount;
  const level = effectiveNotificationLevel(conversation);
  const otherMember =
    conversation.type === "direct" && members && userId
      ? members.find(
          (m) =>
            m.userId !== userId && conversation.memberIds.includes(m.userId),
        )
      : undefined;
  const otherHumanId =
    otherMember?.kind === "human" ? otherMember.userId : undefined;
  const peerPresence = useUserPresence(
    otherHumanId,
    !!presenceEnabled && !!otherHumanId,
  );

  useEffect(() => {
    setNotifOpen(false);
    setMoreOpen(false);
  }, [conversation.id, compactHeader]);

  useEffect(() => {
    if (!notifOpen) return;
    const onPointerDown = (event: PointerEvent) => {
      if (
        event.target instanceof Node &&
        !notifWrapRef.current?.contains(event.target)
      ) {
        setNotifOpen(false);
      }
    };
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === "Escape") {
        event.stopPropagation();
        setNotifOpen(false);
        notifWrapRef.current
          ?.querySelector<HTMLElement>("[aria-haspopup]")
          ?.focus({ preventScroll: true });
      }
    };
    // Focus the checked level so arrow keys start from the current choice.
    notifWrapRef.current
      ?.querySelector<HTMLElement>('[role="menuitemradio"][aria-checked="true"]')
      ?.focus({ preventScroll: true });
    document.addEventListener("pointerdown", onPointerDown);
    document.addEventListener("keydown", onKeyDown, true);
    return () => {
      document.removeEventListener("pointerdown", onPointerDown);
      document.removeEventListener("keydown", onKeyDown, true);
    };
  }, [notifOpen]);

  useEffect(() => {
    if (!moreOpen) return;
    const onPointerDown = (event: PointerEvent) => {
      if (
        event.target instanceof Node &&
        !moreWrapRef.current?.contains(event.target)
      ) {
        setMoreOpen(false);
      }
    };
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === "Escape") {
        event.stopPropagation();
        setMoreOpen(false);
        moreWrapRef.current
          ?.querySelector<HTMLElement>("[aria-haspopup]")
          ?.focus({ preventScroll: true });
      }
    };
    const menu = moreWrapRef.current?.querySelector<HTMLElement>(
      ".conversation-header-more-menu",
    );
    const syncMaxHeight = () => {
      if (!menu) return;
      const rect = menu.getBoundingClientRect();
      const viewport = window.visualViewport;
      const viewportBottom = viewport
        ? viewport.offsetTop + viewport.height
        : window.innerHeight;
      if (viewportBottom > 0 && rect.top >= 0) {
        const available = Math.max(120, Math.floor(viewportBottom - rect.top - 12));
        menu.style.maxHeight = `${available}px`;
      }
    };
    syncMaxHeight();
    moreWrapRef.current
      ?.querySelector<HTMLElement>('[role="menuitem"], [role="menuitemradio"]')
      ?.focus({ preventScroll: true });
    window.addEventListener("resize", syncMaxHeight);
    window.visualViewport?.addEventListener("resize", syncMaxHeight);
    window.visualViewport?.addEventListener("scroll", syncMaxHeight);
    document.addEventListener("pointerdown", onPointerDown);
    document.addEventListener("keydown", onKeyDown, true);
    return () => {
      window.removeEventListener("resize", syncMaxHeight);
      window.visualViewport?.removeEventListener("resize", syncMaxHeight);
      window.visualViewport?.removeEventListener("scroll", syncMaxHeight);
      document.removeEventListener("pointerdown", onPointerDown);
      document.removeEventListener("keydown", onKeyDown, true);
    };
  }, [moreOpen]);

  async function selectNotificationLevel(next: NotificationLevel) {
    if (notifBusy) return;
    setNotifOpen(false);
    setMoreOpen(false);
    if (next === level) return;
    const token = chatStore.generation;
    setNotifBusy(true);
    try {
      const result = await api.setNotificationLevel(conversation.id, next);
      if (token === chatStore.generation) {
        chatStore.setNotificationLevel(
          conversation.id,
          result.notificationLevel,
        );
      }
    } catch (e) {
      if (token === chatStore.generation)
        toast.error(`通知设置未保存：${errorText(e)}`);
    } finally {
      setNotifBusy(false);
    }
  }

  const isPinned = Boolean(conversation.pinnedAt);
  const hasManageActions =
    (canEditMeta && !conversation.archivedAt && Boolean(onEditConversation)) ||
    (canManageChannel && Boolean(onChannelAction));
  const managementMenuItems = hasManageActions ? (
    <>
      {canEditMeta && !conversation.archivedAt && onEditConversation && (
        <button
          type="button"
          role="menuitem"
          className="menu-item"
          onClick={() => {
            setMoreOpen(false);
            onEditConversation();
          }}
        >
          <Pencil size={ICON.md} aria-hidden="true" />
          <span>{conversation.type === "channel" ? "编辑频道信息" : "编辑小组信息"}</span>
        </button>
      )}
      {canManageChannel && onChannelAction && (
        <>
          <button
            type="button"
            role="menuitem"
            className="menu-item"
            onClick={() => {
              setMoreOpen(false);
              onChannelAction(conversation.archivedAt ? "unarchive" : "archive");
            }}
          >
            {conversation.archivedAt ? (
              <ArchiveRestore size={ICON.md} aria-hidden="true" />
            ) : (
              <Archive size={ICON.md} aria-hidden="true" />
            )}
            <span>{conversation.archivedAt ? "取消归档" : "归档频道"}</span>
          </button>
          <button
            type="button"
            role="menuitem"
            className="menu-item danger"
            onClick={() => {
              setMoreOpen(false);
              onChannelAction("delete");
            }}
          >
            <Trash2 size={ICON.md} aria-hidden="true" />
            <span>删除频道</span>
          </button>
        </>
      )}
    </>
  ) : null;

  return (
    <header className="conversation-header">
      <MobileNavButton onClick={onMenu} />
      <span className="conversation-symbol">
        {conversation.type === "channel" ? (
          conversation.archivedAt ? <Archive size={ICON.lg} /> : <Hash size={ICON.xl} />
        ) : conversation.type === "group" ? (
          <Users size={ICON.lg} />
        ) : (
          <MessageCircle size={ICON.lg} />
        )}
      </span>
      <div>
        <h1>{name}</h1>
        <span
          className={`conversation-header-meta${conversation.topic ? " has-topic" : ""}${conversation.archivedAt ? " is-archived" : ""}`}
        >
          <span className="conversation-header-kind">
            {conversation.type === "channel"
              ? "频道"
              : conversation.type === "direct"
                ? "私信"
                : "小组对话"}
          </span>
          {conversation.archivedAt && (
            <span className="conversation-archived-pill">已归档</span>
          )}
          {conversation.topic && (
            <>
              <span
                className="header-presence-sep conversation-header-topic-sep"
                aria-hidden="true"
              >
                ·
              </span>
              <span className="conversation-header-topic" title={conversation.topic}>
                {conversation.topic}
              </span>
            </>
          )}
          {presenceEnabled && otherHumanId && (
            <>
              <span className="header-presence-sep" aria-hidden="true">
                ·
              </span>
              <span
                className={`header-presence ${presenceClassName(peerPresence)}`}
              >
                <i
                  className={`presence-dot ${presenceClassName(peerPresence)}`}
                  aria-hidden="true"
                />
                <span className="sr-only">对方状态：</span>
                {formatPresenceLabel(peerPresence)}
              </span>
            </>
          )}
          {otherMember?.kind === "agent" && (
            <AgentAvailability enabled={otherMember.agentEnabled} />
          )}
        </span>
      </div>
      <div className="conversation-header-actions">
        {compactHeader ? (
          <>
            <IconButton
              label="搜索会话"
              onClick={onSearchOpen}
              aria-haspopup="dialog"
            >
              <Search size={ICON.lg} />
            </IconButton>
            <div className="conversation-header-more" ref={moreWrapRef}>
              <IconButton
                label="更多会话操作"
                className={
                  runningAppsCount > 0 || level !== "all"
                    ? "is-customized"
                    : undefined
                }
                aria-haspopup="menu"
                aria-expanded={moreOpen}
                aria-describedby={runningAppsCount > 0 ? appsBadgeId : undefined}
                onClick={() => setMoreOpen((open) => !open)}
              >
                <MoreHorizontal size={ICON.lg} />
                {runningAppsCount > 0 && (
                  <span className="mp-running-badge" aria-hidden="true">
                    {runningAppsCount}
                  </span>
                )}
              </IconButton>
              {runningAppsCount > 0 && (
                <span id={appsBadgeId} className="sr-only">
                  {`已打开 ${runningAppsCount} 个应用标签页`}
                </span>
              )}
              {moreOpen && (
                <div
                  className="menu conversation-header-more-menu"
                  role="menu"
                  aria-label="更多会话操作"
                  tabIndex={-1}
                  onKeyDown={(event) => {
                    handleRovingKeys(
                      event,
                      '[role="menuitem"], [role="menuitemradio"]',
                    );
                  }}
                >
                  <button
                    type="button"
                    role="menuitem"
                    className={`menu-item${membersOpen ? " active" : ""}`}
                    onClick={() => {
                      setMoreOpen(false);
                      onMembers();
                    }}
                  >
                    <Users size={ICON.md} aria-hidden="true" />
                    <span>查看会话成员</span>
                  </button>
                  {onGallery && (
                    <button
                      type="button"
                      role="menuitem"
                      className={`menu-item${galleryOpen ? " active" : ""}`}
                      onClick={() => {
                        setMoreOpen(false);
                        onGallery();
                      }}
                    >
                      <Images size={ICON.md} aria-hidden="true" />
                      <span>媒体与文件</span>
                    </button>
                  )}
                  {conversation.type === "group" && onApps && (
                    <button
                      type="button"
                      role="menuitem"
                      className={`menu-item${appsOpen ? " active" : ""}`}
                      onClick={() => {
                        setMoreOpen(false);
                        onApps();
                      }}
                    >
                      <Blocks size={ICON.md} aria-hidden="true" />
                      <span>小组应用</span>
                      {runningAppsCount > 0 && (
                        <span className="header-menu-badge">
                          {runningAppsCount}
                        </span>
                      )}
                    </button>
                  )}
                  <button
                    type="button"
                    role="menuitem"
                    className={`menu-item${isPinned ? " active" : ""}`}
                    onClick={() => {
                      setMoreOpen(false);
                      void toggleConversationPin(conversation);
                    }}
                  >
                    {isPinned ? <PinOff size={ICON.md} aria-hidden="true" /> : <Pin size={ICON.md} aria-hidden="true" />}
                    <span>{isPinned ? "取消置顶对话" : "置顶对话"}</span>
                  </button>
                  {managementMenuItems && (
                    <>
                      <div className="header-menu-divider" role="separator" />
                      {managementMenuItems}
                    </>
                  )}
                  {canConfigureNotifications ? (
                    <>
                      <div className="header-menu-divider" role="separator" />
                      <div className="header-menu-section-label">通知设置</div>
                      {NOTIFICATION_LEVEL_OPTIONS.map((option) => {
                        const active = level === option.value;
                        return (
                          <button
                            key={option.value}
                            type="button"
                            role="menuitemradio"
                            aria-checked={active}
                            disabled={notifBusy}
                            className={`menu-item notification-level-option ${active ? "active" : ""}`.trim()}
                            onClick={() =>
                              void selectNotificationLevel(option.value)
                            }
                          >
                            <div className="notification-level-option-text">
                              <b>{option.label}</b>
                              <span>{option.description}</span>
                            </div>
                            {active && (
                              <Check size={ICON.sm} aria-hidden="true" />
                            )}
                          </button>
                        );
                      })}
                    </>
                  ) : level !== "all" ? (
                    <>
                      <div className="header-menu-divider" role="separator" />
                      <div className="header-menu-readonly">
                        {level === "none" ? (
                          <BellOff size={ICON.sm} aria-hidden="true" />
                        ) : (
                          <AtSign size={ICON.sm} aria-hidden="true" />
                        )}
                        <span>会话通知：{notificationLevelLabel(level)}</span>
                      </div>
                    </>
                  ) : null}
                </div>
              )}
            </div>
          </>
        ) : (
          <>
            {canConfigureNotifications ? (
              <div className="notification-level-control" ref={notifWrapRef}>
                <IconButton
                  label={`会话通知设置（当前：${notificationLevelLabel(level)}）`}
                  className={level !== "all" ? "is-customized" : undefined}
                  aria-haspopup="menu"
                  aria-expanded={notifOpen}
                  disabled={notifBusy}
                  onClick={() => setNotifOpen((open) => !open)}
                >
                  {level === "none" ? (
                    <BellOff size={ICON.lg} />
                  ) : level === "mentions" ? (
                    <AtSign size={ICON.lg} />
                  ) : (
                    <Bell size={ICON.lg} />
                  )}
                </IconButton>
                {notifOpen && (
                  <div
                    className="menu notification-level-menu"
                    role="menu"
                    aria-label="会话通知级别"
                    tabIndex={-1}
                    onKeyDown={(event) => {
                      handleRovingKeys(event, '[role="menuitemradio"]');
                    }}
                  >
                    {NOTIFICATION_LEVEL_OPTIONS.map((option) => {
                      const active = level === option.value;
                      return (
                        <button
                          key={option.value}
                          type="button"
                          role="menuitemradio"
                          aria-checked={active}
                          className={`menu-item notification-level-option ${active ? "active" : ""}`.trim()}
                          onClick={() =>
                            void selectNotificationLevel(option.value)
                          }
                        >
                          <div className="notification-level-option-text">
                            <b>{option.label}</b>
                            <span>{option.description}</span>
                          </div>
                          {active && <Check size={ICON.sm} aria-hidden="true" />}
                        </button>
                      );
                    })}
                  </div>
                )}
              </div>
            ) : level !== "all" ? (
              <span
                className="notification-level-readonly"
                role="img"
                title={`会话通知：${notificationLevelLabel(level)}`}
                aria-label={`会话通知：${notificationLevelLabel(level)}`}
              >
                {level === "none" ? (
                  <BellOff size={ICON.sm} aria-hidden="true" />
                ) : (
                  <AtSign size={ICON.sm} aria-hidden="true" />
                )}
              </span>
            ) : null}
            <IconButton
              label={isPinned ? "取消置顶对话" : "置顶对话"}
              className={isPinned ? "is-customized" : undefined}
              aria-pressed={isPinned}
              onClick={() => void toggleConversationPin(conversation)}
            >
              {isPinned ? <PinOff size={ICON.lg} /> : <Pin size={ICON.lg} />}
            </IconButton>
            <IconButton
              label="搜索会话"
              onClick={onSearchOpen}
              aria-haspopup="dialog"
            >
              <Search size={ICON.lg} />
            </IconButton>
            {onGallery && (
              <IconButton
                label="媒体与文件"
                onClick={onGallery}
                aria-expanded={galleryOpen}
              >
                <Images size={ICON.lg} />
              </IconButton>
            )}
            {conversation.type === "group" && onApps && (
              <>
                <IconButton
                  label="小组应用"
                  className={`mp-apps-trigger${runningAppsCount > 0 ? " has-running-apps" : ""}`}
                  onClick={onApps}
                  aria-expanded={appsOpen}
                  aria-describedby={runningAppsCount > 0 ? appsBadgeId : undefined}
                >
                  <Blocks size={ICON.lg} />
                  {runningAppsCount > 0 && (
                    <span className="mp-running-badge" aria-hidden="true">
                      {runningAppsCount}
                    </span>
                  )}
                </IconButton>
                {runningAppsCount > 0 && (
                  <span id={appsBadgeId} className="sr-only">
                    {`已打开 ${runningAppsCount} 个应用标签页`}
                  </span>
                )}
              </>
            )}
            <IconButton
              label="查看会话成员"
              onClick={onMembers}
              aria-expanded={membersOpen}
            >
              <Users size={ICON.lg} />
            </IconButton>
            {managementMenuItems && (
              <div className="conversation-header-more" ref={moreWrapRef}>
                <IconButton
                  label="会话管理"
                  aria-haspopup="menu"
                  aria-expanded={moreOpen}
                  onClick={() => setMoreOpen((open) => !open)}
                >
                  <MoreHorizontal size={ICON.lg} />
                </IconButton>
                {moreOpen && (
                  <div
                    className="menu conversation-header-more-menu"
                    role="menu"
                    aria-label="会话管理"
                    tabIndex={-1}
                    onKeyDown={(event) => {
                      handleRovingKeys(event, '[role="menuitem"]');
                    }}
                  >
                    {managementMenuItems}
                  </div>
                )}
              </div>
            )}
          </>
        )}
      </div>
    </header>
  );
}
