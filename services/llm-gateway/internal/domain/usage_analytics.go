package domain

import (
	"math"
	"strings"
	"time"
)

const (
	CallKindUnary     = "unary"
	CallKindStream    = "stream"
	CallKindAdminTest = "admin_test"

	UsageRetentionDays    = 30
	UsageRetentionMaxRows = int64(100000)

	UsageWindow1h  = "1h"
	UsageWindow24h = "24h"
	UsageWindow7d  = "7d"
	UsageWindow30d = "30d"
)

// NormalizeCallKind returns one of the canonical persisted call kinds.
func NormalizeCallKind(kind string) string {
	switch strings.TrimSpace(kind) {
	case CallKindStream:
		return CallKindStream
	case CallKindAdminTest:
		return CallKindAdminTest
	default:
		return CallKindUnary
	}
}

// SanitizeUsageErrorCode maps any usage error status strictly to the canonical
// safe allowlist so raw upstream text, URLs, headers, or credentials can never
// leak through browser administrator analytics endpoints.
func SanitizeUsageErrorCode(code string) string {
	switch strings.TrimSpace(code) {
	case "upstream_rate_limited":
		return "upstream_rate_limited"
	case "gateway_busy":
		return "gateway_busy"
	case "canceled":
		return "canceled"
	case "client_interrupted":
		return "client_interrupted"
	case "upstream_timeout":
		return "upstream_timeout"
	case "provider_auth_failed":
		return "provider_auth_failed"
	case "provider_invalid_response", "invalid_upstream_response":
		return "provider_invalid_response"
	case "upstream_http_error":
		return "upstream_http_error"
	case "upstream_error":
		return "upstream_error"
	case "upstream_unavailable":
		return "upstream_unavailable"
	case "upstream_interrupted":
		return "upstream_interrupted"
	case "upstream_in_stream_error":
		return "upstream_in_stream_error"
	case "context_overflow":
		return "context_overflow"
	case "request_too_large":
		return "request_too_large"
	case "invalid_request":
		return "invalid_request"
	case "protocol_unsupported":
		return "protocol_unsupported"
	case "gateway_unavailable":
		return "gateway_unavailable"
	default:
		return "provider_failed"
	}
}

// IsUsageCanceledStatus reports whether a usage status represents caller cancellation or disconnect.
func IsUsageCanceledStatus(status string) bool {
	s := strings.TrimSpace(status)
	return s == "canceled" || s == "client_interrupted"
}

// ComputeSuccessRate computes success / (total - canceled), rounded to 4 decimals.
// Returns 0 when there are no non-canceled terminal attempts.
func ComputeSuccessRate(success, total, canceled int64) float64 {
	denom := total - canceled
	if denom <= 0 || success <= 0 {
		return 0
	}
	if success >= denom {
		return 1
	}
	return math.Round((float64(success)/float64(denom))*10000) / 10000
}

// UsageQuery specifies validated read-only aggregation parameters over gateway_usage.
type UsageQuery struct {
	Window            string
	From              time.Time
	To                time.Time
	BucketSeconds     int32
	ProviderID        string
	ModelID           string
	IncludeAdminTests bool
	// ProviderModelIDs holds catalog model IDs currently attached to ProviderID so
	// pre-Schema-8 rows with empty provider_id still match provider-scoped queries.
	ProviderModelIDs []string
}

// ParseUsageWindow validates window and returns its canonical name, duration, and bucket seconds.
func ParseUsageWindow(raw string) (window string, span time.Duration, bucketSec int32, err error) {
	w := strings.TrimSpace(raw)
	if w == "" {
		w = UsageWindow24h
	}
	switch w {
	case UsageWindow1h:
		return UsageWindow1h, time.Hour, 300, nil
	case UsageWindow24h:
		return UsageWindow24h, 24 * time.Hour, 3600, nil
	case UsageWindow7d:
		return UsageWindow7d, 7 * 24 * time.Hour, 6 * 3600, nil
	case UsageWindow30d:
		return UsageWindow30d, 30 * 24 * time.Hour, 24 * 3600, nil
	default:
		return "", 0, 0, Err(400, "invalid_query", "Unsupported usage window; expected 1h, 24h, 7d, or 30d")
	}
}

// ParseUsageQuery validates browser administrator usage query parameters and aligns bucket boundaries.
func ParseUsageQuery(now time.Time, rawWindow, rawProviderID, rawModelID, rawIncludeAdminTests string) (UsageQuery, error) {
	window, span, bucketSec, err := ParseUsageWindow(rawWindow)
	if err != nil {
		return UsageQuery{}, err
	}
	providerID := strings.TrimSpace(rawProviderID)
	if providerID != "" && !ValidProviderID(providerID) {
		return UsageQuery{}, Err(400, "invalid_query", "Invalid providerId filter")
	}
	modelID := strings.TrimSpace(rawModelID)
	if modelID != "" && !ValidModelID(modelID) {
		return UsageQuery{}, Err(400, "invalid_query", "Invalid modelId filter")
	}
	includeAdminTests := false
	switch strings.ToLower(strings.TrimSpace(rawIncludeAdminTests)) {
	case "", "false", "0":
		includeAdminTests = false
	case "true", "1":
		includeAdminTests = true
	default:
		return UsageQuery{}, Err(400, "invalid_query", "Invalid includeAdminTests filter")
	}

	utcNow := now.UTC()
	bucketDur := time.Duration(bucketSec) * time.Second
	alignedEnd := utcNow.Truncate(bucketDur).Add(bucketDur)
	from := alignedEnd.Add(-span)
	return UsageQuery{
		Window:            window,
		From:              from,
		To:                utcNow,
		BucketSeconds:     bucketSec,
		ProviderID:        providerID,
		ModelID:           modelID,
		IncludeAdminTests: includeAdminTests,
	}, nil
}

// UsageSummary contains aggregated counters, tokens, and latency distributions.
type UsageSummary struct {
	TotalCalls          int64
	SuccessCalls        int64
	ErrorCalls          int64
	CanceledCalls       int64
	RateLimitedCalls    int64
	BusyRejectedCalls   int64
	FallbackCalls       int64
	RetriedCalls        int64
	RetryRecoveredCalls int64
	SuccessRate         float64
	PromptTokens        int64
	CompletionTokens    int64
	TotalTokens         int64
	AvgLatencyMS        int64
	P50LatencyMS        int64
	P95LatencyMS        int64
	AvgQueueWaitMS      int64
	P95FirstTokenMS     *int64
}

// UsageBucket represents one contiguous time bucket in the trend series.
type UsageBucket struct {
	BucketStart      time.Time
	TotalCalls       int64
	SuccessCalls     int64
	ErrorCalls       int64
	CanceledCalls    int64
	RateLimitedCalls int64
	PromptTokens     int64
	CompletionTokens int64
	AvgLatencyMS     int64
}

// ProviderUsage represents provider-level aggregated usage metrics.
type ProviderUsage struct {
	ProviderID       string
	ProviderName     string
	Deleted          bool
	TotalCalls       int64
	SuccessCalls     int64
	ErrorCalls       int64
	CanceledCalls    int64
	RateLimitedCalls int64
	RetriedCalls     int64
	SuccessRate      float64
	PromptTokens     int64
	CompletionTokens int64
	AvgLatencyMS     int64
	P95LatencyMS     int64
}

// ModelUsage represents model-level aggregated usage metrics.
type ModelUsage struct {
	ModelID          string
	ModelName        string
	ProviderID       string
	ProviderName     string
	Deleted          bool
	TotalCalls       int64
	SuccessCalls     int64
	ErrorCalls       int64
	CanceledCalls    int64
	RateLimitedCalls int64
	FallbackCalls    int64
	RetriedCalls     int64
	SuccessRate      float64
	PromptTokens     int64
	CompletionTokens int64
	AvgLatencyMS     int64
	P50LatencyMS     int64
	P95LatencyMS     int64
	P95FirstTokenMS  *int64
	LastErrorCode    string
	LastErrorAt      *time.Time
}

// UsageErrorStat aggregates occurrences of a single canonical safe error code.
type UsageErrorStat struct {
	ErrorCode  string
	Count      int64
	Share      float64
	LastSeenAt time.Time
}

// UsageReport is the strictly privacy-safe aggregate analytics projection for administrators.
type UsageReport struct {
	Window           string
	From             time.Time
	To               time.Time
	BucketSeconds    int32
	RetentionDays    int32
	RetentionMaxRows int64
	Summary          UsageSummary
	Timeseries       []UsageBucket
	ByProvider       []ProviderUsage
	ByModel          []ModelUsage
	Errors           []UsageErrorStat
}

// GatewayCapacitySnapshot holds live concurrency and queue counters for the active gateway instance.
type GatewayCapacitySnapshot struct {
	GlobalSlotsUsed  int
	GlobalSlotsMax   int
	WebSlotsUsed     int
	WebSlotsMax      int
	ActiveCallsTotal int
	QueuedTotal      int
}

// ProviderOpsSnapshot captures live per-provider worker pool and 429 cooldown state.
type ProviderOpsSnapshot struct {
	ProviderID          string
	DisplayName         string
	Enabled             bool
	Configured          bool
	ActiveWorkers       int
	MaxWorkers          int
	QueuedRequests      int
	MaxQueue            int
	CooldownActive      bool
	CooldownUntil       *time.Time
	CooldownRemainingMS int64
	Consecutive429      int
}

// ModelOpsSnapshot captures live per-model in-flight load and fresh admin test diagnostics.
type ModelOpsSnapshot struct {
	ModelID          string
	ProviderID       string
	DisplayName      string
	EffectiveEnabled bool
	IsDefault        bool
	ActiveCalls      int
	LastTest         *ModelTestRecord
}

// GatewayOpsSnapshot is the live operational snapshot served to platform administrators.
type GatewayOpsSnapshot struct {
	CapturedAt time.Time
	Capacity   GatewayCapacitySnapshot
	Providers  []ProviderOpsSnapshot
	Models     []ModelOpsSnapshot
}
