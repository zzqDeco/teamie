import type { RefObject } from "react";
import type { Conversation, Member, User, Workspace } from "@teamie/api-client";
import type { Participant } from "../participants";
import { RouteBoundary } from "../route-boundary";
import { ShellMembersPane } from "../shell-members-pane";
import { ConversationGalleryPane } from "../chat/conversation-gallery-pane";
import {
  ConversationAppsPane,
  useConversationAppTabsController,
} from "../marketplace/conversation-apps";
import { route } from "../shell-sidebar";

export function ShellRightPanes({
  membersVisible,
  galleryVisible,
  appsVisible,
  appsAvailable,
  membersRef,
  overlayMembers,
  mobile,
  sidebar,
  workspace,
  conversation,
  user,
  owner,
  caps,
  busy,
  directBusyId,
  directError,
  members,
  visibleMembers,
  membersLoading,
  membersHasError,
  appTabs,
  onCloseDetails,
  onStartDirect,
  onRequestRemove,
  onManageGroup,
  onLeaveGroup,
  onDissolveGroup,
  onInvite,
  onNavigate,
  onOpenWorkspaceApps,
}: {
  membersVisible: boolean;
  galleryVisible: boolean;
  appsVisible: boolean;
  appsAvailable: boolean;
  membersRef: RefObject<HTMLElement | null>;
  overlayMembers: boolean;
  mobile: boolean;
  sidebar: boolean;
  workspace: Workspace | undefined;
  conversation: Conversation | undefined;
  user: User;
  owner: boolean;
  caps: Record<string, boolean>;
  busy: boolean;
  directBusyId: string | null;
  directError: string;
  members: Participant[];
  visibleMembers: Participant[];
  membersLoading: boolean;
  membersHasError: boolean;
  appTabs: ReturnType<typeof useConversationAppTabsController>;
  onCloseDetails: () => void;
  onStartDirect: (member: Member) => void;
  onRequestRemove: (member: Member, fromGroup: boolean) => void;
  onManageGroup: () => void;
  onLeaveGroup: () => void;
  onDissolveGroup: () => void;
  onInvite: () => void;
  onNavigate: (to: string) => void;
  onOpenWorkspaceApps: () => void;
}) {
  const closeApps = () => {
    if (conversation) appTabs.setPaneOpen(conversation.id, false);
  };
  return (
    <>
      {membersVisible && workspace && conversation && (
        <RouteBoundary
          resetKey={`members:${conversation.id}`}
          pane={{ label: "会话成员", paneRef: membersRef, onClose: onCloseDetails }}
        >
          <ShellMembersPane
            membersRef={membersRef} overlayMembers={overlayMembers} mobile={mobile}
            sidebar={sidebar} workspace={workspace} conversation={conversation}
            userId={user.id} owner={owner} caps={caps} busy={busy}
            directBusyId={directBusyId} directError={directError}
            members={members} visibleMembers={visibleMembers}
            isLoading={membersLoading} hasError={membersHasError}
            onClose={onCloseDetails} onStartDirect={onStartDirect}
            onRequestRemove={onRequestRemove} onManageGroup={onManageGroup}
            onLeaveGroup={onLeaveGroup} onDissolveGroup={onDissolveGroup}
            onInvite={onInvite}
          />
        </RouteBoundary>
      )}
      {galleryVisible && workspace && conversation && (
        <RouteBoundary
          resetKey={`gallery:${conversation.id}`}
          pane={{ label: "图片与文件", paneRef: membersRef, onClose: onCloseDetails }}
        >
          <ConversationGalleryPane
            key={`${user.id}:${conversation.id}`}
            paneRef={membersRef} overlayMembers={overlayMembers} mobile={mobile} sidebar={sidebar}
            conversation={conversation} onClose={onCloseDetails}
            onLocateMessage={(id) => onNavigate(`${route(conversation)}?message=${encodeURIComponent(id)}`)}
          />
        </RouteBoundary>
      )}
      <RouteBoundary
        resetKey={`apps:${conversation?.id ?? ""}`}
        hidden={!appsVisible}
        pane={{ label: "小组应用", paneRef: appsVisible ? membersRef : undefined, onClose: closeApps }}
      >
        <ConversationAppsPane
          paneRef={appsVisible ? membersRef : undefined}
          visible={appsVisible}
          tabsController={appTabs}
          overlayMembers={overlayMembers}
          mobile={mobile}
          sidebar={sidebar}
          workspace={appsAvailable ? workspace : undefined}
          conversation={appsAvailable ? conversation : undefined}
          user={user}
          owner={owner}
          onClose={closeApps}
          onOpenWorkspaceApps={onOpenWorkspaceApps}
        />
      </RouteBoundary>
    </>
  );
}
