package domain

import (
	"testing"
	"time"
)

func TestParseUsageQueryAndWindowValidation(t *testing.T) {
	now := time.Date(2026, 12, 14, 10, 23, 45, 0, time.UTC)

	q, err := ParseUsageQuery(now, "", "", "", "")
	if err != nil {
		t.Fatalf("default query failed: %v", err)
	}
	if q.Window != UsageWindow24h || q.BucketSeconds != 3600 || q.IncludeAdminTests {
		t.Fatalf("unexpected default query: %+v", q)
	}
	if !q.To.Equal(now) || !q.From.Equal(time.Date(2026, 12, 13, 11, 0, 0, 0, time.UTC)) {
		t.Fatalf("unexpected aligned 24h range: from=%s to=%s", q.From, q.To)
	}

	q1h, err := ParseUsageQuery(now, "1h", "prov-a", "model-1", "true")
	if err != nil {
		t.Fatalf("1h query failed: %v", err)
	}
	if q1h.BucketSeconds != 300 || q1h.ProviderID != "prov-a" || q1h.ModelID != "model-1" || !q1h.IncludeAdminTests {
		t.Fatalf("unexpected 1h query: %+v", q1h)
	}

	for _, tc := range []struct {
		name                             string
		window, prov, model, includeTest string
	}{
		{"bad window", "90d", "", "", ""},
		{"bad provider", "24h", "../escape", "", ""},
		{"bad model", "24h", "", "bad model id", ""},
		{"bad includeAdminTests", "24h", "", "", "maybe"},
	} {
		if _, err := ParseUsageQuery(now, tc.window, tc.prov, tc.model, tc.includeTest); err == nil {
			t.Fatalf("%s: expected 400 error", tc.name)
		}
	}
}

func TestSanitizeUsageErrorCodeAndSuccessRate(t *testing.T) {
	if got := SanitizeUsageErrorCode("invalid_upstream_response"); got != "provider_invalid_response" {
		t.Fatalf("expected provider_invalid_response, got %q", got)
	}
	if got := SanitizeUsageErrorCode("upstream_rate_limited"); got != "upstream_rate_limited" {
		t.Fatalf("expected upstream_rate_limited, got %q", got)
	}
	if got := SanitizeUsageErrorCode("secret sk-12345 raw upstream body"); got != "provider_failed" {
		t.Fatalf("raw text must collapse to provider_failed, got %q", got)
	}
	if rate := ComputeSuccessRate(9, 12, 2); rate != 0.9 {
		t.Fatalf("expected 0.9 success rate excluding 2 cancellations, got %v", rate)
	}
	if rate := ComputeSuccessRate(0, 3, 3); rate != 0 {
		t.Fatalf("expected 0 when all calls were canceled, got %v", rate)
	}
}
