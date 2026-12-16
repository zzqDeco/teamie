import { useEffect, useState } from "react";
import type { FormEvent } from "react";
import { Archive, ArchiveRestore } from "lucide-react";
import { useQueryClient } from "@tanstack/react-query";
import { api } from "@teamie/api-client";
import type { Conversation, Workspace } from "@teamie/api-client";
import { useChat } from "./chat";
import { errorText } from "./errors";
import { ICON } from "./icons";
import type { Participant } from "./participants";
import { chatStore } from "./store";
import { toast } from "./toast";
import { Button, Modal, Notice } from "./ui";

export type ChannelLifecycleAction = "archive" | "unarchive" | "delete";

export async function toggleConversationPin(conversation: Conversation) {
  const scope = chatStore.reactionScope(conversation.id);
  if (!scope) return;
  const pinEpoch = chatStore.conversationPinEpoch(conversation.id);
  const wasPinned = Boolean(conversation.pinnedAt);
  try {
    if (wasPinned) {
      await api.unpinConversation(conversation.id);
      if (!chatStore.reactionScopeCurrent(scope)) return;
      chatStore.setConversationPinned(conversation.id, undefined, pinEpoch);
      if (!chatStore.getSnapshot().conversations[conversation.id]?.pinnedAt) toast.success("已取消置顶对话");
    } else {
      const res = await api.pinConversation(conversation.id);
      if (!chatStore.reactionScopeCurrent(scope)) return;
      chatStore.setConversationPinned(conversation.id, res.pinnedAt, pinEpoch);
      if (chatStore.getSnapshot().conversations[conversation.id]?.pinnedAt) toast.success("已置顶对话");
    }
  } catch (e) {
    if (chatStore.reactionScopeCurrent(scope)) {
      toast.error(`${wasPinned ? "取消置顶" : "置顶"}对话失败：${errorText(e)}`);
    }
  }
}

export function WorkspaceSettingsModal({
  workspace,
  userId,
  members,
  onClose,
}: {
  workspace: Workspace;
  userId: string;
  members: Participant[];
  onClose: () => void;
}) {
  const { refresh } = useChat();
  const queryClient = useQueryClient();
  const [name, setName] = useState(workspace.name);
  const [renameBusy, setRenameBusy] = useState(false);
  const [renameError, setRenameError] = useState("");
  const [targetUserId, setTargetUserId] = useState("");
  const [confirmTransfer, setConfirmTransfer] = useState(false);
  const [transferBusy, setTransferBusy] = useState(false);
  const [transferError, setTransferError] = useState("");

  useEffect(() => {
    setName(workspace.name);
  }, [workspace.id, workspace.name]);

  const humanCandidates = members.filter(
    (m) => m.kind === "human" && m.userId !== userId && m.selectable !== false,
  );
  const selectedCandidate = humanCandidates.find((m) => m.userId === targetUserId);

  async function submitRename(event: FormEvent) {
    event.preventDefault();
    const trimmed = name.trim();
    if (!trimmed || renameBusy) return;
    setRenameBusy(true);
    setRenameError("");
    try {
      await api.updateWorkspace(workspace.id, trimmed);
      await refresh();
      toast.success("已更新工作空间名称");
      onClose();
    } catch (e) {
      setRenameError(errorText(e));
    } finally {
      setRenameBusy(false);
    }
  }

  async function submitTransfer() {
    if (!targetUserId || transferBusy) return;
    setTransferBusy(true);
    setTransferError("");
    try {
      await api.transferWorkspaceOwner(workspace.id, targetUserId);
      await Promise.all([
        refresh(),
        queryClient.invalidateQueries({ queryKey: ["members"] }),
      ]);
      toast.success(
        `已将工作空间所有权转让给 ${selectedCandidate?.displayName || "新所有者"}`,
      );
      onClose();
    } catch (e) {
      setTransferError(errorText(e));
    } finally {
      setTransferBusy(false);
    }
  }

  return (
    <Modal
      title="工作空间设置"
      subtitle="管理当前工作空间的名称与所有者权限。"
      onClose={onClose}
    >
      <form className="management-modal-section" onSubmit={(e) => void submitRename(e)}>
        <label className="field">
          <span>工作空间名称</span>
          <input
            value={name}
            onChange={(e) => setName(e.target.value)}
            maxLength={80}
            required
            disabled={renameBusy || transferBusy}
            placeholder="例如：产品研发中心"
          />
        </label>
        <Notice kind="error">{renameError}</Notice>
        <div className="modal-actions">
          <Button
            type="submit"
            busy={renameBusy}
            disabled={!name.trim() || name.trim() === workspace.name || transferBusy}
          >
            保存名称
          </Button>
        </div>
      </form>

      <div className="management-modal-divider" role="separator" />

      <div className="management-modal-section">
        <div className="management-section-heading">
          <b>转让工作空间所有权</b>
          <p>
            转让后，对方将获得空间管理、频道归档/删除与成员邀请权限，你将自动降级为普通成员。仅可转让给其他人类成员。
          </p>
        </div>
        {humanCandidates.length === 0 ? (
          <p className="management-muted-hint">
            当前没有其他人类成员可接收所有权，请先邀请成员加入工作空间。
          </p>
        ) : (
          <>
            <label className="field">
              <span>选择新所有者</span>
              <select
                aria-label="选择新所有者"
                value={targetUserId}
                disabled={transferBusy || renameBusy}
                onChange={(e) => {
                  setTargetUserId(e.target.value);
                  setConfirmTransfer(false);
                  setTransferError("");
                }}
              >
                <option value="">请选择成员…</option>
                {humanCandidates.map((m) => (
                  <option key={m.userId} value={m.userId}>
                    {m.displayName}
                  </option>
                ))}
              </select>
            </label>
            {selectedCandidate && (
              <label className="management-confirm-check">
                <input
                  type="checkbox"
                  checked={confirmTransfer}
                  disabled={transferBusy}
                  onChange={(e) => setConfirmTransfer(e.target.checked)}
                />
                <span>
                  确认将「{workspace.name}」转让给 {selectedCandidate.displayName}，并放弃所有者权限
                </span>
              </label>
            )}
            <Notice kind="error">{transferError}</Notice>
            <div className="modal-actions">
              <Button type="button" variant="secondary" onClick={onClose} disabled={transferBusy}>
                取消
              </Button>
              <Button
                type="button"
                variant="danger"
                busy={transferBusy}
                disabled={!selectedCandidate || !confirmTransfer || renameBusy}
                onClick={() => void submitTransfer()}
              >
                确认转让
              </Button>
            </div>
          </>
        )}
      </div>
    </Modal>
  );
}

export function EditConversationModal({
  conversation,
  onClose,
}: {
  conversation: Conversation;
  onClose: () => void;
}) {
  const { refresh } = useChat();
  const isChannel = conversation.type === "channel";
  const [name, setName] = useState(conversation.name);
  const [topic, setTopic] = useState(conversation.topic || "");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  async function submit(event: FormEvent) {
    event.preventDefault();
    if (busy) return;
    const trimmedName = name.trim();
    const trimmedTopic = topic.trim();
    if (isChannel && !trimmedName) {
      setError("频道名称不能为空。");
      return;
    }
    setBusy(true);
    setError("");
    try {
      const res = await api.updateConversation(conversation.id, {
        name: trimmedName,
        topic: trimmedTopic,
      });
      chatStore.addConversation(res.conversation);
      await refresh();
      toast.success(isChannel ? "已更新频道信息" : "已更新小组信息");
      onClose();
    } catch (e) {
      setError(errorText(e));
    } finally {
      setBusy(false);
    }
  }

  return (
    <Modal
      title={isChannel ? "编辑频道信息" : "编辑小组信息"}
      subtitle={
        isChannel
          ? "修改频道名称与单行话题说明，所有空间成员将立即同步。"
          : "修改小组名称与话题说明，所有小组成员将立即同步。"
      }
      onClose={onClose}
    >
      <form className="management-modal-section" onSubmit={(e) => void submit(e)}>
        <label className="field">
          <span>{isChannel ? "频道名称" : "小组名称（可选）"}</span>
          <input
            value={name}
            onChange={(e) => setName(e.target.value)}
            maxLength={80}
            required={isChannel}
            disabled={busy}
            placeholder={isChannel ? "例如：product-design" : "留空则按成员名称展示"}
          />
        </label>
        <label className="field">
          <span>话题说明（可选，最多 250 字）</span>
          <input
            value={topic}
            onChange={(e) => setTopic(e.target.value)}
            maxLength={250}
            disabled={busy}
            placeholder="例如：同步版本发布节奏与线上变更"
          />
        </label>
        <Notice kind="error">{error}</Notice>
        <div className="modal-actions">
          <Button type="button" variant="secondary" onClick={onClose} disabled={busy}>
            取消
          </Button>
          <Button type="submit" busy={busy} disabled={isChannel && !name.trim()}>
            保存修改
          </Button>
        </div>
      </form>
    </Modal>
  );
}

export function ChannelLifecycleModal({
  action,
  conversation,
  onClose,
  onDeleted,
}: {
  action: ChannelLifecycleAction;
  conversation: Conversation;
  onClose: () => void;
  onDeleted: (conversationId: string) => Promise<void>;
}) {
  const { refresh } = useChat();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  const title =
    action === "archive"
      ? `归档频道 #${conversation.name}`
      : action === "unarchive"
        ? `取消归档 #${conversation.name}`
        : `永久删除频道 #${conversation.name}`;
  const description =
    action === "archive"
      ? "归档后该频道将变为只读状态：所有成员仍可浏览历史消息、搜索和下载文件，但无法发送、编辑、撤回消息或添加表情回应。工作空间至少需要保留一个活跃频道。"
      : action === "unarchive"
        ? "恢复后频道将重新允许所有成员发言、编辑消息与上传文件。"
        : "此操作不可撤销：将永久删除该频道及其中所有消息、附件、置顶与收藏记录（已转发到其他对话的快照与副本不受影响）。工作空间至少需要保留一个活跃频道。";

  async function confirm() {
    if (busy) return;
    setBusy(true);
    setError("");
    try {
      if (action === "archive") {
        const res = await api.archiveConversation(conversation.id);
        chatStore.addConversation(res.conversation);
        await refresh();
        toast.success(`已归档 #${conversation.name}`);
        onClose();
      } else if (action === "unarchive") {
        const res = await api.unarchiveConversation(conversation.id);
        chatStore.addConversation(res.conversation);
        await refresh();
        toast.success(`已恢复活跃 #${conversation.name}`);
        onClose();
      } else {
        await api.deleteConversation(conversation.id);
        await onDeleted(conversation.id);
      }
    } catch (e) {
      setError(errorText(e));
    } finally {
      setBusy(false);
    }
  }

  return (
    <Modal title={title} onClose={onClose}>
      <div className="management-modal-section">
        <p className="management-modal-copy">{description}</p>
        <Notice kind="error">{error}</Notice>
        <div className="modal-actions">
          <Button type="button" variant="secondary" onClick={onClose} disabled={busy}>
            取消
          </Button>
          <Button
            type="button"
            variant={action === "delete" ? "danger" : "primary"}
            busy={busy}
            onClick={() => void confirm()}
          >
            {action === "archive"
              ? "确认归档"
              : action === "unarchive"
                ? "确认恢复"
                : "确认永久删除"}
          </Button>
        </div>
      </div>
    </Modal>
  );
}

export function ArchivedChannelBanner({
  canUnarchive,
  onUnarchive,
}: {
  canUnarchive: boolean;
  onUnarchive?: () => void;
}) {
  return (
    <div className="archived-channel-banner" role="status">
      <Archive size={ICON.md} aria-hidden="true" />
      <span>此频道已归档，当前处于只读状态，仅可浏览历史消息与文件。</span>
      {canUnarchive && onUnarchive && (
        <Button type="button" variant="secondary" onClick={onUnarchive}>
          <ArchiveRestore size={ICON.sm} aria-hidden="true" />
          取消归档
        </Button>
      )}
    </div>
  );
}

export function WorkspaceManagementModals({
  workspace,
  conversation,
  userId,
  owner,
  members,
  workspaceSettingsOpen,
  editingConversation,
  channelAction,
  onCloseWorkspaceSettings,
  onCloseEditConversation,
  onCloseChannelAction,
  onChannelDeleted,
}: {
  workspace?: Workspace;
  conversation?: Conversation;
  userId: string;
  owner: boolean;
  members: Participant[];
  workspaceSettingsOpen: boolean;
  editingConversation: boolean;
  channelAction: ChannelLifecycleAction | null;
  onCloseWorkspaceSettings: () => void;
  onCloseEditConversation: () => void;
  onCloseChannelAction: () => void;
  onChannelDeleted: (conversationId: string) => Promise<void>;
}) {
  return (
    <>
      {workspaceSettingsOpen && workspace && owner && (
        <WorkspaceSettingsModal
          workspace={workspace}
          userId={userId}
          members={members}
          onClose={onCloseWorkspaceSettings}
        />
      )}
      {editingConversation &&
        conversation &&
        !conversation.archivedAt &&
        ((conversation.type === "channel" && owner) ||
          (conversation.type === "group" && conversation.canManageMembers)) && (
          <EditConversationModal
            conversation={conversation}
            onClose={onCloseEditConversation}
          />
        )}
      {channelAction && conversation?.type === "channel" && owner && (
        <ChannelLifecycleModal
          action={channelAction}
          conversation={conversation}
          onClose={onCloseChannelAction}
          onDeleted={onChannelDeleted}
        />
      )}
    </>
  );
}
