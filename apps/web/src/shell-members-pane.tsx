import { useState } from "react";
import type { RefObject } from "react";
import { Link } from "react-router-dom";
import {
  LoaderCircle,
  LogOut,
  MessageCircle,
  Plus,
  ShieldCheck,
  Trash2,
  UserMinus,
  UserPlus,
  Users,
  X,
} from "lucide-react";
import { userAvatarUrl } from "@teamie/api-client";
import type { Conversation, Member, Workspace } from "@teamie/api-client";
import { AgentAvatar, AgentAvailability, AgentBadge } from "./agent-ui";
import { agentDisabledState } from "./member-picker";
import type { Participant } from "./participants";
import { conversationName } from "./messages";
import {
  formatPresenceLabel,
  presenceClassName,
  usePresenceMap,
} from "./engagement-store";
import {
  Avatar,
  ConfirmDialog,
  IconButton,
  Notice,
} from "./ui";
import { ICON } from "./icons";
import {
  UserProfileModal,
  UserStatusBadge,
} from "./profile/user-profile-popover";

export function ShellMembersPane({
  membersRef,
  overlayMembers,
  mobile,
  sidebar,
  workspace,
  conversation,
  userId,
  owner,
  caps,
  busy,
  directBusyId = null,
  directError = "",
  members,
  visibleMembers,
  isLoading,
  hasError,
  onClose,
  onStartDirect,
  onRequestRemove,
  onManageGroup,
  onLeaveGroup,
  onDissolveGroup,
  onInvite,
}: {
  membersRef: RefObject<HTMLElement | null>;
  overlayMembers: boolean;
  mobile: boolean;
  sidebar: boolean;
  workspace: Workspace;
  conversation: Conversation;
  userId: string;
  owner: boolean;
  caps: Record<string, boolean>;
  busy: boolean;
  /** Member whose direct conversation is being opened. */
  directBusyId?: string | null;
  /** Failure starting a direct conversation from this pane. */
  directError?: string;
  members: Participant[];
  visibleMembers: Participant[];
  isLoading: boolean;
  hasError: boolean;
  onClose: () => void;
  onStartDirect: (member: Participant) => void;
  onRequestRemove: (member: Member, fromGroup: boolean) => void;
  onManageGroup: () => void;
  onLeaveGroup?: () => void;
  onDissolveGroup?: () => void;
  onInvite: () => void;
}) {
  const presenceEnabled = !!caps["im.presence.publish"];
  const presenceMap = usePresenceMap(presenceEnabled);
  const [selectedProfile, setSelectedProfile] = useState<Participant | null>(
    null,
  );
  return (
    <>
      {overlayMembers && !sidebar && (
        <button
          className="side-pane-shade"
          aria-label="关闭成员列表"
          onClick={onClose}
        />
      )}
      <aside
        className="side-pane members-pane"
        ref={membersRef}
        role={overlayMembers ? "dialog" : undefined}
        aria-modal={overlayMembers ? true : undefined}
        aria-label="对话成员"
        tabIndex={-1}
        inert={mobile && sidebar}
      >
        <header>
          <span>
            对话成员 <b>{visibleMembers.length}</b>
          </span>
          <IconButton label="关闭成员列表" onClick={onClose}>
            <X size={ICON.md} />
          </IconButton>
        </header>
        <div className="members-description">
          <span className="member-cover">
            <Users size={ICON.xl} />
          </span>
          <h3>
            {conversation
              ? conversationName(conversation, userId, members)
              : workspace.name}
          </h3>
        </div>
        <div className="members-list">
          <span className="members-list-label">
            {conversation.type === "channel"
              ? "工作空间成员"
              : "当前对话成员"}
          </span>
          {isLoading && (
            <div className="member-loading">
              <LoaderCircle size={ICON.sm} className="spin" />
              加载成员…
            </div>
          )}
          {hasError && <Notice kind="error">成员暂时无法加载。</Notice>}
          <Notice kind="error">{directError}</Notice>
          {visibleMembers.map((member) => {
            const humanPresence =
              presenceEnabled && member.kind === "human"
                ? presenceMap[member.userId] || "offline"
                : null;
            return (
            <div className="member-row" key={member.userId}>
              {member.kind === "agent" ? (
                <AgentAvatar seed={member.userId} disabled={agentDisabledState(member)} />
              ) : humanPresence ? (
                <button
                  type="button"
                  className="avatar-trigger-btn"
                  aria-label={`查看 ${member.displayName} 的资料`}
                  onClick={() => setSelectedProfile(member)}
                >
                  <div className="avatar-with-presence">
                    <Avatar
                      name={member.displayName}
                      seed={member.userId}
                      avatarUrl={userAvatarUrl(member.userId, member.avatarVersion)}
                    />
                    <i
                      className={`presence-dot ${presenceClassName(humanPresence)}`}
                      title={formatPresenceLabel(humanPresence)}
                      aria-hidden="true"
                    />
                  </div>
                </button>
              ) : (
                <button
                  type="button"
                  className="avatar-trigger-btn"
                  aria-label={`查看 ${member.displayName} 的资料`}
                  onClick={() => setSelectedProfile(member)}
                >
                  <Avatar
                    name={member.displayName}
                    seed={member.userId}
                    avatarUrl={userAvatarUrl(member.userId, member.avatarVersion)}
                  />
                </button>
              )}
              <div className="member-row-info">
                <b>
                  {member.kind === "human" ? (
                    <button
                      type="button"
                      className="sender-name-btn member-row-name"
                      onClick={() => setSelectedProfile(member)}
                    >
                      {member.displayName}
                    </button>
                  ) : (
                    <span className="member-row-name">{member.displayName}</span>
                  )}
                  {member.kind === "human" && (
                    <UserStatusBadge status={member.status} compact />
                  )}
                  {member.userId === userId && <small>你</small>}
                  {member.kind === "agent" && (
                    <AgentBadge compact ownerName={member.ownerName} />
                  )}
                  {member.kind === "agent" && (
                    <AgentAvailability enabled={member.agentEnabled} />
                  )}
                </b>
                <span>
                  {member.kind === "agent"
                    ? member.ownerName
                      ? `由 ${member.ownerName} 创建`
                      : "Agent"
                    : `${member.role === "owner" ? "空间所有者" : "成员"}${humanPresence ? ` · ${formatPresenceLabel(humanPresence)}` : ""}`}
                </span>
              </div>
              {member.role === "owner" && (
                <ShieldCheck size={ICON.xs} className="owner-shield" />
              )}
              {member.userId !== userId &&
                caps["im.dm.create"] &&
                member.selectable !== false && (
                  <IconButton
                    className="member-dm"
                    label={`与 ${member.displayName} 发起私信`}
                    disabled={busy}
                    aria-busy={directBusyId === member.userId || undefined}
                    onClick={() => onStartDirect(member)}
                  >
                    {directBusyId === member.userId ? (
                      <LoaderCircle size={ICON.xs} className="spin" />
                    ) : (
                      <MessageCircle size={ICON.xs} />
                    )}
                  </IconButton>
                )}
              {((conversation.type === "group" &&
                conversation.canManageMembers) ||
                (conversation.type === "channel" &&
                  owner &&
                  member.role !== "owner" &&
                  member.workspaceMember !== false)) &&
                member.userId !== userId && (
                  <IconButton
                    className="remove-member"
                    label={`${conversation.type === "group" ? "移出小组" : "从工作空间移除"} ${member.displayName}`}
                    onClick={() =>
                      onRequestRemove(member, conversation.type === "group")
                    }
                  >
                    <UserMinus size={ICON.xs} />
                  </IconButton>
                )}
            </div>
            );
          })}
        </div>
        <Link
          className="members-directory-link"
          to={`/app/w/${workspace.id}/members`}
          onClick={onClose}
        >
          <Users size={ICON.sm} />
          查看全部成员
        </Link>
        {conversation.type === "group" && conversation.canManageMembers && (
          <button className="members-invite" onClick={onManageGroup}>
            <Users size={ICON.sm} />
            管理小组成员
            <Plus size={ICON.xs} />
          </button>
        )}
        {conversation.type === "group" &&
          conversation.memberIds.includes(userId) &&
          onLeaveGroup && (
            <button
              type="button"
              className="members-danger-action"
              disabled={busy}
              onClick={onLeaveGroup}
            >
              <LogOut size={ICON.sm} />
              退出小组
            </button>
          )}
        {conversation.type === "group" &&
          conversation.canManageMembers &&
          onDissolveGroup && (
            <button
              type="button"
              className="members-danger-action"
              disabled={busy}
              onClick={onDissolveGroup}
            >
              <Trash2 size={ICON.sm} />
              解散小组
            </button>
          )}
        {owner && conversation.type === "channel" && (
          <button className="members-invite" onClick={onInvite}>
            <UserPlus size={ICON.sm} />
            邀请成员
            <Plus size={ICON.xs} />
          </button>
        )}
      </aside>
      {selectedProfile && (
        <UserProfileModal
          member={selectedProfile}
          isSelf={selectedProfile.userId === userId}
          presenceEnabled={presenceEnabled}
          onStartDirect={
            selectedProfile.userId !== userId &&
            caps["im.dm.create"] &&
            selectedProfile.selectable !== false
              ? () => onStartDirect(selectedProfile)
              : undefined
          }
          onClose={() => setSelectedProfile(null)}
        />
      )}
    </>
  );
}

export function RemoveMemberModal({
  removing,
  removingFromGroup,
  error,
  busy,
  onClose,
  onConfirm,
}: {
  removing: Member;
  removingFromGroup: boolean;
  error: string;
  busy: boolean;
  onClose: () => void;
  onConfirm: () => void;
}) {
  return (
    <ConfirmDialog
      tone="danger"
      title={`移除 ${removing.displayName}？`}
      subtitle={
        removingFromGroup
          ? "该成员将无法继续访问这个小组对话。工作空间成员资格不受影响。"
          : "该成员将无法继续访问这个工作空间及其中的对话。可以通过新邀请重新加入。"
      }
      confirmLabel="确认移除"
      busy={busy}
      error={error}
      onCancel={onClose}
      onConfirm={onConfirm}
    />
  );
}
