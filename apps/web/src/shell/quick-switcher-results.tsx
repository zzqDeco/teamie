import {
  AtSign,
  Bell,
  Blocks,
  Bookmark,
  Bot,
  Building2,
  Code2,
  Hash,
  Keyboard,
  MessageCircle,
  Settings,
  ShieldCheck,
  Users,
} from "lucide-react";
import type { LucideIcon } from "lucide-react";
import type { Conversation } from "@teamie/api-client";
import { ICON } from "../icons";
import type { ConversationUnreadSummary } from "../notification-model";
import { Modal } from "../ui";
import { UnreadBadge } from "../unread-badge";
import type { QuickGroup, QuickItem } from "./quick-switcher-items";

const PAGE_ICONS: Record<string, LucideIcon> = {
  members: Users,
  apps: Blocks,
  attention: AtSign,
  saved: Bookmark,
  agents: Bot,
  settings: Settings,
  developers: Code2,
  shortcuts: Keyboard,
};

function QuickItemIcon({ item }: { item: QuickItem }) {
  const Icon =
    item.kind === "channel"
      ? Hash
      : item.kind === "group"
        ? Users
        : item.kind === "direct"
          ? MessageCircle
          : item.kind === "workspace"
            ? Building2
            : PAGE_ICONS[item.page || ""] ||
              (item.page?.startsWith("admin") ? ShieldCheck : Bell);
  return <Icon size={ICON.sm} />;
}

/**
 * Renders jump/navigation source groups directly as `li[role=presentation]`
 * children of the shared `#quick-switcher-listbox`. Each `li[role=option]`
 * handles its own click with no nested interactive controls.
 */
export function UnifiedSearchJumpGroups({
  groups,
  activeItemId,
  setActiveId,
  onSelect,
  summaryOf,
}: {
  groups: QuickGroup[];
  activeItemId?: string;
  setActiveId: (id: string) => void;
  onSelect: (path: string) => void;
  summaryOf: (conversation: Conversation) => ConversationUnreadSummary;
}) {
  const renderOption = (item: QuickItem) => {
    const selected = item.id === activeItemId;
    return (
      <li
        key={item.id}
        id={`quick-switcher-opt-${item.id}`}
        role="option"
        aria-selected={selected}
        className={`quick-switcher-option ${selected ? "selected" : ""}`}
        onMouseMove={() => {
          if (!selected) setActiveId(item.id);
        }}
        onClick={() => onSelect(item.path)}
        onKeyDown={(event) => {
          if (event.key === "Enter" || event.key === " ") {
            event.preventDefault();
            onSelect(item.path);
          }
        }}
      >
        <span className={`quick-switcher-icon ${item.kind}`} aria-hidden="true">
          <QuickItemIcon item={item} />
        </span>
        <span className="quick-switcher-text">
          <b>{item.label}</b>
          <small>{item.subtitle}</small>
        </span>
        {item.conversation && (
          <UnreadBadge
            summary={summaryOf(item.conversation)}
            conversationType={item.conversation.type}
            showLevelIcons={false}
            showDot
          />
        )}
      </li>
    );
  };

  return (
    <>
      {groups.map((group) =>
        group.label ? (
          <li
            key={group.id}
            role="presentation"
            className="quick-switcher-group"
          >
            <div
              className="quick-switcher-group-header"
              id={`quick-switcher-group-${group.id}`}
            >
              {group.label}
            </div>
            <ul
              className="quick-switcher-group-items"
              role="group"
              aria-labelledby={`quick-switcher-group-${group.id}`}
            >
              {group.items.map(renderOption)}
            </ul>
          </li>
        ) : (
          group.items.map(renderOption)
        ),
      )}
    </>
  );
}

const shortcuts = [
  { keys: ["⌘ / Ctrl", "K"], description: "打开搜索（会话、页面、消息与文件）" },
  { keys: ["⌘ / Ctrl", "Shift", "F"], description: "打开搜索并筛选消息" },
  { keys: ["Alt", "↑ / ↓"], description: "切换到上一个或下一个对话" },
  { keys: ["Alt", "Shift", "↑ / ↓"], description: "跳转到上一个或下一个未读对话" },
  { keys: ["↑"], description: "在空输入框中编辑上一条自己发送的消息" },
  { keys: ["Enter"], description: "发送消息，或在聚焦消息上打开操作菜单" },
  { keys: ["Shift", "Enter"], description: "消息换行" },
  { keys: ["Esc"], description: "关闭弹窗或返回消息输入框" },
];

export function KeyboardShortcutsModal({ onClose }: { onClose: () => void }) {
  return (
    <Modal
      title="键盘快捷键"
      subtitle="使用键盘更快地搜索、切换对话和处理消息"
      onClose={onClose}
    >
      <dl className="shortcuts-list">
        {shortcuts.map((item) => (
          <div key={item.description} className="shortcuts-row">
            <dt>{item.description}</dt>
            <dd>
              {item.keys.map((key) => (
                <kbd key={key}>{key}</kbd>
              ))}
            </dd>
          </div>
        ))}
      </dl>
    </Modal>
  );
}
