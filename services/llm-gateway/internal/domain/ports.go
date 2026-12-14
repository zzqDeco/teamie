package domain

import "context"

// Cipher encrypts and decrypts stored provider credentials.
type Cipher interface {
	Encrypt(key string) ([]byte, error)
	Decrypt(data []byte) (string, error)
}

// ConfigStore persists and retrieves model gateway configuration and usage records.
type ConfigStore interface {
	Load(ctx context.Context) (Config, error)
	UpdateCatalog(ctx context.Context, change func(providers []ProviderProfile, models []ModelProfile) ([]ProviderProfile, []ModelProfile, error)) (Config, error)
	UpdateRouting(ctx context.Context, routing ModelRoutingConfig) (Config, error)
	UpdateWebSearch(ctx context.Context, change func(WebSearchConfig) (WebSearchConfig, error)) (Config, error)
	Record(ctx context.Context, u Usage) error
	Ready(ctx context.Context) error
}

// ModelTestStore persists and loads administrator model connection test diagnostics,
// isolated from gateway configuration, routing, web-search, and usage stores.
type ModelTestStore interface {
	LoadModelTests(ctx context.Context) (map[string]ModelTestRecord, error)
	RecordModelTest(ctx context.Context, rec ModelTestRecord) error
}

// UsageAnalyticsStore queries strictly aggregated, privacy-safe model usage metrics
// for platform administrators without exposing Agent, Session, Run, or Owner records.
type UsageAnalyticsStore interface {
	QueryUsage(ctx context.Context, q UsageQuery) (UsageReport, error)
}

// UpstreamModel executes unary or streaming model inference against the configured provider.
type UpstreamModel interface {
	Chat(ctx context.Context, c ResolvedModel, key, raw string, messageLimits ...int) (body string, prompt, completion int64, err error)
	Stream(ctx context.Context, c ResolvedModel, key, raw string, emit func(string) error, messageLimits ...int) (prompt, completion int64, err error)
}

// WebSearchProvider executes Tavily search and extract calls.
type WebSearchProvider interface {
	Search(ctx context.Context, baseURL, apiKey string, payload map[string]any, maxResults int) (results []WebSearchItem, respBytes int, err error)
	Extract(ctx context.Context, baseURL, apiKey string, payload map[string]any) (results []WebExtractItem, failed []WebExtractFailure, respBytes int, err error)
}
