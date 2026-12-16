import { IDL_ROUTES } from "./generated";
import { executeTransportRequest, routePath } from "./transport";
import type { HttpTransportState } from "./transport";
import type { Conversation, Workspace } from "./types";

export type UpdateConversationInput = {
  name?: string;
  topic?: string;
};

export function createWorkspaceManagementClient(state: HttpTransportState) {
  const request = <T>(path: string, options?: RequestInit): Promise<T> =>
    executeTransportRequest<T>(state, path, options, "json");

  return {
    updateWorkspace: (workspaceId: string, name: string) =>
      request<{ workspace: Workspace }>(
        routePath(IDL_ROUTES.UpdateWorkspace, { id: workspaceId }),
        { method: IDL_ROUTES.UpdateWorkspace.method, body: JSON.stringify({ name }) },
      ),
    transferWorkspaceOwner: (workspaceId: string, targetUserId: string) =>
      request<{ workspace: Workspace }>(
        routePath(IDL_ROUTES.TransferWorkspaceOwner, { id: workspaceId }),
        {
          method: IDL_ROUTES.TransferWorkspaceOwner.method,
          body: JSON.stringify({ targetUserId }),
        },
      ),
    updateConversation: (
      conversationId: string,
      input: UpdateConversationInput,
    ) =>
      request<{ conversation: Conversation }>(
        routePath(IDL_ROUTES.UpdateConversation, { id: conversationId }),
        {
          method: IDL_ROUTES.UpdateConversation.method,
          body: JSON.stringify(input),
        },
      ),
    archiveConversation: (conversationId: string) =>
      request<{ conversation: Conversation }>(
        routePath(IDL_ROUTES.ArchiveConversation, { id: conversationId }),
        { method: IDL_ROUTES.ArchiveConversation.method },
      ),
    unarchiveConversation: (conversationId: string) =>
      request<{ conversation: Conversation }>(
        routePath(IDL_ROUTES.UnarchiveConversation, { id: conversationId }),
        { method: IDL_ROUTES.UnarchiveConversation.method },
      ),
    pinConversation: (conversationId: string) =>
      request<{ conversationId: string; pinnedAt: string }>(
        routePath(IDL_ROUTES.PinConversation, { id: conversationId }),
        { method: IDL_ROUTES.PinConversation.method },
      ),
    unpinConversation: (conversationId: string) =>
      request<void>(
        routePath(IDL_ROUTES.UnpinConversation, { id: conversationId }),
        { method: IDL_ROUTES.UnpinConversation.method },
      ),
  };
}
