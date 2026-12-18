import { useMemo, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import {
  BarChart3,
  LoaderCircle,
  RefreshCw,
} from "lucide-react";
import { api, ApiError } from "@teamie/api-client";
import type {
  AdminModelProfile,
  AdminModelProvider,
  GatewayModelUsage,
  GatewayUsageBucket,
  GatewayUsageWindow,
} from "@teamie/api-client";
import { gatewayFailureText } from "../agent-management";
import { ICON } from "../icons";
import { BadgePill, Button, EmptyState, Notice, Tabs } from "../ui";
import { GatewayScrollTable } from "./gateway-scroll-table";
import {
  chartTickLayout,
  formatBucketTime,
  formatCompactNumber,
  formatInteger,
  formatLatencyMs,
  formatPercent,
  formatSharePercent,
  formatTimestampShort,
  formatUsageErrorLabel,
} from "./gateway-ops-format";

const WINDOW_ITEMS = [
  { value: "1h" as const, label: "1 小时" },
  { value: "24h" as const, label: "24 小时" },
  { value: "7d" as const, label: "7 天" },
  { value: "30d" as const, label: "30 天" },
];

type ChartMetric = "calls" | "tokens";
const CHART_METRIC_ITEMS = [
  { value: "calls" as const, label: "请求量" },
  { value: "tokens" as const, label: "Token 消耗" },
];

type ModelSortKey = "calls" | "tokens" | "p95" | "errors";

export function GatewayUsagePanel({
  userId,
  enabled,
  providers,
  models,
}: {
  userId: string;
  enabled: boolean;
  providers: AdminModelProvider[];
  models: AdminModelProfile[];
}) {
  const [window, setWindow] = useState<GatewayUsageWindow>("24h");
  const [providerId, setProviderId] = useState("");
  const [modelId, setModelId] = useState("");
  const [includeAdminTests, setIncludeAdminTests] = useState(false);
  const [chartMetric, setChartMetric] = useState<ChartMetric>("calls");
  const [sortBy, setSortBy] = useState<ModelSortKey>("calls");
  const [selectedBucketIdx, setSelectedBucketIdx] = useState<number | null>(
    null,
  );

  const visibleModels = useMemo(() => {
    if (!providerId) return models;
    return models.filter((m) => (m.providerId || m.id) === providerId);
  }, [models, providerId]);

  const query = useQuery({
    queryKey: [
      "modelGatewayUsage",
      userId,
      window,
      providerId,
      modelId,
      includeAdminTests,
    ],
    queryFn: () =>
      api.modelGatewayUsage({
        window,
        providerId: providerId || undefined,
        modelId: modelId || undefined,
        includeAdminTests,
      }),
    enabled,
    retry: (count, e) =>
      !(e instanceof ApiError && [401, 403].includes(e.status)) && count < 1,
  });

  const data = query.data;
  const sortedModels = useMemo(() => {
    const items = [...(data?.byModel ?? [])];
    items.sort((a: GatewayModelUsage, b: GatewayModelUsage) => {
      if (sortBy === "tokens") {
        return (
          b.promptTokens +
          b.completionTokens -
          (a.promptTokens + a.completionTokens)
        );
      }
      if (sortBy === "p95") return b.p95LatencyMs - a.p95LatencyMs;
      if (sortBy === "errors") return b.errorCalls - a.errorCalls;
      return b.totalCalls - a.totalCalls;
    });
    return items;
  }, [data?.byModel, sortBy]);

  const maxBucketValue = useMemo(() => {
    const series = data?.timeseries ?? [];
    let peak = 0;
    for (const b of series) {
      const val =
        chartMetric === "calls"
          ? b.totalCalls
          : b.promptTokens + b.completionTokens;
      if (val > peak) peak = val;
    }
    return peak;
  }, [data?.timeseries, chartMetric]);

  const activeBucket: GatewayUsageBucket | null = useMemo(() => {
    const series = data?.timeseries ?? [];
    if (series.length === 0) return null;
    if (
      selectedBucketIdx !== null &&
      selectedBucketIdx >= 0 &&
      selectedBucketIdx < series.length
    ) {
      return series[selectedBucketIdx] ?? null;
    }
    for (let i = series.length - 1; i >= 0; i--) {
      if (series[i]!.totalCalls > 0) return series[i]!;
    }
    return series[series.length - 1] ?? null;
  }, [data?.timeseries, selectedBucketIdx]);

  function handleProviderChange(nextProviderId: string) {
    setProviderId(nextProviderId);
    if (
      nextProviderId &&
      modelId &&
      !models.some(
        (m) => m.id === modelId && (m.providerId || m.id) === nextProviderId,
      )
    ) {
      setModelId("");
    }
    setSelectedBucketIdx(null);
  }

  return (
    <section
      className="gateway-usage-section"
      aria-label="历史用量与多模型质量分析"
    >
      <div className="gateway-ops-section-head">
        <div>
          <h2>历史用量与多模型质量分析</h2>
          <p>
            按服务商与模型维度聚合真实调用量、Token 吞吐、延迟分布、429 限流与重试恢复情况。
          </p>
        </div>
        <Button
          type="button"
          variant="secondary"
          size="sm"
          busy={query.isFetching && !query.isLoading}
          onClick={() => void query.refetch()}
        >
          <RefreshCw size={ICON.xs} aria-hidden="true" />
          刷新数据
        </Button>
      </div>

      <div className="gateway-usage-toolbar">
        <Tabs
          items={WINDOW_ITEMS}
          value={window}
          onChange={(next) => {
            setWindow(next);
            setSelectedBucketIdx(null);
          }}
          ariaLabel="统计时间窗口"
          variant="segmented"
          mode="group"
        />
        <div className="gateway-usage-filters">
          <label className="gateway-usage-filter-field">
            <span>服务商</span>
            <select
              aria-label="按服务商筛选"
              value={providerId}
              onChange={(e) => handleProviderChange(e.target.value)}
            >
              <option value="">全部服务商</option>
              {providers.map((p) => (
                <option key={p.id} value={p.id}>
                  {p.displayName || p.id}
                </option>
              ))}
            </select>
          </label>
          <label className="gateway-usage-filter-field">
            <span>模型</span>
            <select
              aria-label="按模型筛选"
              value={modelId}
              onChange={(e) => {
                setModelId(e.target.value);
                setSelectedBucketIdx(null);
              }}
            >
              <option value="">全部模型</option>
              {visibleModels.map((m) => (
                <option key={m.id} value={m.id}>
                  {m.displayName || m.id}
                </option>
              ))}
            </select>
          </label>
          <label className="gateway-usage-checkbox">
            <input
              type="checkbox"
              checked={includeAdminTests}
              onChange={(e) => setIncludeAdminTests(e.target.checked)}
            />
            <span>包含管理探测</span>
          </label>
        </div>
      </div>

      {query.isLoading ? (
        <div className="gateway-ops-loading">
          <LoaderCircle className="spin" size={ICON.lg} aria-hidden="true" />
          <span>正在聚合网关用量统计…</span>
        </div>
      ) : !data ? (
        <div className="gateway-ops-error">
          <Notice kind="error">{gatewayFailureText(query.error)}</Notice>
          <Button
            type="button"
            variant="secondary"
            size="sm"
            onClick={() => void query.refetch()}
          >
            重新加载
          </Button>
        </div>
      ) : (
        <>
          <div className="gateway-usage-kpi-grid">
            <div className="gateway-usage-kpi-card">
              <span className="gateway-usage-kpi-label">请求与有效成功率</span>
              <strong className="gateway-usage-kpi-value">
                {formatPercent(
                  data.summary.successRate,
                  data.summary.totalCalls,
                  data.summary.canceledCalls,
                )}
              </strong>
              <span className="gateway-usage-kpi-sub">
                总 {formatCompactNumber(data.summary.totalCalls)} · 成功{" "}
                {formatCompactNumber(data.summary.successCalls)} · 失败{" "}
                {formatCompactNumber(data.summary.errorCalls)}
                {data.summary.canceledCalls > 0
                  ? ` · 取消 ${formatCompactNumber(data.summary.canceledCalls)}`
                  : ""}
              </span>
            </div>

            <div className="gateway-usage-kpi-card">
              <span className="gateway-usage-kpi-label">Token 总吞吐</span>
              <strong className="gateway-usage-kpi-value">
                {formatCompactNumber(data.summary.totalTokens)}
              </strong>
              <span className="gateway-usage-kpi-sub">
                输入 {formatCompactNumber(data.summary.promptTokens)} · 输出{" "}
                {formatCompactNumber(data.summary.completionTokens)}
              </span>
            </div>

            <div className="gateway-usage-kpi-card">
              <span className="gateway-usage-kpi-label">响应耗时（P50 / P95）</span>
              <strong className="gateway-usage-kpi-value">
                {formatLatencyMs(data.summary.p50LatencyMs)} /{" "}
                {formatLatencyMs(data.summary.p95LatencyMs)}
              </strong>
              <span className="gateway-usage-kpi-sub">
                均排队 {formatLatencyMs(data.summary.avgQueueWaitMs)} · 流式首字 P95{" "}
                {formatLatencyMs(data.summary.p95FirstTokenMs)}
              </span>
            </div>

            <div className="gateway-usage-kpi-card">
              <span className="gateway-usage-kpi-label">限流、重试与回退</span>
              <strong className="gateway-usage-kpi-value">
                {formatCompactNumber(data.summary.rateLimitedCalls)} 次 429
              </strong>
              <span className="gateway-usage-kpi-sub">
                重试恢复 {formatCompactNumber(data.summary.retryRecoveredCalls)} /{" "}
                {formatCompactNumber(data.summary.retriedCalls)} · 回退{" "}
                {formatCompactNumber(data.summary.fallbackCalls)} · 满载拒载{" "}
                {formatCompactNumber(data.summary.busyRejectedCalls)}
              </span>
            </div>
          </div>

          <div className="gateway-usage-card">
            <div className="gateway-usage-card-head">
              <div>
                <h3>分时段趋势</h3>
                {activeBucket ? (
                  <p className="gateway-usage-bucket-readout">
                    {formatBucketTime(activeBucket.bucketStart, window)}：
                    {chartMetric === "calls"
                      ? `总 ${activeBucket.totalCalls} 次（成功 ${activeBucket.successCalls}，429 限流 ${activeBucket.rateLimitedCalls}，错误 ${activeBucket.errorCalls}，均耗时 ${formatLatencyMs(activeBucket.avgLatencyMs)}）`
                      : `总 ${formatCompactNumber(activeBucket.promptTokens + activeBucket.completionTokens)} Tokens（输入 ${formatCompactNumber(activeBucket.promptTokens)}，输出 ${formatCompactNumber(activeBucket.completionTokens)}）`}
                  </p>
                ) : null}
              </div>
              <Tabs
                items={CHART_METRIC_ITEMS}
                value={chartMetric}
                onChange={setChartMetric}
                ariaLabel="趋势图指标切换"
                variant="segmented"
                mode="group"
              />
            </div>

            {data.summary.totalCalls === 0 ? (
              <EmptyState
                icon={<BarChart3 size={ICON.xl} />}
                title="所选范围内暂无调用记录"
                description="当 Agent 触发模型推理后，分时段请求量、Token 消耗与延迟趋势会展示在这里。"
              />
            ) : (
              <>
                <div className="gateway-usage-legend">
                  {chartMetric === "calls" ? (
                    <>
                      <span>
                        <i className="gateway-legend-dot success" aria-hidden="true" />
                        成功
                      </span>
                      <span>
                        <i className="gateway-legend-dot warning" aria-hidden="true" />
                        429 限流
                      </span>
                      <span>
                        <i className="gateway-legend-dot danger" aria-hidden="true" />
                        其他错误
                      </span>
                    </>
                  ) : (
                    <>
                      <span>
                        <i className="gateway-legend-dot brand" aria-hidden="true" />
                        输入 Prompt
                      </span>
                      <span>
                        <i className="gateway-legend-dot info" aria-hidden="true" />
                        输出 Completion
                      </span>
                    </>
                  )}
                </div>

                <div
                  className="gateway-usage-chart"
                  role="group"
                  aria-label="分时段用量柱状图"
                >
                  {data.timeseries.map((bucket, idx) => {
                    const totalVal =
                      chartMetric === "calls"
                        ? bucket.totalCalls
                        : bucket.promptTokens + bucket.completionTokens;
                    const heightPct =
                      maxBucketValue > 0
                        ? Math.max(totalVal > 0 ? 4 : 0, Math.round((totalVal / maxBucketValue) * 100))
                        : 0;
                    const otherErr = Math.max(0, bucket.errorCalls - bucket.rateLimitedCalls);
                    const s1 = chartMetric === "calls" ? bucket.successCalls : bucket.promptTokens;
                    const s2 =
                      chartMetric === "calls" ? bucket.rateLimitedCalls : bucket.completionTokens;
                    const s3 = chartMetric === "calls" ? otherErr : 0;
                    const segTotal = Math.max(1, s1 + s2 + s3);
                    const isSelected = activeBucket?.bucketStart === bucket.bucketStart;
                    const { showTick, tickClass } = chartTickLayout(data.timeseries.length, idx);
                    return (
                      <button
                        key={bucket.bucketStart}
                        type="button"
                        aria-pressed={isSelected}
                        className={`gateway-chart-col ${isSelected ? "active" : ""}`}
                        aria-label={`${formatBucketTime(bucket.bucketStart, window)}，共 ${bucket.totalCalls} 次请求，${formatCompactNumber(bucket.promptTokens + bucket.completionTokens)} Tokens`}
                        onMouseEnter={() => setSelectedBucketIdx(idx)}
                        onFocus={() => setSelectedBucketIdx(idx)}
                        onClick={() => setSelectedBucketIdx(idx)}
                      >
                        <span className="gateway-chart-bar-track">
                          {totalVal > 0 ? (
                            <span
                              className="gateway-chart-bar-stack"
                              style={{ height: `${heightPct}%` }}
                            >
                              {s3 > 0 ? (
                                <span
                                  className="gateway-chart-seg danger"
                                  style={{ height: `${(s3 / segTotal) * 100}%` }}
                                />
                              ) : null}
                              {s2 > 0 ? (
                                <span
                                  className={`gateway-chart-seg ${chartMetric === "calls" ? "warning" : "info"}`}
                                  style={{ height: `${(s2 / segTotal) * 100}%` }}
                                />
                              ) : null}
                              {s1 > 0 ? (
                                <span
                                  className={`gateway-chart-seg ${chartMetric === "calls" ? "success" : "brand"}`}
                                  style={{ height: `${(s1 / segTotal) * 100}%` }}
                                />
                              ) : null}
                            </span>
                          ) : null}
                        </span>
                        <span className={tickClass}>
                          {showTick ? formatBucketTime(bucket.bucketStart, window) : ""}
                        </span>
                      </button>
                    );
                  })}
                </div>
              </>
            )}
          </div>

          <div className="gateway-usage-card">
            <div className="gateway-usage-card-head">
              <h3>模型维度明细</h3>
              <label className="gateway-usage-filter-field">
                <span>排序</span>
                <select
                  aria-label="模型明细排序方式"
                  value={sortBy}
                  onChange={(e) => setSortBy(e.target.value as ModelSortKey)}
                >
                  <option value="calls">按请求量</option>
                  <option value="tokens">按 Token 消耗</option>
                  <option value="p95">按 P95 耗时</option>
                  <option value="errors">按失败次数</option>
                </select>
              </label>
            </div>
            {sortedModels.length === 0 ? (
              <p className="gateway-usage-empty-inline">
                当前时间窗内暂无模型调用记录。
              </p>
            ) : (
              <GatewayScrollTable dep={`${sortedModels.length}:${sortBy}:${window}`}>
                <table className="gateway-usage-table gateway-usage-model-table">
                  <thead>
                    <tr>
                      <th>模型 / 服务商</th>
                      <th>请求数</th>
                      <th>成功率</th>
                      <th title="Tokens（入 / 出）">Tokens</th>
                      <th>P50 / P95</th>
                      <th>首字 P95</th>
                      <th>回退 / 重试</th>
                      <th>最近异常</th>
                    </tr>
                  </thead>
                  <tbody>
                    {sortedModels.map((item) => (
                      <tr key={item.modelId || "unknown"}>
                        <td>
                          <div className="gateway-table-primary">
                            <span title={item.modelName}>{item.modelName}</span>
                            {item.deleted ? (
                              <BadgePill tone="neutral">已删除</BadgePill>
                            ) : null}
                          </div>
                          <div
                            className="gateway-table-secondary"
                            title={`${item.modelId || "—"} · ${item.providerName}`}
                          >
                            <code>{item.modelId || "—"}</code> · {item.providerName}
                          </div>
                        </td>
                        <td>
                          <strong>{formatCompactNumber(item.totalCalls)}</strong>
                          {item.rateLimitedCalls > 0 ? (
                            <div className="gateway-table-secondary">
                              429: {item.rateLimitedCalls}
                            </div>
                          ) : null}
                        </td>
                        <td>
                          <BadgePill
                            tone={
                              item.totalCalls - item.canceledCalls <= 0
                                ? "neutral"
                                : item.successRate >= 0.95
                                  ? "success"
                                  : item.successRate >= 0.85
                                    ? "warning"
                                    : "danger"
                            }
                          >
                            {formatPercent(
                              item.successRate,
                              item.totalCalls,
                              item.canceledCalls,
                            )}
                          </BadgePill>
                        </td>
                        <td>
                          <strong>
                            {formatCompactNumber(
                              item.promptTokens + item.completionTokens,
                            )}
                          </strong>
                          <div className="gateway-table-secondary">
                            {formatCompactNumber(item.promptTokens)} /{" "}
                            {formatCompactNumber(item.completionTokens)}
                          </div>
                        </td>
                        <td>
                          <div>{formatLatencyMs(item.p50LatencyMs)}</div>
                          <div className="gateway-table-secondary">
                            P95 {formatLatencyMs(item.p95LatencyMs)}
                          </div>
                        </td>
                        <td>{formatLatencyMs(item.p95FirstTokenMs)}</td>
                        <td>
                          <div>{item.fallbackCalls} 回退</div>
                          <div className="gateway-table-secondary">
                            {item.retriedCalls} 重试
                          </div>
                        </td>
                        <td>
                          {item.lastErrorCode ? (
                            <div className="gateway-table-error">
                              <BadgePill tone="danger">
                                {formatUsageErrorLabel(item.lastErrorCode)}
                              </BadgePill>
                              <span className="gateway-table-secondary">
                                {formatTimestampShort(item.lastErrorAt)}
                              </span>
                            </div>
                          ) : (
                            <span className="gateway-table-secondary">无</span>
                          )}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </GatewayScrollTable>
            )}
          </div>

          <div className="gateway-usage-split">
            <div className="gateway-usage-card">
              <h3>服务商维度汇总</h3>
              {data.byProvider.length === 0 ? (
                <p className="gateway-usage-empty-inline">
                  当前时间窗内暂无服务商汇总记录。
                </p>
              ) : (
                <GatewayScrollTable dep={`${data.byProvider.length}:${window}`}>
                  <table className="gateway-usage-table">
                    <thead>
                      <tr>
                        <th>服务商</th>
                        <th>请求</th>
                        <th>成功率</th>
                        <th>429 / 重试</th>
                        <th>Tokens</th>
                        <th>P95</th>
                      </tr>
                    </thead>
                    <tbody>
                      {data.byProvider.map((p) => (
                        <tr key={p.providerId || "unassigned"}>
                          <td>
                            <div className="gateway-table-primary">
                              <span>{p.providerName}</span>
                              {p.deleted ? (
                                <BadgePill tone="neutral">历史</BadgePill>
                              ) : null}
                            </div>
                          </td>
                          <td>{formatCompactNumber(p.totalCalls)}</td>
                          <td>
                            {formatPercent(
                              p.successRate,
                              p.totalCalls,
                              p.canceledCalls,
                            )}
                          </td>
                          <td>
                            {p.rateLimitedCalls} / {p.retriedCalls}
                          </td>
                          <td>
                            {formatCompactNumber(
                              p.promptTokens + p.completionTokens,
                            )}
                          </td>
                          <td>{formatLatencyMs(p.p95LatencyMs)}</td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </GatewayScrollTable>
              )}
            </div>

            <div className="gateway-usage-card">
              <h3>异常错误码分布</h3>
              {data.errors.length === 0 ? (
                <p className="gateway-usage-empty-inline">
                  当前时间窗内无失败调用。
                </p>
              ) : (
                <ul className="gateway-error-list">
                  {data.errors.map((errItem) => (
                    <li key={errItem.errorCode} className="gateway-error-row">
                      <div className="gateway-error-head">
                        <span>
                          <strong>{formatUsageErrorLabel(errItem.errorCode)}</strong>{" "}
                          <code>{errItem.errorCode}</code>
                        </span>
                        <span>
                          {errItem.count} 次 · {formatSharePercent(errItem.share)}
                        </span>
                      </div>
                      <div className="gateway-ops-meter">
                        <span
                          className={`gateway-ops-meter-fill ${errItem.errorCode === "upstream_rate_limited" || errItem.errorCode === "gateway_busy" ? "warning" : "danger"}`}
                          style={{
                            width: `${Math.max(4, Math.round(errItem.share * 100))}%`,
                          }}
                        />
                      </div>
                      <span className="gateway-table-secondary">
                        最近发生：{formatTimestampShort(errItem.lastSeenAt)}
                      </span>
                    </li>
                  ))}
                </ul>
              )}
            </div>
          </div>

          <p className="gateway-usage-footnote">
            数据保留策略：最近 {data.retentionDays} 天或最近{" "}
            {formatInteger(data.retentionMaxRows)} 条记录；统计仅按服务商与模型维度聚合，不包含任何对话内容、密钥或个人/Agent 隐私明细。
          </p>
        </>
      )}
    </section>
  );
}
