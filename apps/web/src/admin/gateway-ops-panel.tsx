import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import {
  Activity,
  AlertTriangle,
  LoaderCircle,
  RefreshCw,
  Server,
} from "lucide-react";
import { api, ApiError } from "@teamie/api-client";
import { gatewayFailureText } from "../agent-management";
import { ICON } from "../icons";
import { BadgePill, Button, EmptyState, Notice, Tabs } from "../ui";
import {
  formatCooldownRemaining,
  formatLatencyMs,
  formatTimestampShort,
  meterRatio,
} from "./gateway-ops-format";
import { formatModelTestErrorCode, formatModelTestedAt } from "./model-last-test";

type PollInterval = "5s" | "15s" | "off";

const POLL_ITEMS = [
  { value: "5s" as const, label: "5 秒" },
  { value: "15s" as const, label: "15 秒" },
  { value: "off" as const, label: "暂停" },
];

export function GatewayOpsPanel({
  userId,
  enabled,
  testingModels,
  onTestModel,
  onOpenConfig,
}: {
  userId: string;
  enabled: boolean;
  testingModels: Record<string, boolean>;
  onTestModel: (modelId: string) => void;
  onOpenConfig: () => void;
}) {
  const [poll, setPoll] = useState<PollInterval>("15s");
  const refetchInterval =
    poll === "5s" ? 5000 : poll === "15s" ? 15000 : false;

  const query = useQuery({
    queryKey: ["modelGatewayOps", userId],
    queryFn: api.modelGatewayOps,
    enabled,
    refetchInterval: enabled ? refetchInterval : false,
    retry: (count, e) =>
      !(e instanceof ApiError && [401, 403].includes(e.status)) && count < 1,
  });

  const data = query.data;
  const globalPct = data
    ? meterRatio(data.capacity.globalSlotsUsed, data.capacity.globalSlotsMax)
    : 0;
  const webPct = data
    ? meterRatio(data.capacity.webSlotsUsed, data.capacity.webSlotsMax)
    : 0;

  return (
    <section
      className="gateway-ops-section"
      aria-label="实时运行态与并发队列"
    >
      <div className="gateway-ops-section-head">
        <div>
          <h2>实时运行态与并发队列</h2>
          <p>
            查看当前网关实例的并发槽占用、各服务商虚拟工作池排队与 429 冷却倒计时。
          </p>
        </div>
        <div className="gateway-ops-controls">
          <Tabs
            items={POLL_ITEMS}
            value={poll}
            onChange={setPoll}
            ariaLabel="实时刷新频率"
            variant="segmented"
            mode="group"
          />
          <Button
            type="button"
            variant="secondary"
            size="sm"
            busy={query.isFetching && !query.isLoading}
            onClick={() => void query.refetch()}
          >
            <RefreshCw size={ICON.xs} aria-hidden="true" />
            刷新
          </Button>
        </div>
      </div>

      {query.isLoading ? (
        <div className="gateway-ops-loading">
          <LoaderCircle className="spin" size={ICON.lg} aria-hidden="true" />
          <span>正在加载实时运行态…</span>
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
          <div className="gateway-ops-capacity-grid">
            <div className="gateway-ops-cap-card">
              <div className="gateway-ops-cap-row">
                <span className="gateway-ops-cap-label">全局模型并发槽</span>
                <b className="gateway-ops-cap-value">
                  {data.capacity.globalSlotsUsed} / {data.capacity.globalSlotsMax}
                </b>
              </div>
              <div
                className="gateway-ops-meter"
                role="progressbar"
                aria-label="全局模型并发槽占用"
                aria-valuenow={data.capacity.globalSlotsUsed}
                aria-valuemin={0}
                aria-valuemax={data.capacity.globalSlotsMax}
              >
                <span
                  className={`gateway-ops-meter-fill ${globalPct >= 85 ? "danger" : globalPct >= 60 ? "warning" : "brand"}`}
                  style={{ width: `${globalPct}%` }}
                />
              </div>
              <span className="gateway-ops-cap-meta">
                活跃调用 {data.capacity.activeCallsTotal} · 排队 {data.capacity.queuedTotal}
              </span>
            </div>

            <div className="gateway-ops-cap-card">
              <div className="gateway-ops-cap-row">
                <span className="gateway-ops-cap-label">联网搜索并发槽</span>
                <b className="gateway-ops-cap-value">
                  {data.capacity.webSlotsUsed} / {data.capacity.webSlotsMax}
                </b>
              </div>
              <div
                className="gateway-ops-meter"
                role="progressbar"
                aria-label="联网搜索并发槽占用"
                aria-valuenow={data.capacity.webSlotsUsed}
                aria-valuemin={0}
                aria-valuemax={data.capacity.webSlotsMax}
              >
                <span
                  className={`gateway-ops-meter-fill ${webPct >= 85 ? "warning" : "info"}`}
                  style={{ width: `${webPct}%` }}
                />
              </div>
              <span className="gateway-ops-cap-meta">
                Tavily Search / Extract 独立并发池
              </span>
            </div>

            <div className="gateway-ops-cap-card">
              <div className="gateway-ops-cap-row">
                <span className="gateway-ops-cap-label">快照采集时间</span>
                <BadgePill
                  tone={data.capacity.queuedTotal > 0 ? "warning" : "success"}
                >
                  <Activity size={ICON.xs} aria-hidden="true" />
                  {data.capacity.queuedTotal > 0 ? "存在排队" : "运行平稳"}
                </BadgePill>
              </div>
              <b className="gateway-ops-cap-time">
                {formatTimestampShort(data.capturedAt)}
              </b>
              <span className="gateway-ops-cap-meta">
                仅反映当前网关实例实时态
              </span>
            </div>
          </div>

          {data.providers.length === 0 ? (
            <EmptyState
              icon={<Server size={ICON.xl} />}
              title="暂无模型服务商"
              description="先在「配置管理」中添加并启用模型服务商，实时工作池与冷却状态会显示在这里。"
              action={
                <Button type="button" variant="secondary" onClick={onOpenConfig}>
                  前往配置管理
                </Button>
              }
            />
          ) : (
            <div className="gateway-ops-provider-grid">
              {data.providers.map((provider) => {
                const workerPct = meterRatio(
                  provider.activeWorkers,
                  provider.maxWorkers,
                );
                const provModels = data.models.filter(
                  (m) => m.providerId === provider.providerId,
                );
                return (
                  <article
                    key={provider.providerId}
                    className={`gateway-ops-provider-card ${provider.cooldownActive ? "cooling" : ""}`}
                  >
                    <div className="gateway-ops-provider-head">
                      <div>
                        <h3>{provider.displayName}</h3>
                        <code>{provider.providerId}</code>
                      </div>
                      <div className="gateway-ops-provider-badges">
                        {provider.cooldownActive ? (
                          <BadgePill tone="warning">
                            <AlertTriangle size={ICON.xs} aria-hidden="true" />
                            429 冷却中 · {formatCooldownRemaining(provider.cooldownRemainingMs)}
                          </BadgePill>
                        ) : !provider.configured ? (
                          <BadgePill tone="neutral">未配置密钥</BadgePill>
                        ) : provider.enabled ? (
                          <BadgePill tone="success">已启用</BadgePill>
                        ) : (
                          <BadgePill tone="neutral">已停用</BadgePill>
                        )}
                      </div>
                    </div>

                    <div className="gateway-ops-worker-stats">
                      <div className="gateway-ops-cap-row">
                        <span>虚拟工作池</span>
                        <strong>
                          {provider.activeWorkers} / {provider.maxWorkers} 活跃 ·{" "}
                          {provider.queuedRequests} / {provider.maxQueue} 排队
                        </strong>
                      </div>
                      <div className="gateway-ops-meter">
                        <span
                          className={`gateway-ops-meter-fill ${provider.cooldownActive ? "warning" : workerPct >= 90 ? "danger" : "brand"}`}
                          style={{ width: `${workerPct}%` }}
                        />
                      </div>
                    </div>

                    {provider.cooldownActive ? (
                      <p className="gateway-ops-cooldown-note">
                        已连续触发 {provider.consecutive429} 次上游 429，新请求将平滑等待至{" "}
                        {formatTimestampShort(provider.cooldownUntil)} 后调度。
                      </p>
                    ) : null}

                    {provModels.length > 0 ? (
                      <ul className="gateway-ops-model-list">
                        {provModels.map((model) => (
                          <li key={model.modelId} className="gateway-ops-model-row">
                            <div className="gateway-ops-model-info">
                              <span className="gateway-ops-model-name">
                                {model.displayName}
                                {model.isDefault ? (
                                  <BadgePill tone="brand">默认</BadgePill>
                                ) : null}
                                {!model.effectiveEnabled ? (
                                  <BadgePill tone="neutral">不可用</BadgePill>
                                ) : null}
                              </span>
                              <span className="gateway-ops-model-sub">
                                活跃 {model.activeCalls}
                                {model.lastTest
                                  ? model.lastTest.ok
                                    ? ` · 最近测试通过 (${formatLatencyMs(model.lastTest.latencyMs)}, ${formatModelTestedAt(model.lastTest.testedAt)})`
                                    : ` · 最近测试失败 (${formatModelTestErrorCode(model.lastTest.errorCode)})`
                                  : " · 尚未测试"}
                              </span>
                            </div>
                            <Button
                              type="button"
                              variant="secondary"
                              size="sm"
                              busy={Boolean(testingModels[model.modelId])}
                              disabled={!model.effectiveEnabled}
                              onClick={() => onTestModel(model.modelId)}
                            >
                              测试
                            </Button>
                          </li>
                        ))}
                      </ul>
                    ) : null}
                  </article>
                );
              })}
            </div>
          )}
        </>
      )}
    </section>
  );
}
