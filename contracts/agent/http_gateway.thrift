namespace go agent.gateway

// HTTP and NDJSON stream wire contract for the Teamie Model Gateway service.
// Covers administrator configuration endpoints and internal runtime model/web endpoints.

struct WebSearchConfigDTO {
  1: required string provider (api.body="provider")
  2: required bool enabled (api.body="enabled")
  3: required bool hasApiKey (api.body="hasApiKey")
  4: required bool configured (api.body="configured")
  5: optional string updatedAt (api.body="updatedAt")
}

struct ModelRoutingConfigDTO {
  1: required string defaultModelId (api.body="defaultModelId")
  2: required string effectiveModelId (api.body="effectiveModelId")
}

struct UpdateAdminModelRoutingReq {
  1: required string defaultModelId (api.body="defaultModelId")
}

struct UpdateAdminWebSearchConfigReq {
  1: optional bool enabled (api.body="enabled")
  2: optional string apiKey (api.body="apiKey")
  3: optional bool clearApiKey (api.body="clearApiKey")
}

struct ModelConfigDTO {
  1: required string baseUrl (api.body="baseUrl")
  2: required string model (api.body="model")
  3: required i64 contextWindowTokens (api.body="contextWindowTokens")
  4: required bool hasApiKey (api.body="hasApiKey")
  5: required bool enabled (api.body="enabled")
  6: required bool configured (api.body="configured")
  7: required WebSearchConfigDTO webSearch (api.body="webSearch")
  8: required string updatedAt (api.body="updatedAt")
}

struct AdminModelProviderDTO {
  1: required string id (api.body="id")
  2: required string displayName (api.body="displayName")
  3: required string baseUrl (api.body="baseUrl")
  4: required bool hasApiKey (api.body="hasApiKey")
  5: required bool enabled (api.body="enabled")
  6: required bool configured (api.body="configured")
  7: required i32 modelCount (api.body="modelCount")
  8: required string updatedAt (api.body="updatedAt")
}

struct ModelLastTest {
  1: required bool ok (api.body="ok")
  2: required string testedAt (api.body="testedAt")
  3: optional i64 latencyMs (api.body="latencyMs")
  4: optional string errorCode (api.body="errorCode")
}

struct AdminModelProfileDTO {
  1: required string id (api.body="id")
  2: required string displayName (api.body="displayName")
  3: required string description (api.body="description")
  4: required string baseUrl (api.body="baseUrl")
  5: required string model (api.body="model")
  6: required i64 contextWindowTokens (api.body="contextWindowTokens")
  7: required bool hasApiKey (api.body="hasApiKey")
  8: required bool enabled (api.body="enabled")
  9: required bool configured (api.body="configured")
  10: required bool isDefault (api.body="isDefault")
  11: required string updatedAt (api.body="updatedAt")
  12: required string providerId (api.body="providerId")
  13: required string providerDisplayName (api.body="providerDisplayName")
  14: required bool providerEnabled (api.body="providerEnabled")
  15: required bool effectiveEnabled (api.body="effectiveEnabled")
  16: optional ModelLastTest lastTest (api.body="lastTest")
  17: required bool supportsVision (api.body="supportsVision")
}

struct GetModelCatalogReq {}

struct PublicModelOptionDTO {
  1: required string id (api.body="id")
  2: required string displayName (api.body="displayName")
  3: required string description (api.body="description")
  4: required i64 contextWindowTokens (api.body="contextWindowTokens")
  5: required bool isDefault (api.body="isDefault")
  6: required bool supportsVision (api.body="supportsVision")
}

struct ModelCatalogResp {
  1: required list<PublicModelOptionDTO> models (api.body="models")
  2: optional string defaultModelId (api.body="defaultModelId")
}

struct GetAdminModelConfigReq {}

struct AdminModelConfigResp {
  1: required ModelConfigDTO config (api.body="config")
  2: required string status (api.body="status")
  3: optional list<AdminModelProfileDTO> models (api.body="models")
  4: optional string defaultModelId (api.body="defaultModelId")
  5: required ModelRoutingConfigDTO routing (api.body="routing")
  6: required WebSearchConfigDTO webSearch (api.body="webSearch")
  7: optional list<AdminModelProviderDTO> providers (api.body="providers")
}

struct UpdateAdminModelConfigReq {
  1: required string baseUrl (api.body="baseUrl")
  2: required string model (api.body="model")
  3: optional string apiKey (api.body="apiKey")
  4: required bool enabled (api.body="enabled")
  5: optional bool clearApiKey (api.body="clearApiKey")
  6: optional i64 contextWindowTokens (api.body="contextWindowTokens")
  7: optional bool webSearchEnabled (api.body="webSearchEnabled")
  8: optional string webSearchApiKey (api.body="webSearchApiKey")
  9: optional bool clearWebSearchApiKey (api.body="clearWebSearchApiKey")
}

struct CreateAdminModelProviderReq {
  1: optional string id (api.body="id")
  2: optional string displayName (api.body="displayName")
  3: required string baseUrl (api.body="baseUrl")
  4: optional string apiKey (api.body="apiKey")
  5: required bool enabled (api.body="enabled")
}

struct UpdateAdminModelProviderReq {
  1: required string id (api.path="id", go.tag="json:\"-\"")
  2: optional string displayName (api.body="displayName")
  3: optional string baseUrl (api.body="baseUrl")
  4: optional string apiKey (api.body="apiKey")
  5: optional bool clearApiKey (api.body="clearApiKey")
  6: optional bool enabled (api.body="enabled")
}

struct DeleteAdminModelProviderReq {
  1: required string id (api.path="id", go.tag="json:\"-\"")
}

struct CreateAdminModelProfileReq {
  1: optional string id (api.body="id")
  2: optional string displayName (api.body="displayName")
  3: optional string description (api.body="description")
  // Field 4 retired: baseUrl belongs to the Provider resource.
  5: required string model (api.body="model")
  // Field 6 retired: apiKey belongs to the Provider resource.
  7: required bool enabled (api.body="enabled")
  8: optional i64 contextWindowTokens (api.body="contextWindowTokens")
  // Field 9 retired: default selection is updated through the routing API.
  10: required string providerId (api.body="providerId")
  11: optional bool supportsVision (api.body="supportsVision")
}

struct UpdateAdminModelProfileReq {
  1: required string id (api.path="id", go.tag="json:\"-\"")
  2: optional string displayName (api.body="displayName")
  3: optional string description (api.body="description")
  // Field 4 retired: baseUrl belongs to the Provider resource.
  5: optional string model (api.body="model")
  // Fields 6-7 retired: apiKey and clearApiKey belong to the Provider resource.
  8: optional bool enabled (api.body="enabled")
  9: optional i64 contextWindowTokens (api.body="contextWindowTokens")
  // Field 10 retired: default selection is updated through the routing API.
  11: optional string providerId (api.body="providerId")
  12: optional bool supportsVision (api.body="supportsVision")
}

struct DeleteAdminModelProfileReq {
  1: required string id (api.path="id", go.tag="json:\"-\"")
}

struct TestAdminModelProfileReq {
  1: required string id (api.path="id", go.tag="json:\"-\"")
}

struct TestAdminModelConfigReq {}

struct TestAdminModelConfigResp {
  1: required bool ok (api.body="ok")
  2: required string model (api.body="model")
  3: required i64 latencyMs (api.body="latencyMs")
}

struct GetAdminModelGatewayOpsReq {}

struct GatewayCapacityDTO {
  1: required i32 globalSlotsUsed (api.body="globalSlotsUsed")
  2: required i32 globalSlotsMax (api.body="globalSlotsMax")
  3: required i32 webSlotsUsed (api.body="webSlotsUsed")
  4: required i32 webSlotsMax (api.body="webSlotsMax")
  5: required i32 activeCallsTotal (api.body="activeCallsTotal")
  6: required i32 queuedTotal (api.body="queuedTotal")
}

struct AdminProviderOpsDTO {
  1: required string providerId (api.body="providerId")
  2: required string displayName (api.body="displayName")
  3: required bool enabled (api.body="enabled")
  4: required bool configured (api.body="configured")
  5: required i32 activeWorkers (api.body="activeWorkers")
  6: required i32 maxWorkers (api.body="maxWorkers")
  7: required i32 queuedRequests (api.body="queuedRequests")
  8: required i32 maxQueue (api.body="maxQueue")
  9: required bool cooldownActive (api.body="cooldownActive")
  10: optional string cooldownUntil (api.body="cooldownUntil")
  11: required i64 cooldownRemainingMs (api.body="cooldownRemainingMs")
  12: required i32 consecutive429 (api.body="consecutive429")
}

struct AdminModelOpsDTO {
  1: required string modelId (api.body="modelId")
  2: required string providerId (api.body="providerId")
  3: required string displayName (api.body="displayName")
  4: required bool effectiveEnabled (api.body="effectiveEnabled")
  5: required bool isDefault (api.body="isDefault")
  6: required i32 activeCalls (api.body="activeCalls")
  7: optional ModelLastTest lastTest (api.body="lastTest")
}

struct AdminModelGatewayOpsResp {
  1: required string capturedAt (api.body="capturedAt")
  2: required GatewayCapacityDTO capacity (api.body="capacity")
  3: required list<AdminProviderOpsDTO> providers (api.body="providers")
  4: required list<AdminModelOpsDTO> models (api.body="models")
}

struct GetAdminModelGatewayUsageReq {
  1: optional string window (api.query="window")
  2: optional string providerId (api.query="providerId")
  3: optional string modelId (api.query="modelId")
  4: optional string includeAdminTests (api.query="includeAdminTests")
}

struct GatewayUsageSummaryDTO {
  1: required i64 totalCalls (api.body="totalCalls")
  2: required i64 successCalls (api.body="successCalls")
  3: required i64 errorCalls (api.body="errorCalls")
  4: required i64 canceledCalls (api.body="canceledCalls")
  5: required i64 rateLimitedCalls (api.body="rateLimitedCalls")
  6: required i64 busyRejectedCalls (api.body="busyRejectedCalls")
  7: required i64 fallbackCalls (api.body="fallbackCalls")
  8: required i64 retriedCalls (api.body="retriedCalls")
  9: required i64 retryRecoveredCalls (api.body="retryRecoveredCalls")
  10: required double successRate (api.body="successRate")
  11: required i64 promptTokens (api.body="promptTokens")
  12: required i64 completionTokens (api.body="completionTokens")
  13: required i64 totalTokens (api.body="totalTokens")
  14: required i64 avgLatencyMs (api.body="avgLatencyMs")
  15: required i64 p50LatencyMs (api.body="p50LatencyMs")
  16: required i64 p95LatencyMs (api.body="p95LatencyMs")
  17: required i64 avgQueueWaitMs (api.body="avgQueueWaitMs")
  18: optional i64 p95FirstTokenMs (api.body="p95FirstTokenMs")
}

struct GatewayUsageBucketDTO {
  1: required string bucketStart (api.body="bucketStart")
  2: required i64 totalCalls (api.body="totalCalls")
  3: required i64 successCalls (api.body="successCalls")
  4: required i64 errorCalls (api.body="errorCalls")
  5: required i64 canceledCalls (api.body="canceledCalls")
  6: required i64 rateLimitedCalls (api.body="rateLimitedCalls")
  7: required i64 promptTokens (api.body="promptTokens")
  8: required i64 completionTokens (api.body="completionTokens")
  9: required i64 avgLatencyMs (api.body="avgLatencyMs")
}

struct GatewayProviderUsageDTO {
  1: required string providerId (api.body="providerId")
  2: required string providerName (api.body="providerName")
  3: required bool deleted (api.body="deleted")
  4: required i64 totalCalls (api.body="totalCalls")
  5: required i64 successCalls (api.body="successCalls")
  6: required i64 errorCalls (api.body="errorCalls")
  7: required i64 canceledCalls (api.body="canceledCalls")
  8: required i64 rateLimitedCalls (api.body="rateLimitedCalls")
  9: required i64 retriedCalls (api.body="retriedCalls")
  10: required double successRate (api.body="successRate")
  11: required i64 promptTokens (api.body="promptTokens")
  12: required i64 completionTokens (api.body="completionTokens")
  13: required i64 avgLatencyMs (api.body="avgLatencyMs")
  14: required i64 p95LatencyMs (api.body="p95LatencyMs")
}

struct GatewayModelUsageDTO {
  1: required string modelId (api.body="modelId")
  2: required string modelName (api.body="modelName")
  3: required string providerId (api.body="providerId")
  4: required string providerName (api.body="providerName")
  5: required bool deleted (api.body="deleted")
  6: required i64 totalCalls (api.body="totalCalls")
  7: required i64 successCalls (api.body="successCalls")
  8: required i64 errorCalls (api.body="errorCalls")
  9: required i64 canceledCalls (api.body="canceledCalls")
  10: required i64 rateLimitedCalls (api.body="rateLimitedCalls")
  11: required i64 fallbackCalls (api.body="fallbackCalls")
  12: required i64 retriedCalls (api.body="retriedCalls")
  13: required double successRate (api.body="successRate")
  14: required i64 promptTokens (api.body="promptTokens")
  15: required i64 completionTokens (api.body="completionTokens")
  16: required i64 avgLatencyMs (api.body="avgLatencyMs")
  17: required i64 p50LatencyMs (api.body="p50LatencyMs")
  18: required i64 p95LatencyMs (api.body="p95LatencyMs")
  19: optional i64 p95FirstTokenMs (api.body="p95FirstTokenMs")
  20: optional string lastErrorCode (api.body="lastErrorCode")
  21: optional string lastErrorAt (api.body="lastErrorAt")
}

struct GatewayUsageErrorDTO {
  1: required string errorCode (api.body="errorCode")
  2: required i64 count (api.body="count")
  3: required double share (api.body="share")
  4: required string lastSeenAt (api.body="lastSeenAt")
}

struct AdminModelGatewayUsageResp {
  1: required string window (api.body="window")
  2: required string from (api.body="from")
  3: required string to (api.body="to")
  4: required i32 bucketSeconds (api.body="bucketSeconds")
  5: required i32 retentionDays (api.body="retentionDays")
  6: required i64 retentionMaxRows (api.body="retentionMaxRows")
  7: required GatewayUsageSummaryDTO summary (api.body="summary")
  8: required list<GatewayUsageBucketDTO> timeseries (api.body="timeseries")
  9: required list<GatewayProviderUsageDTO> byProvider (api.body="byProvider")
  10: required list<GatewayModelUsageDTO> byModel (api.body="byModel")
  11: required list<GatewayUsageErrorDTO> errors (api.body="errors")
}

struct ChatCallReq {
  1: required string ownerId (api.body="ownerId")
  2: required string agentId (api.body="agentId")
  3: required string sessionId (api.body="sessionId")
  4: required string runId (api.body="runId")
  5: required string requestJson (api.body="requestJson")
  6: optional i32 messageLimit (api.body="messageLimit")
  7: optional string expectedModelConfigId (api.header="X-Teamie-Model-Config-Id")
  8: optional string modelId (api.body="modelId")
}

struct ChatCallResp {
  1: required bool ok (api.body="ok")
  2: optional string responseJson (api.body="responseJson")
  3: optional string errorCode (api.body="errorCode")
  4: optional string errorMessage (api.body="errorMessage")
  5: optional i32 statusCode (api.body="statusCode")
  6: optional string modelConfigId (api.body="modelConfigId")
}

struct StreamEventFrameDTO {
  1: required string type (api.body="type")
  2: optional string responseJson (api.body="responseJson")
  3: optional string errorCode (api.body="errorCode")
  4: optional string errorMessage (api.body="errorMessage")
  5: optional i32 statusCode (api.body="statusCode")
  6: optional string modelConfigId (api.body="modelConfigId")
}

struct WebSearchReq {
  1: required string ownerId (api.body="ownerId")
  2: required string agentId (api.body="agentId")
  3: required string sessionId (api.body="sessionId")
  4: required string runId (api.body="runId")
  5: required string query (api.body="query")
  6: optional i32 maxResults (api.body="maxResults")
  7: optional string timeRange (api.body="timeRange")
  8: optional list<string> includeDomains (api.body="includeDomains")
  9: optional list<string> excludeDomains (api.body="excludeDomains")
}

struct WebSearchResultDTO {
  1: required string title (api.body="title")
  2: required string url (api.body="url")
  3: required string snippet (api.body="snippet")
  4: optional string publishedDate (api.body="publishedDate")
  5: optional double score (api.body="score")
}

struct WebSearchResp {
  1: required bool ok (api.body="ok")
  2: optional list<WebSearchResultDTO> results (api.body="results")
  3: optional string errorCode (api.body="errorCode")
  4: optional string errorMessage (api.body="errorMessage")
  5: optional i32 statusCode (api.body="statusCode")
}

struct WebExtractReq {
  1: required string ownerId (api.body="ownerId")
  2: required string agentId (api.body="agentId")
  3: required string sessionId (api.body="sessionId")
  4: required string runId (api.body="runId")
  5: required list<string> urls (api.body="urls")
}

struct WebExtractResultDTO {
  1: required string url (api.body="url")
  2: required string content (api.body="content")
}

struct WebExtractFailureDTO {
  1: required string url (api.body="url")
  2: optional string error (api.body="error")
}

struct WebExtractResp {
  1: required bool ok (api.body="ok")
  2: optional list<WebExtractResultDTO> results (api.body="results")
  3: optional list<WebExtractFailureDTO> failedResults (api.body="failedResults")
  4: optional string errorCode (api.body="errorCode")
  5: optional string errorMessage (api.body="errorMessage")
  6: optional i32 statusCode (api.body="statusCode")
}

service ModelGatewayHTTPService {
  ModelCatalogResp GetModelCatalog(1: GetModelCatalogReq req) (api.get="/api/v1/model-gateway/catalog")
  AdminModelConfigResp GetAdminModelConfig(1: GetAdminModelConfigReq req) (api.get="/api/v1/admin/model-gateway")
  AdminModelConfigResp UpdateAdminWebSearchConfig(1: UpdateAdminWebSearchConfigReq req) (api.patch="/api/v1/admin/model-gateway/web-search")
  AdminModelConfigResp UpdateAdminModelRouting(1: UpdateAdminModelRoutingReq req) (api.put="/api/v1/admin/model-gateway/routing")
  // Retired combined write: returns 409 config_api_changed without side effects.
  AdminModelConfigResp UpdateAdminModelConfig(1: UpdateAdminModelConfigReq req) (api.put="/api/v1/admin/model-gateway")
  TestAdminModelConfigResp TestAdminModelConfig(1: TestAdminModelConfigReq req) (api.post="/api/v1/admin/model-gateway/test")
  AdminModelConfigResp CreateAdminModelProvider(1: CreateAdminModelProviderReq req) (api.post="/api/v1/admin/model-gateway/providers", api.status="201")
  AdminModelConfigResp UpdateAdminModelProvider(1: UpdateAdminModelProviderReq req) (api.patch="/api/v1/admin/model-gateway/providers/:id")
  AdminModelConfigResp DeleteAdminModelProvider(1: DeleteAdminModelProviderReq req) (api.delete="/api/v1/admin/model-gateway/providers/:id")
  AdminModelConfigResp CreateAdminModelProfile(1: CreateAdminModelProfileReq req) (api.post="/api/v1/admin/model-gateway/models", api.status="201")
  AdminModelConfigResp UpdateAdminModelProfile(1: UpdateAdminModelProfileReq req) (api.patch="/api/v1/admin/model-gateway/models/:id")
  AdminModelConfigResp DeleteAdminModelProfile(1: DeleteAdminModelProfileReq req) (api.delete="/api/v1/admin/model-gateway/models/:id")
  TestAdminModelConfigResp TestAdminModelProfile(1: TestAdminModelProfileReq req) (api.post="/api/v1/admin/model-gateway/models/:id/test")
  AdminModelGatewayOpsResp GetAdminModelGatewayOps(1: GetAdminModelGatewayOpsReq req) (api.get="/api/v1/admin/model-gateway/ops")
  AdminModelGatewayUsageResp GetAdminModelGatewayUsage(1: GetAdminModelGatewayUsageReq req) (api.get="/api/v1/admin/model-gateway/usage")
  ChatCallResp GenerateChat(1: ChatCallReq req) (api.post="/internal/v1/chat")
  StreamEventFrameDTO StreamChat(1: ChatCallReq req) (api.post="/internal/v1/chat/stream")
  WebSearchResp WebSearch(1: WebSearchReq req) (api.post="/internal/v1/web/search")
  WebExtractResp WebExtract(1: WebExtractReq req) (api.post="/internal/v1/web/extract")
}
