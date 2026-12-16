import { useState } from "react";
import { MessagesSquare, Paperclip } from "lucide-react";
import type { ForwardedBundleSummary } from "@teamie/api-client";
import { ICON } from "../icons";
import { ForwardedBundleModal } from "./forwarded-bundle-modal";

export function ForwardedBundleCard({
  conversationId,
  messageId,
  bundle,
  userId,
  disabled = false,
}: {
  conversationId: string;
  messageId: string;
  bundle: ForwardedBundleSummary;
  userId: string;
  disabled?: boolean;
}) {
  const [open, setOpen] = useState(false);

  return (
    <div className="forwarded-bundle-card" data-testid="forwarded-bundle-card">
      <button
        type="button"
        className="forwarded-bundle-trigger"
        disabled={disabled}
        aria-label={`查看聊天记录：${bundle.title}，共 ${bundle.itemCount} 条`}
        onClick={(event) => {
          event.stopPropagation();
          setOpen(true);
        }}
      >
        <div className="forwarded-bundle-head">
          <MessagesSquare size={ICON.xs} aria-hidden="true" />
          <b className="forwarded-bundle-title">{bundle.title}</b>
        </div>
        {bundle.preview.length > 0 && (
          <ul className="forwarded-bundle-preview">
            {bundle.preview.slice(0, 4).map((row, idx) => (
              <li key={`${idx}:${row.senderName}`}>
                <span className="forwarded-bundle-preview-sender">
                  {row.senderName}：
                </span>
                <span className="forwarded-bundle-preview-text">
                  {row.preview}
                </span>
              </li>
            ))}
          </ul>
        )}
        <div className="forwarded-bundle-foot">
          <span>聊天记录 · 共 {bundle.itemCount} 条</span>
          {Boolean(bundle.attachmentCount && bundle.attachmentCount > 0) && (
            <span className="forwarded-bundle-att-count">
              <Paperclip size={ICON.xs} aria-hidden="true" />
              {bundle.attachmentCount} 个附件
            </span>
          )}
          <span className="forwarded-bundle-open-hint">查看详情</span>
        </div>
      </button>
      {open && (
        <ForwardedBundleModal
          conversationId={conversationId}
          messageId={messageId}
          initialSummary={bundle}
          userId={userId}
          onClose={() => setOpen(false)}
        />
      )}
    </div>
  );
}
