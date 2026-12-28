import { expect, test } from "@playwright/test";
import type { Page } from "@playwright/test";

function buildTimeseries24h() {
  const base = Date.parse("2026-12-17T00:00:00Z");
  return Array.from({ length: 24 }, (_, idx) => ({
    bucketStart: new Date(base + idx * 3600_000).toISOString(),
    totalCalls: 4 + ((idx * 7) % 25),
    successCalls: 3 + ((idx * 5) % 20),
    errorCalls: idx % 5 === 0 ? 3 : 1,
    canceledCalls: idx % 7 === 0 ? 1 : 0,
    rateLimitedCalls: idx % 5 === 0 ? 2 : 0,
    promptTokens: 5000 + idx * 1200,
    completionTokens: 2000 + idx * 500,
    avgLatencyMs: 600 + (idx % 6) * 140,
  }));
}

async function mountAdminFixture(page: Page) {
  const user = {
    id: "admin-1",
    email: "admin@example.test",
    displayName: "林远",
    kind: "human",
    platformRole: "admin",
    avatarVersion: "0123456789abcdef",
    createdAt: "2026-11-14T12:00:00Z",
    status: {
      emoji: "🚀",
      text: "v0.5.7 发布回归中，请留言",
      availability: "auto",
    },
  };
  const peer = {
    userId: "peer-1",
    displayName: "周宁",
    kind: "human",
    role: "member",
  };
  const workspace = {
    id: "workspace",
    name: "Fixture workspace",
    createdBy: user.id,
    createdAt: user.createdAt,
  };
  const group = {
    id: "group",
    workspaceId: workspace.id,
    type: "group",
    name: "视觉回归联调组",
    memberIds: [user.id, peer.userId],
    lastSeq: 30,
    readSeq: 30,
    notificationLevel: "all",
    updatedAt: user.createdAt,
  };
  const messages = Array.from({ length: 30 }, (_, idx) => ({
    id: `m${idx + 1}`,
    clientMessageId: `c${idx + 1}`,
    conversationId: group.id,
    senderId: idx % 2 === 0 ? peer.userId : user.id,
    senderName: idx % 2 === 0 ? peer.displayName : user.displayName,
    senderKind: "human",
    seq: idx + 1,
    body: `第 ${idx + 1} 条用于回归验证多选与触控目标的消息内容，长度足够撑开行高便于滚动。`,
    createdAt: new Date(Date.parse("2026-11-14T12:00:00Z") + idx * 60_000).toISOString(),
  }));

  const gatewayConfig = {
    routing: { defaultModelId: "m-fast", effectiveModelId: "m-fast" },
    status: "ready",
    webSearch: {
      provider: "tavily",
      hasApiKey: true,
      enabled: true,
      configured: true,
      updatedAt: user.createdAt,
    },
    config: {
      baseUrl: "https://llm.example.test/v1",
      model: "gpt-4o-mini",
      hasApiKey: true,
      enabled: true,
      configured: true,
      contextWindowTokens: 64000,
      updatedAt: user.createdAt,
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
        updatedAt: user.createdAt,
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
        updatedAt: user.createdAt,
      },
    ],
  };

  const gatewayOps = {
    capturedAt: "2026-12-17T10:00:00Z",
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
        cooldownActive: false,
        cooldownRemainingMs: 0,
        consecutive429: 0,
      },
    ],
    models: [],
  };

  const gatewayUsage = {
    window: "24h",
    from: "2026-12-17T00:00:00Z",
    to: "2026-12-18T00:00:00Z",
    bucketSeconds: 3600,
    retentionDays: 30,
    retentionMaxRows: 100000,
    summary: {
      totalCalls: 420,
      successCalls: 392,
      errorCalls: 20,
      canceledCalls: 8,
      successRate: 392 / 412,
      promptTokens: 1200000,
      completionTokens: 450000,
      totalTokens: 1650000,
      avgLatencyMs: 850,
      p50LatencyMs: 620,
      p95LatencyMs: 2400,
      avgQueueWaitMs: 35,
      p95FirstTokenMs: 410,
      rateLimitedCalls: 12,
      busyRejectedCalls: 3,
      retriedCalls: 18,
      retryRecoveredCalls: 10,
      fallbackCalls: 9,
    },
    timeseries: buildTimeseries24h(),
    byModel: [
      {
        modelId: "m-fast-production-v2",
        modelName: "主力快模型 Pro",
        providerId: "p-openai",
        providerName: "OpenAI 兼容网关",
        deleted: false,
        totalCalls: 300,
        successCalls: 286,
        errorCalls: 10,
        canceledCalls: 4,
        successRate: 286 / 296,
        promptTokens: 500000,
        completionTokens: 120000,
        avgLatencyMs: 560,
        p50LatencyMs: 480,
        p95LatencyMs: 1200,
        p95FirstTokenMs: 300,
        rateLimitedCalls: 4,
        retriedCalls: 6,
        fallbackCalls: 5,
        lastErrorCode: "upstream_rate_limited",
        lastErrorAt: "2026-12-17T09:12:00Z",
      },
      {
        modelId: "m-legacy-archived-01",
        modelName: "历史模型",
        providerId: "p-old",
        providerName: "已归档服务商",
        deleted: true,
        totalCalls: 120,
        successCalls: 86,
        errorCalls: 30,
        canceledCalls: 4,
        successRate: 86 / 116,
        promptTokens: 700000,
        completionTokens: 330000,
        avgLatencyMs: 1450,
        p50LatencyMs: 1100,
        p95LatencyMs: 3600,
        p95FirstTokenMs: 900,
        rateLimitedCalls: 8,
        retriedCalls: 12,
        fallbackCalls: 4,
        lastErrorCode: "gateway_busy",
        lastErrorAt: "2026-12-17T09:30:00Z",
      },
    ],
    byProvider: [
      {
        providerId: "p-openai",
        providerName: "OpenAI 兼容网关",
        deleted: false,
        totalCalls: 300,
        successCalls: 286,
        errorCalls: 10,
        canceledCalls: 4,
        successRate: 286 / 296,
        rateLimitedCalls: 4,
        retriedCalls: 6,
        promptTokens: 500000,
        completionTokens: 120000,
        avgLatencyMs: 560,
        p95LatencyMs: 1200,
      },
    ],
    errors: [
      {
        errorCode: "upstream_rate_limited",
        count: 12,
        share: 0.6,
        lastSeenAt: "2026-12-17T09:12:00Z",
      },
    ],
  };

  await page.routeWebSocket("**/api/v1/ws", () => {});
  await page.route("**/api/v1/**", async (route) => {
    const path = new URL(route.request().url()).pathname;
    if (path.includes("/avatar")) {
      // 1x1 transparent PNG
      await route.fulfill({
        status: 200,
        contentType: "image/png",
        body: Buffer.from(
          "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+a8L8AAAAASUVORK5CYII=",
          "base64",
        ),
      });
      return;
    }
    let json: unknown;
    if (path.endsWith("/auth/session")) {
      json = { user, csrfToken: "fixture-session" };
    } else if (path.endsWith("/bootstrap")) {
      json = {
        user,
        workspaces: [workspace],
        conversations: [group],
        capabilities: {
          "im.marketplace.enabled": true,
          "im.attachments.upload": true,
          "im.messages.forward": true,
          "im.messages.save": true,
          "im.announcements.publish": true,
          "agents.model_gateway.configure": true,
        },
        flagsRevision: "1",
        syncCursor: "30",
      };
    } else if (path.endsWith("/sync")) {
      json = { events: [], cursor: "30", hasMore: false };
    } else if (path.endsWith("/members")) {
      json = {
        members: [
          {
            userId: user.id,
            displayName: user.displayName,
            kind: "human",
            role: "owner",
            avatarVersion: user.avatarVersion,
            status: user.status,
          },
          peer,
        ],
      };
    } else if (path.endsWith("/messages")) {
      json = { messages, hasMore: false };
    } else if (path.endsWith("/read")) {
      json = { readSeq: 30 };
    } else if (path.endsWith("/pins")) {
      json = { pins: [], pinsVersion: "0" };
    } else if (/\/conversations\/[^/]+\/saved$/.test(path)) {
      json = { messageIds: [] };
    } else if (path.endsWith("/saved")) {
      json = { items: [] };
    } else if (path.endsWith("/admin/model-gateway")) {
      json = gatewayConfig;
    } else if (path.endsWith("/admin/model-gateway/ops")) {
      json = gatewayOps;
    } else if (path.endsWith("/admin/model-gateway/usage")) {
      json = gatewayUsage;
    } else if (path.endsWith("/admin/invites")) {
      json = { invites: [] };
    } else if (path.endsWith("/admin/announcements")) {
      json = { items: [] };
    } else {
      json = {
        items: [],
        invites: [],
        users: [],
        apps: [],
        agents: [],
        unreadCount: 0,
        attentionUnreadByConversation: {},
        receipts: [],
        presence: [],
        models: [],
      };
    }
    await route.fulfill({ json });
  });
}

test("account menu status item stays single-line with ellipsis preview", async ({ page }) => {
  await mountAdminFixture(page);
  await page.goto("/app/w/workspace/c/group");
  await expect(page.locator("#message-m30")).toBeVisible();

  const viewport = page.viewportSize()!;
  if (viewport.width <= 780) {
    await page.locator(".app-main .mobile-menu").click();
    await expect(page.locator(".app-shell")).toHaveClass(/sidebar-open/);
  }
  await page.locator(".account-trigger").click();
  const menu = page.locator(".account-menu");
  await expect(menu).toBeVisible();

  const metrics = await page.evaluate(() => {
    const m = document.querySelector<HTMLElement>(".account-menu")!;
    const btn = Array.from(m.querySelectorAll<HTMLElement>("button")).find((el) =>
      el.textContent?.includes("设置个人状态"),
    )!;
    const chip = btn.querySelector<HTMLElement>(".account-status-chip")!;
    const mRect = m.getBoundingClientRect();
    const bRect = btn.getBoundingClientRect();
    const cRect = chip.getBoundingClientRect();
    const cs = getComputedStyle(chip);
    return {
      menuOverflowX: m.scrollWidth - m.clientWidth,
      menuRight: mRect.right,
      btnHeight: bRect.height,
      chipDisplay: cs.display,
      chipOverflow: cs.overflowX,
      chipEllipsis: cs.textOverflow,
      chipRight: cRect.right,
      chipTruncated: chip.scrollWidth > chip.clientWidth,
    };
  });

  expect(metrics.menuOverflowX).toBeLessThanOrEqual(1);
  expect(metrics.menuRight).toBeLessThanOrEqual(viewport.width + 1);
  expect(metrics.btnHeight).toBeLessThanOrEqual(48);
  expect(metrics.chipDisplay).toBe("block");
  expect(metrics.chipOverflow).toBe("hidden");
  expect(metrics.chipEllipsis).toBe("ellipsis");
  expect(metrics.chipRight).toBeLessThanOrEqual(metrics.menuRight + 1);
  expect(metrics.chipTruncated).toBe(true);
});

test("gateway usage table, scroll hint, sticky first column, and 24h chart ticks fit cleanly", async ({
  page,
}) => {
  await mountAdminFixture(page);
  await page.goto("/app/admin/gateway?tab=ops");
  await expect(page.locator(".gateway-usage-model-table")).toBeVisible();
  await expect(page.locator(".gateway-usage-chart")).toBeVisible();

  const viewport = page.viewportSize()!;
  await page.waitForTimeout(100);

  const chart = await page.evaluate(() => {
    const container = document.querySelector<HTMLElement>(".gateway-usage-chart")!;
    const cRect = container.getBoundingClientRect();
    const ticks = Array.from(container.querySelectorAll<HTMLElement>(".gateway-chart-tick"))
      .filter((el) => {
        const cs = getComputedStyle(el);
        return (
          el.textContent &&
          el.textContent.trim().length > 0 &&
          cs.display !== "none" &&
          cs.visibility !== "hidden"
        );
      })
      .map((el) => {
        const r = el.getBoundingClientRect();
        return { text: el.textContent!.trim(), left: r.left, right: r.right, top: r.top, width: r.width };
      });
    const trackBottoms = Array.from(
      container.querySelectorAll<HTMLElement>(".gateway-chart-bar-track"),
    ).map((el) => el.getBoundingClientRect().bottom);
    return {
      left: cRect.left,
      right: cRect.right,
      ticks,
      trackBottomMin: Math.min(...trackBottoms),
      trackBottomMax: Math.max(...trackBottoms),
    };
  });

  if (viewport.width <= 780) {
    expect(chart.ticks.length).toBe(3);
  }
  expect(chart.trackBottomMax - chart.trackBottomMin).toBeLessThanOrEqual(1);
  expect(chart.ticks[0]!.left).toBeGreaterThanOrEqual(chart.left - 1);
  expect(chart.ticks.at(-1)!.right).toBeLessThanOrEqual(chart.right + 1);
  for (let i = 0; i < chart.ticks.length; i++) {
    expect(chart.ticks[i]!.top).toBeGreaterThanOrEqual(chart.trackBottomMax - 1);
  }
  for (let i = 1; i < chart.ticks.length; i++) {
    expect(chart.ticks[i]!.left).toBeGreaterThanOrEqual(chart.ticks[i - 1]!.right - 1);
  }

  const { modelTable: tableInfo, providerTable } = await page.evaluate(() => {
    const shells = Array.from(
      document.querySelectorAll<HTMLElement>(".gateway-usage-table-shell"),
    );
    const inspect = (shell: HTMLElement) => {
      const wrap = shell.querySelector<HTMLElement>(".gateway-usage-table-wrap")!;
      const headers = Array.from(wrap.querySelectorAll<HTMLElement>("thead th"));
      const lastTh = headers.at(-1)!;
      const firstTd = wrap.querySelector<HTMLElement>("tbody td:first-child")!;
      return {
        overflow: wrap.scrollWidth - wrap.clientWidth,
        canScrollRight: shell.dataset.canScrollRight,
        canScrollLeft: shell.dataset.canScrollLeft,
        lastHeaderText: lastTh.textContent?.trim() ?? "",
        lastThRight: lastTh.getBoundingClientRect().right,
        wrapRight: wrap.getBoundingClientRect().right,
        firstTdPosition: getComputedStyle(firstTd).position,
        afterWidth: getComputedStyle(shell, "::after").width,
      };
    };
    const providerShell = document.querySelector<HTMLElement>(
      ".gateway-usage-split .gateway-usage-table-shell",
    )!;
    return {
      modelTable: inspect(shells[0]!),
      providerTable: inspect(providerShell),
    };
  });

  expect(tableInfo.firstTdPosition).toBe("sticky");
  expect(providerTable.firstTdPosition).toBe("sticky");
  expect(providerTable.lastHeaderText).toBe("P95");
  if (viewport.width >= 1024) {
    // Full-width provider summary card displays all 6 columns including P95 without horizontal scrolling.
    expect(providerTable.overflow).toBeLessThanOrEqual(1);
    expect(providerTable.canScrollRight).toBe("false");
    expect(providerTable.lastThRight).toBeLessThanOrEqual(providerTable.wrapRight + 1);
  } else if (providerTable.overflow > 2) {
    expect(providerTable.canScrollRight).toBe("true");
    expect(Number.parseFloat(providerTable.afterWidth)).toBeGreaterThanOrEqual(40);
  }
  if (viewport.width >= 1440) {
    expect(tableInfo.overflow).toBeLessThanOrEqual(1);
    expect(tableInfo.lastThRight).toBeLessThanOrEqual(tableInfo.wrapRight + 1);
  } else if (tableInfo.overflow > 2) {
    expect(tableInfo.canScrollRight).toBe("true");
    expect(Number.parseFloat(tableInfo.afterWidth)).toBeGreaterThanOrEqual(40);
    await page.evaluate(() => {
      const wrap = document.querySelector<HTMLElement>(".gateway-usage-table-wrap")!;
      wrap.scrollLeft = 80;
    });
    await page.waitForTimeout(80);
    const after = await page.evaluate(() => {
      const shell = document.querySelector<HTMLElement>(".gateway-usage-table-shell")!;
      const wrap = shell.querySelector<HTMLElement>(".gateway-usage-table-wrap")!;
      const firstTd = wrap.querySelector<HTMLElement>("tbody td:first-child")!;
      return {
        canScrollLeft: shell.dataset.canScrollLeft,
        firstTdLeft: firstTd.getBoundingClientRect().left,
        wrapLeft: wrap.getBoundingClientRect().left,
      };
    });
    expect(after.canScrollLeft).toBe("true");
    expect(Math.abs(after.firstTdLeft - after.wrapLeft)).toBeLessThanOrEqual(2);
  }
});

test("admin primary tabs show scroll fade hints and scroll active tab into view on mobile", async ({
  page,
}) => {
  const viewport = page.viewportSize()!;
  await mountAdminFixture(page);
  await page.goto("/app/admin");
  await expect(page.locator(".page-tabs")).toBeVisible();
  await page.waitForTimeout(100);

  if (viewport.width >= 1024) {
    const desktopTabs = await page.evaluate(() => {
      const shell = document.querySelector<HTMLElement>(".page-tabs-shell")!;
      const nav = shell.querySelector<HTMLElement>(".page-tabs")!;
      return {
        overflow: nav.scrollWidth - nav.clientWidth,
        canScrollLeft: shell.dataset.canScrollLeft,
        canScrollRight: shell.dataset.canScrollRight,
      };
    });
    expect(desktopTabs.overflow).toBeLessThanOrEqual(1);
    expect(desktopTabs.canScrollLeft).toBe("false");
    expect(desktopTabs.canScrollRight).toBe("false");
    await expect(page.locator(".page-tabs-scroll-btn")).toHaveCount(0);
    return;
  }

  for (const width of [viewport.width, 360]) {
    if (width !== viewport.width) {
      await page.setViewportSize({ width, height: 800 });
      await page.goto("/app/admin");
      await expect(page.locator(".page-tabs")).toBeVisible();
      await page.waitForTimeout(100);
    }

    const initial = await page.evaluate(() => {
      const shell = document.querySelector<HTMLElement>(".page-tabs-shell")!;
      const nav = shell.querySelector<HTMLElement>(".page-tabs")!;
      return {
        overflow: nav.scrollWidth - nav.clientWidth,
        canScrollLeft: shell.dataset.canScrollLeft,
        canScrollRight: shell.dataset.canScrollRight,
        afterWidth: getComputedStyle(shell, "::after").width,
      };
    });
    expect(initial.overflow).toBeGreaterThan(2);
    expect(initial.canScrollLeft).toBe("false");
    expect(initial.canScrollRight).toBe("true");
    expect(Number.parseFloat(initial.afterWidth)).toBeGreaterThanOrEqual(44);

    const rightBtn = page.getByRole("button", { name: "向右滚动标签" });
    const leftBtn = page.getByRole("button", { name: "向左滚动标签" });
    await expect(rightBtn).toBeVisible();
    await expect(leftBtn).toHaveCount(0);
    const rightBox = await rightBtn.boundingBox();
    expect(rightBox).not.toBeNull();
    expect(rightBox!.width).toBeGreaterThanOrEqual(28);
    expect(rightBox!.height).toBeGreaterThanOrEqual(28);
    expect(rightBox!.x + rightBox!.width).toBeLessThanOrEqual(width + 1);

    await rightBtn.click();
    await expect
      .poll(async () =>
        page.evaluate(() => document.querySelector<HTMLElement>(".page-tabs")!.scrollLeft),
      )
      .toBeGreaterThan(40);
    await expect(leftBtn).toBeVisible();

    await page.goto("/app/admin/announcements");
    await expect(page.locator('.page-tabs a[aria-current="page"]')).toBeVisible();
    await page.waitForTimeout(100);

    const lastTab = await page.evaluate(() => {
      const shell = document.querySelector<HTMLElement>(".page-tabs-shell")!;
      const nav = shell.querySelector<HTMLElement>(".page-tabs")!;
      const active = nav.querySelector<HTMLElement>('a[aria-current="page"]')!;
      const nRect = nav.getBoundingClientRect();
      const aRect = active.getBoundingClientRect();
      return {
        canScrollLeft: shell.dataset.canScrollLeft,
        activeLeft: aRect.left,
        activeRight: aRect.right,
        navLeft: nRect.left,
        navRight: nRect.right,
      };
    });
    expect(lastTab.canScrollLeft).toBe("true");
    expect(lastTab.activeLeft).toBeGreaterThanOrEqual(lastTab.navLeft - 1);
    expect(lastTab.activeRight).toBeLessThanOrEqual(lastTab.navRight + 1);
    await expect(leftBtn).toBeVisible();
  }
});

test("multi-select mode hides jump-latest floating pill until exited", async ({ page }) => {
  await mountAdminFixture(page);
  await page.goto("/app/w/workspace/c/group");
  await expect(page.locator("#message-m30")).toBeVisible();

  await page.evaluate(() => document.fonts.ready);
  await page.waitForFunction(() => {
    const scroll = document.querySelector<HTMLElement>(".message-scroll");
    return Boolean(
      scroll &&
        scroll.scrollHeight - scroll.clientHeight > 200 &&
        scroll.scrollTop > 0,
    );
  });

  // Scroll to top (retrying past any initial stick-to-bottom resize/rAF) until jump-latest appears.
  await expect(async () => {
    const scrollTop = await page.evaluate(() => {
      const scroll = document.querySelector<HTMLElement>(".message-scroll");
      if (!scroll) return -1;
      scroll.scrollTop = 0;
      scroll.dispatchEvent(new Event("scroll"));
      return scroll.scrollTop;
    });
    expect(scrollTop).toBe(0);
    await expect(page.locator(".jump-latest")).toBeVisible({ timeout: 1500 });
  }).toPass({ intervals: [100, 200, 400], timeout: 10_000 });

  // Open action sheet (mobile) or overflow menu (tablet/desktop) for #message-m1 and enter multi-select.
  const msg = page.locator("#message-m1");
  const isMobile = page.viewportSize()!.width <= 780;
  if (isMobile) {
    await msg.getByRole("button", { name: /消息操作/ }).click();
    await page.locator(".message-action-sheet .message-sheet-action", { hasText: "多选" }).click();
  } else {
    await msg.hover();
    await msg.getByRole("button", { name: "更多操作" }).click();
    await page.locator('[aria-label="更多消息操作"] button', { hasText: "多选" }).click();
  }

  await expect(page.getByTestId("multi-select-bar")).toBeVisible();
  await expect(page.locator(".jump-latest")).toHaveCount(0);

  // Exit multi-select and confirm jump-latest pill returns.
  await page.keyboard.press("Escape");
  await expect(page.getByTestId("multi-select-bar")).toHaveCount(0);
  await expect(page.locator(".jump-latest")).toBeVisible();
});

test("settings profile card is left-aligned and install-app heading gap stays compact", async ({
  page,
}) => {
  await mountAdminFixture(page);
  await page.goto("/app/settings");
  await expect(page.locator(".profile-card")).toBeVisible();
  await expect(page.locator(".pwa-install-card")).toBeVisible();

  const metrics = await page.evaluate(() => {
    const avatar = document.querySelector<HTMLElement>(".profile-avatar-preview .avatar")!;
    const h2 = document.querySelector<HTMLElement>(".profile-content > h2")!;
    const email = document.querySelector<HTMLElement>(".profile-content > p")!;
    const tag = document.querySelector<HTMLElement>(".profile-tag")!;
    const actions = document.querySelector<HTMLElement>(".profile-avatar-actions")!;
    const pwaTitle = document.querySelector<HTMLElement>(".pwa-install-card > h3")!;
    const pwaHelp = document.querySelector<HTMLElement>(".pwa-install-card > .field-help")!;
    const aRect = avatar.getBoundingClientRect();
    const hRect = h2.getBoundingClientRect();
    const eRect = email.getBoundingClientRect();
    const tRect = tag.getBoundingClientRect();
    const actRect = actions.getBoundingClientRect();
    const overlaps = (r1: DOMRect, r2: DOMRect) =>
      r1.left < r2.right - 1 && r1.right > r2.left + 1 && r1.top < r2.bottom - 1 && r1.bottom > r2.top + 1;
    return {
      avatarLeft: aRect.left,
      h2Left: hRect.left,
      emailLeft: eRect.left,
      tagOverlapsActions: overlaps(tRect, actRect),
      tagOverlapsH2: overlaps(tRect, hRect),
      pwaGap: pwaHelp.getBoundingClientRect().top - pwaTitle.getBoundingClientRect().bottom,
    };
  });

  expect(Math.abs(metrics.avatarLeft - metrics.h2Left)).toBeLessThanOrEqual(2);
  expect(Math.abs(metrics.emailLeft - metrics.h2Left)).toBeLessThanOrEqual(2);
  expect(metrics.tagOverlapsActions).toBe(false);
  expect(metrics.tagOverlapsH2).toBe(false);
  // Confirms #170-8 stays fixed (previously ~35px gap).
  expect(metrics.pwaGap).toBeLessThanOrEqual(14);
});

test("sender name button meets minimum target size on desktop and coarse-pointer touch", async ({
  page,
  browser,
}, testInfo) => {
  await mountAdminFixture(page);
  await page.goto("/app/w/workspace/c/group");
  const senderBtn = page.locator("#message-m30 .sender-name-btn");
  await expect(senderBtn).toBeVisible();
  const box = await senderBtn.boundingBox();
  expect(box).not.toBeNull();
  expect(box!.height).toBeGreaterThanOrEqual(24);

  if (testInfo.project.name === "mobile") {
    const touchCtx = await browser.newContext({
      viewport: { width: 390, height: 844 },
      hasTouch: true,
      isMobile: true,
    });
    try {
      const touchPage = await touchCtx.newPage();
      await mountAdminFixture(touchPage);
      await touchPage.goto("/app/w/workspace/c/group");
      const touchBtn = touchPage.locator("#message-m30 .sender-name-btn");
      await expect(touchBtn).toBeVisible();
      const touchBox = await touchBtn.boundingBox();
      expect(touchBox).not.toBeNull();
      expect(touchBox!.height).toBeGreaterThanOrEqual(44);
      expect(touchBox!.width).toBeGreaterThanOrEqual(44);
    } finally {
      await touchCtx.close();
    }
  }
});
