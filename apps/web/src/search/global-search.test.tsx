// @vitest-environment jsdom
import { act } from "react";
import { createRoot } from "react-dom/client";
import type { Root } from "react-dom/client";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { api } from "@teamie/api-client";
import type {
  Bootstrap,
  Conversation,
  GlobalSearchItem,
  Member,
  Message,
  User,
  Workspace,
} from "@teamie/api-client";
import { QuickSwitcher } from "../quick-switcher";
import type { SearchSourceFilter } from "../quick-switcher";
import { chatStore } from "../store";

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT =
  true;

const currentUser: User = {
  id: "u-1",
  email: "lin@example.test",
  displayName: "林舟",
  kind: "human",
  platformRole: "user",
  createdAt: "2026-10-01T00:00:00Z",
};

const ws1: Workspace = {
  id: "ws-1",
  name: "研发工作空间",
  createdBy: "u-1",
  createdAt: "2026-10-01T00:00:00Z",
};

const ws2: Workspace = {
  id: "ws-2",
  name: "运维工作空间",
  createdBy: "u-2",
  createdAt: "2026-10-02T00:00:00Z",
};

const conv1: Conversation = {
  id: "c-1",
  workspaceId: "ws-1",
  type: "channel",
  name: "general",
  memberIds: ["u-1", "u-2"],
  lastSeq: 12,
  readSeq: 12,
  updatedAt: "2026-11-24T01:00:00Z",
};

const conv2: Conversation = {
  id: "c-2",
  workspaceId: "ws-2",
  type: "group",
  name: "值班小组",
  memberIds: ["u-1", "u-2"],
  lastSeq: 8,
  readSeq: 8,
  updatedAt: "2026-11-24T02:00:00Z",
};

const membersWs1: Member[] = [
  { userId: "u-1", displayName: "林舟", role: "owner", kind: "human" },
  { userId: "u-2", displayName: "陈工", role: "member", kind: "human" },
];

const bootstrap: Bootstrap = {
  user: currentUser,
  workspaces: [ws1, ws2],
  conversations: [conv1, conv2],
  capabilities: { "agents.discover": true },
  flagsRevision: "test",
  syncCursor: "10",
};

vi.mock("../auth", () => ({
  useAuth: () => ({ user: currentUser, logout: vi.fn() }),
}));

vi.mock("../chat", async (original) => ({
  ...(await original<typeof import("../chat")>()),
  useChat: () => ({
    data: bootstrap,
    loading: false,
    error: "",
    connection: "connected",
    syncError: "",
    sync: vi.fn(),
    refresh: vi.fn(),
    sendTyping: vi.fn(),
    typing: {},
  }),
}));

function makeMessage(
  id: string,
  conversationId: string,
  seq: number,
  body: string,
  extra: Partial<Message> = {},
): Message {
  return {
    id,
    clientMessageId: `cm-${id}`,
    conversationId,
    senderId: "u-2",
    senderName: "陈工",
    senderKind: "human",
    seq,
    body,
    createdAt: "2026-11-24T08:00:00Z",
    ...extra,
  };
}

describe("Unified federated search UI", () => {
  let host: HTMLDivElement;
  let root: Root;
  let queryClient: QueryClient;

  beforeEach(() => {
    vi.useFakeTimers();
    vi.stubGlobal("matchMedia", () => ({
      matches: false,
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
    }));
    Object.defineProperty(HTMLElement.prototype, "scrollIntoView", {
      configurable: true,
      value: vi.fn(),
    });
    host = document.createElement("div");
    document.body.append(host);
    root = createRoot(host);
    queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false, gcTime: 0 } },
    });
    chatStore.begin(currentUser.id);
    chatStore.replaceConversations([conv1, conv2]);
    vi.spyOn(api, "members").mockResolvedValue({ members: membersWs1 });
    vi.spyOn(api, "workspaceAgents").mockResolvedValue({ agents: [] });
  });

  afterEach(async () => {
    await act(async () => {
      root.unmount();
      queryClient.clear();
    });
    host.remove();
    chatStore.clear();
    vi.useRealTimers();
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
  });

  async function flush(ms = 300) {
    await act(async () => {
      vi.advanceTimersByTime(ms);
      await Promise.resolve();
      await Promise.resolve();
    });
  }

  function setInputValue(
    el: HTMLInputElement | HTMLSelectElement,
    value: string,
  ) {
    const proto =
      el instanceof HTMLSelectElement
        ? HTMLSelectElement.prototype
        : HTMLInputElement.prototype;
    const setter = Object.getOwnPropertyDescriptor(proto, "value")?.set;
    setter?.call(el, value);
    el.dispatchEvent(new Event("input", { bubbles: true }));
    el.dispatchEvent(new Event("change", { bubbles: true }));
  }

  async function renderUnifiedSearch(props: {
    modalKey?: string;
    initialSource?: SearchSourceFilter;
    initialWorkspaceId?: string;
    initialConversationId?: string;
    onSelect?: (path: string) => void;
    onLocate?: (messageId: string) => void;
  } = {}) {
    await act(async () => {
      root.render(
        <QueryClientProvider client={queryClient}>
          <QuickSwitcher
            key={props.modalKey ?? "default"}
            workspaces={[ws1, ws2]}
            conversations={[conv1, conv2]}
            currentWorkspaceId="ws-1"
            initialSource={props.initialSource ?? "all"}
            initialWorkspaceId={props.initialWorkspaceId}
            initialConversationId={props.initialConversationId}
            discoveryAllowed
            members={membersWs1}
            userId={currentUser.id}
            recentConversationIds={["c-1"]}
            onSelect={props.onSelect ?? vi.fn()}
            onLocate={props.onLocate}
            onClose={vi.fn()}
          />
        </QueryClientProvider>,
      );
    });
  }

  it("searches across workspaces with multi-term highlights, filters, cursor pagination, and live reconciliation", async () => {
    const onSelect = vi.fn();
    const hit1: GlobalSearchItem = {
      message: makeMessage("m-1", "c-1", 10, "发布 v0.4.11 架构评审通过", {
        attachments: [
          {
            id: "a-1",
            filename: "release_v0411.pdf",
            mediaType: "application/pdf",
            sizeBytes: 2048,
            sha256: "h1",
          },
        ],
      }),
      conversation: {
        id: "c-1",
        workspaceId: "ws-1",
        name: "general",
        type: "channel",
      },
      workspaceName: "研发工作空间",
    };
    const hit2: GlobalSearchItem = {
      message: makeMessage("m-2", "c-2", 6, "发布 v0.4.11 运维上线确认"),
      conversation: {
        id: "c-2",
        workspaceId: "ws-2",
        name: "值班小组",
        type: "group",
      },
      workspaceName: "运维工作空间",
    };
    const hit3: GlobalSearchItem = {
      message: makeMessage("m-3", "c-1", 5, "历史发布 v0.4.11 记录"),
      conversation: {
        id: "c-1",
        workspaceId: "ws-1",
        name: "general",
        type: "channel",
      },
      workspaceName: "研发工作空间",
    };

    const searchSpy = vi
      .spyOn(api, "searchGlobalMessages")
      .mockImplementation(async (options) => {
        if (options?.cursor === "page-2") {
          return { items: [hit3] };
        }
        return { items: [hit1, hit2], cursor: "page-2" };
      });

    await renderUnifiedSearch({ initialSource: "messages", onSelect });
    const searchInput = host.querySelector<HTMLInputElement>(
      '.quick-switcher-input input[type="search"]',
    )!;
    await act(async () => {
      setInputValue(searchInput, "发布 v0.4.11");
    });

    await flush(300);
    expect(searchSpy).toHaveBeenCalledWith(
      { q: "发布 v0.4.11", limit: 20 },
      expect.any(AbortSignal),
    );

    const cards = host.querySelectorAll<HTMLElement>(".global-search-card");
    expect(cards).toHaveLength(2);
    expect(host.textContent).toContain("研发工作空间");
    expect(host.textContent).toContain("运维工作空间");
    expect(host.textContent).toContain("release_v0411.pdf");

    // Multi-term highlights render <mark> for both terms
    const marks = Array.from(cards[0].querySelectorAll("mark")).map(
      (el) => el.textContent,
    );
    expect(marks).toContain("发布");
    expect(marks).toContain("v0.4.11");

    // Clicking first card navigates to /app/w/ws-1/c/c-1?message=m-1
    await act(async () => {
      cards[0].click();
    });
    expect(onSelect).toHaveBeenCalledWith("/app/w/ws-1/c/c-1?message=m-1");

    // Load next page via cursor
    const moreBtn = host.querySelector<HTMLButtonElement>(".global-search-more");
    expect(moreBtn).not.toBeNull();
    await act(async () => {
      moreBtn!.click();
      await Promise.resolve();
    });
    expect(searchSpy).toHaveBeenLastCalledWith(
      { q: "发布 v0.4.11", cursor: "page-2", limit: 20 },
      expect.any(AbortSignal),
    );
    expect(host.querySelectorAll(".global-search-card")).toHaveLength(3);

    // Live retraction immediately hides m-2 without a refetch
    await act(async () => {
      chatStore.merge([
        { ...hit2.message, body: "", retractedAt: "2026-11-24T09:00:00Z" },
      ]);
    });
    expect(host.querySelectorAll(".global-search-card")).toHaveLength(2);

    // Toggle "仅含附件" filter triggers filtered API call
    const filesChip = host.querySelector<HTMLButtonElement>(".search-filter-chip")!;
    await act(async () => {
      filesChip.click();
    });
    await flush(300);
    expect(searchSpy).toHaveBeenLastCalledWith(
      { q: "发布 v0.4.11", hasFiles: true, limit: 20 },
      expect.any(AbortSignal),
    );

    // Clear query while keeping hasFiles=true -> pure filter-only search still runs!
    await act(async () => {
      setInputValue(searchInput, "");
    });
    await flush(300);
    expect(searchSpy).toHaveBeenLastCalledWith(
      { hasFiles: true, limit: 20 },
      expect.any(AbortSignal),
    );
  });

  it("groups federated results by source under '全部' and filters cleanly by source chip", async () => {
    const onSelect = vi.fn();
    const globalSpy = vi.spyOn(api, "searchGlobalMessages").mockResolvedValue({
      items: [
        {
          message: makeMessage("m-9", "c-2", 7, "值班 交接记录"),
          conversation: {
            id: "c-2",
            workspaceId: "ws-2",
            name: "值班小组",
            type: "group",
          },
          workspaceName: "运维工作空间",
        },
      ],
    });

    await renderUnifiedSearch({ initialSource: "all", onSelect });
    const input = host.querySelector<HTMLInputElement>(
      '.quick-switcher-input input[type="search"]',
    )!;
    await act(async () => {
      setInputValue(input, "值班");
    });
    await flush(300);

    // Both "私信与小组" and "消息" source groups render beneath the same search input!
    const headers = Array.from(
      host.querySelectorAll(".quick-switcher-group-header"),
    ).map((el) => el.textContent?.trim());
    expect(headers).toEqual(["私信与小组", "消息"]);
    expect(globalSpy).toHaveBeenCalledWith(
      { q: "值班", limit: 20 },
      expect.any(AbortSignal),
    );

    // Clicking "会话与页面" hides message group
    const chips = Array.from(
      host.querySelectorAll<HTMLButtonElement>(".unified-search-chip"),
    );
    await act(async () => {
      chips.find((c) => c.textContent?.trim() === "会话与页面")!.click();
    });
    expect(host.querySelectorAll(".global-search-card")).toHaveLength(0);
    expect(host.querySelectorAll(".quick-switcher-option")).toHaveLength(1);

    // Clicking "文件" immediately triggers hasFiles=true search even with empty query
    await act(async () => {
      setInputValue(input, "");
    });
    await act(async () => {
      chips.find((c) => c.textContent?.trim() === "文件")!.click();
    });
    await flush(50);
    expect(globalSpy).toHaveBeenLastCalledWith(
      { hasFiles: true, limit: 20 },
      expect.any(AbortSignal),
    );
  });

  it("prioritizes current conversation scope pill, drops non-matching local edits, and widens when scope pill is removed", async () => {
    const onLocate = vi.fn();
    const serverHit = makeMessage("m-20", "c-1", 11, "检查 审批流程 变更");
    const searchSpy = vi.spyOn(api, "searchGlobalMessages").mockResolvedValue({
      items: [
        {
          message: serverHit,
          conversation: {
            id: "c-1",
            workspaceId: "ws-1",
            name: "general",
            type: "channel",
          },
          workspaceName: "研发工作空间",
        },
      ],
    });

    await renderUnifiedSearch({
      initialSource: "all",
      initialWorkspaceId: "ws-1",
      initialConversationId: "c-1",
      onLocate,
    });

    const scopePill = host.querySelector<HTMLButtonElement>(
      ".unified-search-scope-pill",
    )!;
    expect(scopePill).not.toBeNull();
    expect(scopePill.textContent).toContain("对话：general");

    const input = host.querySelector<HTMLInputElement>('input[type="search"]')!;
    await act(async () => {
      setInputValue(input, "审批流程");
    });
    await flush(300);

    expect(searchSpy).toHaveBeenLastCalledWith(
      { q: "审批流程", workspaceId: "ws-1", conversationId: "c-1", limit: 20 },
      expect.any(AbortSignal),
    );
    expect(host.querySelectorAll(".global-search-card")).toHaveLength(1);
    expect(
      host.querySelector(".quick-switcher-group-header")?.textContent,
    ).toContain("当前对话消息 · general");

    // Clicking result uses fast-path onLocate for current conversation
    await act(async () => {
      host.querySelector<HTMLElement>(".global-search-card")!.click();
    });
    expect(onLocate).toHaveBeenCalledWith("m-20");

    // Local sync edit removing the matched term drops the stale hit
    await act(async () => {
      chatStore.merge([
        {
          ...serverHit,
          body: "已修改为无关内容",
          editedAt: "2026-11-24T09:10:00Z",
        },
      ]);
    });
    expect(host.querySelectorAll(".global-search-card")).toHaveLength(0);

    // Removing the scope pill widens search to all conversations/workspaces
    await act(async () => {
      scopePill.click();
    });
    await flush(300);
    expect(host.querySelector(".unified-search-scope-pill")).toBeNull();
    expect(searchSpy).toHaveBeenLastCalledWith(
      { q: "审批流程", limit: 20 },
      expect.any(AbortSignal),
    );
  });

  it("handles empty-page pagination, final conversation revocation, selected sender preservation, and local custom dates", async () => {
    const hitA: GlobalSearchItem = {
      message: makeMessage("m-a", "c-1", 10, "first-query hit"),
      conversation: {
        id: "c-1",
        workspaceId: "ws-1",
        name: "general",
        type: "channel",
      },
      workspaceName: "研发工作空间",
    };
    const hitB: GlobalSearchItem = {
      message: makeMessage("m-b", "c-1", 9, "first-query page2"),
      conversation: {
        id: "c-1",
        workspaceId: "ws-1",
        name: "general",
        type: "channel",
      },
      workspaceName: "研发工作空间",
    };

    const searchSpy = vi
      .spyOn(api, "searchGlobalMessages")
      .mockImplementation(async (options) => {
        if (options?.cursor === "next-page") {
          return { items: [hitB] };
        }
        return { items: [hitA], cursor: "next-page" };
      });

    await renderUnifiedSearch({ initialSource: "messages" });
    const searchInput = host.querySelector<HTMLInputElement>(
      '.quick-switcher-input input[type="search"]',
    )!;
    await act(async () => {
      setInputValue(searchInput, "first-query");
    });
    await flush(300);
    expect(host.querySelectorAll(".global-search-card")).toHaveLength(1);

    // 1) Retracting every hit on page 1 while cursor exists keeps "加载更多" visible and loads page 2!
    await act(async () => {
      chatStore.merge([
        { ...hitA.message, body: "", retractedAt: "2026-11-24T09:30:00Z" },
      ]);
    });
    expect(host.querySelectorAll(".global-search-card")).toHaveLength(0);
    const loadMoreBtn = host.querySelector<HTMLButtonElement>(".global-search-more");
    expect(loadMoreBtn).not.toBeNull();
    await act(async () => {
      loadMoreBtn!.click();
      await Promise.resolve();
    });
    expect(searchSpy).toHaveBeenLastCalledWith(
      { q: "first-query", cursor: "next-page", limit: 20 },
      expect.any(AbortSignal),
    );
    expect(host.querySelectorAll(".global-search-card")).toHaveLength(1);

    // 2) Authoritative empty conversation list after final membership revocation hides all hits!
    await act(async () => {
      chatStore.replaceConversations([]);
    });
    expect(host.querySelectorAll(".global-search-card")).toHaveLength(0);

    // 3) Selected sender stays represented in searchable sender picker when filter narrows options, and clears on workspace switch.
    const senderTrigger = host.querySelector<HTMLButtonElement>(
      "#global-search-sender-select",
    )!;
    await act(async () => {
      senderTrigger.click();
    });
    const peerOption = Array.from(
      host.querySelectorAll<HTMLButtonElement>(".search-sender-option"),
    ).find((opt) => opt.textContent?.includes("陈工"))!;
    expect(peerOption).toBeDefined();
    await act(async () => {
      peerOption.click();
    });
    expect(senderTrigger.textContent).toContain("陈工");

    await act(async () => {
      senderTrigger.click();
    });
    const senderFilterInput = host.querySelector<HTMLInputElement>(
      ".search-sender-filter-input",
    )!;
    await act(async () => {
      setInputValue(senderFilterInput, "不存在的姓名");
    });
    expect(senderTrigger.textContent).toContain("陈工");
    expect(
      Array.from(
        host.querySelectorAll<HTMLButtonElement>(".search-sender-option"),
      ).some(
        (opt) =>
          opt.getAttribute("aria-selected") === "true" &&
          opt.textContent?.includes("陈工"),
      ),
    ).toBe(true);

    const wsSelect = host.querySelector<HTMLSelectElement>(
      'select[aria-label="按工作空间筛选"]',
    )!;
    await act(async () => {
      setInputValue(wsSelect, "ws-2");
    });
    expect(senderTrigger.textContent).toContain("全部成员");

    // 4) Custom date boundaries use local calendar-day start/end rather than hardcoded UTC.
    const dateSelect = host.querySelector<HTMLSelectElement>(
      'select[aria-label="按时间范围筛选"]',
    )!;
    await act(async () => {
      setInputValue(dateSelect, "custom");
    });
    await act(async () => {
      setInputValue(
        host.querySelector<HTMLInputElement>('input[aria-label="起始日期"]')!,
        "2026-11-24",
      );
    });
    await act(async () => {
      setInputValue(
        host.querySelector<HTMLInputElement>('input[aria-label="结束日期"]')!,
        "2026-11-24",
      );
    });
    await flush(300);
    expect(searchSpy).toHaveBeenLastCalledWith(
      expect.objectContaining({
        after: new Date(2026, 10, 24, 0, 0, 0, 0).toISOString(),
        before: new Date(2026, 10, 24, 23, 59, 59, 999).toISOString(),
      }),
      expect.any(AbortSignal),
    );
  });

  it("supports fileType filter, freezes 7d window across loadMore, supports custom time-of-day, and filters conversation-scoped search via global search", async () => {
    const docHit: GlobalSearchItem = {
      message: makeMessage("m-doc-1", "c-1", 15, "架构方案文档", {
        attachments: [
          {
            id: "att-doc",
            filename: "arch.docx",
            mediaType: "application/zip",
            sizeBytes: 4096,
            sha256: "h-doc",
          },
        ],
      }),
      conversation: {
        id: "c-1",
        workspaceId: "ws-1",
        name: "general",
        type: "channel",
      },
      workspaceName: "研发工作空间",
    };
    const docHit2: GlobalSearchItem = {
      message: makeMessage("m-doc-2", "c-1", 14, "旧方案文档"),
      conversation: {
        id: "c-1",
        workspaceId: "ws-1",
        name: "general",
        type: "channel",
      },
      workspaceName: "研发工作空间",
    };

    const searchSpy = vi
      .spyOn(api, "searchGlobalMessages")
      .mockImplementation(async (options) => {
        if (options?.cursor === "c-next") return { items: [docHit2] };
        return { items: [docHit], cursor: "c-next" };
      });

    await renderUnifiedSearch({ initialSource: "messages" });
    const dateSelect = host.querySelector<HTMLSelectElement>(
      'select[aria-label="按时间范围筛选"]',
    )!;
    await act(async () => {
      setInputValue(dateSelect, "7d");
    });
    await flush(50);

    const initialAfter = searchSpy.mock.calls[0]?.[0]?.after;
    expect(initialAfter).toBeTruthy();

    // Advance clock by 5 minutes before loadMore -> frozen after timestamp must NOT drift!
    vi.advanceTimersByTime(5 * 60 * 1000);
    await act(async () => {
      host.querySelector<HTMLButtonElement>(".global-search-more")!.click();
      await Promise.resolve();
    });
    expect(searchSpy).toHaveBeenLastCalledWith(
      expect.objectContaining({
        after: initialAfter,
        cursor: "c-next",
      }),
      expect.any(AbortSignal),
    );

    // Select attachment type = document
    const fileTypeSelect = host.querySelector<HTMLSelectElement>(
      'select[aria-label="按附件类型筛选"]',
    )!;
    await act(async () => {
      setInputValue(fileTypeSelect, "document");
    });
    await flush(50);
    expect(searchSpy).toHaveBeenLastCalledWith(
      expect.objectContaining({ fileType: "document" }),
      expect.any(AbortSignal),
    );

    // Switch to custom date + time-of-day
    await act(async () => {
      setInputValue(dateSelect, "custom");
    });
    await act(async () => {
      setInputValue(
        host.querySelector<HTMLInputElement>('input[aria-label="起始日期"]')!,
        "2026-11-24",
      );
    });
    await act(async () => {
      setInputValue(
        host.querySelector<HTMLInputElement>('input[aria-label="结束日期"]')!,
        "2026-11-24",
      );
    });
    await act(async () => {
      setInputValue(
        host.querySelector<HTMLInputElement>('input[aria-label="起始时间"]')!,
        "09:30",
      );
    });
    await act(async () => {
      setInputValue(
        host.querySelector<HTMLInputElement>('input[aria-label="结束时间"]')!,
        "18:15",
      );
    });
    await flush(50);
    expect(searchSpy).toHaveBeenLastCalledWith(
      expect.objectContaining({
        after: new Date(2026, 10, 24, 9, 30, 0, 0).toISOString(),
        before: new Date(2026, 10, 24, 18, 15, 59, 999).toISOString(),
      }),
      expect.any(AbortSignal),
    );

    // Sender popover ArrowDown moves focus from search input into listbox options
    const senderTrigger = host.querySelector<HTMLButtonElement>(
      "#global-search-sender-select",
    )!;
    await act(async () => {
      senderTrigger.click();
    });
    const senderSearch = host.querySelector<HTMLInputElement>(
      ".search-sender-filter-input",
    )!;
    await act(async () => {
      senderSearch.dispatchEvent(
        new KeyboardEvent("keydown", { key: "ArrowDown", bubbles: true }),
      );
    });
    expect(document.activeElement?.className).toContain("search-sender-option");

    // Conversation-scoped unified search routes fileType filter through searchGlobalMessages
    await renderUnifiedSearch({
      modalKey: "conv-scoped",
      initialSource: "messages",
      initialWorkspaceId: "ws-1",
      initialConversationId: "c-1",
    });
    const convFileType = host.querySelector<HTMLSelectElement>(
      '.global-search-filters select[aria-label="按附件类型筛选"]',
    )!;
    await act(async () => {
      setInputValue(convFileType, "document");
    });
    await flush(50);
    expect(searchSpy).toHaveBeenLastCalledWith(
      expect.objectContaining({
        conversationId: "c-1",
        fileType: "document",
      }),
      expect.any(AbortSignal),
    );
    expect(host.textContent).toContain("arch.docx");
  });
});
