import AxeBuilder from "@axe-core/playwright";
import { expect, test } from "@playwright/test";
import type { Page } from "@playwright/test";
import type {
  AdminUserPageResp,
  AgentListResp,
  AttentionItemDTO,
  AttentionPageResp,
  BootstrapResp,
  ConversationDTO,
  GlobalSearchPageResp,
  ListAnnouncementsResp,
  ListConversationSavedResp,
  ListConversationsResp,
  ListInvitesResp,
  ListMessagesResp,
  ListPinsResp,
  ListSavedResp,
  ListWorkspaceMembersResp,
  MarkReadResp,
  MarketplaceAppListResp,
  MemberDTO,
  MessageDTO,
  ModelCatalogResp,
  PublicAgentDTO,
  PushConfigResp,
  ReadReceiptsResp,
  SessionResp,
  SyncResp,
  UserDTO,
  WorkspaceDTO,
  WorkspacePresenceResp,
  WorkspaceSearchPageResp,
} from "@teamie/api-client";

const WCAG_AA_TAGS = ["wcag2a", "wcag2aa", "wcag21a", "wcag21aa"];
const BLOCKING_IMPACTS = new Set(["critical", "serious"]);

async function expectNoSeriousA11yViolations(page: Page, contextLabel: string) {
  const results = await new AxeBuilder({ page })
    .withTags(WCAG_AA_TAGS)
    .analyze();
  const blocking = results.violations.filter((violation) =>
    BLOCKING_IMPACTS.has(violation.impact ?? ""),
  );
  const summary = blocking
    .map(
      (v) =>
        `[${v.impact}] ${v.id}: ${v.help} (${v.nodes
          .slice(0, 3)
          .map((n) => n.target.join(" "))
          .join(", ")})`,
    )
    .join("\n");
  expect(blocking, `${contextLabel}\n${summary}`).toEqual([]);
}

async function mockAuthenticatedRoutes(page: Page) {
  const user: UserDTO = {
    id: "admin-1",
    email: "admin@example.test",
    displayName: "林青",
    kind: "human",
    platformRole: "admin",
    createdAt: "2026-11-14T12:00:00Z",
  };
  const peer: MemberDTO = {
    userId: "peer-1",
    displayName: "周予",
    kind: "human",
    role: "member",
  };
  const agentMember: MemberDTO = {
    userId: "agent-1",
    displayName: "长工",
    kind: "agent",
    role: "member",
  };
  const workspace: WorkspaceDTO = {
    id: "workspace",
    name: "设计研发空间",
    createdBy: user.id,
    createdAt: user.createdAt,
  };
  const agentProfile: PublicAgentDTO = {
    id: agentMember.userId,
    principalId: agentMember.userId,
    ownerId: user.id,
    ownerName: user.displayName,
    name: agentMember.displayName,
    description: "无障碍巡检助手",
    workspaceIds: [workspace.id],
    enabled: true,
    createdAt: user.createdAt,
    updatedAt: user.createdAt,
  };
  const channel: ConversationDTO = {
    id: "general",
    workspaceId: workspace.id,
    type: "channel",
    name: "general",
    memberIds: [user.id, peer.userId, agentMember.userId],
    lastSeq: 1,
    readSeq: 1,
    canManageMembers: false,
    notificationLevel: "all",
    updatedAt: user.createdAt,
  };
  const group: ConversationDTO = {
    id: "group",
    workspaceId: workspace.id,
    type: "group",
    name: "产品评审小组",
    memberIds: [user.id, peer.userId, agentMember.userId],
    lastSeq: 3,
    readSeq: 2,
    canManageMembers: true,
    notificationLevel: "all",
    updatedAt: user.createdAt,
  };
  const messages: MessageDTO[] = [
    {
      id: "m1",
      clientMessageId: "c1",
      conversationId: group.id,
      senderId: user.id,
      senderName: user.displayName,
      senderKind: "human",
      seq: 1,
      body: "今天下午三点评审无障碍改动方案。",
      createdAt: "2026-11-14T12:00:00Z",
    },
    {
      id: "m2",
      clientMessageId: "c2",
      conversationId: group.id,
      senderId: peer.userId,
      senderName: peer.displayName,
      senderKind: "human",
      seq: 2,
      body: "收到，我把对比度测试结果贴上来。",
      replyToId: "m1",
      reactions: [{ emoji: "👍", count: 1, userIds: [user.id] }],
      createdAt: "2026-11-14T12:01:00Z",
    },
    {
      id: "m3",
      clientMessageId: "c3",
      conversationId: group.id,
      senderId: agentMember.userId,
      senderName: agentMember.displayName,
      senderKind: "agent",
      seq: 3,
      body: "已完成亮暗双主题扫描。",
      createdAt: "2026-11-14T12:02:00Z",
    },
  ];
  const attentionItems: AttentionItemDTO[] = [
    {
      message: messages[1],
      conversation: {
        id: group.id,
        workspaceId: workspace.id,
        name: group.name,
        type: group.type,
      },
      workspaceName: workspace.name,
      reasons: ["reply"],
      isRead: false,
    },
  ];

  await page.routeWebSocket("**/api/v1/ws", () => {});
  await page.route("**/api/v1/**", async (route) => {
    const url = new URL(route.request().url());
    const pathname = url.pathname;
    let json: unknown;
    if (pathname.endsWith("/auth/session")) {
      json = { user, csrfToken: "fixture-session" } satisfies SessionResp;
    } else if (pathname.endsWith("/bootstrap")) {
      json = {
        user,
        workspaces: [workspace],
        conversations: [channel, group],
        capabilities: {
          "im.attachments.upload": true,
          "im.message.edit": true,
          "im.message.retract": true,
          "im.message.mentions": true,
          "im.mentions.broadcast": true,
          "im.reactions.create": true,
          "im.read_receipts.view": true,
          "im.notifications.configure": true,
          "im.presence.publish": true,
          "im.marketplace.enabled": true,
          "im.dm.create": true,
          "im.group.create": true,
          "agents.discover": true,
        },
        flagsRevision: "1",
        syncCursor: "3",
        attachmentLimits: {
          maxFileBytes: 4 * 1024 * 1024,
          maxFilesPerMessage: 8,
        },
      } satisfies BootstrapResp;
    } else if (pathname.endsWith("/sync")) {
      json = { events: [], cursor: "3", hasMore: false } satisfies SyncResp;
    } else if (pathname.endsWith("/members")) {
      json = {
        members: [
          {
            userId: user.id,
            displayName: user.displayName,
            kind: "human",
            role: "owner",
          },
          peer,
          agentMember,
        ],
      } satisfies ListWorkspaceMembersResp;
    } else if (/\/workspaces\/[^/]+\/messages\/search$/.test(pathname)) {
      json = {
        items: [
          {
            message: messages[1],
            conversation: {
              id: group.id,
              workspaceId: workspace.id,
              name: group.name,
              type: group.type,
            },
          },
        ],
      } satisfies WorkspaceSearchPageResp;
    } else if (pathname.endsWith("/messages/search")) {
      json = {
        items: [
          {
            message: messages[1],
            conversation: {
              id: group.id,
              workspaceId: workspace.id,
              name: group.name,
              type: group.type,
            },
            workspaceName: workspace.name,
          },
        ],
      } satisfies GlobalSearchPageResp;
    } else if (pathname.endsWith("/messages")) {
      json = {
        messages: url.searchParams.has("q") ? [messages[1]] : messages,
        hasMore: false,
      } satisfies ListMessagesResp;
    } else if (pathname.endsWith("/read")) {
      json = { readSeq: 3 } satisfies MarkReadResp;
    } else if (pathname.endsWith("/read-receipts")) {
      json = {
        conversationId: group.id,
        eligibleCount: 2,
        readSeqCounts: [{ readSeq: 3, count: 2 }],
        members: [
          { userId: peer.userId, readSeq: 3 },
          { userId: agentMember.userId, readSeq: 3 },
        ],
      } satisfies ReadReceiptsResp;
    } else if (pathname.endsWith("/attention")) {
      json = {
        items: attentionItems,
        unreadCount: 1,
        channelUnreadCount: 0,
        attentionUnreadByConversation: [
          { conversationId: group.id, unreadCount: 1 },
        ],
      } satisfies AttentionPageResp;
    } else if (/\/conversations\/[^/]+\/saved$/.test(pathname)) {
      json = { messageIds: [] } satisfies ListConversationSavedResp;
    } else if (pathname.endsWith("/saved")) {
      json = { items: [] } satisfies ListSavedResp;
    } else if (pathname.endsWith("/pins")) {
      json = { pins: [], pinsVersion: "0" } satisfies ListPinsResp;
    } else if (pathname.endsWith("/presence")) {
      json = {
        items: [{ userId: peer.userId, state: "online" }],
      } satisfies WorkspacePresenceResp;
    } else if (pathname.endsWith("/auth/admin/invites")) {
      json = {
        invites: [
          {
            id: "inv-1",
            createdAt: "2026-11-14T10:00:00Z",
            expiresAt: "2026-11-21T10:00:00Z",
          },
        ],
      } satisfies ListInvitesResp;
    } else if (pathname.endsWith("/auth/admin/users")) {
      json = { users: [user] } satisfies AdminUserPageResp;
    } else if (pathname.endsWith("/announcements")) {
      json = {
        items: [],
        latestSeq: 0,
        readSeq: 0,
        hasMore: false,
      } satisfies ListAnnouncementsResp;
    } else if (pathname.endsWith("/model-gateway/catalog")) {
      json = { models: [] } satisfies ModelCatalogResp;
    } else if (pathname.endsWith("/push/config")) {
      json = { enabled: false, maxSubscriptions: 0 } satisfies PushConfigResp;
    } else if (pathname.endsWith("/apps")) {
      json = { apps: [] } satisfies MarketplaceAppListResp;
    } else if (pathname.endsWith("/agents")) {
      json = { agents: [agentProfile] } satisfies AgentListResp;
    } else if (pathname.endsWith("/conversations")) {
      json = { conversations: [channel, group] } satisfies ListConversationsResp;
    } else {
      json = {};
    }
    await route.fulfill({ json });
  });
}

for (const theme of ["light", "dark"] as const) {
  test.describe(`WCAG 2.1 AA axe scan (${theme})`, () => {
    test.beforeEach(async ({ page }) => {
      await page.addInitScript((mode) => {
        localStorage.setItem("teamie.theme", mode);
      }, theme);
    });

    test("landing page has zero critical/serious WCAG 2.1 AA violations", async ({
      page,
    }) => {
      await page.route("**/api/v1/auth/session", async (route) => {
        await route.fulfill({ status: 401, json: { error: { code: "unauthorized", message: "unauthorized" } } });
      });
      await page.goto("/");
      await expect(page.locator("h1")).toBeVisible();
      await expect(page.locator("html")).toHaveAttribute("data-theme", theme);
      await expectNoSeriousA11yViolations(page, `landing (${theme})`);
    });

    test("chat, search modal, attention, members, settings, and admin have zero critical/serious WCAG 2.1 AA violations", async ({
      page,
    }) => {
      // Runs 7 full Axe WCAG 2.1 AA page scans sequentially; give 2-vCPU CI runners 3x timeout.
      test.slow();
      await mockAuthenticatedRoutes(page);

      // 1. Main conversation timeline
      await page.goto("/app/w/workspace/c/group");
      await expect(page.locator("#message-m2")).toBeVisible();
      await expect(page.locator("html")).toHaveAttribute("data-theme", theme);
      await expectNoSeriousA11yViolations(page, `chat (${theme})`);

      // 1b. Expanded message action sheet (mobile) or emoji reaction picker popover (desktop/tablet)
      const row = page.locator("#message-m2");
      await row.hover();
      const moreBtn = row.locator(".message-more-button");
      if (await moreBtn.isVisible()) {
        await moreBtn.click();
        await expect(page.locator(".message-action-sheet")).toBeVisible();
        await expectNoSeriousA11yViolations(page, `message action sheet (${theme})`);
        await page.keyboard.press("Escape");
        await expect(page.locator(".message-action-sheet")).toBeHidden();
      } else {
        await row.locator('button[aria-label="添加表情回应"]').click();
        await page.locator('button[aria-label="更多表情"]').click();
        await expect(page.locator(".emoji-panel-grid")).toBeVisible();
        await expectNoSeriousA11yViolations(page, `emoji picker (${theme})`);
        await page.keyboard.press("Escape");
        await expect(page.locator(".reaction-picker-popover")).toBeHidden();
      }

      // 2. Unified search modal opened from conversation header (pre-scoped to current conversation)
      await page.locator('button[aria-label="搜索会话"]').click();
      const searchInput = page.locator('.unified-search-modal input[type="search"]');
      await expect(searchInput).toBeVisible();
      await expect(page.locator(".unified-search-scope-pill")).toContainText("产品评审小组");
      await searchInput.fill("对比度");
      await expect(page.locator('.unified-search-modal .global-search-card[role="option"]')).toBeVisible();
      await expectNoSeriousA11yViolations(page, `conversation-scoped search modal (${theme})`);
      await page.keyboard.press("Escape");
      await expect(searchInput).toBeHidden();

      // 3. Attention (mentions & replies)
      await page.goto("/app/attention");
      await expect(page.locator(".attention-view")).toBeVisible();
      await expectNoSeriousA11yViolations(page, `attention (${theme})`);

      // 4. Workspace members directory
      await page.goto("/app/w/workspace/members");
      await expect(page.locator(".members-view")).toBeVisible();
      await expectNoSeriousA11yViolations(page, `members (${theme})`);

      // 5. Account settings
      await page.goto("/app/settings");
      await expect(page.locator(".settings-view")).toBeVisible();
      await expectNoSeriousA11yViolations(page, `settings (${theme})`);

      // 6. Platform admin
      await page.goto("/app/admin");
      await expect(page.locator(".admin-view")).toBeVisible();
      await expectNoSeriousA11yViolations(page, `admin (${theme})`);

      // 7. Workspace header menu & unified global search modal (no duplicate /app/search sidebar button)
      await page.goto("/app/w/workspace/c/group");
      await expect(page.locator("#message-m2")).toBeVisible();
      await expect(page.locator('.navigation-sidebar a[href="/app/search"]')).toHaveCount(0);
      await expect(page.locator(".workspace-title button")).toHaveCount(0);

      const mobileMenuBtn = page.locator('button[aria-label="打开导航"]');
      if (await mobileMenuBtn.isVisible()) {
        await mobileMenuBtn.click();
      }
      await page.locator('button[aria-label="工作空间菜单"]').click();
      await expect(page.locator(".workspace-title-menu")).toBeVisible();
      await expectNoSeriousA11yViolations(page, `workspace header menu (${theme})`);
      await page.keyboard.press("Escape");
      await expect(page.locator(".workspace-title-menu")).toBeHidden();

      await page.locator(".sidebar-quick-switcher").click();
      const globalInput = page.locator('.unified-search-modal input[type="search"]');
      await expect(globalInput).toBeVisible();
      await globalInput.fill("对比度");
      await page.locator(".unified-search-filter-toggle").click();
      await expect(page.locator(".global-search-filters")).toBeVisible();
      await expect(page.locator('.unified-search-modal .global-search-card[role="option"]')).toBeVisible();
      await expectNoSeriousA11yViolations(page, `unified global search modal (${theme})`);
      await page.keyboard.press("Escape");
      await expect(globalInput).toBeHidden();
    });
  });
}
