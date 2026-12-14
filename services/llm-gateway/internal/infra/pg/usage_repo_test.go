package pg_test

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"teamie/pkg/postgres/testdb"
	"teamie/services/llm-gateway/internal/domain"
	"teamie/services/llm-gateway/internal/infra/pg"
)

func TestSchema7To8MigrationAndUsageAnalyticsSQL(t *testing.T) {
	if pg.GatewaySchemaVersion != 8 {
		t.Fatalf("expected GatewaySchemaVersion = 8, got %d", pg.GatewaySchemaVersion)
	}
	ctx := context.Background()
	baseDSN := testdb.URL(t)
	_, schemaDSN := newIsolatedSchemaDSN(t, baseDSN, "gateway_mig_v7_v8")

	// Seed a schema-7 database first (reusing schemaV6OnlySQL + schema 7 table + legacy rows).
	conn, err := pgx.Connect(ctx, schemaDSN)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)

	if _, err := conn.Exec(ctx, schemaV6OnlySQL+`
CREATE TABLE gateway_model_tests(
	model_id TEXT PRIMARY KEY REFERENCES gateway_models(id) ON DELETE CASCADE,
	ok BOOLEAN NOT NULL,
	tested_at TIMESTAMPTZ NOT NULL,
	latency_ms BIGINT CHECK (latency_ms IS NULL OR latency_ms >= 0),
	error_code TEXT,
	model_updated_at TIMESTAMPTZ NOT NULL,
	provider_updated_at TIMESTAMPTZ NOT NULL
);
INSERT INTO gateway_schema_migrations(version) VALUES (7);
INSERT INTO gateway_providers(id, display_name, base_url, encrypted_key, enabled)
VALUES ('prov-1', 'OpenAI Primary', 'https://1.1.1.1/v1', 'enc'::bytea, true);
INSERT INTO gateway_models(id, provider_id, display_name, description, model, context_window_tokens, enabled)
VALUES ('model-a', 'prov-1', 'GPT-4.1', '', 'gpt-4.1', 131072, true),
       ('model-b', 'prov-1', 'GPT-4.1 Mini', '', 'gpt-4.1-mini', 131072, true);
INSERT INTO gateway_usage(owner_id, agent_id, session_id, run_id, model_id, status, prompt_tokens, completion_tokens, latency_ms)
VALUES ('o1', 'admin-test', 'admin-test', 'probe-old', 'model-a', 'success', 5, 2, 120),
       ('o1', 'a1', 'agent:a1', 'run-legacy', 'model-a', 'success', 100, 50, 800);
`); err != nil {
		t.Fatalf("seed v7 schema: %v", err)
	}

	store, err := pg.Open(ctx, schemaDSN)
	if err != nil {
		t.Fatalf("open & migrate v7->v8: %v", err)
	}
	defer store.DB.Close()

	// Verify admin-test backfill.
	var backfilledKind string
	if err := store.DB.QueryRow(ctx, `SELECT call_kind FROM gateway_usage WHERE run_id='probe-old'`).Scan(&backfilledKind); err != nil {
		t.Fatal(err)
	}
	if backfilledKind != domain.CallKindAdminTest {
		t.Fatalf("expected legacy admin-test row backfilled to admin_test, got %q", backfilledKind)
	}

	// Record Schema 8 rows: streaming with TTFT + retry recovery + fallback + rate limit error + canceled.
	ttft1 := int64(250)
	ttft2 := int64(600)
	for _, u := range []domain.Usage{
		{
			OwnerID: "o1", AgentID: "a1", SessionID: "agent:a1", RunID: "run-stream-1",
			ProviderID: "prov-1", ModelID: "model-a", RequestedModelID: "model-b", IsFallback: true,
			CallKind: domain.CallKindStream, Status: "success", RetryCount: 1,
			PromptTokens: 200, CompletionTokens: 80, LatencyMS: 1200, QueueWaitMS: 40, FirstTokenMS: &ttft1,
		},
		{
			OwnerID: "o1", AgentID: "a1", SessionID: "agent:a1", RunID: "run-stream-2",
			ProviderID: "prov-1", ModelID: "model-b", RequestedModelID: "model-b",
			CallKind: domain.CallKindStream, Status: "upstream_rate_limited", RetryCount: 2,
			PromptTokens: 0, CompletionTokens: 0, LatencyMS: 2400, QueueWaitMS: 300, FirstTokenMS: &ttft2,
		},
		{
			OwnerID: "o1", AgentID: "a1", SessionID: "agent:a1", RunID: "run-cancel",
			ProviderID: "prov-1", ModelID: "model-b",
			CallKind: domain.CallKindStream, Status: "canceled",
			PromptTokens: 0, CompletionTokens: 0, LatencyMS: 300, QueueWaitMS: 10,
		},
	} {
		if err := store.Record(ctx, u); err != nil {
			t.Fatalf("Record %s failed: %v", u.RunID, err)
		}
	}

	q, err := domain.ParseUsageQuery(time.Now().UTC().Add(time.Second), "24h", "prov-1", "", "false")
	if err != nil {
		t.Fatal(err)
	}
	report, err := store.QueryUsage(ctx, q)
	if err != nil {
		t.Fatalf("QueryUsage failed: %v", err)
	}
	// Legacy run-legacy (matched via LEFT JOIN gateway_models.provider_id='prov-1') + 3 new rows = 4; probe-old excluded.
	if report.Summary.TotalCalls != 4 || report.Summary.SuccessCalls != 2 || report.Summary.CanceledCalls != 1 || report.Summary.ErrorCalls != 1 {
		t.Fatalf("unexpected SQL summary: %+v", report.Summary)
	}
	if report.Summary.FallbackCalls != 1 || report.Summary.RetriedCalls != 2 || report.Summary.RetryRecoveredCalls != 1 || report.Summary.RateLimitedCalls != 1 {
		t.Fatalf("unexpected resilience counters: %+v", report.Summary)
	}
	if report.Summary.PromptTokens != 300 || report.Summary.CompletionTokens != 130 || report.Summary.TotalTokens != 430 {
		t.Fatalf("unexpected token sums: %+v", report.Summary)
	}
	if report.Summary.P95FirstTokenMS == nil || *report.Summary.P95FirstTokenMS < 250 {
		t.Fatalf("expected non-nil p95FirstTokenMs >= 250, got %v", report.Summary.P95FirstTokenMS)
	}
	if len(report.Timeseries) != 24 {
		t.Fatalf("expected 24 hourly buckets, got %d", len(report.Timeseries))
	}
	if len(report.ByProvider) != 1 || report.ByProvider[0].ProviderID != "prov-1" {
		t.Fatalf("unexpected byProvider: %+v", report.ByProvider)
	}
	if len(report.ByModel) != 2 {
		t.Fatalf("expected 2 models in breakdown, got %+v", report.ByModel)
	}
	if len(report.Errors) != 1 || report.Errors[0].ErrorCode != "upstream_rate_limited" || report.Errors[0].Count != 1 {
		t.Fatalf("unexpected error distribution: %+v", report.Errors)
	}
}
