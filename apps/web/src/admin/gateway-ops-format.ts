import type { GatewayUsageWindow } from "@teamie/api-client";

const USAGE_ERROR_LABELS: Record<string, string> = {
  upstream_rate_limited: "上游 429 限流",
  gateway_busy: "网关并发/队列满载",
  upstream_timeout: "上游超时",
  provider_auth_failed: "服务商鉴权失败",
  provider_invalid_response: "上游响应格式无效",
  upstream_http_error: "上游 HTTP 异常",
  upstream_error: "上游调用异常",
  upstream_unavailable: "上游不可达",
  upstream_interrupted: "上游流中断",
  upstream_in_stream_error: "流式过程报错",
  context_overflow: "上下文超限",
  request_too_large: "请求体积超限",
  invalid_request: "请求参数无效",
  protocol_unsupported: "协议不兼容",
  gateway_unavailable: "网关不可用",
  canceled: "请求已取消",
  client_interrupted: "客户端断开",
  provider_failed: "上游调用失败",
};

export function formatUsageErrorLabel(code: string): string {
  const key = code.trim();
  return USAGE_ERROR_LABELS[key] ?? (key || "未知异常");
}

export function formatInteger(value: number): string {
  const n = Number.isFinite(value) ? Math.round(value) : 0;
  return String(n).replace(/\B(?=(\d{3})+(?!\d))/g, ",");
}

export function formatCompactNumber(value: number): string {
  const n = Number.isFinite(value) ? value : 0;
  const abs = Math.abs(n);
  if (abs >= 1_000_000_000) return `${(n / 1_000_000_000).toFixed(2)}B`;
  if (abs >= 1_000_000) return `${(n / 1_000_000).toFixed(2)}M`;
  if (abs >= 10_000) return `${(n / 1_000).toFixed(1)}K`;
  return formatInteger(n);
}

export function formatLatencyMs(ms?: number | null): string {
  if (ms === undefined || ms === null || !Number.isFinite(ms)) return "—";
  if (ms < 1000) return `${Math.round(ms)} ms`;
  if (ms < 60_000) return `${(ms / 1000).toFixed(2)} s`;
  const mins = Math.floor(ms / 60_000);
  const secs = Math.round((ms % 60_000) / 1000);
  return `${mins}m ${secs}s`;
}

export function formatPercent(
  rate: number,
  totalCalls: number,
  canceledCalls: number,
): string {
  if (totalCalls - canceledCalls <= 0) return "—";
  return `${(Math.max(0, Math.min(1, rate)) * 100).toFixed(1)}%`;
}

export function formatSharePercent(share: number): string {
  return `${(Math.max(0, Math.min(1, share)) * 100).toFixed(1)}%`;
}

export function formatCooldownRemaining(ms: number): string {
  if (!Number.isFinite(ms) || ms <= 0) return "即将恢复";
  const totalSec = Math.ceil(ms / 1000);
  if (totalSec < 60) return `${totalSec}s`;
  const mins = Math.floor(totalSec / 60);
  const secs = totalSec % 60;
  return secs > 0 ? `${mins}m ${secs}s` : `${mins}m`;
}

export function formatBucketTime(
  iso: string,
  window: GatewayUsageWindow,
): string {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  const mm = String(d.getMonth() + 1).padStart(2, "0");
  const dd = String(d.getDate()).padStart(2, "0");
  const hh = String(d.getHours()).padStart(2, "0");
  const min = String(d.getMinutes()).padStart(2, "0");
  if (window === "1h" || window === "24h") return `${hh}:${min}`;
  if (window === "7d") return `${mm}-${dd} ${hh}:${min}`;
  return `${mm}-${dd}`;
}

export function formatTimestampShort(iso?: string): string {
  if (!iso) return "—";
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  const mm = String(d.getMonth() + 1).padStart(2, "0");
  const dd = String(d.getDate()).padStart(2, "0");
  const hh = String(d.getHours()).padStart(2, "0");
  const min = String(d.getMinutes()).padStart(2, "0");
  const sec = String(d.getSeconds()).padStart(2, "0");
  return `${mm}-${dd} ${hh}:${min}:${sec}`;
}

export function meterRatio(used: number, max: number): number {
  if (!Number.isFinite(used) || !Number.isFinite(max) || max <= 0) return 0;
  return Math.max(0, Math.min(100, Math.round((used / max) * 100)));
}

/** Computes visible x-axis tick flags so narrow viewports keep start/mid/end ticks. */
export function chartTickLayout(len: number, idx: number) {
  const step = Math.max(1, Math.ceil(len / 6));
  const isStart = idx === 0;
  const isEnd = len > 1 && idx === len - 1;
  let midIdx = -1;
  if (len >= 3) {
    const target = Math.floor((len - 1) / 2);
    let bestDist = Infinity;
    for (let i = 1; i < len - 1; i++) {
      if (i % step === 0 || len <= 3) {
        const dist = Math.abs(i - target);
        if (dist < bestDist) {
          bestDist = dist;
          midIdx = i;
        }
      }
    }
    if (midIdx === -1) midIdx = target;
  }
  const isMid = idx === midIdx;
  return {
    showTick: isStart || isEnd || isMid || idx % step === 0,
    tickClass: `gateway-chart-tick${isStart ? " is-start" : ""}${isMid ? " is-mid" : ""}${isEnd ? " is-end" : ""}`,
  };
}
