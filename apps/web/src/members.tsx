import { useCallback, useContext, useState } from "react";
import { QueryClientContext } from "@tanstack/react-query";
import { Link, useNavigate } from "react-router-dom";
import {
  ArrowRight,
  LoaderCircle,
  MessageCircle,
  Search,
  UserMinus,
  UserPlus,
  Users,
} from "lucide-react";
import { api, isWorkspaceOwner } from "@teamie/api-client";
import type { Agent, Workspace } from "@teamie/api-client";
import { useAuth } from "./auth";
import { canManageAgent } from "./agent-management";
import { AgentAvailability } from "./agent-ui";
import { useChat } from "./chat";
import { errorText } from "./errors";
import { WorkspaceDialog } from "./dialogs";
import {
  AddParticipantToGroupDialog,
  ParticipantIdentity,
} from "./group-members";
import { rankParticipantsByQuery } from "./member-picker";
import type { Participant } from "./participants";
import { usePinyin } from "./shell/pinyin-match";
import { chatStore } from "./store";
import { toast } from "./toast";
import {
  formatPresenceLabel,
  presenceClassName,
  usePresenceMap,
} from "./engagement-store";
import { BadgePill, Button, ConfirmDialog, DataList, EmptyState, Notice, PageIntro } from "./ui";
import { ICON } from "./icons";

export function WorkspaceMembers({
  workspace,
  members,
  agents,
  loading,
  loadError,
  onRetry,
}: {
  workspace: Workspace;
  members: Participant[];
  agents: Agent[];
  loading: boolean;
  loadError: boolean;
  onRetry: () => void;
}) {
  const { user } = useAuth();
  const { data, refresh, sync } = useChat();
  const queryClient = useContext(QueryClientContext);
  const presenceEnabled = !!data?.capabilities["im.presence.publish"];
  const presenceMap = usePresenceMap(presenceEnabled);
  const navigate = useNavigate();
  const owner = isWorkspaceOwner(workspace, user!.id);
  const [search, setSearch] = useState("");
  const [busyId, setBusyId] = useState("");
  const [error, setError] = useState("");
  const [inviting, setInviting] = useState(false);
  const [groupMemberId, setGroupMemberId] = useState("");
  const [newGroupMemberId, setNewGroupMemberId] = useState("");
  const [removingMember, setRemovingMember] = useState<Participant | null>(null);
  const [removeBusy, setRemoveBusy] = useState(false);
  const [removeError, setRemoveError] = useState("");
  const closeInviting = useCallback(() => setInviting(false), []);
  const closeGroup = useCallback(() => setGroupMemberId(""), []);
  const closeNewGroup = useCallback(() => setNewGroupMemberId(""), []);
  const closeRemove = useCallback(() => {
    if (!removeBusy) {
      setRemovingMember(null);
      setRemoveError("");
    }
  }, [removeBusy]);
  const eligibleMember = (id: string) =>
    members.find(
      (member) => member.userId === id && member.selectable !== false,
    );
  const groupMember = eligibleMember(groupMemberId);
  const newGroupMember = eligibleMember(newGroupMemberId);
  const toPinyin = usePinyin();
  const filtered = rankParticipantsByQuery(members, search, toPinyin);

  async function direct(member: Participant) {
    if (member.selectable === false || !data?.capabilities["im.dm.create"])
      return;
    setBusyId(member.userId);
    setError("");
    const generation = chatStore.generation;
    try {
      const result = await api.createConversation(workspace.id, {
        type: "direct",
        memberIds: [member.userId],
      });
      if (generation !== chatStore.generation) return;
      chatStore.addConversation(result.conversation);
      await refresh();
      if (generation !== chatStore.generation) return;
      navigate(`/app/w/${workspace.id}/c/${result.conversation.id}`);
    } catch (e) {
      if (generation === chatStore.generation) setError(errorText(e));
    } finally {
      setBusyId("");
    }
  }

  async function confirmRemoveWorkspaceMember() {
    if (!removingMember || removeBusy) return;
    const target = removingMember;
    const generation = chatStore.generation;
    setRemoveBusy(true);
    setRemoveError("");
    try {
      await api.removeMember(workspace.id, target.userId);
      if (generation !== chatStore.generation) return;
      setRemovingMember(null);
      toast.success(`已将 ${target.displayName} 移出工作空间`);
      await Promise.all([
        queryClient?.invalidateQueries({ queryKey: ["members"] }),
        queryClient?.invalidateQueries({ queryKey: ["attention"] }),
        refresh(),
      ]);
      if (!queryClient) onRetry();
      sync();
    } catch (e) {
      if (generation === chatStore.generation) setRemoveError(errorText(e));
    } finally {
      setRemoveBusy(false);
    }
  }

  return (
    <div className="members-view">
      <PageIntro
        className="members-heading"
        description={
          <>
            <b>{workspace.name}</b> · 共 {members.length} 位成员
          </>
        }
        actions={
          owner ? (
            <Button onClick={() => setInviting(true)}>
              <UserPlus size={ICON.sm} /> 邀请成员
            </Button>
          ) : (
            <span className="members-invite-hint">请联系空间创建者邀请</span>
          )
        }
      />
      <label className="member-search">
        <Search size={ICON.md} aria-hidden="true" />
        <span className="sr-only">搜索成员</span>
        <input
          type="search"
          value={search}
          onChange={(event) => setSearch(event.target.value)}
          placeholder="搜索名称、拼音或 Agent 创建者"
          maxLength={200}
        />
      </label>
      <Notice kind="error">{error}</Notice>
      {loadError && (
        <div className="member-load-error">
          <Notice kind="error">部分成员暂时无法加载，请重试。</Notice>
          <Button variant="secondary" onClick={onRetry}>
            重新加载
          </Button>
        </div>
      )}
      {loading && !members.length ? (
        <div className="members-empty" role="status">
          <LoaderCircle className="spin" size={ICON.xl} />
          <p>正在加载成员…</p>
        </div>
      ) : filtered.length ? (
        <DataList label="工作空间成员" className="member-directory-list">
          {filtered.map((member) => {
            const agent = agents.find(
              (item) => item.principalId === member.userId,
            );
            const self = member.userId === user!.id;
            const humanPresence =
              presenceEnabled && member.kind === "human"
                ? presenceMap[member.userId] || "offline"
                : null;
            return (
              <li key={member.userId} className="member-directory-row">
                <div className="member-directory-identity">
                  <ParticipantIdentity
                    member={member}
                    badges={
                      <>
                        {self && (
                          <BadgePill className="member-self-label">
                            你
                          </BadgePill>
                        )}
                        {humanPresence && (
                          <BadgePill
                            className={`member-presence-badge ${presenceClassName(humanPresence)}`}
                          >
                            <i
                              className={`presence-dot ${presenceClassName(humanPresence)}`}
                              aria-hidden="true"
                            />
                            {formatPresenceLabel(humanPresence)}
                          </BadgePill>
                        )}
                        {member.kind === "agent" && (
                          <AgentAvailability enabled={member.agentEnabled} />
                        )}
                        {member.kind === "agent" &&
                          member.agentEnabled === undefined && (
                            <BadgePill className="member-unavailable">
                              暂不可添加
                            </BadgePill>
                          )}
                      </>
                    }
                  />
                </div>
                <div className="member-directory-actions">
                  {!self && data?.capabilities["im.dm.create"] && (
                    <Button
                      variant="secondary"
                      disabled={member.selectable === false || !!busyId}
                      busy={busyId === member.userId}
                      aria-label={`与 ${member.displayName} 发起私信`}
                      onClick={() => void direct(member)}
                    >
                      <MessageCircle size={ICON.sm} /> 私信
                    </Button>
                  )}
                  {!self && data?.capabilities["im.group.create"] && (
                    <Button
                      variant="secondary"
                      disabled={member.selectable === false || !!busyId}
                      aria-label={`将 ${member.displayName} 添加到小组`}
                      onClick={() => setGroupMemberId(member.userId)}
                    >
                      <Users size={ICON.sm} /> 添加到小组
                    </Button>
                  )}
                  {agent && canManageAgent(user, agent) && (
                    <Link
                      to={`/app/agents/${agent.id}`}
                      className="member-manage-link"
                      aria-label={`管理 ${member.displayName}`}
                    >
                      管理 <ArrowRight size={ICON.xs} />
                    </Link>
                  )}
                  {owner &&
                    !self &&
                    member.role !== "owner" &&
                    member.workspaceMember !== false && (
                      <Button
                        type="button"
                        variant="ghost"
                        size="sm"
                        className="member-remove-button"
                        disabled={!!busyId || removeBusy}
                        aria-label={`将 ${member.displayName} 移出工作空间`}
                        onClick={() => {
                          setRemoveError("");
                          setRemovingMember(member);
                        }}
                      >
                        <UserMinus size={ICON.sm} /> 移出工作空间
                      </Button>
                    )}
                </div>
              </li>
            );
          })}
        </DataList>
      ) : (
        <EmptyState
          role="status"
          headingLevel="h2"
          icon={<Users size={ICON.xl} />}
          title={search ? "没有找到成员" : "暂无成员"}
          description={search ? "试试其他名称或 Agent 创建者。" : undefined}
        />
      )}
      {groupMember && data?.capabilities["im.group.create"] && (
        <AddParticipantToGroupDialog
          member={groupMember}
          workspace={workspace}
          onClose={closeGroup}
          onCreateGroup={() => {
            setNewGroupMemberId(groupMember.userId);
            setGroupMemberId("");
          }}
        />
      )}
      {newGroupMember && data?.capabilities["im.group.create"] && (
        <WorkspaceDialog
          kind="group"
          workspace={workspace}
          initialMemberIds={[newGroupMember.userId]}
          onClose={closeNewGroup}
        />
      )}
      {inviting && owner && (
        <WorkspaceDialog
          kind="invite"
          workspace={workspace}
          onClose={closeInviting}
        />
      )}
      {removingMember && owner && (
        <ConfirmDialog
          tone="danger"
          title={`将 ${removingMember.displayName} 移出工作空间？`}
          subtitle="移除后该成员将无法继续访问这个工作空间及其中的对话。"
          impact={[
            "立即撤销其对该工作空间频道与私信/小组的访问权限。",
            "如需再次加入，需要由空间所有者重新发送邀请链接。",
          ]}
          confirmLabel="确认移出"
          busy={removeBusy}
          error={removeError}
          onCancel={closeRemove}
          onConfirm={() => void confirmRemoveWorkspaceMember()}
        />
      )}
    </div>
  );
}
