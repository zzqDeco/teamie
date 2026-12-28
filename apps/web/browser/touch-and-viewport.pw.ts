import { expect, test } from "@playwright/test";
import type { Page } from "@playwright/test";
import type {
  AgentListResp,
  AttentionPageResp,
  BootstrapResp,
  ConversationDTO,
  ListAnnouncementsResp,
  ListConversationSavedResp,
  ListConversationsResp,
  ListMessagesResp,
  ListPinsResp,
  ListSavedResp,
  ListWorkspaceMembersResp,
  MarkReadResp,
  MarkUnreadResp,
  MarketplaceAppListResp,
  MemberDTO,
  MessageDTO,
  ModelCatalogResp,
  NotificationLevelResp,
  PushConfigResp,
  ReactionsResp,
  ReadReceiptsResp,
  SaveMessageResp,
  SessionResp,
  SyncResp,
  UpdateProfileResp,
  UserDTO,
  UserStatusDTO,
  WorkspaceDTO,
  WorkspacePresenceResp,
} from "@teamie/api-client";

async function mountConversationFixture(
  page: Page,
  options: {
    topic?: string;
    initialConversationId?: string;
    extraConversations?: ConversationDTO[];
    status?: UserStatusDTO;
  } = {},
) {
  let user: UserDTO = {
    id: "owner",
    email: "owner@example.test",
    displayName: "Owner",
    kind: "human",
    platformRole: "user",
    createdAt: "2026-11-14T12:00:00Z",
    ...(options.status ? { status: options.status } : {}),
  };
  const peer: MemberDTO = {
    userId: "peer-1",
    displayName: "林远",
    kind: "human",
    role: "member",
  };
  const workspace: WorkspaceDTO = {
    id: "workspace",
    name: "Fixture workspace",
    createdBy: user.id,
    createdAt: user.createdAt,
  };
  const group: ConversationDTO = {
    id: "group",
    workspaceId: workspace.id,
    type: "group",
    name: "移动端联调组",
    memberIds: [user.id, peer.userId],
    lastSeq: 8,
    readSeq: 8,
    canManageMembers: true,
    notificationLevel: "all",
    updatedAt: user.createdAt,
    ...(options.topic ? { topic: options.topic } : {}),
  };
  const conversations: ConversationDTO[] = [group, ...(options.extraConversations ?? [])];
  const initialConversationId = options.initialConversationId ?? group.id;
  const messages: MessageDTO[] = Array.from({ length: 8 }, (_, idx) => ({
    id: `m${idx + 1}`,
    clientMessageId: `c${idx + 1}`,
    conversationId: group.id,
    senderId: idx % 2 === 0 ? peer.userId : user.id,
    senderName: idx % 2 === 0 ? peer.displayName : user.displayName,
    senderKind: "human",
    seq: idx + 1,
    body: `第 ${idx + 1} 条用于移动端长按与视口缩放回归验证的消息内容`,
    createdAt: new Date(Date.parse("2026-11-14T12:00:00Z") + idx * 60_000).toISOString(),
  }));

  const mutations: string[] = [];

  await page.routeWebSocket("**/api/v1/ws", () => {});
  await page.route("**/api/v1/**", async (route) => {
    const req = route.request();
    const path = new URL(req.url()).pathname;
    if (req.method() !== "GET") {
      mutations.push(`${req.method()} ${path}`);
    }
    let json: unknown;
    if (path.endsWith("/auth/session")) {
      json = { user, csrfToken: "fixture-session" } satisfies SessionResp;
    } else if (path.endsWith("/auth/profile/status") && req.method() === "PUT") {
      const payload = req.postDataJSON() as UserStatusDTO | null;
      user = { ...user, status: payload ?? {} };
      json = { user } satisfies UpdateProfileResp;
    } else if (path.endsWith("/bootstrap")) {
      json = {
        user,
        workspaces: [workspace],
        conversations,
        capabilities: {
          "im.marketplace.enabled": true,
          "im.attachments.upload": true,
          "im.reactions.create": true,
          "im.notifications.configure": true,
          "im.messages.forward": true,
          "im.messages.pin": true,
          "im.messages.save": true,
          "im.unread.mark": true,
          "im.message.edit": true,
          "im.message.retract": true,
        },
        flagsRevision: "1",
        syncCursor: "8",
        attachmentLimits: {
          maxFileBytes: 4 * 1024 * 1024,
          maxFilesPerMessage: 8,
        },
      } satisfies BootstrapResp;
    } else if (path.endsWith("/sync")) {
      json = { events: [], cursor: "8", hasMore: false } satisfies SyncResp;
    } else if (path.endsWith("/members")) {
      json = {
        members: [
          {
            userId: user.id,
            displayName: user.displayName,
            kind: "human",
            role: "owner",
          },
          peer,
        ],
      } satisfies ListWorkspaceMembersResp;
    } else if (path.endsWith("/messages")) {
      const match = /\/conversations\/([^/]+)\/messages$/.exec(path);
      const cid = match ? decodeURIComponent(match[1]) : group.id;
      json = {
        messages: messages.map((m) => ({ ...m, conversationId: cid })),
        hasMore: false,
      } satisfies ListMessagesResp;
    } else if (path.endsWith("/read")) {
      json = { readSeq: 8 } satisfies MarkReadResp;
    } else if (path.endsWith("/read-receipts")) {
      json = {
        conversationId: group.id,
        eligibleCount: 1,
        readSeqCounts: [{ readSeq: 8, count: 1 }],
        members: [{ userId: peer.userId, readSeq: 8 }],
      } satisfies ReadReceiptsResp;
    } else if (/\/conversations\/[^/]+\/messages\/[^/]+\/saved$/.test(path)) {
      if (req.method() === "DELETE") {
        json = {};
      } else {
        json = {
          saved: { conversationId: group.id, messageId: "m8", savedAt: user.createdAt },
        } satisfies SaveMessageResp;
      }
    } else if (/\/conversations\/[^/]+\/saved$/.test(path)) {
      json = { messageIds: [] } satisfies ListConversationSavedResp;
    } else if (path.endsWith("/saved")) {
      json = { items: [] } satisfies ListSavedResp;
    } else if (path.endsWith("/pins")) {
      json = { pins: [], pinsVersion: "0" } satisfies ListPinsResp;
    } else if (path.endsWith("/unread")) {
      json = { conversationId: group.id, manualUnreadSeq: 8 } satisfies MarkUnreadResp;
    } else if (path.includes("/reactions/")) {
      json = {
        reactions: [{ emoji: "🚀", count: 1, userIds: [user.id] }],
        reactionsVersion: "1",
      } satisfies ReactionsResp;
    } else if (path.endsWith("/notification-level")) {
      json = { conversationId: group.id, notificationLevel: "none" } satisfies NotificationLevelResp;
    } else if (path.endsWith("/attention")) {
      json = {
        items: [],
        unreadCount: 0,
        channelUnreadCount: 0,
        attentionUnreadByConversation: [],
      } satisfies AttentionPageResp;
    } else if (path.endsWith("/presence")) {
      json = { items: [] } satisfies WorkspacePresenceResp;
    } else if (path.endsWith("/announcements")) {
      json = { items: [], latestSeq: 0, readSeq: 0, hasMore: false } satisfies ListAnnouncementsResp;
    } else if (path.endsWith("/model-gateway/catalog")) {
      json = { models: [] } satisfies ModelCatalogResp;
    } else if (path.endsWith("/push/config")) {
      json = { enabled: false, maxSubscriptions: 0 } satisfies PushConfigResp;
    } else if (path.endsWith("/apps")) {
      json = { apps: [] } satisfies MarketplaceAppListResp;
    } else if (path.endsWith("/agents")) {
      json = { agents: [] } satisfies AgentListResp;
    } else if (path.endsWith("/conversations")) {
      json = { conversations } satisfies ListConversationsResp;
    } else {
      json = {};
    }
    await route.fulfill({ json });
  });

  await page.goto(`/app/w/workspace/c/${initialConversationId}`);
  await expect(page.locator("#message-m8")).toBeVisible();
  return { mutations };
}

test("long-press on touch opens action sheet without ghost-clicking any menu item on release", async ({
  page,
  hasTouch,
  browserName,
}) => {
  test.skip(!hasTouch, "Touch long-press check runs on touch-enabled mobile/WebKit projects");

  const { mutations } = await mountConversationFixture(page);
  mutations.length = 0;

  const targetMsg = page.locator("#message-m8 .message-text");
  await expect(targetMsg).toBeVisible();

  // Coarse pointer / touch devices suppress native selection callout on message rows to avoid colliding with the sheet.
  const msgSelection = await page.locator("#message-m8").evaluate((el) => {
    const cs = getComputedStyle(el);
    return {
      userSelect: cs.userSelect,
      webkitUserSelect: cs.getPropertyValue("-webkit-user-select"),
      matchesTouchMedia:
        window.matchMedia("(pointer: coarse)").matches ||
        window.matchMedia("(hover: none)").matches,
    };
  });
  if (msgSelection.matchesTouchMedia) {
    expect([msgSelection.userSelect, msgSelection.webkitUserSelect]).toContain("none");
  }

  const box = await targetMsg.boundingBox();
  expect(box).not.toBeNull();
  const pressX = Math.round(box!.x + box!.width / 2);
  const pressY = Math.round(box!.y + box!.height / 2);

  const sheet = page.locator(".message-action-sheet");

  if (browserName === "chromium") {
    // Exercise genuine native Chromium touch gesture via CDP (touchStart -> hold 700ms -> touchEnd)
    // so the browser itself synthesizes any post-lift compatibility mouse/click at (pressX, pressY)
    // directly on top of the bottom sheet that mounted under the finger.
    const cdp = await page.context().newCDPSession(page);
    await cdp.send("Input.dispatchTouchEvent", {
      type: "touchStart",
      touchPoints: [{ x: pressX, y: pressY, id: 1 }],
    });
    await page.waitForTimeout(700);
    await expect(sheet).toBeVisible();
    await cdp.send("Input.dispatchTouchEvent", {
      type: "touchEnd",
      touchPoints: [],
    });
    await page.waitForTimeout(150);
  } else {
    // WebKit touch simulation: hold touch pointerdown past LONG_PRESS_MS, then lift & synthesize ghost burst on sheet item.
    await page.evaluate(
      ({ x, y }) => {
        const target = document.elementFromPoint(x, y) ?? document.querySelector("#message-m8 .message-text")!;
        target.dispatchEvent(
          new PointerEvent("pointerdown", {
            bubbles: true,
            cancelable: true,
            pointerType: "touch",
            isPrimary: true,
            pointerId: 42,
            clientX: x,
            clientY: y,
          }),
        );
      },
      { x: pressX, y: pressY },
    );
    await page.waitForTimeout(700);
    await expect(sheet).toBeVisible();

    const saveButton = sheet.locator(".message-sheet-action", { hasText: "收藏" });
    const saveBox = await saveButton.boundingBox();
    expect(saveBox).not.toBeNull();
    const liftX = Math.round(saveBox!.x + saveBox!.width / 2);
    const liftY = Math.round(saveBox!.y + saveBox!.height / 2);

    await page.evaluate(
      ({ x, y }) => {
        const el = document.elementFromPoint(x, y) as HTMLElement | null;
        const target = el ?? document.querySelector<HTMLElement>(".message-action-sheet .message-sheet-action")!;
        window.dispatchEvent(
          new PointerEvent("pointerup", {
            bubbles: true,
            cancelable: true,
            pointerType: "touch",
            isPrimary: true,
            pointerId: 42,
            clientX: x,
            clientY: y,
          }),
        );
        target.dispatchEvent(new MouseEvent("mousedown", { bubbles: true, cancelable: true, clientX: x, clientY: y }));
        target.dispatchEvent(new MouseEvent("mouseup", { bubbles: true, cancelable: true, clientX: x, clientY: y }));
        target.dispatchEvent(new MouseEvent("click", { bubbles: true, cancelable: true, clientX: x, clientY: y }));
      },
      { x: liftX, y: liftY },
    );
  }

  // Sheet stays open and zero unintended mutations (save / unread / pin) occurred.
  await expect(sheet).toBeVisible();
  expect(mutations.filter((m) => !m.endsWith("/read"))).toEqual([]);

  // #163 #4: No action item under the lifted finger keeps a stuck hover/active background.
  const stuckHighlightCount = await sheet.locator(".message-sheet-action").evaluateAll((els) =>
    els.filter((el) => {
      const bg = getComputedStyle(el).backgroundColor;
      return bg !== "rgba(0, 0, 0, 0)" && bg !== "transparent";
    }).length,
  );
  expect(stuckHighlightCount).toBe(0);

  // A subsequent deliberate tap on "回复" works immediately.
  const replyButton = sheet.locator(".message-sheet-action", { hasText: "回复" });
  await replyButton.tap();
  await expect(sheet).toHaveCount(0);
  await expect(page.locator(".reply-preview")).toBeVisible();

  // #163 #3: Tapping the "..." more button on touch opens the bottom action sheet instead of overlapping text.
  await page.locator("#message-m8 .message-more-button").tap();
  await expect(sheet).toBeVisible();
  await expect(page.locator("#message-m8 .message-actions")).toBeHidden();

  // Touch devices retain full searchable emoji picker access inside MessageActionSheet.
  await sheet.getByRole("button", { name: "更多表情", exact: true }).tap();
  const emojiSearch = sheet.locator(".emoji-panel-search");
  await expect(emojiSearch).toBeVisible();
  await emojiSearch.fill("rocket");
  const rocketBtn = sheet.locator(".emoji-panel-grid button", { hasText: "🚀" }).first();
  await expect(rocketBtn).toBeVisible();
  await rocketBtn.tap();
  await expect(sheet).toHaveCount(0);
  expect(mutations.some((m) => m.includes("/reactions/"))).toBe(true);
});

test("compact conversation header overflow menu scrolls within short landscape viewports", async ({
  page,
}) => {
  await page.setViewportSize({ width: 667, height: 375 });
  const { mutations } = await mountConversationFixture(page);
  mutations.length = 0;

  const moreBtn = page.getByRole("button", { name: "更多会话操作", exact: true });
  await expect(moreBtn).toBeVisible();
  await moreBtn.click();

  const menu = page.locator(".conversation-header-more-menu");
  await expect(menu).toBeVisible();
  const metrics = await menu.evaluate((el) => {
    const rect = el.getBoundingClientRect();
    const cs = getComputedStyle(el);
    return {
      bottom: rect.bottom,
      overflowY: cs.overflowY,
      scrollHeight: el.scrollHeight,
      clientHeight: el.clientHeight,
    };
  });
  expect(metrics.bottom).toBeLessThanOrEqual(375);
  expect(metrics.overflowY).toBe("auto");
  expect(metrics.scrollHeight).toBeGreaterThan(metrics.clientHeight);

  // Scrolling inside the menu reaches the bottom notification choice ("静音").
  const muteItem = menu.getByRole("menuitemradio", { name: /静音/ });
  await muteItem.scrollIntoViewIfNeeded();
  const muteBox = await muteItem.boundingBox();
  expect(muteBox).not.toBeNull();
  expect(muteBox!.y + muteBox!.height).toBeLessThanOrEqual(375);
  await muteItem.click();
  await expect(menu).toHaveCount(0);
  expect(mutations.some((m) => m.endsWith("/notification-level"))).toBe(true);
});

test("visualViewport pinch-zoom preserves shell height and iOS keyboard offsetTop aligns fixed shell", async ({
  page,
}) => {
  await page.addInitScript(() => {
    const listeners: Record<string, Set<EventListener>> = {
      resize: new Set(),
      scroll: new Set(),
    };
    const state: {
      height: number | null;
      width: number | null;
      offsetTop: number;
      offsetLeft: number;
      scale: number;
    } = {
      height: null,
      width: null,
      offsetTop: 0,
      offsetLeft: 0,
      scale: 1,
    };
    const fakeViewport = {
      get height() {
        return state.height ?? window.innerHeight;
      },
      get width() {
        return state.width ?? window.innerWidth;
      },
      get offsetTop() {
        return state.offsetTop;
      },
      get offsetLeft() {
        return state.offsetLeft;
      },
      get scale() {
        return state.scale;
      },
      addEventListener(type: string, cb: EventListener) {
        listeners[type]?.add(cb);
      },
      removeEventListener(type: string, cb: EventListener) {
        listeners[type]?.delete(cb);
      },
    };
    Object.defineProperty(window, "visualViewport", {
      configurable: true,
      get: () => fakeViewport,
    });
    (window as unknown as Record<string, unknown>).__setVisualViewport = (
      next: Partial<typeof state>,
      eventType: "resize" | "scroll" = "resize",
    ) => {
      Object.assign(state, next);
      for (const cb of listeners[eventType] ?? []) {
        cb(new Event(eventType));
      }
    };
  });

  await mountConversationFixture(page);

  const initialHeight = await page.evaluate(() => window.innerHeight);
  const initialCssHeight = await page.evaluate(() =>
    document.documentElement.style.getPropertyValue("--app-height"),
  );
  expect(initialCssHeight).toBe(`${initialHeight}px`);

  // Simulate pinch zoom (scale = 2, height halved, offsetTop panned): --app-height must NOT collapse.
  await page.evaluate(() => {
    const setVp = (window as unknown as Record<string, (n: object, e?: string) => void>).__setVisualViewport;
    setVp({ height: Math.round(window.innerHeight / 2), offsetTop: 160, scale: 2 }, "resize");
  });
  const zoomedVars = await page.evaluate(() => ({
    height: document.documentElement.style.getPropertyValue("--app-height"),
    top: document.documentElement.style.getPropertyValue("--app-top"),
  }));
  expect(zoomedVars).toEqual({ height: `${initialHeight}px`, top: "0px" });

  // Simulate iOS soft keyboard open (scale = 1, visualViewport shrunk and offsetTop shifted).
  const keyboardHeight = Math.max(260, Math.round(initialHeight * 0.58));
  await page.evaluate((h) => {
    const setVp = (window as unknown as Record<string, (n: object, e?: string) => void>).__setVisualViewport;
    setVp({ height: h, offsetTop: 36, scale: 1 }, "scroll");
  }, keyboardHeight);

  const keyboardVars = await page.evaluate(() => ({
    height: document.documentElement.style.getPropertyValue("--app-height"),
    top: document.documentElement.style.getPropertyValue("--app-top"),
  }));
  expect(keyboardVars).toEqual({ height: `${keyboardHeight}px`, top: "36px" });

  // On mobile viewports (<= 780px), the fixed .app-shell tracks --app-top and --app-height.
  const viewportWidth = page.viewportSize()!.width;
  if (viewportWidth <= 780) {
    const shellRect = await page.locator(".app-shell").boundingBox();
    expect(shellRect).not.toBeNull();
    expect(Math.round(shellRect!.y)).toBe(36);
    expect(Math.round(shellRect!.height)).toBe(keyboardHeight);
    const headerRect = await page.locator(".conversation-header").boundingBox();
    const composerRect = await page.locator(".composer-area").boundingBox();
    expect(headerRect).not.toBeNull();
    expect(composerRect).not.toBeNull();
    expect(headerRect!.y).toBeGreaterThanOrEqual(35);
    expect(composerRect!.y + composerRect!.height).toBeLessThanOrEqual(36 + keyboardHeight + 2);
  }
});

test("account menu status picker renders visibly, saves, and restores focus on mobile and desktop", async ({
  page,
  browserName,
}, testInfo) => {
  const { mutations } = await mountConversationFixture(page);

  async function openStatusPicker() {
    const viewport = page.viewportSize()!;
    const isMobile = viewport.width <= 780;
    if (isMobile) {
      await page.locator(".app-main .mobile-menu").click();
      await expect(page.locator(".app-shell")).toHaveClass(/sidebar-open/);
    }
    const trigger = page.locator(".account-trigger");
    await expect(trigger).toBeVisible();
    await trigger.click();
    const statusItem = page.locator(".account-menu button", { hasText: "设置个人状态" });
    await expect(statusItem).toBeVisible();
    await statusItem.click();

    const dialog = page.getByRole("dialog", { name: "设置个人状态" });
    await expect(dialog).toBeVisible();
    const box = await dialog.boundingBox();
    expect(box).not.toBeNull();
    expect(box!.x).toBeGreaterThanOrEqual(-1);
    expect(box!.y).toBeGreaterThanOrEqual(-1);
    expect(box!.x + box!.width).toBeLessThanOrEqual(viewport.width + 1);
    expect(box!.width).toBeGreaterThan(200);
    const dialogInert = await dialog.evaluate((el) => Boolean(el.closest("[inert]")));
    expect(dialogInert).toBe(false);
    return { dialog, isMobile };
  }

  async function assertMainRestored(isMobile: boolean) {
    await expect(page.getByRole("dialog", { name: "设置个人状态" })).toHaveCount(0);
    const state = await page.evaluate(() => {
      const main = document.querySelector<HTMLElement>(".app-main");
      const active = document.activeElement as HTMLElement | null;
      return {
        mainInert: Boolean(main?.inert),
        activeTag: active?.tagName ?? "",
        activeInert: Boolean(active?.closest("[inert]")),
        isMobileMenu: Boolean(active?.classList.contains("mobile-menu")),
        isMain: active === main,
        isAccountTrigger: Boolean(active?.classList.contains("account-trigger")),
      };
    });
    expect(state.mainInert).toBe(false);
    expect(state.activeInert).toBe(false);
    expect(state.activeTag).not.toBe("BODY");
    if (isMobile) {
      // WebKit focuses ancestor <main tabIndex=-1> rather than <button> on pointer click.
      expect(
        browserName === "webkit"
          ? state.isMobileMenu || state.isMain
          : state.isMobileMenu,
      ).toBe(true);
    } else {
      expect(state.isAccountTrigger).toBe(true);
    }
    const composer = page.locator(".app-main textarea").first();
    await composer.click();
    await composer.fill("恢复可输入");
    await expect(composer).toHaveValue("恢复可输入");
    await composer.fill("");
  }

  // Open, save status, and verify main view & focus restore.
  const first = await openStatusPicker();
  await first.dialog.getByLabel("状态文字").fill("回归验收中");
  await first.dialog.getByRole("button", { name: "保存状态" }).click();
  await assertMainRestored(first.isMobile);
  expect(mutations).toContain("PUT /api/v1/auth/profile/status");

  // Reopen and dismiss via close button to verify cancel path as well.
  const second = await openStatusPicker();
  await second.dialog.getByRole("button", { name: "关闭弹窗" }).click();
  await assertMainRestored(second.isMobile);

  // Also cover 360px narrow mobile width.
  if (testInfo.project.name === "mobile") {
    await page.setViewportSize({ width: 360, height: 800 });
    const narrow = await openStatusPicker();
    await narrow.dialog.getByRole("button", { name: "关闭弹窗" }).click();
    await assertMainRestored(true);
  }
});

test("conversation header long topic stays single-line with ellipsis and does not overlap timeline", async ({
  page,
}) => {
  const longTopic =
    "本周目标：完成移动端抽屉弹窗修复、会话头部超长话题单行省略截断，以及多端深浅色截图回归验收与上线准备事项同步";
  await mountConversationFixture(page, {
    topic: longTopic,
    extraConversations: [
      {
        id: "archived-channel",
        workspaceId: "workspace",
        type: "channel",
        name: "历史发布记录",
        memberIds: ["owner", "peer-1"],
        topic: longTopic,
        archivedAt: "2026-11-14T12:00:00Z",
        lastSeq: 8,
        readSeq: 8,
        canManageMembers: false,
        notificationLevel: "all",
        updatedAt: "2026-11-14T12:00:00Z",
      },
    ],
  });

  const viewportWidth = page.viewportSize()!.width;
  async function assertSingleLineHeader(expectArchived: boolean) {
    await page.evaluate(() => {
      const scroll = document.querySelector<HTMLElement>(".message-scroll");
      if (scroll) scroll.scrollTop = 0;
    });
    const metrics = await page.evaluate(() => {
      const header = document.querySelector<HTMLElement>(".conversation-header")!;
      const meta = document.querySelector<HTMLElement>(".conversation-header-meta")!;
      const topic = document.querySelector<HTMLElement>(".conversation-header-topic")!;
      const scroll = document.querySelector<HTMLElement>(".message-scroll")!;
      const firstMsg = document.querySelector<HTMLElement>(".message");
      const archived = document.querySelector<HTMLElement>(".conversation-archived-pill");
      const headerRect = header.getBoundingClientRect();
      const metaRect = meta.getBoundingClientRect();
      const topicRect = topic.getBoundingClientRect();
      const scrollRect = scroll.getBoundingClientRect();
      const firstMsgRect = firstMsg?.getBoundingClientRect() ?? null;
      return {
        metaDisplay: getComputedStyle(meta).display,
        headerScrollOverflow: header.scrollWidth - header.clientWidth,
        headerBottom: headerRect.bottom,
        metaHeight: metaRect.height,
        metaBottom: metaRect.bottom,
        topicHeight: topicRect.height,
        topicTitle: topic.getAttribute("title"),
        topicTruncated: topic.scrollWidth > topic.clientWidth,
        scrollTop: scrollRect.top,
        firstMsgTop: firstMsgRect?.top ?? null,
        archivedHeight: archived?.getBoundingClientRect().height ?? null,
        archivedVisible: archived ? getComputedStyle(archived).display !== "none" : false,
      };
    });
    expect(metrics.metaDisplay).toBe("flex");
    expect(metrics.headerScrollOverflow).toBeLessThanOrEqual(1);
    expect(metrics.metaHeight).toBeLessThanOrEqual(30);
    expect(metrics.topicHeight).toBeLessThanOrEqual(26);
    expect(metrics.metaBottom).toBeLessThanOrEqual(metrics.headerBottom + 1);
    expect(metrics.headerBottom).toBeLessThanOrEqual(metrics.scrollTop + 1);
    if (metrics.firstMsgTop !== null) {
      expect(metrics.firstMsgTop).toBeGreaterThanOrEqual(metrics.headerBottom - 1);
    }
    expect(metrics.topicTitle).toBe(longTopic);
    if (viewportWidth <= 1024) {
      expect(metrics.topicTruncated).toBe(true);
    }
    if (expectArchived) {
      expect(metrics.archivedVisible).toBe(true);
      expect(metrics.archivedHeight!).toBeLessThanOrEqual(28);
    }
  }

  await assertSingleLineHeader(false);

  // Navigate to archived channel with the same long topic.
  await page.goto("/app/w/workspace/c/archived-channel");
  await expect(page.locator("#message-m8")).toBeVisible();
  await assertSingleLineHeader(true);
});
