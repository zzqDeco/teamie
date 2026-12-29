import { Forward, Hash, MessageCircle, Paperclip, Users } from "lucide-react";
import { userAvatarUrl } from "@teamie/api-client";
import type { GlobalSearchItem } from "@teamie/api-client";
import { AgentAvatar, AgentBadge } from "../agent-ui";
import { ICON } from "../icons";
import { Avatar, Button, date, Notice, time } from "../ui";
import { allMessageAttachments, MultiTermHighlight } from "./search-highlight";
import "../styles/global-search.css";

export type VisibleGlobalSearchHit = {
  optionId: string;
  item: GlobalSearchItem;
  conversationLabel: string;
  path: string;
};

export function UnifiedSearchMessageGroup({
  groupId,
  groupLabel,
  pending,
  filesOnly,
  items,
  terms,
  activeItemId,
  avatarByUserId,
  setActiveId,
  onSelectHit,
}: {
  groupId: string;
  groupLabel: string;
  pending: boolean;
  filesOnly: boolean;
  items: VisibleGlobalSearchHit[];
  terms: string[];
  activeItemId?: string;
  avatarByUserId?: Record<string, string>;
  setActiveId: (id: string) => void;
  onSelectHit: (hit: VisibleGlobalSearchHit) => void;
}) {
  if (!items.length) return null;
  const headingId = `quick-switcher-group-${groupId}`;
  return (
    <li key={groupId} role="presentation" className="quick-switcher-group">
      <div className="quick-switcher-group-header" id={headingId}>
        <span>{groupLabel}</span>
        {pending && <span className="unified-search-group-meta">更新中…</span>}
      </div>
      <ul
        className="quick-switcher-group-items"
        role="group"
        aria-labelledby={headingId}
      >
        {items.map((hit) => {
          const { optionId, item, conversationLabel } = hit;
          const { message, conversation, workspaceName } = item;
          const attachments = allMessageAttachments(message);
          const forwarded = message.forwarded;
          const selected = optionId === activeItemId;
          const bundleAttachCount = message.forwardedBundle?.attachmentCount || 0;
          return (
            <li
              key={message.id}
              id={`quick-switcher-opt-${optionId}`}
              role="option"
              aria-selected={selected}
              className={`global-search-card${selected ? " selected" : ""}`}
              onMouseMove={() => {
                if (!selected) setActiveId(optionId);
              }}
              onClick={() => onSelectHit(hit)}
              onKeyDown={(event) => {
                if (event.key === "Enter" || event.key === " ") {
                  event.preventDefault();
                  onSelectHit(hit);
                }
              }}
            >
              <div className="global-search-card-source">
                <span className="search-source-workspace">{workspaceName}</span>
                <span className="search-source-sep" aria-hidden="true">
                  /
                </span>
                <span className="search-source-conv">
                  {conversation.type === "channel" ? (
                    <Hash size={ICON.xs} aria-hidden="true" />
                  ) : conversation.type === "group" ? (
                    <Users size={ICON.xs} aria-hidden="true" />
                  ) : (
                    <MessageCircle size={ICON.xs} aria-hidden="true" />
                  )}
                  {conversationLabel}
                </span>
                <time dateTime={message.createdAt}>
                  {date(message.createdAt)} {time(message.createdAt)}
                </time>
              </div>

              <div className="global-search-card-row">
                {message.senderKind === "agent" ? (
                  <AgentAvatar size="small" seed={message.senderId} />
                ) : (
                  <Avatar
                    size="small"
                    name={message.senderName}
                    seed={message.senderId}
                    avatarUrl={userAvatarUrl(
                      message.senderId,
                      avatarByUserId?.[message.senderId],
                    )}
                  />
                )}
                <div className="global-search-card-body">
                  <div className="global-search-card-sender">
                    <b>{message.senderName}</b>
                    {message.senderKind === "agent" && <AgentBadge />}
                  </div>
                  {message.body && (
                    <p className="global-search-snippet">
                      <MultiTermHighlight
                        text={message.body}
                        terms={terms}
                        maxLength={200}
                        plain
                      />
                    </p>
                  )}
                  {message.forwardedBundle && (
                    <p className="global-search-forwarded">
                      <Forward size={ICON.xs} aria-hidden="true" />
                      <span>
                        [聊天记录] {message.forwardedBundle.title}
                        {filesOnly && bundleAttachCount > 0
                          ? `（含 ${bundleAttachCount} 个附件）`
                          : `（共 ${message.forwardedBundle.itemCount} 条）`}
                      </span>
                    </p>
                  )}
                  {forwarded && (
                    <p className="global-search-forwarded">
                      <Forward size={ICON.xs} aria-hidden="true" />
                      <span>转发自 {forwarded.senderName}：</span>
                      <MultiTermHighlight
                        text={
                          forwarded.body ||
                          (forwarded.attachments?.length
                            ? `${forwarded.attachments.length} 个附件`
                            : "")
                        }
                        terms={terms}
                        maxLength={160}
                        plain
                      />
                    </p>
                  )}
                  {attachments.length === 0 &&
                    !filesOnly &&
                    bundleAttachCount > 0 && (
                      <div className="global-search-attachments">
                        <Paperclip size={ICON.xs} aria-hidden="true" />
                        <span>{bundleAttachCount} 个附件（聊天记录内）</span>
                      </div>
                    )}
                  {attachments.length > 0 && (
                    <div className="global-search-attachments">
                      <Paperclip size={ICON.xs} aria-hidden="true" />
                      <span>{attachments.length} 个附件</span>
                      {attachments.slice(0, 3).map((att) => (
                        <span key={att.id} className="global-search-file-pill">
                          <MultiTermHighlight
                            text={att.filename}
                            terms={terms}
                          />
                        </span>
                      ))}
                      {attachments.length > 3 && (
                        <span className="global-search-file-more">
                          +{attachments.length - 3}
                        </span>
                      )}
                    </div>
                  )}
                </div>
              </div>
            </li>
          );
        })}
      </ul>
    </li>
  );
}

export function UnifiedSearchMessageFooter({
  pending,
  error,
  hasMore,
  loadingMore,
  hasHits,
  hasOtherSourceHits,
  filesOnly,
  onLoadMore,
  onRetry,
}: {
  pending: boolean;
  error: string;
  hasMore: boolean;
  loadingMore: boolean;
  hasHits: boolean;
  hasOtherSourceHits: boolean;
  filesOnly: boolean;
  onLoadMore: () => void;
  onRetry: () => void;
}) {
  if (pending && !hasHits) {
    return (
      <div className="quick-switcher-empty" role="status">
        {filesOnly ? "正在检索文件…" : "正在检索消息…"}
      </div>
    );
  }
  if (error && !hasHits && !hasMore) {
    return (
      <div className="global-search-error">
        <Notice kind="error">{error}</Notice>
        <Button type="button" variant="secondary" onClick={onRetry}>
          重试
        </Button>
      </div>
    );
  }
  if (!hasHits) {
    if (hasOtherSourceHits && !hasMore) return null;
    return (
      <>
        <div className="quick-switcher-empty" role="status">
          {hasMore
            ? "当前页匹配消息已被撤回或变更，可继续加载更早结果"
            : filesOnly
              ? "没有找到匹配的文件"
              : "没有找到匹配的消息"}
        </div>
        {error && <Notice kind="error">{error}</Notice>}
        {hasMore && (
          <Button
            type="button"
            variant="secondary"
            className="global-search-more"
            busy={loadingMore}
            onClick={onLoadMore}
          >
            加载更多
          </Button>
        )}
      </>
    );
  }
  return (
    <>
      {error && <Notice kind="error">{error}</Notice>}
      {hasMore && (
        <Button
          type="button"
          variant="secondary"
          className="global-search-more"
          busy={loadingMore}
          onClick={onLoadMore}
        >
          加载更多
        </Button>
      )}
    </>
  );
}
