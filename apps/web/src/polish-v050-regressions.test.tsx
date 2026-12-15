// @vitest-environment jsdom
import { act } from "react";
import { createRoot } from "react-dom/client";
import type { Root } from "react-dom/client";
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { MemoryRouter } from "react-router-dom";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { Conversation, Member, Message, Workspace } from "@teamie/api-client";
import { ConversationHeader } from "./chat/conversation-header";
import { AttachmentLightbox } from "./chat/attachment-lightbox";
import { ForwardMessageModal } from "./chat/collaboration-ui";
import { MessageActionSheet } from "./chat/message-action-sheet";
import { GlobalSearchFilters } from "./search/global-search-filters";
import { PwaInstallSettingsCard } from "./pwa/install-prompt";
import { WorkspaceChips } from "./agents/agent-profile-dialog";
import { PageIntro, BadgePill } from "./ui";

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT =
  true;

const WEB_ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");

let host: HTMLDivElement;
let root: Root;
let queryClient: QueryClient;

beforeEach(() => {
  host = document.createElement("div");
  document.body.appendChild(host);
  root = createRoot(host);
  queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
});

afterEach(async () => {
  await act(async () => {
    root.unmount();
  });
  host.remove();
  queryClient.clear();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

const workspace: Workspace = {
  id: "ws-1",
  name: "研发空间",
  createdBy: "u-1",
  createdAt: "2026-11-01T00:00:00Z",
};

const groupConv: Conversation = {
  id: "c-group",
  workspaceId: "ws-1",
  type: "group",
  name: "v0.5.0 发布冲刺小组",
  memberIds: ["u-1", "u-2"],
  lastSeq: 5,
  readSeq: 5,
  notificationLevel: "all",
  updatedAt: "2026-11-28T00:00:00Z",
};

const channelConv: Conversation = {
  id: "c-chan",
  workspaceId: "ws-1",
  type: "channel",
  name: "general",
  memberIds: ["u-1", "u-2"],
  lastSeq: 5,
  readSeq: 5,
  notificationLevel: "all",
  updatedAt: "2026-11-28T00:00:00Z",
};

const members: Member[] = [
  { userId: "u-1", displayName: "林舟", role: "owner", kind: "human" },
  { userId: "u-2", displayName: "陈工", role: "member", kind: "human" },
];

describe("v0.5.0 visual & interaction polish (#170 & #163)", () => {
  it("hides native webkit search cancel buttons globally and scopes touch hover rules", async () => {
    const [baseCss, timelineCss, conveniencesCss, mobileCss] = await Promise.all([
      fs.promises.readFile(path.join(WEB_ROOT, "src/styles/base.css"), "utf8"),
      fs.promises.readFile(path.join(WEB_ROOT, "src/styles/timeline.css"), "utf8"),
      fs.promises.readFile(path.join(WEB_ROOT, "src/styles/conveniences.css"), "utf8"),
      fs.promises.readFile(path.join(WEB_ROOT, "src/styles/layout-mobile.css"), "utf8"),
    ]);
    expect(baseCss).toMatch(/input\[type="search"\]::-webkit-search-cancel-button/);
    expect(timelineCss).toMatch(/@media\s*\(hover:\s*hover\)\s*\{[\s\S]*?\.message-sheet-action:hover/);
    expect(conveniencesCss).toMatch(/\.attachment-lightbox-stage\s*\{[\s\S]*?height:/);
    expect(conveniencesCss).toMatch(/\.attachment-lightbox-meta-item\s*\{[\s\S]*?white-space:\s*nowrap/);
    expect(conveniencesCss).toMatch(
      /\.conversation-header-more-menu\s*\{[\s\S]*?max-height:[\s\S]*?overflow-y:\s*auto/,
    );
    expect(conveniencesCss).toMatch(/\.conversation-header-more-menu\s*>\s*\*\s*\{[\s\S]*?flex-shrink:\s*0/);
    expect(mobileCss).toMatch(/\.side-pane\.gallery-pane[\s\S]*?width:\s*100%/);
  });

  it("folds secondary conversation header buttons into an accessible overflow menu on mobile widths", async () => {
    vi.stubGlobal("matchMedia", (query: string) => ({
      matches: query.includes("max-width: 780px"),
      media: query,
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
    }));
    const onMembers = vi.fn();
    const onGallery = vi.fn();
    const onApps = vi.fn();

    await act(async () => {
      root.render(
        <QueryClientProvider client={queryClient}>
          <ConversationHeader
            conversation={groupConv}
            name={groupConv.name}
            membersOpen={false}
            openAppsCount={2}
            onMenu={vi.fn()}
            onSearchOpen={vi.fn()}
            onGallery={onGallery}
            onMembers={onMembers}
            onApps={onApps}
            canConfigureNotifications
          />
        </QueryClientProvider>,
      );
    });

    // Only Search and overflow trigger are shown directly in the mobile header.
    const directButtons = host.querySelectorAll(".conversation-header-actions button");
    expect(directButtons).toHaveLength(2);
    const moreBtn = host.querySelector<HTMLButtonElement>('[aria-label="更多会话操作"]')!;
    expect(moreBtn).not.toBeNull();
    expect(moreBtn.querySelector(".mp-running-badge")?.textContent).toBe("2");

    await act(async () => {
      moreBtn.click();
    });
    const menu = host.querySelector('[role="menu"][aria-label="更多会话操作"]');
    expect(menu).not.toBeNull();
    const menuItems = Array.from(menu!.querySelectorAll<HTMLButtonElement>('[role="menuitem"]'));
    expect(menuItems.map((b) => b.textContent)).toEqual([
      "查看会话成员",
      "媒体与文件",
      "小组应用2",
      "置顶对话",
    ]);
    const radioItems = menu!.querySelectorAll('[role="menuitemradio"]');
    expect(radioItems).toHaveLength(3);

    await act(async () => {
      menuItems[1]!.click();
    });
    expect(onGallery).toHaveBeenCalledTimes(1);
    expect(host.querySelector('[role="menu"]')).toBeNull();
  });

  it("renders ForwardMessageModal with radio indicators, no duplicate # prefix, and plainPreview", async () => {
    const msg: Message = {
      id: "m-1",
      conversationId: "c-group",
      senderId: "u-2",
      senderName: "陈工",
      senderKind: "human",
      clientMessageId: "cm-1",
      seq: 1,
      body: "**置顶/收藏** 查看 [发布文档](https://example.test/doc)",
      createdAt: "2026-11-28T09:00:00Z",
    };

    await act(async () => {
      root.render(
        <MemoryRouter>
          <ForwardMessageModal
            message={msg}
            currentConversation={groupConv}
            conversations={[groupConv, channelConv]}
            members={members}
            userId="u-1"
            mentionsEnabled={false}
            onClose={vi.fn()}
          />
        </MemoryRouter>,
      );
    });

    expect(host.querySelector(".forward-target-option .selection-check")).toBeNull();
    expect(host.querySelectorAll(".forward-target-option .selection-radio")).toHaveLength(2);
    const channelName = Array.from(host.querySelectorAll(".forward-target-name")).find((el) =>
      el.textContent?.includes("general"),
    );
    expect(channelName?.textContent).toBe("general");
    const snippet = host.querySelector(".forward-preview-snippet")?.textContent;
    expect(snippet).toBe("置顶/收藏 查看 发布文档");
    expect(snippet).not.toContain("**");
  });

  it("renders AttachmentLightbox with stable stage, nowrap meta segments, and responsive locate button", async () => {
    await act(async () => {
      root.render(
        <AttachmentLightbox
          items={[
            {
              attachment: {
                id: "att-1",
                filename: "release-board.png",
                mediaType: "image/png",
                sizeBytes: 204800,
                sha256: "abc",
                image: { width: 1280, height: 800 },
              },
              conversationId: "c-group",
              thumbnailUrl: "blob:thumb-1",
              messageId: "m-1",
              senderName: "陈工",
              createdAt: "2026-11-26T06:30:00Z",
            },
          ]}
          index={0}
          onIndexChange={vi.fn()}
          onClose={vi.fn()}
          onDownload={vi.fn()}
          onLocateMessage={vi.fn()}
        />,
      );
    });

    expect(host.querySelector(".attachment-lightbox-stage")).not.toBeNull();
    expect(host.querySelectorAll(".attachment-lightbox-meta-item").length).toBeGreaterThanOrEqual(4);
    expect(host.querySelector(".attachment-lightbox-actions .attachment-lightbox-locate")).not.toBeNull();
  });

  it("keeps PwaInstallSettingsCard compact without extra blank area and renders unified PageIntro + Building2 chips", async () => {
    await act(async () => {
      root.render(
        <MemoryRouter>
          <PwaInstallSettingsCard />
          <PageIntro
            eyebrow={<BadgePill tone="brand">平台管理员</BadgePill>}
            description="一次性邀请码，7 天内有效。"
          />
          <WorkspaceChips ids={["ws-1"]} workspaces={[workspace]} interactive />
        </MemoryRouter>,
      );
    });

    const installCard = host.querySelector(".pwa-install-card")!;
    expect(installCard.querySelectorAll("p")).toHaveLength(1);
    expect(host.querySelector(".page-intro .page-intro-eyebrow")?.textContent).toContain("平台管理员");
    expect(host.querySelector(".admin-heading-icon")).toBeNull();
    const chipLink = host.querySelector('.agent-workspace-chips a[href="/app/w/ws-1/members"]');
    expect(chipLink?.textContent).toContain("研发空间");
  });

  it("expands the full searchable EmojiPanel inside MessageActionSheet on touch devices", async () => {
    const msg: Message = {
      id: "m-2",
      conversationId: "c-group",
      senderId: "u-2",
      senderName: "陈工",
      senderKind: "human",
      clientMessageId: "cm-2",
      seq: 2,
      body: "触控端支持完整表情选择器",
      createdAt: "2026-11-28T09:05:00Z",
    };
    const onClose = vi.fn();
    const onReact = vi.fn();

    await act(async () => {
      root.render(
        <MessageActionSheet
          conversationId="c-group"
          message={msg}
          userId="u-1"
          permissions={{
            canReact: true,
            canForward: true,
            canPin: false,
            canSave: true,
            canMarkUnread: false,
            canEdit: false,
            canRetract: false,
            isPinned: false,
            isSaved: false,
            isOwn: false,
          }}
          onClose={onClose}
          onReact={onReact}
          onReply={vi.fn()}
          onForward={vi.fn()}
          onCopyText={vi.fn()}
          onCopyLink={vi.fn()}
          onEdit={vi.fn()}
          onRetract={vi.fn()}
        />,
      );
    });

    const moreEmojiBtn = document.body.querySelector<HTMLButtonElement>(
      '.message-action-sheet button[aria-label="更多表情"]',
    );
    expect(moreEmojiBtn).not.toBeNull();
    expect(document.body.querySelector(".message-sheet-actions")).not.toBeNull();

    await act(async () => {
      moreEmojiBtn!.click();
    });
    // Wait for dynamic emoji catalog chunk to resolve.
    await vi.waitFor(() => {
      expect(document.body.querySelector(".message-sheet-emoji-panel .emoji-panel-search")).not.toBeNull();
    });
    expect(document.body.querySelector(".message-sheet-actions")).toBeNull();

    // Collapsing restores the standard action list.
    const collapseBtn = document.body.querySelector<HTMLButtonElement>(
      '.message-action-sheet button[aria-label="收起更多表情"]',
    );
    expect(collapseBtn).not.toBeNull();
    await act(async () => {
      collapseBtn!.click();
    });
    expect(document.body.querySelector(".message-sheet-actions")).not.toBeNull();

    // Re-expand and pick an emoji outside COMMON_REACTION_EMOJIS.
    await act(async () => {
      document.body
        .querySelector<HTMLButtonElement>('.message-action-sheet button[aria-label="更多表情"]')!
        .click();
    });
    const gridEmoji = document.body.querySelector<HTMLButtonElement>(
      ".message-sheet-emoji-panel .emoji-panel-grid button",
    );
    expect(gridEmoji).not.toBeNull();
    const chosen = gridEmoji!.textContent!;
    await act(async () => {
      gridEmoji!.click();
    });
    expect(onReact).toHaveBeenCalledWith(chosen);
    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it("ignores IME composition Enter and Escape in GlobalSearchFilters sender search", async () => {
    const onSenderChange = vi.fn();
    const membersMap = new Map([[workspace.id, members]]);
    const wsMap = new Map([[workspace.id, workspace]]);

    await act(async () => {
      root.render(
        <GlobalSearchFilters
          workspaces={[workspace]}
          workspaceMap={wsMap}
          scopedConversations={[groupConv]}
          membersByWorkspace={membersMap}
          allSenders={members}
          filteredSenders={[members[1]!]}
          userId="u-1"
          effectiveWorkspaceId=""
          effectiveConversationId=""
          senderId=""
          senderFilterText="chengong"
          hasFiles={false}
          datePreset="any"
          customAfter=""
          customBefore=""
          hasAnyFilter={false}
          onWorkspaceChange={vi.fn()}
          onConversationChange={vi.fn()}
          onSenderFilterTextChange={vi.fn()}
          onSenderChange={onSenderChange}
          onDatePresetChange={vi.fn()}
          onCustomAfterChange={vi.fn()}
          onCustomBeforeChange={vi.fn()}
          onToggleHasFiles={vi.fn()}
          onReset={vi.fn()}
        />,
      );
    });

    const trigger = host.querySelector<HTMLButtonElement>("#global-search-sender-select")!;
    await act(async () => {
      trigger.click();
    });
    const input = host.querySelector<HTMLInputElement>(".search-sender-filter-input")!;
    expect(input).not.toBeNull();

    // Active IME composition: Enter and Escape must not select or close the popover.
    await act(async () => {
      input.dispatchEvent(new CompositionEvent("compositionstart", { bubbles: true }));
      input.dispatchEvent(
        new KeyboardEvent("keydown", { key: "Enter", bubbles: true, cancelable: true }),
      );
      input.dispatchEvent(
        new KeyboardEvent("keydown", { key: "Escape", bubbles: true, cancelable: true }),
      );
    });
    expect(onSenderChange).not.toHaveBeenCalled();
    expect(host.querySelector(".search-sender-filter-input")).not.toBeNull();

    // Post-composition Safari-style keyCode 229 Enter must also be ignored.
    await act(async () => {
      input.dispatchEvent(new CompositionEvent("compositionend", { bubbles: true }));
      const imeEnter = new KeyboardEvent("keydown", {
        key: "Enter",
        bubbles: true,
        cancelable: true,
      });
      Object.defineProperty(imeEnter, "keyCode", { value: 229 });
      input.dispatchEvent(imeEnter);
    });
    expect(onSenderChange).not.toHaveBeenCalled();
    expect(host.querySelector(".search-sender-filter-input")).not.toBeNull();

    // Explicit non-composing Enter selects the single matching sender and closes.
    await act(async () => {
      input.dispatchEvent(
        new KeyboardEvent("keydown", { key: "Enter", bubbles: true, cancelable: true }),
      );
    });
    expect(onSenderChange).toHaveBeenCalledWith("u-2");
    expect(host.querySelector(".search-sender-filter-input")).toBeNull();
  });
});
