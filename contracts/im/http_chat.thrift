namespace go im.chat

// Public HTTP wire contract for the Teamie Chat service.
// Kept independent from any Agent runtime or Eino types.

struct UserStatusDTO {
  1: optional string emoji (api.body="emoji")
  2: optional string text (api.body="text")
  3: optional string expiresAt (api.body="expiresAt")
  4: optional string availability (api.body="availability")
}

struct UserDTO {
  1: required string id (api.body="id")
  2: required string email (api.body="email")
  3: required string displayName (api.body="displayName")
  4: required string kind (api.body="kind")
  5: required string platformRole (api.body="platformRole")
  6: required string createdAt (api.body="createdAt")
  7: optional string avatarVersion (api.body="avatarVersion")
  8: optional UserStatusDTO status (api.body="status")
}

struct WorkspaceDTO {
  1: required string id (api.body="id")
  2: required string name (api.body="name")
  3: required string createdBy (api.body="createdBy")
  4: required string createdAt (api.body="createdAt")
  5: optional string ownerId (api.body="ownerId")
}

struct InviteWorkspaceDTO {
  1: required string id (api.body="id")
  2: required string name (api.body="name")
}

struct MemberDTO {
  1: required string userId (api.body="userId")
  2: required string displayName (api.body="displayName")
  3: required string role (api.body="role")
  4: required string kind (api.body="kind")
  5: optional string avatarVersion (api.body="avatarVersion")
  6: optional UserStatusDTO status (api.body="status")
}

struct ConversationDTO {
  1: required string id (api.body="id")
  2: required string workspaceId (api.body="workspaceId")
  3: required string type (api.body="type")
  4: required string name (api.body="name")
  5: required list<string> memberIds (api.body="memberIds")
  6: required i64 lastSeq (api.body="lastSeq")
  7: required i64 readSeq (api.body="readSeq")
  8: required string updatedAt (api.body="updatedAt")
  9: optional string createdBy (api.body="createdBy")
  10: required bool canManageMembers (api.body="canManageMembers")
  11: optional string notificationLevel (api.body="notificationLevel")
  12: optional i64 manualUnreadSeq (api.body="manualUnreadSeq")
  13: optional string topic (api.body="topic")
  14: optional string archivedAt (api.body="archivedAt")
  15: optional string archivedBy (api.body="archivedBy")
  16: optional string pinnedAt (api.body="pinnedAt")
}

struct AttachmentImageDTO {
  1: required i64 width (api.body="width")
  2: required i64 height (api.body="height")
}

struct AttachmentDTO {
  1: required string id (api.body="id")
  2: required string filename (api.body="filename")
  3: required string mediaType (api.body="mediaType")
  4: required i64 sizeBytes (api.body="sizeBytes")
  5: required string sha256 (api.body="sha256")
  6: optional AttachmentImageDTO image (api.body="image")
}

struct AttachmentLimitsDTO {
  1: required i64 maxFileBytes (api.body="maxFileBytes")
  2: required i64 maxFilesPerMessage (api.body="maxFilesPerMessage")
}

struct MentionDTO {
  1: optional string userId (api.body="userId")
  2: required i64 start (api.body="start")
  3: required i64 end (api.body="end")
  4: optional string kind (api.body="kind")
  5: optional list<string> recipientIds (api.body="recipientIds")
  6: optional i64 recipientCount (api.body="recipientCount")
}

struct ReactionDTO {
  1: required string emoji (api.body="emoji")
  2: required i64 count (api.body="count")
  3: required list<string> userIds (api.body="userIds")
}

struct ForwardSourceDTO {
  1: required string conversationId (api.body="conversationId")
  2: required string messageId (api.body="messageId")
}

struct ForwardBatchSourceDTO {
  1: required string conversationId (api.body="conversationId")
  2: required list<string> messageIds (api.body="messageIds")
}

struct ForwardedBundlePreviewItemDTO {
  1: required string senderName (api.body="senderName")
  2: required string senderKind (api.body="senderKind")
  3: required string preview (api.body="preview")
}

struct ForwardedBundleSummaryDTO {
  1: required string title (api.body="title")
  2: required string sourceConversationId (api.body="sourceConversationId")
  3: required string sourceConversationType (api.body="sourceConversationType")
  4: required i64 itemCount (api.body="itemCount")
  5: required list<ForwardedBundlePreviewItemDTO> preview (api.body="preview")
  6: optional i64 attachmentCount (api.body="attachmentCount")
}

struct ForwardedSnapshotDTO {
  1: required string sourceConversationId (api.body="sourceConversationId")
  2: required string sourceMessageId (api.body="sourceMessageId")
  3: required string senderId (api.body="senderId")
  4: required string senderName (api.body="senderName")
  5: required string senderKind (api.body="senderKind")
  6: required string createdAt (api.body="createdAt")
  7: required string body (api.body="body")
  8: optional list<MentionDTO> mentions (api.body="mentions")
  9: optional list<AttachmentDTO> attachments (api.body="attachments")
}

struct MessageDTO {
  1: required string id (api.body="id")
  2: required string conversationId (api.body="conversationId")
  3: required string senderId (api.body="senderId")
  4: required string senderName (api.body="senderName")
  5: required string senderKind (api.body="senderKind")
  6: required string clientMessageId (api.body="clientMessageId")
  7: required i64 seq (api.body="seq")
  8: required string body (api.body="body")
  9: optional string replyToId (api.body="replyToId")
  10: required string createdAt (api.body="createdAt")
  11: optional string editedAt (api.body="editedAt")
  12: optional string retractedAt (api.body="retractedAt")
  13: optional list<AttachmentDTO> attachments (api.body="attachments")
  14: optional list<MentionDTO> mentions (api.body="mentions")
  15: optional list<ReactionDTO> reactions (api.body="reactions")
  16: optional string reactionsVersion (api.body="reactionsVersion")
  17: optional ForwardedSnapshotDTO forwarded (api.body="forwarded")
  18: optional ForwardedBundleSummaryDTO forwardedBundle (api.body="forwardedBundle")
}

struct EventDTO {
  1: required string id (api.body="id")
  2: required string type (api.body="type")
  3: optional string conversationId (api.body="conversationId")
  4: optional string workspaceId (api.body="workspaceId")
  5: optional MessageDTO message (api.body="message")
  6: optional ConversationDTO conversation (api.body="conversation")
  7: optional i64 readSeq (api.body="readSeq")
  8: required string createdAt (api.body="createdAt")
  9: optional string messageId (api.body="messageId")
  10: optional list<ReactionDTO> reactions (api.body="reactions")
  11: optional string notificationLevel (api.body="notificationLevel")
  12: optional string reactionsVersion (api.body="reactionsVersion")
  13: optional i64 manualUnreadSeq (api.body="manualUnreadSeq")
  14: optional bool pinned (api.body="pinned")
  15: optional string pinnedBy (api.body="pinnedBy")
  16: optional string pinnedAt (api.body="pinnedAt")
  17: optional string pinsVersion (api.body="pinsVersion")
  18: optional bool saved (api.body="saved")
  19: optional string savedAt (api.body="savedAt")
  20: optional WorkspaceDTO workspace (api.body="workspace")
}

struct AttentionConversationDTO {
  1: required string id (api.body="id")
  2: required string workspaceId (api.body="workspaceId")
  3: required string name (api.body="name")
  4: required string type (api.body="type")
}

struct AttentionItemDTO {
  1: required MessageDTO message (api.body="message")
  2: required AttentionConversationDTO conversation (api.body="conversation")
  3: required string workspaceName (api.body="workspaceName")
  4: required list<string> reasons (api.body="reasons")
  5: required bool isRead (api.body="isRead")
}

struct WorkspaceSearchItemDTO {
  1: required MessageDTO message (api.body="message")
  2: required AttentionConversationDTO conversation (api.body="conversation")
}

struct GlobalSearchItemDTO {
  1: required MessageDTO message (api.body="message")
  2: required AttentionConversationDTO conversation (api.body="conversation")
  3: required string workspaceName (api.body="workspaceName")
}

struct ConversationAttachmentItemDTO {
  1: required AttachmentDTO attachment (api.body="attachment")
  2: required string messageId (api.body="messageId")
  3: required i64 messageSeq (api.body="messageSeq")
  4: required string senderId (api.body="senderId")
  5: required string senderName (api.body="senderName")
  6: required string senderKind (api.body="senderKind")
  7: required string createdAt (api.body="createdAt")
  8: required bool isForwarded (api.body="isForwarded")
}

struct EmptyResp {}

struct GetBootstrapReq {}

struct BootstrapResp {
  1: required UserDTO user (api.body="user")
  2: required list<WorkspaceDTO> workspaces (api.body="workspaces")
  3: required list<ConversationDTO> conversations (api.body="conversations")
  4: required map<string, bool> capabilities (api.body="capabilities")
  5: required string flagsRevision (api.body="flagsRevision")
  6: required string syncCursor (api.body="syncCursor")
  7: required AttachmentLimitsDTO attachmentLimits (api.body="attachmentLimits")
}

struct CreateWorkspaceReq {
  1: required string name (api.body="name")
}

struct CreateWorkspaceResp {
  1: required WorkspaceDTO workspace (api.body="workspace")
  2: required ConversationDTO conversation (api.body="conversation")
}

struct WorkspaceResp {
  1: required WorkspaceDTO workspace (api.body="workspace")
}

struct UpdateWorkspaceReq {
  1: required string id (api.path="id", go.tag="json:\"-\"")
  2: required string name (api.body="name")
}

struct TransferWorkspaceOwnerReq {
  1: required string id (api.path="id", go.tag="json:\"-\"")
  2: required string targetUserId (api.body="targetUserId")
}

struct ListWorkspaceMembersReq {
  1: required string id (api.path="id")
}

struct ListWorkspaceMembersResp {
  1: required list<MemberDTO> members (api.body="members")
}

struct CreateWorkspaceInviteReq {
  1: required string id (api.path="id")
}

struct CreateWorkspaceInviteResp {
  1: required string code (api.body="code")
  2: required string expiresAt (api.body="expiresAt")
  3: required string url (api.body="url")
}

struct GetInviteReq {
  1: required string code (api.path="code")
}

struct GetInviteResp {
  1: required InviteWorkspaceDTO workspace (api.body="workspace")
  2: required string expiresAt (api.body="expiresAt")
}

struct AcceptInviteReq {
  1: required string code (api.path="code")
}

struct AcceptInviteResp {
  1: required WorkspaceDTO workspace (api.body="workspace")
  2: required list<ConversationDTO> conversations (api.body="conversations")
}

struct RemoveWorkspaceMemberReq {
  1: required string id (api.path="id")
  2: required string userId (api.path="userId")
}

struct ListConversationsReq {
  1: required string id (api.path="id")
}

struct ListConversationsResp {
  1: required list<ConversationDTO> conversations (api.body="conversations")
}

struct CreateConversationReq {
  1: required string id (api.path="id", go.tag="json:\"-\"")
  2: required string type (api.body="type")
  3: optional string name (api.body="name")
  4: optional list<string> memberIds (api.body="memberIds")
  5: optional string idempotencyKey (api.header="Idempotency-Key", go.tag="json:\"-\"")
}

struct ConversationResp {
  1: required ConversationDTO conversation (api.body="conversation")
}

struct AddConversationMemberReq {
  1: required string id (api.path="id", go.tag="json:\"-\"")
  2: required string userId (api.body="userId")
  3: optional string idempotencyKey (api.header="Idempotency-Key", go.tag="json:\"-\"")
}

struct RemoveConversationMemberReq {
  1: required string id (api.path="id")
  2: required string userId (api.path="userId")
}

struct DeleteConversationReq {
  1: required string id (api.path="id")
}

struct UpdateConversationReq {
  1: required string id (api.path="id", go.tag="json:\"-\"")
  2: optional string name (api.body="name")
  3: optional string topic (api.body="topic")
}

struct ArchiveConversationReq {
  1: required string id (api.path="id")
}

struct UnarchiveConversationReq {
  1: required string id (api.path="id")
}

struct PinConversationReq {
  1: required string id (api.path="id")
}

struct PinConversationResp {
  1: required string conversationId (api.body="conversationId")
  2: required string pinnedAt (api.body="pinnedAt")
}

struct UnpinConversationReq {
  1: required string id (api.path="id")
}

struct ListMessagesReq {
  1: required string id (api.path="id")
  2: optional string beforeSeq (api.query="beforeSeq")
  3: optional string aroundSeq (api.query="aroundSeq")
  4: optional string limit (api.query="limit")
  5: optional string q (api.query="q")
  6: optional string content (api.query="content")
}

struct ListMessagesResp {
  1: required list<MessageDTO> messages (api.body="messages")
  2: required bool hasMore (api.body="hasMore")
}

struct GetMessageReq {
  1: required string id (api.path="id")
  2: required string messageId (api.path="messageId")
}

struct MessageResp {
  1: required MessageDTO message (api.body="message")
}

struct SendMessageReq {
  1: required string id (api.path="id", go.tag="json:\"-\"")
  2: required string clientMessageId (api.body="clientMessageId")
  3: required string body (api.body="body")
  4: optional string replyToId (api.body="replyToId")
  5: optional list<string> attachmentIds (api.body="attachmentIds")
  6: optional list<MentionDTO> mentions (api.body="mentions")
  7: optional ForwardSourceDTO forwardOf (api.body="forwardOf")
  8: optional ForwardBatchSourceDTO forwardBatchOf (api.body="forwardBatchOf")
}

struct ForwardedBundleItemDTO {
  1: required i64 itemIndex (api.body="itemIndex")
  2: required string sourceMessageId (api.body="sourceMessageId")
  3: required string senderId (api.body="senderId")
  4: required string senderName (api.body="senderName")
  5: required string senderKind (api.body="senderKind")
  6: required string createdAt (api.body="createdAt")
  7: required string body (api.body="body")
  8: optional list<MentionDTO> mentions (api.body="mentions")
  9: optional list<AttachmentDTO> attachments (api.body="attachments")
  10: optional ForwardedSnapshotDTO forwarded (api.body="forwarded")
  11: optional ForwardedBundleSummaryDTO forwardedBundle (api.body="forwardedBundle")
}

struct ListForwardedBundleItemsReq {
  1: required string id (api.path="id")
  2: required string messageId (api.path="messageId")
  3: optional string afterIndex (api.query="afterIndex")
  4: optional string limit (api.query="limit")
}

struct ListForwardedBundleItemsResp {
  1: required ForwardedBundleSummaryDTO summary (api.body="summary")
  2: required list<ForwardedBundleItemDTO> items (api.body="items")
  3: required bool hasMore (api.body="hasMore")
  4: optional i64 nextAfterIndex (api.body="nextAfterIndex")
}

struct EditMessageReq {
  1: required string id (api.path="id", go.tag="json:\"-\"")
  2: required string messageId (api.path="messageId", go.tag="json:\"-\"")
  3: required string body (api.body="body")
  4: optional list<MentionDTO> mentions (api.body="mentions")
}

struct RetractMessageReq {
  1: required string id (api.path="id")
  2: required string messageId (api.path="messageId")
}

struct MarkReadReq {
  1: required string id (api.path="id", go.tag="json:\"-\"")
  2: required i64 seq (api.body="seq")
}

struct MarkReadResp {
  1: required i64 readSeq (api.body="readSeq")
  2: optional i64 manualUnreadSeq (api.body="manualUnreadSeq")
}

struct PutReactionReq {
  1: required string id (api.path="id")
  2: required string messageId (api.path="messageId")
  3: required string emoji (api.path="emoji")
}

struct DeleteReactionReq {
  1: required string id (api.path="id")
  2: required string messageId (api.path="messageId")
  3: required string emoji (api.path="emoji")
}

struct ReactionsResp {
  1: required list<ReactionDTO> reactions (api.body="reactions")
  2: required string reactionsVersion (api.body="reactionsVersion")
}

struct ReadSeqCountDTO {
  1: required i64 readSeq (api.body="readSeq")
  2: required i64 count (api.body="count")
}

struct MemberReadReceiptDTO {
  1: required string userId (api.body="userId")
  2: required i64 readSeq (api.body="readSeq")
}

struct GetReadReceiptsReq {
  1: required string id (api.path="id")
}

struct ReadReceiptsResp {
  1: required string conversationId (api.body="conversationId")
  2: required i64 eligibleCount (api.body="eligibleCount")
  3: required list<ReadSeqCountDTO> readSeqCounts (api.body="readSeqCounts")
  4: optional list<MemberReadReceiptDTO> members (api.body="members")
}

struct SetNotificationLevelReq {
  1: required string id (api.path="id", go.tag="json:\"-\"")
  2: required string level (api.body="level")
}

struct NotificationLevelResp {
  1: required string conversationId (api.body="conversationId")
  2: required string notificationLevel (api.body="notificationLevel")
}

struct SearchWorkspaceMessagesReq {
  1: required string id (api.path="id")
  2: optional string q (api.query="q")
  3: optional string cursor (api.query="cursor")
  4: optional string limit (api.query="limit")
}

struct WorkspaceSearchPageResp {
  1: required list<WorkspaceSearchItemDTO> items (api.body="items")
  2: optional string cursor (api.body="cursor")
}

struct SearchMessagesReq {
  1: optional string q (api.query="q")
  2: optional string workspaceId (api.query="workspaceId")
  3: optional string conversationId (api.query="conversationId")
  4: optional string senderId (api.query="senderId")
  5: optional string hasFiles (api.query="hasFiles")
  6: optional string after (api.query="after")
  7: optional string before (api.query="before")
  8: optional string cursor (api.query="cursor")
  9: optional string limit (api.query="limit")
  10: optional string fileType (api.query="fileType")
}

struct GlobalSearchPageResp {
  1: required list<GlobalSearchItemDTO> items (api.body="items")
  2: optional string cursor (api.body="cursor")
}

struct ListConversationAttachmentsReq {
  1: required string id (api.path="id")
  2: optional string kind (api.query="kind")
  3: optional string q (api.query="q")
  4: optional string cursor (api.query="cursor")
  5: optional string limit (api.query="limit")
}

struct ListConversationAttachmentsResp {
  1: required list<ConversationAttachmentItemDTO> items (api.body="items")
  2: optional string cursor (api.body="cursor")
}

struct GetAttentionReq {
  1: optional string cursor (api.query="cursor")
  2: optional string limit (api.query="limit")
  3: optional string unreadOnly (api.query="unreadOnly")
  4: optional string messageId (api.query="messageId")
}

struct AttentionUnreadDTO {
  1: required string conversationId (api.body="conversationId")
  2: required i64 unreadCount (api.body="unreadCount")
}

struct AttentionPageResp {
  1: required list<AttentionItemDTO> items (api.body="items")
  2: optional string cursor (api.body="cursor")
  3: required i64 unreadCount (api.body="unreadCount")
  4: required i64 channelUnreadCount (api.body="channelUnreadCount")
  5: optional list<AttentionUnreadDTO> attentionUnreadByConversation (api.body="attentionUnreadByConversation", go.tag="json:\"attentionUnreadByConversation\"")
}

struct SyncReq {
  1: optional string cursor (api.query="cursor")
  2: optional string limit (api.query="limit")
}

struct SyncResp {
  1: required list<EventDTO> events (api.body="events")
  2: required string cursor (api.body="cursor")
  3: required bool hasMore (api.body="hasMore")
}

struct UploadAttachmentReq {
  1: required string id (api.path="id")
  2: optional string idempotencyKey (api.header="Idempotency-Key")
  3: required string filename
  4: required binary content
}

struct AttachmentResp {
  1: required AttachmentDTO attachment (api.body="attachment")
}

struct GetAttachmentUploadReq {
  1: required string id (api.path="id")
  2: required string uploadKey (api.path="uploadKey")
}

struct DeletePendingAttachmentReq {
  1: required string id (api.path="id")
  2: required string attachmentId (api.path="attachmentId")
}

struct DownloadAttachmentReq {
  1: required string id (api.path="id")
  2: required string attachmentId (api.path="attachmentId")
}

struct DownloadAttachmentResp {
  1: required AttachmentDTO attachment
  2: required binary content
}

struct AnnouncementDTO {
  1: required string id (api.body="id")
  2: required i64 seq (api.body="seq")
  3: required string title (api.body="title")
  4: required string body (api.body="body")
  5: required string authorId (api.body="authorId")
  6: required string authorName (api.body="authorName")
  7: required string createdAt (api.body="createdAt")
}

struct ListAnnouncementsReq {
  1: optional string beforeSeq (api.query="beforeSeq")
  2: optional string limit (api.query="limit")
}

struct ListAnnouncementsResp {
  1: required list<AnnouncementDTO> items (api.body="items")
  2: required i64 latestSeq (api.body="latestSeq")
  3: required i64 readSeq (api.body="readSeq")
  4: required bool hasMore (api.body="hasMore")
}

struct MarkAnnouncementsReadReq {
  1: required i64 seq (api.body="seq")
}

struct MarkAnnouncementsReadResp {
  1: required i64 readSeq (api.body="readSeq")
}

struct CreateAnnouncementReq {
  1: required string title (api.body="title")
  2: required string body (api.body="body")
}

struct AnnouncementResp {
  1: required AnnouncementDTO announcement (api.body="announcement")
}

struct DeleteAnnouncementReq {
  1: required string id (api.path="id")
}

struct PinDTO {
  1: required MessageDTO message (api.body="message")
  2: required string pinnedBy (api.body="pinnedBy")
  3: required string pinnedByName (api.body="pinnedByName")
  4: required string pinnedAt (api.body="pinnedAt")
}

struct PutPinReq {
  1: required string id (api.path="id")
  2: required string messageId (api.path="messageId")
}

struct PutPinResp {
  1: required PinDTO pin (api.body="pin")
  2: required string pinsVersion (api.body="pinsVersion")
}

struct DeletePinReq {
  1: required string id (api.path="id")
  2: required string messageId (api.path="messageId")
}

struct DeletePinResp {
  1: required string pinsVersion (api.body="pinsVersion")
}

struct ListPinsReq {
  1: required string id (api.path="id")
}

struct ListPinsResp {
  1: required list<PinDTO> pins (api.body="pins")
  2: required string pinsVersion (api.body="pinsVersion")
}

struct SavedMarkerDTO {
  1: required string conversationId (api.body="conversationId")
  2: required string messageId (api.body="messageId")
  3: required string savedAt (api.body="savedAt")
}

struct SaveMessageReq {
  1: required string id (api.path="id")
  2: required string messageId (api.path="messageId")
}

struct SaveMessageResp {
  1: required SavedMarkerDTO saved (api.body="saved")
}

struct UnsaveMessageReq {
  1: required string id (api.path="id")
  2: required string messageId (api.path="messageId")
}

struct SavedItemDTO {
  1: required MessageDTO message (api.body="message")
  2: required AttentionConversationDTO conversation (api.body="conversation")
  3: required string workspaceName (api.body="workspaceName")
  4: required string savedAt (api.body="savedAt")
}

struct ListSavedReq {
  1: optional string cursor (api.query="cursor")
  2: optional string limit (api.query="limit")
}

struct ListSavedResp {
  1: required list<SavedItemDTO> items (api.body="items")
  2: optional string cursor (api.body="cursor")
}

struct ListConversationSavedReq {
  1: required string id (api.path="id")
}

struct ListConversationSavedResp {
  1: required list<string> messageIds (api.body="messageIds")
}

struct BatchSaveMessagesReq {
  1: required string id (api.path="id", go.tag="json:\"-\"")
  2: required list<string> messageIds (api.body="messageIds")
}

struct BatchSaveMessagesResp {
  1: required list<SavedMarkerDTO> saved (api.body="saved")
  2: required i64 savedCount (api.body="savedCount")
  3: required i64 skippedCount (api.body="skippedCount")
}

struct MarkUnreadReq {
  1: required string id (api.path="id", go.tag="json:\"-\"")
  2: required i64 seq (api.body="seq")
}

struct MarkUnreadResp {
  1: required string conversationId (api.body="conversationId")
  2: required i64 manualUnreadSeq (api.body="manualUnreadSeq")
}

struct ClearUnreadReq {
  1: required string id (api.path="id")
}

struct DownloadAttachmentThumbnailReq {
  1: required string id (api.path="id")
  2: required string attachmentId (api.path="attachmentId")
}

service ChatHTTPService {
  BootstrapResp GetBootstrap(1: GetBootstrapReq req) (api.get="/api/v1/bootstrap")
  CreateWorkspaceResp CreateWorkspace(1: CreateWorkspaceReq req) (api.post="/api/v1/workspaces", api.status="201")
  WorkspaceResp UpdateWorkspace(1: UpdateWorkspaceReq req) (api.patch="/api/v1/workspaces/:id")
  WorkspaceResp TransferWorkspaceOwner(1: TransferWorkspaceOwnerReq req) (api.post="/api/v1/workspaces/:id/owner")
  ListWorkspaceMembersResp ListWorkspaceMembers(1: ListWorkspaceMembersReq req) (api.get="/api/v1/workspaces/:id/members")
  CreateWorkspaceInviteResp CreateWorkspaceInvite(1: CreateWorkspaceInviteReq req) (api.post="/api/v1/workspaces/:id/invites", api.status="201")
  GetInviteResp GetInvite(1: GetInviteReq req) (api.get="/api/v1/invites/:code")
  AcceptInviteResp AcceptInvite(1: AcceptInviteReq req) (api.post="/api/v1/invites/:code/accept")
  EmptyResp RemoveWorkspaceMember(1: RemoveWorkspaceMemberReq req) (api.delete="/api/v1/workspaces/:id/members/:userId")
  ListConversationsResp ListConversations(1: ListConversationsReq req) (api.get="/api/v1/workspaces/:id/conversations")
  ConversationResp CreateConversation(1: CreateConversationReq req) (api.post="/api/v1/workspaces/:id/conversations", api.status="201")
  ConversationResp UpdateConversation(1: UpdateConversationReq req) (api.patch="/api/v1/conversations/:id")
  ConversationResp ArchiveConversation(1: ArchiveConversationReq req) (api.post="/api/v1/conversations/:id/archive")
  ConversationResp UnarchiveConversation(1: UnarchiveConversationReq req) (api.delete="/api/v1/conversations/:id/archive")
  PinConversationResp PinConversation(1: PinConversationReq req) (api.put="/api/v1/conversations/:id/pinned")
  EmptyResp UnpinConversation(1: UnpinConversationReq req) (api.delete="/api/v1/conversations/:id/pinned")
  ConversationResp AddConversationMember(1: AddConversationMemberReq req) (api.post="/api/v1/conversations/:id/members")
  ConversationResp RemoveConversationMember(1: RemoveConversationMemberReq req) (api.delete="/api/v1/conversations/:id/members/:userId")
  EmptyResp DeleteConversation(1: DeleteConversationReq req) (api.delete="/api/v1/conversations/:id")
  ListMessagesResp ListMessages(1: ListMessagesReq req) (api.get="/api/v1/conversations/:id/messages")
  MessageResp GetMessage(1: GetMessageReq req) (api.get="/api/v1/conversations/:id/messages/:messageId")
  MessageResp SendMessage(1: SendMessageReq req) (api.post="/api/v1/conversations/:id/messages", api.status="201")
  ListForwardedBundleItemsResp ListForwardedBundleItems(1: ListForwardedBundleItemsReq req) (api.get="/api/v1/conversations/:id/messages/:messageId/forwarded-items")
  MessageResp EditMessage(1: EditMessageReq req) (api.patch="/api/v1/conversations/:id/messages/:messageId")
  MessageResp RetractMessage(1: RetractMessageReq req) (api.delete="/api/v1/conversations/:id/messages/:messageId")
  ReactionsResp PutReaction(1: PutReactionReq req) (api.put="/api/v1/conversations/:id/messages/:messageId/reactions/:emoji")
  ReactionsResp DeleteReaction(1: DeleteReactionReq req) (api.delete="/api/v1/conversations/:id/messages/:messageId/reactions/:emoji")
  PutPinResp PutPin(1: PutPinReq req) (api.put="/api/v1/conversations/:id/pins/:messageId")
  DeletePinResp DeletePin(1: DeletePinReq req) (api.delete="/api/v1/conversations/:id/pins/:messageId")
  ListPinsResp ListPins(1: ListPinsReq req) (api.get="/api/v1/conversations/:id/pins")
  SaveMessageResp SaveMessage(1: SaveMessageReq req) (api.put="/api/v1/conversations/:id/messages/:messageId/saved")
  EmptyResp UnsaveMessage(1: UnsaveMessageReq req) (api.delete="/api/v1/conversations/:id/messages/:messageId/saved")
  ListSavedResp ListSaved(1: ListSavedReq req) (api.get="/api/v1/saved")
  ListConversationSavedResp ListConversationSaved(1: ListConversationSavedReq req) (api.get="/api/v1/conversations/:id/saved")
  BatchSaveMessagesResp BatchSaveMessages(1: BatchSaveMessagesReq req) (api.post="/api/v1/conversations/:id/saved/batch")
  MarkReadResp MarkRead(1: MarkReadReq req) (api.post="/api/v1/conversations/:id/read")
  MarkUnreadResp MarkUnread(1: MarkUnreadReq req) (api.post="/api/v1/conversations/:id/unread")
  EmptyResp ClearUnread(1: ClearUnreadReq req) (api.delete="/api/v1/conversations/:id/unread")
  ReadReceiptsResp GetReadReceipts(1: GetReadReceiptsReq req) (api.get="/api/v1/conversations/:id/read-receipts")
  NotificationLevelResp SetNotificationLevel(1: SetNotificationLevelReq req) (api.put="/api/v1/conversations/:id/notification-level")
  WorkspaceSearchPageResp SearchWorkspaceMessages(1: SearchWorkspaceMessagesReq req) (api.get="/api/v1/workspaces/:id/messages/search")
  GlobalSearchPageResp SearchMessages(1: SearchMessagesReq req) (api.get="/api/v1/messages/search")
  AttentionPageResp GetAttention(1: GetAttentionReq req) (api.get="/api/v1/attention")
  SyncResp Sync(1: SyncReq req) (api.get="/api/v1/sync")
  ListConversationAttachmentsResp ListConversationAttachments(1: ListConversationAttachmentsReq req) (api.get="/api/v1/conversations/:id/attachments")
  AttachmentResp UploadAttachment(1: UploadAttachmentReq req) (api.post="/api/v1/conversations/:id/attachments")
  AttachmentResp GetAttachmentUpload(1: GetAttachmentUploadReq req) (api.get="/api/v1/conversations/:id/attachment-uploads/:uploadKey")
  EmptyResp DeletePendingAttachment(1: DeletePendingAttachmentReq req) (api.delete="/api/v1/conversations/:id/attachments/:attachmentId")
  DownloadAttachmentResp DownloadAttachment(1: DownloadAttachmentReq req) (api.get="/api/v1/conversations/:id/attachments/:attachmentId/content")
  DownloadAttachmentResp DownloadAttachmentThumbnail(1: DownloadAttachmentThumbnailReq req) (api.get="/api/v1/conversations/:id/attachments/:attachmentId/thumbnail")
  ListAnnouncementsResp ListAnnouncements(1: ListAnnouncementsReq req) (api.get="/api/v1/announcements")
  MarkAnnouncementsReadResp MarkAnnouncementsRead(1: MarkAnnouncementsReadReq req) (api.post="/api/v1/announcements/read")
  AnnouncementResp CreateAnnouncement(1: CreateAnnouncementReq req) (api.post="/api/v1/admin/announcements", api.status="201")
  EmptyResp DeleteAnnouncement(1: DeleteAnnouncementReq req) (api.delete="/api/v1/admin/announcements/:id")
}
