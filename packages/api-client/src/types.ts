import type {
  MarketplaceAppDTO, DeveloperMarketplaceAppDTO, MarketplaceEndpointVerificationDTO,
  DiscoveredMCPToolDTO, EndpointProbeCheckDTO, MarketplaceAppReviewDTO,
  CreateMarketplaceAppReq, CreateDeveloperMarketplaceAppReq, UpdateMarketplaceAppReq,
  CreatedMarketplaceAppResp, CreatedDeveloperMarketplaceAppResp,
  RotateMarketplaceAppSecretResp, RotateDeveloperMarketplaceAppSecretResp,
  DeveloperMarketplaceAppDetailResp, VerifyMarketplaceAppResp, ConversationAppSessionResp,
  AdminModelConfigResp,
  AdminModelGatewayOpsResp,
  AdminModelGatewayUsageResp,
  AdminModelOpsDTO,
  AdminModelProfileDTO,
  AdminModelProviderDTO,
  AdminProviderOpsDTO,
  GatewayCapacityDTO,
  GatewayModelUsageDTO,
  GatewayProviderUsageDTO,
  GatewayUsageBucketDTO,
  GatewayUsageErrorDTO,
  GatewayUsageSummaryDTO,
  AdminUserPageResp,
  AnnouncementDTO,
  AnnouncementResp,
  AttachmentDTO,
  AttachmentImageDTO,
  AttachmentLimitsDTO,
  AttentionItemDTO,
  AttentionPageResp,
  BatchSaveMessagesResp,
  BootstrapResp,
  ConversationAttachmentItemDTO,
  ConversationDTO,
  CreateAdminModelProfileReq,
  CreateAdminModelProviderReq,
  CreateAnnouncementReq,
  CreatePasswordResetLinkResp,
  DeletePinResp,
  EventDTO,
  ForwardBatchSourceDTO,
  ForwardedBundleItemDTO,
  ForwardedBundlePreviewItemDTO,
  ForwardedBundleSummaryDTO,
  ForwardedSnapshotDTO,
  ForwardSourceDTO,
  GlobalSearchItemDTO,
  GlobalSearchPageResp,
  ListAnnouncementsResp,
  ListConversationAttachmentsResp,
  ListConversationSavedResp,
  ListForwardedBundleItemsResp,
  ListMessagesResp,
  ListPinsResp,
  ListSavedResp,
  MarkAnnouncementsReadResp,
  MarkUnreadResp,
  MemberDTO,
  MemberReadReceiptDTO,
  MentionDTO,
  MessageDTO,
  ModelCatalogResp,
  ModelConfigDTO,
  PasswordResetDTO,
  PasswordResetInspectionResp,
  PinDTO,
  PresenceItemDTO,
  PublicAgentDTO,
  PublicModelOptionDTO,
  PutPinResp,
  PushConfigResp,
  PushSubscriptionDTO,
  PushSubscriptionResp,
  ListPushSubscriptionsResp,
  UpsertPushSubscriptionReq,
  ReactionDTO,
  ReadReceiptsResp,
  ReadSeqCountDTO,
  RegistrationInviteDTO,
  RegistrationMetadataResp,
  SavedItemDTO,
  SavedMarkerDTO,
  SaveMessageResp,
  SessionResp,
  SyncResp,
  UpdateAdminModelProfileReq,
  UpdateAdminModelProviderReq,
  UpdateAdminModelRoutingReq,
  UpdateAdminWebSearchConfigReq,
  UserDTO,
  UserStatusDTO,
  WebSearchConfigDTO,
  WorkspaceDTO,
  WorkspaceSearchItemDTO,
  WorkspaceSearchPageResp,
} from "./generated";

export * from "./generated";

export type UserAvailability = "auto" | "busy" | "dnd";
export type UserStatus = Omit<UserStatusDTO, "availability"> & {
  availability?: UserAvailability;
};
export type UpdateStatusInput = {
  emoji?: string;
  text?: string;
  expiresAt?: string;
  availability?: UserAvailability;
};
export type User = Omit<UserDTO, "kind" | "platformRole" | "status"> & {
  kind: "human" | "agent";
  platformRole: "admin" | "user";
  status?: UserStatus;
};
export type Session = Omit<SessionResp, "user"> & { user: User };
export type RegistrationPolicy = Omit<RegistrationMetadataResp, "mode"> & {
  mode: "invite";
};
export type RegistrationInvite = RegistrationInviteDTO;
export type CreatedRegistrationInvite = {
  invite: Pick<RegistrationInvite, "id" | "createdAt" | "expiresAt"> & {
    code: string;
  };
  url: string;
};
export type PlatformUsersPage = Omit<AdminUserPageResp, "users"> & {
  users: User[];
};
export type PasswordResetLink = PasswordResetDTO;
export type CreatedPasswordResetLink = CreatePasswordResetLinkResp;
export type PasswordResetInspection = PasswordResetInspectionResp;
export type Workspace = WorkspaceDTO;
export function isWorkspaceOwner(
  workspace: Pick<Workspace, "createdBy" | "ownerId"> | undefined,
  userId: string,
): boolean {
  return Boolean(workspace && (workspace.ownerId || workspace.createdBy) === userId);
}
export type NotificationLevel = "all" | "mentions" | "none";
export type Conversation = Omit<
  ConversationDTO,
  "type" | "canManageMembers" | "notificationLevel"
> & {
  type: "channel" | "direct" | "group";
  canManageMembers?: boolean;
  notificationLevel?: NotificationLevel;
};
export type Member = Omit<MemberDTO, "role" | "kind" | "status"> & {
  role: "owner" | "member";
  kind: "human" | "agent";
  status?: UserStatus;
  ownerId?: string;
  ownerName?: string;
};
export type Agent = PublicAgentDTO;
export type AgentProfileInput = {
  name: string;
  description?: string;
  workspaceIds: string[];
  enabled?: boolean;
  modelId?: string;
};
export type WebSearchGatewayConfig = WebSearchConfigDTO;
export type AdminModelProvider = AdminModelProviderDTO;
export type AdminModelProfile = AdminModelProfileDTO;
export type PublicModelOption = PublicModelOptionDTO;
export type ModelCatalog = ModelCatalogResp;
export type CreateModelProviderInput = CreateAdminModelProviderReq;
export type UpdateModelProviderInput = Omit<UpdateAdminModelProviderReq, "id">;
export type CreateModelProfileInput = CreateAdminModelProfileReq;
export type UpdateModelProfileInput = Omit<UpdateAdminModelProfileReq, "id">;
export type ModelGatewayConfig = Omit<
  ModelConfigDTO,
  "contextWindowTokens" | "webSearch"
> & {
  contextWindowTokens?: number;
  webSearch?: WebSearchGatewayConfig;
};
export type ModelGateway = Omit<AdminModelConfigResp, "config" | "status"> & {
  config: ModelGatewayConfig;
  status: "unconfigured" | "ready" | "disabled";
};
export type WebSearchInput = UpdateAdminWebSearchConfigReq;
export type ModelRoutingInput = UpdateAdminModelRoutingReq;
export type Attachment = AttachmentDTO;
export type AttachmentImage = AttachmentImageDTO;
export type AttachmentLimits = AttachmentLimitsDTO;
export const defaultAttachmentLimits: AttachmentLimits = {
  maxFileBytes: 4 * 1024 * 1024,
  maxFilesPerMessage: 8,
};
export type BroadcastMentionKind = "all" | "here";
export type Mention = MentionDTO;
export type ForwardSource = ForwardSourceDTO;
export type ForwardBatchSource = ForwardBatchSourceDTO;
export type ForwardedBundlePreviewItem = Omit<
  ForwardedBundlePreviewItemDTO,
  "senderKind"
> & {
  senderKind: "human" | "agent";
};
export type ForwardedBundleSummary = Omit<
  ForwardedBundleSummaryDTO,
  "sourceConversationType" | "preview"
> & {
  sourceConversationType: Conversation["type"];
  preview: ForwardedBundlePreviewItem[];
};
export type ForwardedSnapshot = Omit<ForwardedSnapshotDTO, "senderKind"> & {
  senderKind: "human" | "agent";
};
export type ForwardedBundleItem = Omit<
  ForwardedBundleItemDTO,
  "senderKind" | "forwarded" | "forwardedBundle"
> & {
  senderKind: "human" | "agent";
  forwarded?: ForwardedSnapshot;
  forwardedBundle?: ForwardedBundleSummary;
};
export type ForwardedBundlePage = Omit<
  ListForwardedBundleItemsResp,
  "summary" | "items"
> & {
  summary: ForwardedBundleSummary;
  items: ForwardedBundleItem[];
};
export type Reaction = ReactionDTO;
export type ReadSeqCount = ReadSeqCountDTO;
export type MemberReadReceipt = MemberReadReceiptDTO;
export type ReadReceipts = ReadReceiptsResp;
export type PresenceState = "online" | "away" | "offline";
export type PresenceItem = Omit<PresenceItemDTO, "state"> & {
  state: "online" | "away";
};
export type Message = Omit<
  MessageDTO,
  "senderKind" | "forwarded" | "forwardedBundle"
> & {
  senderKind: "human" | "agent";
  forwarded?: ForwardedSnapshot;
  forwardedBundle?: ForwardedBundleSummary;
};
export type Pin = Omit<PinDTO, "message"> & { message: Message };
export type PutPinResult = Omit<PutPinResp, "pin"> & { pin: Pin };
export type DeletePinResult = DeletePinResp;
export type PinsList = Omit<ListPinsResp, "pins"> & { pins: Pin[] };
export type SavedMarker = SavedMarkerDTO;
export type SaveMessageResult = SaveMessageResp;
export type BatchSaveResult = BatchSaveMessagesResp;
export type SavedItem = Omit<SavedItemDTO, "message" | "conversation"> & {
  message: Message;
  conversation: Pick<Conversation, "id" | "workspaceId" | "name" | "type">;
};
export type SavedPage = Omit<ListSavedResp, "items"> & {
  items: SavedItem[];
};
export type ConversationSavedIds = ListConversationSavedResp;
export type MarkUnreadResult = MarkUnreadResp;
export type Bootstrap = Omit<
  BootstrapResp,
  "user" | "workspaces" | "conversations" | "attachmentLimits"
> & {
  user: User;
  workspaces: Workspace[];
  conversations: Conversation[];
  attachmentLimits?: AttachmentLimits;
};
export type SyncEvent = Omit<
  EventDTO,
  "type" | "message" | "conversation" | "workspace" | "notificationLevel"
> & {
  type:
    | "message.created"
    | "message.updated"
    | "message.retracted"
    | "conversation.created"
    | "conversation.updated"
    | "conversation.pinned"
    | "workspace.updated"
    | "membership.changed"
    | "read.updated"
    | "reaction.updated"
    | "preference.updated"
    | "pin.updated"
    | "saved.updated";
  message?: Message;
  conversation?: Conversation;
  workspace?: Workspace;
  notificationLevel?: NotificationLevel;
};
export type SyncPage = Omit<SyncResp, "events"> & {
  events: SyncEvent[];
};
export type MessagePage = Omit<ListMessagesResp, "messages"> & {
  messages: Message[];
};
export type AttentionItem = Omit<
  AttentionItemDTO,
  "message" | "conversation" | "reasons"
> & {
  message: Message;
  conversation: Pick<Conversation, "id" | "workspaceId" | "name" | "type">;
  reasons: ("mention" | "reply")[];
};
export type AttentionPage = Omit<
  AttentionPageResp,
  "items" | "channelUnreadCount"
> & {
  items: AttentionItem[];
  channelUnreadCount?: number;
};
export type WorkspaceSearchItem = Omit<
  WorkspaceSearchItemDTO,
  "message" | "conversation"
> & {
  message: Message;
  conversation: Pick<Conversation, "id" | "workspaceId" | "name" | "type">;
};
export type WorkspaceSearchPage = Omit<WorkspaceSearchPageResp, "items"> & {
  items: WorkspaceSearchItem[];
};
export type GlobalSearchItem = Omit<
  GlobalSearchItemDTO,
  "message" | "conversation"
> & {
  message: Message;
  conversation: Pick<Conversation, "id" | "workspaceId" | "name" | "type">;
};
export type GlobalSearchPage = Omit<GlobalSearchPageResp, "items"> & {
  items: GlobalSearchItem[];
};
export type SearchFileType = "image" | "video" | "audio" | "document" | "other";
export type GlobalSearchOptions = {
  q?: string;
  workspaceId?: string;
  conversationId?: string;
  senderId?: string;
  hasFiles?: boolean;
  fileType?: SearchFileType;
  after?: string;
  before?: string;
  cursor?: string;
  limit?: number;
};
export type ConversationAttachmentKind = "all" | "image" | "file";
export type ConversationAttachmentItem = Omit<
  ConversationAttachmentItemDTO,
  "senderKind"
> & {
  senderKind: "human" | "agent";
};
export type ConversationAttachmentPage = Omit<
  ListConversationAttachmentsResp,
  "items"
> & {
  items: ConversationAttachmentItem[];
};
export type ConversationAttachmentOptions = {
  kind?: ConversationAttachmentKind;
  q?: string;
  cursor?: string;
  limit?: number;
};

export type MarketplaceApp = MarketplaceAppDTO;
export type DeveloperMarketplaceApp = DeveloperMarketplaceAppDTO;
export type MarketplaceEndpointVerification = MarketplaceEndpointVerificationDTO;
export type DiscoveredMCPTool = DiscoveredMCPToolDTO;
export type EndpointProbeCheck = EndpointProbeCheckDTO;
export type MarketplaceAppReview = MarketplaceAppReviewDTO;
export type CreateMarketplaceAppInput = CreateMarketplaceAppReq;
export type CreateDeveloperMarketplaceAppInput = CreateDeveloperMarketplaceAppReq;
export type UpdateMarketplaceAppInput = Omit<UpdateMarketplaceAppReq, "id">;
export type CreatedMarketplaceApp = CreatedMarketplaceAppResp;
export type CreatedDeveloperMarketplaceApp = CreatedDeveloperMarketplaceAppResp;
export type RotatedMarketplaceAppSecret = RotateMarketplaceAppSecretResp;
export type RotatedDeveloperMarketplaceAppSecret = RotateDeveloperMarketplaceAppSecretResp;
export type DeveloperMarketplaceAppDetail = DeveloperMarketplaceAppDetailResp;
export type VerifiedMarketplaceApp = VerifyMarketplaceAppResp;
export type ConversationAppSession = ConversationAppSessionResp;

export type Announcement = AnnouncementDTO;
export type AnnouncementsPage = ListAnnouncementsResp;
export type CreateAnnouncementInput = CreateAnnouncementReq;
export type CreatedAnnouncement = AnnouncementResp;
export type MarkAnnouncementsReadResult = MarkAnnouncementsReadResp;

export type PushConfig = PushConfigResp;
export type PushSubscriptionItem = PushSubscriptionDTO;
export type PushSubscriptionList = ListPushSubscriptionsResp;
export type UpsertPushSubscriptionInput = UpsertPushSubscriptionReq;
export type PushSubscriptionResult = PushSubscriptionResp;

export type GatewayUsageWindow = "1h" | "24h" | "7d" | "30d";
export type GatewayUsageQueryOptions = {
  window?: GatewayUsageWindow;
  providerId?: string;
  modelId?: string;
  includeAdminTests?: boolean;
};
export type GatewayCapacity = GatewayCapacityDTO;
export type AdminProviderOps = AdminProviderOpsDTO;
export type AdminModelOps = AdminModelOpsDTO;
export type AdminModelGatewayOps = AdminModelGatewayOpsResp;
export type GatewayUsageSummary = GatewayUsageSummaryDTO;
export type GatewayUsageBucket = GatewayUsageBucketDTO;
export type GatewayProviderUsage = GatewayProviderUsageDTO;
export type GatewayModelUsage = GatewayModelUsageDTO;
export type GatewayUsageError = GatewayUsageErrorDTO;
export type AdminModelGatewayUsage = AdminModelGatewayUsageResp;
