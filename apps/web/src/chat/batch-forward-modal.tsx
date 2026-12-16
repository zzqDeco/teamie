import { useContext, useRef, useState } from "react";
import type { FormEvent } from "react";
import { UNSAFE_NavigationContext, useInRouterContext } from "react-router-dom";
import { api } from "@teamie/api-client";
import type { Conversation, Member, Mention, Message } from "@teamie/api-client";
import { conversationName } from "../composer-drafts";
import { errorText } from "../errors";
import { ConversationTargetPicker } from "../member-picker";
import { MentionInput, trimMentionDraft } from "../mentions";
import { chatStore } from "../store";
import { toast } from "../toast";
import { Button, Modal, Notice } from "../ui";
import { messagePreviewText } from "./plain-preview";
import { MAX_INDIVIDUAL_FORWARD_MESSAGES } from "./use-message-selection";

function usePushPath() {
  const inRouter = useInRouterContext();
  const navCtx = useContext(UNSAFE_NavigationContext);
  return (path: string) => {
    if (inRouter && navCtx?.navigator) navCtx.navigator.push(path);
    else if (typeof window !== "undefined") window.history.pushState(null, "", path);
  };
}

export function BatchForwardModal({
  initialMode,
  messages,
  currentConversation,
  conversations,
  members,
  userId,
  mentionsEnabled,
  allowBroadcastMentions = false,
  isWorkspaceOwner,
  allowHereMention = true,
  onClose,
  onComplete,
}: {
  initialMode: "merged" | "individual";
  messages: Message[];
  currentConversation: Conversation;
  conversations: Conversation[];
  members: Member[];
  userId: string;
  mentionsEnabled: boolean;
  allowBroadcastMentions?: boolean;
  isWorkspaceOwner?: boolean;
  allowHereMention?: boolean;
  onClose: () => void;
  onComplete: () => void;
}) {
  const pushPath = usePushPath();
  const canIndividual = messages.length <= MAX_INDIVIDUAL_FORWARD_MESSAGES;
  const [mode, setMode] = useState<"merged" | "individual">(
    initialMode === "individual" && canIndividual ? "individual" : "merged",
  );
  const [targetId, setTargetId] = useState("");
  const [comment, setComment] = useState("");
  const [mentions, setMentions] = useState<Mention[]>([]);
  const [busy, setBusy] = useState(false);
  const [progress, setProgress] = useState<{ sent: number; total: number } | null>(null);
  const [error, setError] = useState("");
  const mergedAttemptRef = useRef<{ key: string; clientMessageId: string } | null>(null);
  const individualAttemptsRef = useRef<Map<string, { clientMessageId: string; sent: boolean }>>(
    new Map(),
  );

  const targetConv =
    conversations.find((c) => c.id === targetId) ||
    (targetId === currentConversation.id ? currentConversation : undefined);
  const targetMembers = !targetConv
    ? []
    : targetConv.type === "channel" && targetConv.memberIds.length === 0
      ? members
      : members.filter((m) => targetConv.memberIds.includes(m.userId));

  async function submit(event: FormEvent) {
    event.preventDefault();
    if (!targetId || !messages.length || busy) return;
    const scope = chatStore.reactionScope(targetId);
    if (!scope) return;
    setBusy(true);
    setError("");
    const targetName = targetConv
      ? `${targetConv.type === "channel" ? "# " : ""}${conversationName(targetConv, userId, members)}`
      : "目标对话";
    const wsId = targetConv?.workspaceId || currentConversation.workspaceId;

    try {
      if (mode === "merged") {
        const trimmed = trimMentionDraft(comment, mentions);
        const ids = messages.map((m) => m.id);
        const attemptKey = `${targetId}:${ids.join(",")}:${trimmed.body}`;
        const clientMessageId =
          mergedAttemptRef.current?.key === attemptKey
            ? mergedAttemptRef.current.clientMessageId
            : (mergedAttemptRef.current = {
                key: attemptKey,
                clientMessageId: crypto.randomUUID(),
              }).clientMessageId;
        const response = await api.send(targetId, {
          clientMessageId,
          body: trimmed.body,
          ...(trimmed.mentions.length ? { mentions: trimmed.mentions } : {}),
          forwardBatchOf: {
            conversationId: currentConversation.id,
            messageIds: ids,
          },
        });
        if (!chatStore.reactionScopeCurrent(scope)) return;
        if (response?.message) chatStore.merge([response.message]);
        const jumpPath = `/app/w/${encodeURIComponent(wsId)}/c/${encodeURIComponent(targetId)}${response?.message?.id ? `?message=${encodeURIComponent(response.message.id)}` : ""}`;
        toast.success(`已合并转发 ${messages.length} 条消息到 ${targetName}`, {
          action: { label: "查看", onClick: () => pushPath(jumpPath) },
        });
        onComplete();
        return;
      }

      // Sequential chronological individual forward (capped at 20 messages).
      let lastSentId = "";
      let succeeded = 0;
      setProgress({ sent: 0, total: messages.length });
      for (let i = 0; i < messages.length; i++) {
        const msg = messages[i];
        const attemptKey = `${targetId}:${msg.id}`;
        let attempt = individualAttemptsRef.current.get(attemptKey);
        if (attempt?.sent) {
          succeeded += 1;
          setProgress({ sent: succeeded, total: messages.length });
          continue;
        }
        if (!attempt) {
          attempt = { clientMessageId: crypto.randomUUID(), sent: false };
          individualAttemptsRef.current.set(attemptKey, attempt);
        }
        try {
          const response = await api.send(targetId, {
            clientMessageId: attempt.clientMessageId,
            body: "",
            forwardOf: {
              conversationId: msg.conversationId,
              messageId: msg.id,
            },
          });
          if (!chatStore.reactionScopeCurrent(scope)) return;
          attempt.sent = true;
          succeeded += 1;
          if (response?.message) {
            lastSentId = response.message.id;
            chatStore.merge([response.message]);
          }
          setProgress({ sent: succeeded, total: messages.length });
        } catch (e) {
          if (chatStore.reactionScopeCurrent(scope)) {
            setError(
              succeeded > 0
                ? `已转发 ${succeeded} / ${messages.length} 条，第 ${i + 1} 条失败：${errorText(e)}`
                : errorText(e),
            );
          }
          return;
        }
      }
      const jumpPath = `/app/w/${encodeURIComponent(wsId)}/c/${encodeURIComponent(targetId)}${lastSentId ? `?message=${encodeURIComponent(lastSentId)}` : ""}`;
      toast.success(`已逐条转发 ${messages.length} 条消息到 ${targetName}`, {
        action: { label: "查看", onClick: () => pushPath(jumpPath) },
      });
      onComplete();
    } catch (e) {
      if (chatStore.reactionScopeCurrent(scope)) setError(errorText(e));
    } finally {
      if (chatStore.reactionScopeCurrent(scope)) {
        setBusy(false);
        setProgress(null);
      }
    }
  }

  return (
    <Modal
      title={mode === "merged" ? "合并转发消息" : "逐条转发消息"}
      subtitle={`已选 ${messages.length} 条消息，选择同一工作空间内的目标对话。`}
      onClose={busy ? () => {} : onClose}
    >
      <form className="forward-modal-form" onSubmit={(e) => void submit(e)}>
        <div
          className="batch-forward-mode"
          role="radiogroup"
          aria-label="转发方式"
        >
          <button
            type="button"
            role="radio"
            aria-checked={mode === "merged"}
            className={`batch-forward-mode-btn${mode === "merged" ? " active" : ""}`}
            disabled={busy}
            onClick={() => setMode("merged")}
          >
            合并转发
          </button>
          <button
            type="button"
            role="radio"
            aria-checked={mode === "individual"}
            className={`batch-forward-mode-btn${mode === "individual" ? " active" : ""}`}
            disabled={busy || !canIndividual}
            title={
              !canIndividual
                ? `逐条转发最多支持 ${MAX_INDIVIDUAL_FORWARD_MESSAGES} 条，当前已选 ${messages.length} 条`
                : undefined
            }
            onClick={() => setMode("individual")}
          >
            逐条转发（≤{MAX_INDIVIDUAL_FORWARD_MESSAGES} 条）
          </button>
        </div>
        {!canIndividual && (
          <p className="management-muted-hint">
            当前已选 {messages.length} 条消息，超过 {MAX_INDIVIDUAL_FORWARD_MESSAGES} 条仅支持合并转发。
          </p>
        )}
        <ConversationTargetPicker
          conversations={conversations}
          currentConversation={currentConversation}
          members={members}
          userId={userId}
          selectedId={targetId}
          busy={busy}
          onSelect={(nextId) => {
            if (nextId === targetId) return;
            setTargetId(nextId);
            setMentions([]);
            setError("");
          }}
        />
        <div className="forward-preview-box">
          <div className="forward-preview-meta">
            <b>已选 {messages.length} 条消息</b>
          </div>
          <ul className="batch-forward-preview-list">
            {messages.slice(0, 3).map((msg) => (
              <li key={msg.id}>
                <b>{msg.senderName}：</b>
                <span>{messagePreviewText(msg, "消息")}</span>
              </li>
            ))}
            {messages.length > 3 && (
              <li className="batch-forward-preview-more">
                等共 {messages.length} 条消息
              </li>
            )}
          </ul>
        </div>
        {mode === "merged" && (
          <div className="forward-field">
            <span>附加留言（可选）</span>
            <MentionInput
              value={comment}
              mentions={mentions}
              onChange={(body, nextMentions) => {
                setComment(body);
                setMentions(nextMentions);
              }}
              members={targetMembers}
              currentUserId={userId}
              enabled={mentionsEnabled}
              allowBroadcastMentions={Boolean(
                targetConv &&
                  allowBroadcastMentions &&
                  targetConv.type !== "direct" &&
                  (targetConv.type !== "channel" ||
                    (isWorkspaceOwner ??
                      members.some(
                        (m) => m.userId === userId && m.role === "owner",
                      ))),
              )}
              allowHereMention={allowHereMention}
              placeholder="添加留言（可选）"
              aria-label="合并转发留言"
            />
          </div>
        )}
        {progress && (
          <p className="management-muted-hint" role="status">
            正在逐条转发 {progress.sent} / {progress.total}…
          </p>
        )}
        <Notice kind="error">{error}</Notice>
        <div className="modal-actions">
          <Button
            type="button"
            variant="secondary"
            disabled={busy}
            onClick={onClose}
          >
            取消
          </Button>
          <Button type="submit" busy={busy} disabled={!targetId}>
            {mode === "merged" ? "确认合并转发" : "确认逐条转发"}
          </Button>
        </div>
      </form>
    </Modal>
  );
}
