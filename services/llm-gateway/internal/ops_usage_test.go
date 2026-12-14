package gateway_test

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	gatewaygen "teamie/contracts/gen/agent/hertz_gen/agent/gateway"
	"teamie/services/llm-gateway/internal/app"
	"teamie/services/llm-gateway/internal/domain"
	rpcx "teamie/services/llm-gateway/internal/infra/rpcclient"
)

type recordedUsageRow struct {
	usage     domain.Usage
	createdAt time.Time
}

type analyticsMemoryStore struct {
	*memoryStore
	rmu  sync.Mutex
	rows []recordedUsageRow
}

func (a *analyticsMemoryStore) Record(ctx context.Context, u domain.Usage) error {
	if err := a.memoryStore.Record(ctx, u); err != nil {
		return err
	}
	a.rmu.Lock()
	a.rows = append(a.rows, recordedUsageRow{usage: u, createdAt: time.Now().UTC()})
	a.rmu.Unlock()
	return nil
}

func (a *analyticsMemoryStore) QueryUsage(_ context.Context, q domain.UsageQuery) (domain.UsageReport, error) {
	a.rmu.Lock()
	snapshot := append([]recordedUsageRow(nil), a.rows...)
	a.rmu.Unlock()

	provModelSet := make(map[string]struct{}, len(q.ProviderModelIDs))
	for _, mid := range q.ProviderModelIDs {
		provModelSet[mid] = struct{}{}
	}

	report := domain.UsageReport{
		Window:           q.Window,
		From:             q.From.UTC(),
		To:               q.To.UTC(),
		BucketSeconds:    q.BucketSeconds,
		RetentionDays:    domain.UsageRetentionDays,
		RetentionMaxRows: domain.UsageRetentionMaxRows,
		Timeseries:       make([]domain.UsageBucket, 0),
		ByProvider:       make([]domain.ProviderUsage, 0),
		ByModel:          make([]domain.ModelUsage, 0),
		Errors:           make([]domain.UsageErrorStat, 0),
	}

	bucketDur := time.Duration(q.BucketSeconds) * time.Second
	bucketMap := make(map[int64]*domain.UsageBucket)
	provMap := make(map[string]*domain.ProviderUsage)
	modelMap := make(map[string]*domain.ModelUsage)
	errMap := make(map[string]*domain.UsageErrorStat)

	var (
		latencies, ttfts []int64
		latSum, qwSum    int64
		totalErrs        int64
	)

	for _, r := range snapshot {
		if r.createdAt.Before(q.From) || r.createdAt.After(q.To) {
			continue
		}
		u := r.usage
		kind := domain.NormalizeCallKind(u.CallKind)
		if !q.IncludeAdminTests && kind == domain.CallKindAdminTest {
			continue
		}
		if q.ModelID != "" && u.ModelID != q.ModelID {
			continue
		}
		if q.ProviderID != "" {
			_, viaCatalog := provModelSet[u.ModelID]
			if u.ProviderID != q.ProviderID && !(u.ProviderID == "" && viaCatalog) {
				continue
			}
		}

		report.Summary.TotalCalls++
		report.Summary.PromptTokens += u.PromptTokens
		report.Summary.CompletionTokens += u.CompletionTokens
		latSum += u.LatencyMS
		qwSum += u.QueueWaitMS
		latencies = append(latencies, u.LatencyMS)
		if u.FirstTokenMS != nil {
			ttfts = append(ttfts, *u.FirstTokenMS)
		}
		isSuccess := u.Status == "success"
		isCanceled := domain.IsUsageCanceledStatus(u.Status)
		if isSuccess {
			report.Summary.SuccessCalls++
		} else if isCanceled {
			report.Summary.CanceledCalls++
		} else {
			report.Summary.ErrorCalls++
			totalErrs++
			code := domain.SanitizeUsageErrorCode(u.Status)
			if e, ok := errMap[code]; ok {
				e.Count++
				if r.createdAt.After(e.LastSeenAt) {
					e.LastSeenAt = r.createdAt
				}
			} else {
				errMap[code] = &domain.UsageErrorStat{ErrorCode: code, Count: 1, LastSeenAt: r.createdAt}
			}
		}
		if u.Status == "upstream_rate_limited" {
			report.Summary.RateLimitedCalls++
		}
		if u.Status == "gateway_busy" {
			report.Summary.BusyRejectedCalls++
		}
		if u.IsFallback {
			report.Summary.FallbackCalls++
		}
		if u.RetryCount > 0 {
			report.Summary.RetriedCalls++
			if isSuccess {
				report.Summary.RetryRecoveredCalls++
			}
		}

		bStart := r.createdAt.UTC().Truncate(bucketDur)
		b, ok := bucketMap[bStart.Unix()]
		if !ok {
			b = &domain.UsageBucket{BucketStart: bStart}
			bucketMap[bStart.Unix()] = b
		}
		b.TotalCalls++
		if isSuccess {
			b.SuccessCalls++
		} else if isCanceled {
			b.CanceledCalls++
		} else {
			b.ErrorCalls++
		}
		if u.Status == "upstream_rate_limited" {
			b.RateLimitedCalls++
		}
		b.PromptTokens += u.PromptTokens
		b.CompletionTokens += u.CompletionTokens

		p, ok := provMap[u.ProviderID]
		if !ok {
			p = &domain.ProviderUsage{ProviderID: u.ProviderID}
			provMap[u.ProviderID] = p
		}
		p.TotalCalls++
		if isSuccess {
			p.SuccessCalls++
		} else if isCanceled {
			p.CanceledCalls++
		} else {
			p.ErrorCalls++
		}
		if u.Status == "upstream_rate_limited" {
			p.RateLimitedCalls++
		}
		if u.RetryCount > 0 {
			p.RetriedCalls++
		}
		p.PromptTokens += u.PromptTokens
		p.CompletionTokens += u.CompletionTokens

		m, ok := modelMap[u.ModelID]
		if !ok {
			m = &domain.ModelUsage{ModelID: u.ModelID, ProviderID: u.ProviderID}
			modelMap[u.ModelID] = m
		}
		m.TotalCalls++
		if isSuccess {
			m.SuccessCalls++
		} else if isCanceled {
			m.CanceledCalls++
		} else {
			m.ErrorCalls++
			m.LastErrorCode = domain.SanitizeUsageErrorCode(u.Status)
			at := r.createdAt
			m.LastErrorAt = &at
		}
		if u.Status == "upstream_rate_limited" {
			m.RateLimitedCalls++
		}
		if u.IsFallback {
			m.FallbackCalls++
		}
		if u.RetryCount > 0 {
			m.RetriedCalls++
		}
		m.PromptTokens += u.PromptTokens
		m.CompletionTokens += u.CompletionTokens
	}

	report.Summary.TotalTokens = report.Summary.PromptTokens + report.Summary.CompletionTokens
	report.Summary.SuccessRate = domain.ComputeSuccessRate(report.Summary.SuccessCalls, report.Summary.TotalCalls, report.Summary.CanceledCalls)
	if report.Summary.TotalCalls > 0 {
		report.Summary.AvgLatencyMS = latSum / report.Summary.TotalCalls
		report.Summary.AvgQueueWaitMS = qwSum / report.Summary.TotalCalls
		sort.Slice(latencies, func(i, j int) bool { return latencies[i] < latencies[j] })
		report.Summary.P50LatencyMS = latencies[len(latencies)/2]
		report.Summary.P95LatencyMS = latencies[(len(latencies)*95)/100]
	}
	if len(ttfts) > 0 {
		sort.Slice(ttfts, func(i, j int) bool { return ttfts[i] < ttfts[j] })
		v := ttfts[(len(ttfts)*95)/100]
		report.Summary.P95FirstTokenMS = &v
	}

	alignedEnd := q.To.UTC().Truncate(bucketDur).Add(bucketDur)
	for cur := q.From.UTC().Truncate(bucketDur); cur.Before(alignedEnd); cur = cur.Add(bucketDur) {
		if b, ok := bucketMap[cur.Unix()]; ok {
			report.Timeseries = append(report.Timeseries, *b)
		} else {
			report.Timeseries = append(report.Timeseries, domain.UsageBucket{BucketStart: cur})
		}
	}
	for _, p := range provMap {
		p.SuccessRate = domain.ComputeSuccessRate(p.SuccessCalls, p.TotalCalls, p.CanceledCalls)
		report.ByProvider = append(report.ByProvider, *p)
	}
	for _, m := range modelMap {
		m.SuccessRate = domain.ComputeSuccessRate(m.SuccessCalls, m.TotalCalls, m.CanceledCalls)
		report.ByModel = append(report.ByModel, *m)
	}
	for _, e := range errMap {
		if totalErrs > 0 {
			e.Share = math.Round((float64(e.Count)/float64(totalErrs))*10000) / 10000
		}
		report.Errors = append(report.Errors, *e)
	}
	return report, nil
}

func TestAdminOpsAndUsageEndpointsAuthPrivacyAndLiveState(t *testing.T) {
	cipher := testCipher(t)
	encKey, err := cipher.Encrypt("sk-live-secret-never-leak-to-ops")
	if err != nil {
		t.Fatal(err)
	}

	started := make(chan struct{})
	release := make(chan struct{})
	fixture := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/chat/completions" {
			select {
			case <-started:
			default:
				close(started)
			}
			<-release
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"chatcmpl-ops","object":"chat.completion","choices":[{"index":0,"message":{"role":"assistant","content":"OK"},"finish_reason":"stop"}],"usage":{"prompt_tokens":11,"completion_tokens":5,"total_tokens":16}}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer fixture.Close()

	baseStore := &memoryStore{
		c: Config{
			Providers: []ProviderProfile{
				{ID: "prov-main", DisplayName: "Main Provider", BaseURL: fixture.URL + "/v1", CipherKey: encKey, Enabled: true},
			},
			Models: []ModelProfile{
				{ID: "model-fast", ProviderID: "prov-main", DisplayName: "Fast Model", Model: "gpt-fast", ContextWindowTokens: 32768, Enabled: true},
				{ID: "model-disabled", ProviderID: "prov-main", DisplayName: "Disabled Model", Model: "gpt-off", ContextWindowTokens: 32768, Enabled: false},
			},
			Routing: ModelRoutingConfig{DefaultModelID: "model-fast"},
		},
	}
	store := &analyticsMemoryStore{memoryStore: baseStore}
	s := New(store, cipher, testToken)
	s.App.SetMaxConcurrentCalls(4)
	s.App.SetProviderWorkers(1, 2)
	s.Provider = Provider{HTTP: fixture.Client()}
	auth := rpcx.AdminAuth{Identity: roleAwareSessionValidator{}, Origin: "https://teamie.example"}
	handler := s.Routes(auth)

	doReq := func(method, path, cookie string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, "https://teamie.example"+path, nil)
		if cookie != "" {
			req.AddCookie(&http.Cookie{Name: "teamie_session", Value: cookie})
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	adminCookie := strings.Repeat("a", 64)
	userCookie := strings.Repeat("u", 64)

	// 1. Authorization gates: anonymous -> 401, non-admin human -> 403.
	for _, p := range []string{"/api/v1/admin/model-gateway/ops", "/api/v1/admin/model-gateway/usage"} {
		if rec := doReq(http.MethodGet, p, ""); rec.Code != http.StatusUnauthorized {
			t.Fatalf("GET %s unauthenticated: status=%d want 401", p, rec.Code)
		}
		if rec := doReq(http.MethodGet, p, userCookie); rec.Code != http.StatusForbidden {
			t.Fatalf("GET %s non-admin: status=%d want 403", p, rec.Code)
		}
	}

	// 2. Invalid usage query returns 400.
	if rec := doReq(http.MethodGet, "/api/v1/admin/model-gateway/usage?window=invalid", adminCookie); rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid window status=%d want 400", rec.Code)
	}

	// 3. Start one in-flight call (occupies the 1 provider worker) + one queued call + one busy rejection (attempt 0).
	reqRaw := `{"protocol":"teamie-agentic-chat-v1","messages":[{"role":"user","content_blocks":[{"type":"user_input_text","user_input_text":{"text":"hi"}}]}],"options":{}}`
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		ctx := app.WithRequestedModelID(context.Background(), "model-disabled") // triggers fallback to model-fast
		_ = s.App.CallChat(ctx, "secret-owner-999", "secret-agent-888", "agent:secret-agent-888", "secret-run-777", reqRaw)
	}()
	<-started
	go func() {
		defer wg.Done()
		ctx := app.WithRequestedModelID(context.Background(), "model-fast")
		_ = s.App.CallChat(ctx, "secret-owner-999", "secret-agent-888", "agent:secret-agent-888", "secret-run-778", reqRaw)
	}()

	// Wait briefly until the 2nd call queues behind the 1 provider worker.
	deadline := time.Now().Add(2 * time.Second)
	var opsResp gatewaygen.AdminModelGatewayOpsResp
	for time.Now().Before(deadline) {
		rec := doReq(http.MethodGet, "/api/v1/admin/model-gateway/ops", adminCookie)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /ops status=%d body=%s", rec.Code, rec.Body.String())
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &opsResp); err != nil {
			t.Fatalf("decode /ops: %v", err)
		}
		if len(opsResp.Providers) == 1 && opsResp.Providers[0].ActiveWorkers == 1 && opsResp.Providers[0].QueuedRequests == 1 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if opsResp.Capacity.GlobalSlotsUsed != 1 || opsResp.Capacity.GlobalSlotsMax != 4 || opsResp.Capacity.QueuedTotal != 1 {
		t.Fatalf("unexpected live capacity snapshot: %+v", opsResp.Capacity)
	}
	if len(opsResp.Providers) != 1 || opsResp.Providers[0].ActiveWorkers != 1 || opsResp.Providers[0].QueuedRequests != 1 {
		t.Fatalf("unexpected provider ops snapshot: %+v", opsResp.Providers)
	}

	// Fill queue to maxQueue=2 (3rd call waits) and trigger 4th call -> attempt-0 gateway_busy recorded!
	wg.Add(1)
	go func() {
		defer wg.Done()
		_ = s.App.CallChat(context.Background(), "secret-owner-999", "secret-agent-888", "agent:secret-agent-888", "secret-run-779", reqRaw)
	}()
	for time.Now().Before(time.Now().Add(2 * time.Second)) {
		rec := doReq(http.MethodGet, "/api/v1/admin/model-gateway/ops", adminCookie)
		_ = json.Unmarshal(rec.Body.Bytes(), &opsResp)
		if len(opsResp.Providers) == 1 && opsResp.Providers[0].QueuedRequests == 2 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	busyOut := s.App.CallChat(context.Background(), "secret-owner-999", "secret-agent-888", "agent:secret-agent-888", "secret-run-busy", reqRaw)
	if busyOut.Result.OK || busyOut.Result.ErrorCode != "gateway_busy" {
		t.Fatalf("expected attempt-0 gateway_busy, got %+v", busyOut.Result)
	}

	close(release)
	wg.Wait()

	// Also insert an admin_test row and verify it is excluded by default and included when requested.
	_ = store.Record(context.Background(), domain.Usage{
		OwnerID: "admin-1", AgentID: "admin-test", SessionID: "admin-test", RunID: "probe-1",
		ProviderID: "prov-main", ModelID: "model-fast", CallKind: domain.CallKindAdminTest,
		Status: "success", PromptTokens: 3, CompletionTokens: 1, LatencyMS: 50,
	})
	// And a deleted historical model row with a raw error string that must be sanitized.
	_ = store.Record(context.Background(), domain.Usage{
		OwnerID: "secret-owner-999", AgentID: "secret-agent-888", SessionID: "agent:secret-agent-888", RunID: "deleted-run",
		ProviderID: "deleted-prov", ModelID: "deleted-model", CallKind: domain.CallKindStream,
		Status: "raw-leaked-upstream-message", PromptTokens: 20, CompletionTokens: 0, LatencyMS: 400,
	})

	rec := doReq(http.MethodGet, "/api/v1/admin/model-gateway/usage?window=1h", adminCookie)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /usage status=%d body=%s", rec.Code, rec.Body.String())
	}
	rawJSON := rec.Body.String()
	// Privacy assertions: ZERO owner/agent/session/run/secret/raw-error strings anywhere in response!
	for _, forbidden := range []string{"secret-owner-999", "secret-agent-888", "secret-run-777", "sk-live-secret", "raw-leaked-upstream-message", "ownerId", "agentId", "sessionId", "runId"} {
		if strings.Contains(rawJSON, forbidden) {
			t.Fatalf("usage response leaked forbidden value %q: %s", forbidden, rawJSON)
		}
	}
	if cc := rec.Header().Get("Cache-Control"); !strings.Contains(cc, "no-store") {
		t.Fatalf("expected Cache-Control no-store, got %q", cc)
	}

	var usageResp gatewaygen.AdminModelGatewayUsageResp
	if err := json.Unmarshal(rec.Body.Bytes(), &usageResp); err != nil {
		t.Fatalf("decode /usage: %v", err)
	}
	// 3 succeeded calls + 1 attempt-0 gateway_busy + 1 deleted-model error = 5 production calls (admin_test excluded!)
	if usageResp.Summary.TotalCalls != 5 || usageResp.Summary.SuccessCalls != 3 || usageResp.Summary.BusyRejectedCalls != 1 || usageResp.Summary.FallbackCalls != 1 {
		t.Fatalf("unexpected usage summary: %+v", usageResp.Summary)
	}
	if len(usageResp.Timeseries) != 12 {
		t.Fatalf("expected 12 five-minute buckets for 1h window, got %d", len(usageResp.Timeseries))
	}
	// Verify sanitized error codes only (raw-leaked-upstream-message collapsed to provider_failed).
	foundProviderFailed := false
	foundBusy := false
	for _, e := range usageResp.Errors {
		if e.ErrorCode == "provider_failed" {
			foundProviderFailed = true
		}
		if e.ErrorCode == "gateway_busy" {
			foundBusy = true
		}
	}
	if !foundProviderFailed || !foundBusy {
		t.Fatalf("expected provider_failed and gateway_busy in errors, got %+v", usageResp.Errors)
	}

	// Verify includeAdminTests=true includes the admin_test call (5 -> 6).
	recAll := doReq(http.MethodGet, "/api/v1/admin/model-gateway/usage?window=1h&includeAdminTests=true", adminCookie)
	if recAll.Code != http.StatusOK {
		t.Fatalf("GET /usage?includeAdminTests=true status=%d", recAll.Code)
	}
	var allResp gatewaygen.AdminModelGatewayUsageResp
	_ = json.Unmarshal(recAll.Body.Bytes(), &allResp)
	if allResp.Summary.TotalCalls != 6 || allResp.Summary.SuccessCalls != 4 {
		t.Fatalf("expected 6 total / 4 success with includeAdminTests=true, got %+v", allResp.Summary)
	}
}
