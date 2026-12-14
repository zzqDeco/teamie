package pg

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"teamie/services/llm-gateway/internal/domain"
)

const usageQueryTimeout = 3 * time.Second

// Record inserts a model usage audit record via the context-aware connection/tx.
func (s *PGStore) Record(ctx context.Context, u domain.Usage) error {
	callKind := domain.NormalizeCallKind(u.CallKind)
	retryCount := max(u.RetryCount, 0)
	latencyMS := max(u.LatencyMS, int64(0))
	queueWaitMS := max(u.QueueWaitMS, int64(0))
	var firstTokenMS *int64
	if u.FirstTokenMS != nil {
		v := max(*u.FirstTokenMS, int64(0))
		firstTokenMS = &v
	}
	_, err := s.DB.Conn(ctx).Exec(
		ctx,
		`INSERT INTO gateway_usage(
			owner_id, agent_id, session_id, run_id,
			provider_id, model_id, requested_model_id, is_fallback, call_kind,
			status, retry_count, prompt_tokens, completion_tokens,
			latency_ms, queue_wait_ms, first_token_ms
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16);`,
		u.OwnerID, u.AgentID, u.SessionID, u.RunID,
		strings.TrimSpace(u.ProviderID), strings.TrimSpace(u.ModelID), strings.TrimSpace(u.RequestedModelID),
		u.IsFallback, callKind,
		strings.TrimSpace(u.Status), retryCount, max(u.PromptTokens, int64(0)), max(u.CompletionTokens, int64(0)),
		latencyMS, queueWaitMS, firstTokenMS,
	)
	return err
}

// Prune deletes old or excess usage audit rows.
func (s *PGStore) Prune(ctx context.Context) error {
	_, err := s.DB.Conn(ctx).Exec(ctx, `DELETE FROM gateway_usage WHERE id IN(SELECT id FROM gateway_usage WHERE created_at<now()-interval '30 days' OR id <= (SELECT coalesce(max(id),0)-100000 FROM gateway_usage) ORDER BY id LIMIT 10000)`)
	return err
}

func buildUsageWhere(q domain.UsageQuery) (whereSQL string, args []any) {
	clauses := []string{"u.created_at >= $1", "u.created_at <= $2"}
	args = append(args, q.From.UTC(), q.To.UTC())
	if !q.IncludeAdminTests {
		clauses = append(clauses, "u.call_kind <> 'admin_test'")
	}
	if q.ModelID != "" {
		args = append(args, q.ModelID)
		clauses = append(clauses, fmt.Sprintf("u.model_id = $%d", len(args)))
	}
	if q.ProviderID != "" {
		args = append(args, q.ProviderID)
		pIdx := len(args)
		clauses = append(clauses, fmt.Sprintf("(u.provider_id = $%d OR (u.provider_id = '' AND m.provider_id = $%d))", pIdx, pIdx))
	}
	return strings.Join(clauses, " AND "), args
}

// QueryUsage computes strictly aggregated, privacy-safe usage metrics directly in PostgreSQL
// so no row-level attribution records (owner/agent/session/run) ever leave the database.
func (s *PGStore) QueryUsage(ctx context.Context, q domain.UsageQuery) (domain.UsageReport, error) {
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, usageQueryTimeout)
		defer cancel()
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

	conn := s.DB.Conn(ctx)
	whereSQL, baseArgs := buildUsageWhere(q)

	// 1. Summary totals and percentiles.
	summarySQL := fmt.Sprintf(`
SELECT
	COUNT(*)::bigint,
	COUNT(*) FILTER (WHERE u.status = 'success')::bigint,
	COUNT(*) FILTER (WHERE u.status IN ('canceled', 'client_interrupted'))::bigint,
	COUNT(*) FILTER (WHERE u.status = 'upstream_rate_limited')::bigint,
	COUNT(*) FILTER (WHERE u.status = 'gateway_busy')::bigint,
	COUNT(*) FILTER (WHERE u.is_fallback)::bigint,
	COUNT(*) FILTER (WHERE u.retry_count > 0)::bigint,
	COUNT(*) FILTER (WHERE u.retry_count > 0 AND u.status = 'success')::bigint,
	COALESCE(SUM(u.prompt_tokens), 0)::bigint,
	COALESCE(SUM(u.completion_tokens), 0)::bigint,
	COALESCE(ROUND(AVG(u.latency_ms))::bigint, 0),
	COALESCE(ROUND(percentile_cont(0.5) WITHIN GROUP (ORDER BY u.latency_ms))::bigint, 0),
	COALESCE(ROUND(percentile_cont(0.95) WITHIN GROUP (ORDER BY u.latency_ms))::bigint, 0),
	COALESCE(ROUND(AVG(u.queue_wait_ms))::bigint, 0),
	ROUND(percentile_cont(0.95) WITHIN GROUP (ORDER BY u.first_token_ms) FILTER (WHERE u.first_token_ms IS NOT NULL))::bigint
FROM gateway_usage u
LEFT JOIN gateway_models m ON m.id = u.model_id
WHERE %s`, whereSQL)

	var sum domain.UsageSummary
	if err := conn.QueryRow(ctx, summarySQL, baseArgs...).Scan(
		&sum.TotalCalls,
		&sum.SuccessCalls,
		&sum.CanceledCalls,
		&sum.RateLimitedCalls,
		&sum.BusyRejectedCalls,
		&sum.FallbackCalls,
		&sum.RetriedCalls,
		&sum.RetryRecoveredCalls,
		&sum.PromptTokens,
		&sum.CompletionTokens,
		&sum.AvgLatencyMS,
		&sum.P50LatencyMS,
		&sum.P95LatencyMS,
		&sum.AvgQueueWaitMS,
		&sum.P95FirstTokenMS,
	); err != nil {
		return domain.UsageReport{}, err
	}
	sum.ErrorCalls = max(sum.TotalCalls-sum.SuccessCalls-sum.CanceledCalls, int64(0))
	sum.TotalTokens = sum.PromptTokens + sum.CompletionTokens
	sum.SuccessRate = domain.ComputeSuccessRate(sum.SuccessCalls, sum.TotalCalls, sum.CanceledCalls)
	report.Summary = sum

	// 2. Contiguous time-bucketed series.
	bucketArgs := append(append([]any(nil), baseArgs...), int64(q.BucketSeconds))
	bucketParam := len(bucketArgs)
	seriesSQL := fmt.Sprintf(`
SELECT
	to_timestamp(floor(extract(epoch from u.created_at) / $%d) * $%d) AT TIME ZONE 'UTC' AS bucket_utc,
	COUNT(*)::bigint,
	COUNT(*) FILTER (WHERE u.status = 'success')::bigint,
	COUNT(*) FILTER (WHERE u.status IN ('canceled', 'client_interrupted'))::bigint,
	COUNT(*) FILTER (WHERE u.status = 'upstream_rate_limited')::bigint,
	COALESCE(SUM(u.prompt_tokens), 0)::bigint,
	COALESCE(SUM(u.completion_tokens), 0)::bigint,
	COALESCE(ROUND(AVG(u.latency_ms))::bigint, 0)
FROM gateway_usage u
LEFT JOIN gateway_models m ON m.id = u.model_id
WHERE %s
GROUP BY bucket_utc
ORDER BY bucket_utc ASC`, bucketParam, bucketParam, whereSQL)

	bucketMap := make(map[int64]domain.UsageBucket)
	seriesRows, err := conn.Query(ctx, seriesSQL, bucketArgs...)
	if err != nil {
		return domain.UsageReport{}, err
	}
	for seriesRows.Next() {
		var (
			ts time.Time
			b  domain.UsageBucket
		)
		if err := seriesRows.Scan(
			&ts,
			&b.TotalCalls,
			&b.SuccessCalls,
			&b.CanceledCalls,
			&b.RateLimitedCalls,
			&b.PromptTokens,
			&b.CompletionTokens,
			&b.AvgLatencyMS,
		); err != nil {
			seriesRows.Close()
			return domain.UsageReport{}, err
		}
		b.BucketStart = time.Date(ts.Year(), ts.Month(), ts.Day(), ts.Hour(), ts.Minute(), ts.Second(), 0, time.UTC)
		b.ErrorCalls = max(b.TotalCalls-b.SuccessCalls-b.CanceledCalls, int64(0))
		bucketMap[b.BucketStart.Unix()] = b
	}
	if err := seriesRows.Err(); err != nil {
		seriesRows.Close()
		return domain.UsageReport{}, err
	}
	seriesRows.Close()

	bucketDur := time.Duration(q.BucketSeconds) * time.Second
	alignedEnd := q.To.UTC().Truncate(bucketDur).Add(bucketDur)
	for cur := q.From.UTC().Truncate(bucketDur); cur.Before(alignedEnd); cur = cur.Add(bucketDur) {
		if existing, ok := bucketMap[cur.Unix()]; ok {
			report.Timeseries = append(report.Timeseries, existing)
		} else {
			report.Timeseries = append(report.Timeseries, domain.UsageBucket{BucketStart: cur})
		}
	}

	// 3. Per-provider breakdown.
	providerSQL := fmt.Sprintf(`
SELECT
	COALESCE(NULLIF(u.provider_id, ''), m.provider_id, '') AS eff_provider_id,
	COUNT(*)::bigint,
	COUNT(*) FILTER (WHERE u.status = 'success')::bigint,
	COUNT(*) FILTER (WHERE u.status IN ('canceled', 'client_interrupted'))::bigint,
	COUNT(*) FILTER (WHERE u.status = 'upstream_rate_limited')::bigint,
	COUNT(*) FILTER (WHERE u.retry_count > 0)::bigint,
	COALESCE(SUM(u.prompt_tokens), 0)::bigint,
	COALESCE(SUM(u.completion_tokens), 0)::bigint,
	COALESCE(ROUND(AVG(u.latency_ms))::bigint, 0),
	COALESCE(ROUND(percentile_cont(0.95) WITHIN GROUP (ORDER BY u.latency_ms))::bigint, 0)
FROM gateway_usage u
LEFT JOIN gateway_models m ON m.id = u.model_id
WHERE %s
GROUP BY eff_provider_id
ORDER BY COUNT(*) DESC, eff_provider_id ASC`, whereSQL)

	provRows, err := conn.Query(ctx, providerSQL, baseArgs...)
	if err != nil {
		return domain.UsageReport{}, err
	}
	for provRows.Next() {
		var p domain.ProviderUsage
		if err := provRows.Scan(
			&p.ProviderID,
			&p.TotalCalls,
			&p.SuccessCalls,
			&p.CanceledCalls,
			&p.RateLimitedCalls,
			&p.RetriedCalls,
			&p.PromptTokens,
			&p.CompletionTokens,
			&p.AvgLatencyMS,
			&p.P95LatencyMS,
		); err != nil {
			provRows.Close()
			return domain.UsageReport{}, err
		}
		p.ErrorCalls = max(p.TotalCalls-p.SuccessCalls-p.CanceledCalls, int64(0))
		p.SuccessRate = domain.ComputeSuccessRate(p.SuccessCalls, p.TotalCalls, p.CanceledCalls)
		report.ByProvider = append(report.ByProvider, p)
	}
	if err := provRows.Err(); err != nil {
		provRows.Close()
		return domain.UsageReport{}, err
	}
	provRows.Close()

	// 4. Per-model breakdown (with most recent non-canceled error code & time).
	modelSQL := fmt.Sprintf(`
SELECT
	u.model_id,
	COALESCE(
		NULLIF((ARRAY_AGG(u.provider_id ORDER BY u.created_at DESC, u.id DESC) FILTER (WHERE u.provider_id <> ''))[1], ''),
		MAX(m.provider_id),
		''
	) AS eff_provider_id,
	COUNT(*)::bigint,
	COUNT(*) FILTER (WHERE u.status = 'success')::bigint,
	COUNT(*) FILTER (WHERE u.status IN ('canceled', 'client_interrupted'))::bigint,
	COUNT(*) FILTER (WHERE u.status = 'upstream_rate_limited')::bigint,
	COUNT(*) FILTER (WHERE u.is_fallback)::bigint,
	COUNT(*) FILTER (WHERE u.retry_count > 0)::bigint,
	COALESCE(SUM(u.prompt_tokens), 0)::bigint,
	COALESCE(SUM(u.completion_tokens), 0)::bigint,
	COALESCE(ROUND(AVG(u.latency_ms))::bigint, 0),
	COALESCE(ROUND(percentile_cont(0.5) WITHIN GROUP (ORDER BY u.latency_ms))::bigint, 0),
	COALESCE(ROUND(percentile_cont(0.95) WITHIN GROUP (ORDER BY u.latency_ms))::bigint, 0),
	ROUND(percentile_cont(0.95) WITHIN GROUP (ORDER BY u.first_token_ms) FILTER (WHERE u.first_token_ms IS NOT NULL))::bigint,
	(ARRAY_AGG(u.status ORDER BY u.created_at DESC, u.id DESC) FILTER (WHERE u.status NOT IN ('success', 'canceled', 'client_interrupted')))[1],
	MAX(u.created_at) FILTER (WHERE u.status NOT IN ('success', 'canceled', 'client_interrupted'))
FROM gateway_usage u
LEFT JOIN gateway_models m ON m.id = u.model_id
WHERE %s
GROUP BY u.model_id
ORDER BY COUNT(*) DESC, u.model_id ASC`, whereSQL)

	modelRows, err := conn.Query(ctx, modelSQL, baseArgs...)
	if err != nil {
		return domain.UsageReport{}, err
	}
	for modelRows.Next() {
		var (
			mu            domain.ModelUsage
			rawErrCode    *string
			lastErrAt     *time.Time
		)
		if err := modelRows.Scan(
			&mu.ModelID,
			&mu.ProviderID,
			&mu.TotalCalls,
			&mu.SuccessCalls,
			&mu.CanceledCalls,
			&mu.RateLimitedCalls,
			&mu.FallbackCalls,
			&mu.RetriedCalls,
			&mu.PromptTokens,
			&mu.CompletionTokens,
			&mu.AvgLatencyMS,
			&mu.P50LatencyMS,
			&mu.P95LatencyMS,
			&mu.P95FirstTokenMS,
			&rawErrCode,
			&lastErrAt,
		); err != nil {
			modelRows.Close()
			return domain.UsageReport{}, err
		}
		mu.ErrorCalls = max(mu.TotalCalls-mu.SuccessCalls-mu.CanceledCalls, int64(0))
		mu.SuccessRate = domain.ComputeSuccessRate(mu.SuccessCalls, mu.TotalCalls, mu.CanceledCalls)
		if rawErrCode != nil && strings.TrimSpace(*rawErrCode) != "" {
			mu.LastErrorCode = domain.SanitizeUsageErrorCode(*rawErrCode)
		}
		if lastErrAt != nil {
			tUTC := lastErrAt.UTC()
			mu.LastErrorAt = &tUTC
		}
		report.ByModel = append(report.ByModel, mu)
	}
	if err := modelRows.Err(); err != nil {
		modelRows.Close()
		return domain.UsageReport{}, err
	}
	modelRows.Close()

	// 5. Canonical error code distribution (excluding success & caller cancellation).
	errSQL := fmt.Sprintf(`
SELECT
	u.status,
	COUNT(*)::bigint,
	MAX(u.created_at)
FROM gateway_usage u
LEFT JOIN gateway_models m ON m.id = u.model_id
WHERE %s AND u.status NOT IN ('success', 'canceled', 'client_interrupted')
GROUP BY u.status`, whereSQL)

	errMerged := make(map[string]*domain.UsageErrorStat)
	errRows, err := conn.Query(ctx, errSQL, baseArgs...)
	if err != nil {
		return domain.UsageReport{}, err
	}
	var totalErrCount int64
	for errRows.Next() {
		var (
			rawStatus string
			count     int64
			lastSeen  time.Time
		)
		if err := errRows.Scan(&rawStatus, &count, &lastSeen); err != nil {
			errRows.Close()
			return domain.UsageReport{}, err
		}
		code := domain.SanitizeUsageErrorCode(rawStatus)
		totalErrCount += count
		lastUTC := lastSeen.UTC()
		if existing, ok := errMerged[code]; ok {
			existing.Count += count
			if lastUTC.After(existing.LastSeenAt) {
				existing.LastSeenAt = lastUTC
			}
		} else {
			errMerged[code] = &domain.UsageErrorStat{
				ErrorCode:  code,
				Count:      count,
				LastSeenAt: lastUTC,
			}
		}
	}
	if err := errRows.Err(); err != nil {
		errRows.Close()
		return domain.UsageReport{}, err
	}
	errRows.Close()

	for _, item := range errMerged {
		if totalErrCount > 0 {
			item.Share = math.Round((float64(item.Count)/float64(totalErrCount))*10000) / 10000
		}
		report.Errors = append(report.Errors, *item)
	}
	sort.Slice(report.Errors, func(i, j int) bool {
		if report.Errors[i].Count != report.Errors[j].Count {
			return report.Errors[i].Count > report.Errors[j].Count
		}
		return report.Errors[i].ErrorCode < report.Errors[j].ErrorCode
	})

	return report, nil
}
