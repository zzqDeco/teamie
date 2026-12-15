import { useCallback, useEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { LoaderCircle, MessagesSquare, Paperclip } from "lucide-react";
import { api } from "@teamie/api-client";
import type {
  Attachment,
  ForwardedBundleItem,
  ForwardedBundleSummary,
} from "@teamie/api-client";
import { AgentAvatar, AgentBadge } from "../agent-ui";
import { MessageAttachments } from "../attachments";
import { errorText } from "../errors";
import { formatDateTime } from "../format-datetime";
import { ICON } from "../icons";
import { MessageBody } from "../markdown";
import { Avatar, Button, Modal, Notice } from "../ui";
import { ForwardedMessageCard } from "./collaboration-ui";

const BUNDLE_PAGE_SIZE = 50;

function LazyBundleAttachments({
  conversationId,
  attachments,
  scrollRoot,
}: {
  conversationId: string;
  attachments: Attachment[];
  scrollRoot: HTMLElement | null;
}) {
  const hostRef = useRef<HTMLDivElement>(null);
  const [visible, setVisible] = useState(
    () => typeof IntersectionObserver !== "function",
  );

  useEffect(() => {
    if (visible) return;
    const node = hostRef.current;
    if (!node || typeof IntersectionObserver !== "function") {
      setVisible(true);
      return;
    }
    const observer = new IntersectionObserver(
      (entries) => {
        if (entries.some((entry) => entry.isIntersecting)) {
          setVisible(true);
          observer.disconnect();
        }
      },
      { root: scrollRoot, rootMargin: "120px 0px" },
    );
    observer.observe(node);
    return () => observer.disconnect();
  }, [visible, scrollRoot]);

  if (!attachments.length) return null;
  return (
    <div ref={hostRef} className="forwarded-bundle-attachments">
      {visible ? (
        <MessageAttachments
          conversationId={conversationId}
          attachments={attachments}
        />
      ) : (
        <button
          type="button"
          className="forwarded-bundle-att-placeholder"
          onClick={() => setVisible(true)}
        >
          <Paperclip size={ICON.xs} aria-hidden="true" />
          <span>
            {attachments.length} 个附件（
            {attachments
              .slice(0, 2)
              .map((a) => a.filename)
              .join("、")}
            {attachments.length > 2 ? "…" : ""}）· 点击或滚动加载
          </span>
        </button>
      )}
    </div>
  );
}

export function ForwardedBundleModal({
  conversationId,
  messageId,
  initialSummary,
  userId,
  onClose,
}: {
  conversationId: string;
  messageId: string;
  initialSummary: ForwardedBundleSummary;
  userId: string;
  onClose: () => void;
}) {
  const [summary, setSummary] = useState<ForwardedBundleSummary>(initialSummary);
  const [items, setItems] = useState<ForwardedBundleItem[]>([]);
  const [hasMore, setHasMore] = useState(false);
  const [nextAfterIndex, setNextAfterIndex] = useState(-1);
  const [loading, setLoading] = useState(true);
  const [loadingMore, setLoadingMore] = useState(false);
  const [error, setError] = useState("");
  const [scrollRoot, setScrollRoot] = useState<HTMLDivElement | null>(null);
  const sentinelRef = useRef<HTMLDivElement>(null);
  const abortRef = useRef<AbortController | null>(null);
  const loadingMoreRef = useRef(false);

  const fetchPage = useCallback(
    async (afterIndex: number, append: boolean) => {
      abortRef.current?.abort();
      const ctrl = new AbortController();
      abortRef.current = ctrl;
      if (append) {
        loadingMoreRef.current = true;
        setLoadingMore(true);
      } else {
        setLoading(true);
      }
      setError("");
      try {
        const page = await api.listForwardedBundleItems(
          conversationId,
          messageId,
          { afterIndex, limit: BUNDLE_PAGE_SIZE },
          ctrl.signal,
        );
        if (ctrl.signal.aborted) return;
        setSummary(page.summary);
        setItems((prev) => {
          if (!append) return page.items;
          const seen = new Set(prev.map((item) => item.itemIndex));
          const merged = [...prev];
          for (const item of page.items) {
            if (!seen.has(item.itemIndex)) merged.push(item);
          }
          return merged;
        });
        setHasMore(page.hasMore);
        setNextAfterIndex(
          page.nextAfterIndex ??
            (page.items.length
              ? page.items[page.items.length - 1].itemIndex
              : afterIndex),
        );
      } catch (e) {
        if (ctrl.signal.aborted) return;
        setError(errorText(e));
      } finally {
        if (!ctrl.signal.aborted) {
          if (append) {
            loadingMoreRef.current = false;
            setLoadingMore(false);
          } else {
            setLoading(false);
          }
        }
      }
    },
    [conversationId, messageId],
  );

  useEffect(() => {
    void fetchPage(-1, false);
    return () => {
      abortRef.current?.abort();
    };
  }, [fetchPage]);

  useEffect(() => {
    if (!hasMore || loading || loadingMore || error) return;
    const sentinel = sentinelRef.current;
    if (!sentinel || typeof IntersectionObserver !== "function") return;
    const observer = new IntersectionObserver(
      (entries) => {
        if (
          entries.some((entry) => entry.isIntersecting) &&
          !loadingMoreRef.current
        ) {
          void fetchPage(nextAfterIndex, true);
        }
      },
      { root: scrollRoot, rootMargin: "160px 0px" },
    );
    observer.observe(sentinel);
    return () => observer.disconnect();
  }, [hasMore, loading, loadingMore, error, nextAfterIndex, scrollRoot, fetchPage]);

  const subtitle = `共 ${summary.itemCount} 条消息${
    summary.attachmentCount ? ` · ${summary.attachmentCount} 个附件` : ""
  }`;

  return createPortal(
    <Modal
      title={summary.title}
      subtitle={subtitle}
      onClose={onClose}
      className="forwarded-bundle-modal"
    >
      <div
        ref={setScrollRoot}
        className="forwarded-bundle-scroll"
        aria-busy={loading || loadingMore || undefined}
      >
        {loading && !items.length && (
          <div className="forwarded-bundle-loading" role="status">
            <LoaderCircle size={ICON.md} className="spin" aria-hidden="true" />
            <span>正在加载聊天记录…</span>
          </div>
        )}
        {error && (
          <div className="forwarded-bundle-error">
            <Notice kind="error">{error}</Notice>
            <Button
              type="button"
              variant="secondary"
              size="sm"
              onClick={() =>
                void fetchPage(items.length ? nextAfterIndex : -1, items.length > 0)
              }
            >
              重试
            </Button>
          </div>
        )}
        {items.length > 0 && (
          <ol className="forwarded-bundle-list" aria-label={summary.title}>
            {items.map((item) => (
              <li key={item.itemIndex} className="forwarded-bundle-item">
                <div className="forwarded-bundle-item-avatar">
                  {item.senderKind === "agent" ? (
                    <AgentAvatar size="small" seed={item.senderId} />
                  ) : (
                    <Avatar
                      size="small"
                      name={item.senderName}
                      seed={item.senderId}
                    />
                  )}
                </div>
                <div className="forwarded-bundle-item-body">
                  <div className="forwarded-bundle-item-meta">
                    <b>{item.senderName}</b>
                    {item.senderKind === "agent" && <AgentBadge compact />}
                    <time
                      dateTime={item.createdAt}
                      title={formatDateTime(item.createdAt, "full")}
                    >
                      {formatDateTime(item.createdAt, "datetime")}
                    </time>
                  </div>
                  {item.body && (
                    <div className="forwarded-bundle-item-text">
                      <MessageBody
                        body={item.body}
                        mentions={item.mentions}
                        userId={userId}
                      />
                    </div>
                  )}
                  {!!item.attachments?.length && (
                    <LazyBundleAttachments
                      conversationId={conversationId}
                      attachments={item.attachments}
                      scrollRoot={scrollRoot}
                    />
                  )}
                  {item.forwarded && (
                    <ForwardedMessageCard
                      forwarded={item.forwarded}
                      conversationId={conversationId}
                      userId={userId}
                    />
                  )}
                  {item.forwardedBundle && (
                    <div className="forwarded-bundle-nested">
                      <MessagesSquare size={ICON.xs} aria-hidden="true" />
                      <span>
                        [聊天记录] {item.forwardedBundle.title}（共{" "}
                        {item.forwardedBundle.itemCount} 条）
                      </span>
                    </div>
                  )}
                </div>
              </li>
            ))}
          </ol>
        )}
        <div ref={sentinelRef} className="forwarded-bundle-sentinel" aria-hidden="true" />
        {hasMore && (
          <div className="forwarded-bundle-more">
            <Button
              type="button"
              variant="secondary"
              size="sm"
              busy={loadingMore}
              disabled={loading || loadingMore}
              onClick={() => void fetchPage(nextAfterIndex, true)}
            >
              加载更多（已加载 {items.length} / {summary.itemCount} 条）
            </Button>
          </div>
        )}
      </div>
    </Modal>,
    document.body,
  );
}
