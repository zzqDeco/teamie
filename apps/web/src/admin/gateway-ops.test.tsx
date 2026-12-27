// @vitest-environment jsdom
import { act } from "react";
import { createRoot } from "react-dom/client";
import type { Root } from "react-dom/client";
import { MemoryRouter } from "react-router-dom";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { api, ApiError } from "@teamie/api-client";
import type {
  AdminModelGatewayOps,
  AdminModelGatewayUsage,
  ModelGateway,
  User,
} from "@teamie/api-client";
import { ModelGatewaySettings } from "../model-gateway";

const adminUser: User = {
  id: "u-admin",
  kind: "human",
  platformRole: "admin",
  displayName: "平台管理员",
  email: "admin@example.test",
  createdAt: "2026-10-16T00:00:00Z",
};

vi.mock("../auth", () => ({ useAuth: () => ({ user: adminUser }) }));

const sampleGateway: ModelGateway = {
  routing: { defaultModelId: "m-fast", effectiveModelId: "m-fast" },
  status: "ready",
  webSearch: {
    provider: "tavily",
    hasApiKey: true,
    enabled: true,
    configured: true,
    updatedAt: "2026-12-14T08:00:00Z",
  },
  config: {
    baseUrl: "https://llm.example.test/v1",
    model: "gpt-4o-mini",
    hasApiKey: true,
    enabled: true,
    configured: true,
    contextWindowTokens: 64000,
    updatedAt: "2026-12-14T08:00:00Z",
  },
  providers: [
    {
      id: "p-openai",
      displayName: "OpenAI 兼容网关",
      baseUrl: "https://llm.example.test/v1",
      hasApiKey: true,
      enabled: true,
      configured: true,
      modelCount: 2,
      updatedAt: "2026-12-14T08:00:00Z",
    },
    {
      id: "p-backup",
      displayName: "备用服务商",
      baseUrl: "https://backup.example.test/v1",
      hasApiKey: true,
      enabled: true,
      configured: true,
      modelCount: 1,
      updatedAt: "2026-12-14T08:00:00Z",
    },
  ],
  models: [
    {
      id: "m-fast",
      providerId: "p-openai",
      providerDisplayName: "OpenAI 兼容网关",
      providerEnabled: true,
      displayName: "主力快模型",
      description: "",
      baseUrl: "https://llm.example.test/v1",
      model: "gpt-4o-mini",
      contextWindowTokens: 64000,
      supportsVision: false,
      hasApiKey: true,
      enabled: true,
      effectiveEnabled: true,
      configured: true,
      isDefault: true,
      updatedAt: "2026-12-14T08:00:00Z",
    },
    {
      id: "m-reason",
      providerId: "p-backup",
      providerDisplayName: "备用服务商",
      providerEnabled: true,
      displayName: "深度推理模型",
      description: "",
      baseUrl: "https://backup.example.test/v1",
      model: "o3-mini",
      contextWindowTokens: 128000,
      supportsVision: false,
      hasApiKey: true,
      enabled: true,
      effectiveEnabled: true,
      configured: true,
      isDefault: false,
      updatedAt: "2026-12-14T08:00:00Z",
    },
  ],
};

const sampleOps: AdminModelGatewayOps = {
  capturedAt: "2026-12-14T10:00:00Z",
  capacity: {
    globalSlotsUsed: 3,
    globalSlotsMax: 8,
    webSlotsUsed: 1,
    webSlotsMax: 4,
    activeCallsTotal: 3,
    queuedTotal: 2,
  },
  providers: [
    {
      providerId: "p-openai",
      displayName: "OpenAI 兼容网关",
      enabled: true,
      configured: true,
      activeWorkers: 2,
      maxWorkers: 4,
      queuedRequests: 2,
      maxQueue: 16,
      cooldownActive: true,
      cooldownUntil: "2026-12-14T10:00:15Z",
      cooldownRemainingMs: 12000,
      consecutive429: 2,
    },
    {
      providerId: "p-backup",
      displayName: "备用服务商",
      enabled: true,
      configured: true,
      activeWorkers: 1,
      maxWorkers: 4,
      queuedRequests: 0,
      maxQueue: 16,
      cooldownActive: false,
      cooldownRemainingMs: 0,
      consecutive429: 0,
    },
  ],
  models: [
    {
      modelId: "m-fast",
      providerId: "p-openai",
      displayName: "主力快模型",
      isDefault: true,
      effectiveEnabled: true,
      activeCalls: 2,
      lastTest: {
        ok: true,
        latencyMs: 210,
        testedAt: "2026-12-14T09:50:00Z",
      },
    },
    {
      modelId: "m-reason",
      providerId: "p-backup",
      displayName: "深度推理模型",
      isDefault: false,
      effectiveEnabled: true,
      activeCalls: 1,
    },
  ],
};

const sampleUsage: AdminModelGatewayUsage = {
  window: "24h",
  from: "2026-12-13T10:00:00Z",
  to: "2026-12-14T10:00:00Z",
  bucketSeconds: 3600,
  retentionDays: 30,
  retentionMaxRows: 100000,
  summary: {
    totalCalls: 42,
    successCalls: 36,
    errorCalls: 4,
    canceledCalls: 2,
    successRate: 0.9,
    promptTokens: 120000,
    completionTokens: 45000,
    totalTokens: 165000,
    avgLatencyMs: 850,
    p50LatencyMs: 620,
    p95LatencyMs: 2400,
    avgQueueWaitMs: 35,
    p95FirstTokenMs: 410,
    rateLimitedCalls: 3,
    busyRejectedCalls: 1,
    retriedCalls: 4,
    retryRecoveredCalls: 2,
    fallbackCalls: 5,
  },
  timeseries: [
    {
      bucketStart: "2026-12-14T08:00:00Z",
      totalCalls: 12,
      successCalls: 11,
      errorCalls: 1,
      canceledCalls: 0,
      rateLimitedCalls: 1,
      promptTokens: 40000,
      completionTokens: 15000,
      avgLatencyMs: 700,
    },
    {
      bucketStart: "2026-12-14T09:00:00Z",
      totalCalls: 30,
      successCalls: 25,
      errorCalls: 3,
      canceledCalls: 2,
      rateLimitedCalls: 2,
      promptTokens: 80000,
      completionTokens: 30000,
      avgLatencyMs: 910,
    },
  ],
  byModel: [
    {
      modelId: "m-fast",
      modelName: "主力快模型",
      providerId: "p-openai",
      providerName: "OpenAI 兼容网关",
      deleted: false,
      totalCalls: 30,
      successCalls: 28,
      errorCalls: 1,
      canceledCalls: 1,
      successRate: 28 / 29,
      promptTokens: 50000,
      completionTokens: 10000,
      avgLatencyMs: 560,
      p50LatencyMs: 480,
      p95LatencyMs: 1200,
      p95FirstTokenMs: 300,
      rateLimitedCalls: 1,
      retriedCalls: 2,
      fallbackCalls: 5,
      lastErrorCode: "upstream_rate_limited",
      lastErrorAt: "2026-12-14T09:12:00Z",
    },
    {
      modelId: "m-legacy",
      modelName: "历史模型 (m-legacy)",
      providerId: "p-old",
      providerName: "已归档服务商",
      deleted: true,
      totalCalls: 12,
      successCalls: 8,
      errorCalls: 3,
      canceledCalls: 1,
      successRate: 8 / 11,
      promptTokens: 70000,
      completionTokens: 35000,
      avgLatencyMs: 1450,
      p50LatencyMs: 1100,
      p95LatencyMs: 3600,
      p95FirstTokenMs: 900,
      rateLimitedCalls: 2,
      retriedCalls: 2,
      fallbackCalls: 0,
      lastErrorCode: "gateway_busy",
      lastErrorAt: "2026-12-14T09:30:00Z",
    },
  ],
  byProvider: [
    {
      providerId: "p-openai",
      providerName: "OpenAI 兼容网关",
      deleted: false,
      totalCalls: 30,
      successCalls: 28,
      errorCalls: 1,
      canceledCalls: 1,
      successRate: 28 / 29,
      rateLimitedCalls: 1,
      retriedCalls: 2,
      promptTokens: 50000,
      completionTokens: 10000,
      avgLatencyMs: 560,
      p95LatencyMs: 1200,
    },
  ],
  errors: [
    {
      errorCode: "upstream_rate_limited",
      count: 3,
      share: 0.75,
      lastSeenAt: "2026-12-14T09:12:00Z",
    },
    {
      errorCode: "gateway_busy",
      count: 1,
      share: 0.25,
      lastSeenAt: "2026-12-14T09:30:00Z",
    },
  ],
};

let host: HTMLDivElement;
let root: Root;

beforeEach(() => {
  vi.stubGlobal("IS_REACT_ACT_ENVIRONMENT", true);
  host = document.createElement("div");
  document.body.append(host);
  root = createRoot(host);
});

afterEach(async () => {
  await act(async () => root.unmount());
  host.remove();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

async function flush() {
  await act(async () => {
    await new Promise((r) => setTimeout(r, 0));
  });
}

async function renderGateway(initialEntry = "/app/admin/gateway") {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false, retryDelay: 0 } },
  });
  await act(async () => {
    root.render(
      <QueryClientProvider client={client}>
        <MemoryRouter initialEntries={[initialEntry]}>
          <ModelGatewaySettings />
        </MemoryRouter>
      </QueryClientProvider>,
    );
  });
  await flush();
  await flush();
}

function buttonContaining(text: string): HTMLButtonElement {
  const btn = [...document.body.querySelectorAll("button")].find((node) =>
    node.textContent?.includes(text),
  );
  if (!btn) throw new Error(`Missing button containing: ${text}`);
  return btn;
}

describe("ModelGatewaySettings Ops & Usage Dashboard", () => {
  it("stays on config tab by default without fetching ops/usage until switched", async () => {
    vi.spyOn(api, "modelGateway").mockResolvedValue(sampleGateway);
    const opsSpy = vi.spyOn(api, "modelGatewayOps").mockResolvedValue(sampleOps);
    const usageSpy = vi
      .spyOn(api, "modelGatewayUsage")
      .mockResolvedValue(sampleUsage);

    await renderGateway();

    expect(opsSpy).not.toHaveBeenCalled();
    expect(usageSpy).not.toHaveBeenCalled();
    expect(document.body.textContent).toContain("服务商与可选模型目录");

    await act(async () => {
      buttonContaining("用量与运维面板").click();
    });
    await flush();

    expect(opsSpy).toHaveBeenCalledTimes(1);
    expect(usageSpy).toHaveBeenCalledWith({
      window: "24h",
      providerId: undefined,
      modelId: undefined,
      includeAdminTests: false,
    });
    expect(document.body.textContent).toContain("3 / 8");
    expect(document.body.textContent).toContain("429 冷却中");
    expect(document.body.textContent).toContain("90.0%");
    expect(document.body.textContent).toContain("165.0K");
    expect(document.body.textContent).toContain("已删除");
    expect(document.body.textContent).toContain("上游 429 限流");
    expect(document.body.textContent).toContain("网关并发/队列满载");
  });

  it("deep-links directly to ?tab=ops and updates filters, sorting, and chart metrics", async () => {
    vi.spyOn(api, "modelGateway").mockResolvedValue(sampleGateway);
    vi.spyOn(api, "modelGatewayOps").mockResolvedValue(sampleOps);
    const usageSpy = vi
      .spyOn(api, "modelGatewayUsage")
      .mockResolvedValue(sampleUsage);

    await renderGateway("/app/admin/gateway?tab=ops");

    expect(usageSpy).toHaveBeenCalledWith({
      window: "24h",
      providerId: undefined,
      modelId: undefined,
      includeAdminTests: false,
    });

    // Switch window to 7d
    await act(async () => {
      buttonContaining("7 天").click();
    });
    await flush();
    expect(usageSpy).toHaveBeenLastCalledWith({
      window: "7d",
      providerId: undefined,
      modelId: undefined,
      includeAdminTests: false,
    });

    // Filter by provider and toggle includeAdminTests
    const providerSelect = document.body.querySelector<HTMLSelectElement>(
      'select[aria-label="按服务商筛选"]',
    )!;
    await act(async () => {
      providerSelect.value = "p-openai";
      providerSelect.dispatchEvent(new Event("change", { bubbles: true }));
    });
    await flush();
    expect(usageSpy).toHaveBeenLastCalledWith({
      window: "7d",
      providerId: "p-openai",
      modelId: undefined,
      includeAdminTests: false,
    });

    const checkbox = document.body.querySelector<HTMLInputElement>(
      '.gateway-usage-checkbox input[type="checkbox"]',
    )!;
    await act(async () => {
      checkbox.click();
    });
    await flush();
    expect(usageSpy).toHaveBeenLastCalledWith({
      window: "7d",
      providerId: "p-openai",
      modelId: undefined,
      includeAdminTests: true,
    });

    // Sort models by token consumption -> deleted m-legacy (105K) moves above m-fast (60K)
    const sortSelect = document.body.querySelector<HTMLSelectElement>(
      'select[aria-label="模型明细排序方式"]',
    )!;
    await act(async () => {
      sortSelect.value = "tokens";
      sortSelect.dispatchEvent(new Event("change", { bubbles: true }));
    });
    await flush();

    const firstRowText = document.body.querySelector(
      ".gateway-usage-table tbody tr",
    )?.textContent;
    expect(firstRowText).toContain("m-legacy");

    // Toggle chart metric to tokens
    await act(async () => {
      buttonContaining("Token 消耗").click();
    });
    await flush();
    expect(document.body.textContent).toContain("输入 Prompt");
    expect(document.body.textContent).toContain("输出 Completion");
  });

  it("renders empty usage state and error retry state gracefully", async () => {
    vi.spyOn(api, "modelGateway").mockResolvedValue(sampleGateway);
    const opsSpy = vi
      .spyOn(api, "modelGatewayOps")
      .mockRejectedValueOnce(new ApiError(503, "gateway_unavailable", "down"))
      .mockRejectedValueOnce(new ApiError(503, "gateway_unavailable", "down"))
      .mockResolvedValueOnce(sampleOps);
    vi.spyOn(api, "modelGatewayUsage").mockResolvedValue({
      ...sampleUsage,
      summary: {
        ...sampleUsage.summary,
        totalCalls: 0,
        successCalls: 0,
        errorCalls: 0,
        canceledCalls: 0,
        successRate: 0,
        promptTokens: 0,
        completionTokens: 0,
        totalTokens: 0,
      },
      timeseries: [],
      byModel: [],
      byProvider: [],
      errors: [],
    });

    await renderGateway("/app/admin/gateway?tab=ops");
    await flush();

    expect(document.body.textContent).toContain("所选范围内暂无调用记录");
    expect(document.body.textContent).toContain("重新加载");

    await act(async () => {
      buttonContaining("重新加载").click();
    });
    await flush();

    expect(opsSpy).toHaveBeenCalledTimes(3);
    expect(document.body.textContent).toContain("3 / 8");
  });
});
