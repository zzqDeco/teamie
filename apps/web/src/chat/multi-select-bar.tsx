import { useState } from "react";
import { Bookmark, CornerUpRight, MessagesSquare, X } from "lucide-react";
import { api } from "@teamie/api-client";
import type { Message } from "@teamie/api-client";
import { errorText } from "../errors";
import { ICON } from "../icons";
import { chatStore } from "../store";
import { toast } from "../toast";
import { Button } from "../ui";
import {
  MAX_BATCH_SELECT_MESSAGES,
  MAX_INDIVIDUAL_FORWARD_MESSAGES,
} from "./use-message-selection";

export function MultiSelectBar({
  conversationId,
  selectedMessages,
  canForward,
  canSave,
  onForwardMerged,
  onForwardIndividual,
  onClear,
  onCancel,
}: {
  conversationId: string;
  selectedMessages: Message[];
  canForward: boolean;
  canSave: boolean;
  onForwardMerged: () => void;
  onForwardIndividual: () => void;
  onClear: () => void;
  onCancel: () => void;
}) {
  const [saving, setSaving] = useState(false);
  const count = selectedMessages.length;
  const tooManyForIndividual = count > MAX_INDIVIDUAL_FORWARD_MESSAGES;

  async function handleBatchSave() {
    if (!count || saving) return;
    const scope = chatStore.reactionScope(conversationId);
    if (!scope) return;
    setSaving(true);
    try {
      const ids = selectedMessages.map((m) => m.id);
      const res = await api.batchSaveMessages(conversationId, ids);
      if (!chatStore.reactionScopeCurrent(scope)) return;
      const byId = new Map(selectedMessages.map((m) => [m.id, m]));
      for (const marker of res.saved || []) {
        chatStore.applySavedUpdated({
          conversationId,
          messageId: marker.messageId,
          action: "saved",
          saved: true,
          savedAt: marker.savedAt,
          message: byId.get(marker.messageId),
        });
      }
      if (res.savedCount === 0 && res.skippedCount > 0) {
        toast.info(`所选 ${res.skippedCount} 条消息均已收藏`);
      } else if (res.skippedCount > 0) {
        toast.success(
          `已收藏 ${res.savedCount} 条消息（跳过 ${res.skippedCount} 条已收藏）`,
        );
      } else {
        toast.success(`已收藏 ${res.savedCount} 条消息`);
      }
      onCancel();
    } catch (e) {
      if (chatStore.reactionScopeCurrent(scope)) {
        toast.error(`批量收藏失败：${errorText(e)}`);
      }
    } finally {
      if (chatStore.reactionScopeCurrent(scope)) setSaving(false);
    }
  }

  return (
    <div
      className="multi-select-bar"
      role="region"
      aria-label="批量操作栏"
      data-testid="multi-select-bar"
    >
      <div className="multi-select-summary">
        <b>
          已选 {count} / {MAX_BATCH_SELECT_MESSAGES} 条
        </b>
        {tooManyForIndividual && canForward && (
          <span className="multi-select-hint">
            超过 {MAX_INDIVIDUAL_FORWARD_MESSAGES} 条请使用合并转发
          </span>
        )}
        {count > 0 && (
          <button
            type="button"
            className="multi-select-clear"
            onClick={onClear}
          >
            清空
          </button>
        )}
      </div>
      <div className="multi-select-actions">
        {canForward && (
          <>
            <Button
              type="button"
              size="sm"
              disabled={count === 0 || saving}
              onClick={onForwardMerged}
            >
              <MessagesSquare size={ICON.xs} aria-hidden="true" />
              合并转发
            </Button>
            <Button
              type="button"
              variant="secondary"
              size="sm"
              disabled={count === 0 || tooManyForIndividual || saving}
              title={
                tooManyForIndividual
                  ? `逐条转发最多支持 ${MAX_INDIVIDUAL_FORWARD_MESSAGES} 条，请改用合并转发`
                  : undefined
              }
              onClick={onForwardIndividual}
            >
              <CornerUpRight size={ICON.xs} aria-hidden="true" />
              逐条转发
            </Button>
          </>
        )}
        {canSave && (
          <Button
            type="button"
            variant="secondary"
            size="sm"
            busy={saving}
            disabled={count === 0}
            onClick={() => void handleBatchSave()}
          >
            <Bookmark size={ICON.xs} aria-hidden="true" />
            批量收藏
          </Button>
        )}
        <Button
          type="button"
          variant="ghost"
          size="sm"
          disabled={saving}
          onClick={onCancel}
        >
          <X size={ICON.xs} aria-hidden="true" />
          取消
        </Button>
      </div>
    </div>
  );
}
