// @vitest-environment jsdom
import { act } from "react";
import { createRoot } from "react-dom/client";
import type { Root } from "react-dom/client";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { api, TeamieClient } from "@teamie/api-client";
import type {
  Conversation,
  GlobalSearchPage,
  Member,
  Message,
  Workspace,
} from "@teamie/api-client";
import { QuickSwitcher } from "./quick-switcher";
import { chatStore } from "./store";

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT =
  true;

const workspace: Workspace = {
  id: "ws-1",
  name: "Teamie 研发空间",
  createdBy: "u-1",
  createdAt: "2026-10-18T00:00:00Z",
};

const channelConv: Conversation = {
  id: "c-chan",
  workspaceId: "ws-1",
  type: "channel",
  name: "架构讨论",
  memberIds: ["u-1", "u-2"],
  lastSeq: 50,
  readSeq: 10,
  updatedAt: "2026-10-18T10:00:00Z",
};

const groupConv: Conversation = {
  id: "c-group",
  workspaceId: "ws-1",
  type: "group",
  name: "前端攻坚组",
  memberIds: ["u-1", "u-2"],
  lastSeq: 30,
  readSeq: 5,
  updatedAt: "2026-10-18T11:00:00Z",
};

const members: Member[] = [
  { userId: "u-1", displayName: "林舟", role: "owner", kind: "human" },
  { userId: "u-2", displayName: "陈工", role: "member", kind: "human" },
];

const makeMsg = (
  id: string,
  conversationId: string,
  seq: number,
  body: string,
  extra: Partial<Message> = {},
): Message => ({
  id,
  clientMessageId: `client-${id}`,
  conversationId,
  senderId: "u-2",
  senderName: "陈工",
  senderKind: "human",
  seq,
  body,
  createdAt: "2026-10-18T12:00:00Z",
  ...extra,
});

const toHit = (message: Message, conv: Conversation) => ({
  message,
  conversation: {
    id: conv.id,
    workspaceId: conv.workspaceId,
    name: conv.name,
    type: conv.type,
  },
  workspaceName: workspace.name,
});

describe("PR-8 unified message search in QuickSwitcher and API client", () => {
  let host: HTMLDivElement;
  let root: Root;
  let queryClient: QueryClient;
  const onSelect = vi.fn();
  const onClose = vi.fn();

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
    chatStore.begin("u-1");
    chatStore.replaceConversations([channelConv, groupConv]);
    vi.spyOn(api, "members").mockResolvedValue({ members });
    vi.spyOn(api, "workspaceAgents").mockResolvedValue({ agents: [] });
    vi.spyOn(api, "read").mockResolvedValue({ readSeq: 50 });
    onSelect.mockClear();
    onClose.mockClear();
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

  async function renderSwitcher(initialWorkspaceId = "") {
    await act(async () => {
      root.render(
        <QueryClientProvider client={queryClient}>
          <QuickSwitcher
            workspaces={[workspace]}
            conversations={[channelConv, groupConv]}
            currentWorkspaceId="ws-1"
            initialWorkspaceId={initialWorkspaceId}
            members={members}
            userId="u-1"
            recentConversationIds={["c-chan"]}
            onSelect={onSelect}
            onClose={onClose}
          />
        </QueryClientProvider>,
      );
    });
  }

  async function selectSource(label: string) {
    const chip = Array.from(
      host.querySelectorAll<HTMLButtonElement>(".unified-search-chip"),
    ).find((b) => b.textContent?.trim() === label)!;
    await act(async () => {
      chip.click();
    });
  }

  async function typeQuery(value: string) {
    await act(async () => {
      const input = host.querySelector<HTMLInputElement>(
        'input[type="search"]',
      )!;
      Object.getOwnPropertyDescriptor(
        HTMLInputElement.prototype,
        "value",
      )!.set!.call(input, value);
      input.dispatchEvent(new Event("input", { bubbles: true }));
    });
  }

  async function tick(ms = 300) {
    await act(async () => {
      await vi.advanceTimersByTimeAsync(ms);
    });
  }

  it("calls GET /api/v1/workspaces/:id/messages/search with encoded parameters", async () => {
    const fetchSpy = vi.spyOn(globalThis, "fetch").mockResolvedValue(
      new Response(JSON.stringify({ items: [], cursor: "next-1" }), {
        status: 200,
        headers: { "Content-Type": "application/json" },
      }),
    );
    const client = new TeamieClient();
    client.csrfToken = "csrf-tok";
    const controller = new AbortController();
    const res = await client.searchWorkspaceMessages(
      "ws/1",
      { q: "alpha 10%", cursor: "cur-0", limit: 20 },
      controller.signal,
    );
    expect(res.cursor).toBe("next-1");
    expect(fetchSpy).toHaveBeenCalledTimes(1);
    const [url, init] = fetchSpy.mock.calls[0];
    expect(url).toBe(
      "/api/v1/workspaces/ws%2F1/messages/search?q=alpha+10%25&cursor=cur-0&limit=20",
    );
    expect(init?.signal).toBe(controller.signal);
  });

  it("lists federated and message results, highlights literal matches safely, supports cursor pagination, and navigates via ?message=", async () => {
    const m1 = makeMsg(
      "m-1",
      "c-chan",
      25,
      "部署 Alpha 10%_ <script>alert(1)</script>",
    );
    const m2 = makeMsg("m-2", "c-group", 18, "评审 alpha 方案通过", {
      senderKind: "agent",
      senderName: "架构助手",
    });
    const m3 = makeMsg("m-3", "c-chan", 12, "早期 alpha 讨论记录");

    const searchSpy = vi
      .spyOn(api, "searchGlobalMessages")
      .mockImplementation(async (options) => {
        if (options?.cursor === "cursor-page-2") {
          return { items: [toHit(m3, channelConv)] };
        }
        return {
          items: [toHit(m1, channelConv), toHit(m2, groupConv)],
          cursor: "cursor-page-2",
        };
      });

    await renderSwitcher("ws-1");
    await selectSource("消息");

    await typeQuery("  Alpha  ");
    await tick(300);

    expect(searchSpy).toHaveBeenCalledWith(
      { q: "Alpha", workspaceId: "ws-1", limit: 20 },
      expect.any(AbortSignal),
    );

    const cards = host.querySelectorAll(".global-search-card");
    expect(cards).toHaveLength(2);
    expect(cards[0].textContent).toContain("架构讨论");
    expect(cards[1].textContent).toContain("前端攻坚组");

    // Highlighted literal matches without injecting <script>
    const marks = Array.from(host.querySelectorAll("mark")).map(
      (el) => el.textContent,
    );
    expect(marks).toEqual(["Alpha", "alpha"]);
    expect(host.querySelector("script")).toBeNull();
    expect(host.textContent).toContain("<script>alert(1)</script>");

    // Load more via cursor pagination appends m3
    const moreBtn = host.querySelector<HTMLButtonElement>(".global-search-more")!;
    expect(moreBtn).not.toBeNull();
    await act(async () => {
      moreBtn.click();
    });
    expect(searchSpy).toHaveBeenLastCalledWith(
      { q: "Alpha", workspaceId: "ws-1", cursor: "cursor-page-2", limit: 20 },
      expect.any(AbortSignal),
    );
    expect(host.querySelectorAll('[role="option"]')).toHaveLength(3);

    // Navigating via keyboard ArrowDown + ArrowDown + Enter selects m-3
    const input = host.querySelector<HTMLInputElement>('input[type="search"]')!;
    await act(async () => {
      input.dispatchEvent(
        new KeyboardEvent("keydown", { key: "ArrowDown", bubbles: true }),
      );
    });
    await act(async () => {
      input.dispatchEvent(
        new KeyboardEvent("keydown", { key: "ArrowDown", bubbles: true }),
      );
    });
    await act(async () => {
      input.dispatchEvent(
        new KeyboardEvent("keydown", { key: "Enter", bubbles: true }),
      );
    });
    expect(onSelect).toHaveBeenCalledWith("/app/w/ws-1/c/c-chan?message=m-3");
    expect(api.read).not.toHaveBeenCalled();
    expect(chatStore.getSnapshot().messages["c-chan"]).toBeUndefined();
  });

  it("reconciles live sync edits/retractions and aborts stale requests on query change", async () => {
    let resolveFirst!: (page: GlobalSearchPage) => void;
    const firstPromise = new Promise<GlobalSearchPage>((r) => {
      resolveFirst = r;
    });
    const m1 = makeMsg("m-1", "c-chan", 25, "包含关键字 beta 的原消息");
    const m2 = makeMsg("m-2", "c-chan", 26, "另一条 beta 消息");

    const signals: AbortSignal[] = [];
    vi.spyOn(api, "searchGlobalMessages")
      .mockImplementationOnce((_opts, signal) => {
        if (signal) signals.push(signal);
        return firstPromise;
      })
      .mockImplementationOnce(async (_opts, signal) => {
        if (signal) signals.push(signal);
        return {
          items: [toHit(m1, channelConv), toHit(m2, channelConv)],
        };
      });

    await renderSwitcher("ws-1");
    await selectSource("消息");

    await typeQuery("stale");
    await tick(300);
    expect(signals).toHaveLength(1);

    // Changing query aborts the in-flight request
    await typeQuery("beta");
    expect(signals[0].aborted).toBe(true);
    await tick(300);

    // Resolving the aborted first request is ignored
    await act(async () => {
      resolveFirst({
        items: [toHit(makeMsg("m-stale", "c-chan", 1, "stale 结果"), channelConv)],
      });
    });
    expect(host.textContent).not.toContain("stale 结果");
    expect(host.querySelectorAll('[role="option"]')).toHaveLength(2);

    // Live sync retracts m-1 and edits m-2 -> m-1 is removed and m-2 updates immediately
    await act(async () => {
      chatStore.merge([
        {
          ...m1,
          body: "",
          retractedAt: "2026-10-18T12:05:00Z",
        },
        {
          ...m2,
          body: "已编辑的 beta 最新内容",
          editedAt: "2026-10-18T12:06:00Z",
        },
      ]);
    });

    const options = host.querySelectorAll('[role="option"]');
    expect(options).toHaveLength(1);
    expect(options[0].textContent).toContain("已编辑的 beta 最新内容");
  });

  it("keeps pagination available when reconciliation empties a page, preserves loaded results on load-more error, and avoids locale-dependent false negatives", async () => {
    const mRetracted = makeMsg("m-ret", "c-chan", 30, "INPUT 规划");
    const mOlder = makeMsg("m-old", "c-chan", 15, "INPUT 历史定稿");

    chatStore.merge([
      {
        ...mRetracted,
        body: "",
        retractedAt: "2026-10-18T12:10:00Z",
      },
    ]);

    const origToLocaleLower = String.prototype.toLocaleLowerCase;
    vi.spyOn(String.prototype, "toLocaleLowerCase").mockImplementation(
      function (this: string) {
        return origToLocaleLower.call(this).replace(/i/g, "ı");
      },
    );

    let call = 0;
    vi.spyOn(api, "searchGlobalMessages").mockImplementation(async (opts) => {
      call += 1;
      if (!opts?.cursor) {
        return {
          items: [toHit(mRetracted, channelConv)],
          cursor: "cursor-after-empty-page",
        };
      }
      if (call === 2) {
        throw new Error("分页服务暂时不可用");
      }
      return {
        items: [toHit(mOlder, channelConv)],
        cursor: "cursor-page-3",
      };
    });

    await renderSwitcher("ws-1");
    await selectSource("消息");

    await typeQuery("input");
    await tick(300);

    const moreBtn = host.querySelector<HTMLButtonElement>(".global-search-more")!;
    expect(moreBtn).not.toBeNull();
    expect(moreBtn.textContent).toContain("加载更多");

    await act(async () => {
      moreBtn.click();
    });
    expect(host.textContent).toContain("请求失败，请稍后重试。");
    expect(host.querySelector(".global-search-more")).not.toBeNull();

    await act(async () => {
      host.querySelector<HTMLButtonElement>(".global-search-more")!.click();
    });
    expect(host.querySelectorAll('[role="option"]')).toHaveLength(1);
    expect(host.textContent).toContain("INPUT 历史定稿");
  });

  it("renders forwarded snapshot matches in QuickSwitcher, preserves snapshot-matched forwards across comment edits, and drops non-matching edits or retractions", async () => {
    const commentlessForward = makeMsg("m-fwd-empty", "c-chan", 40, "", {
      forwarded: {
        sourceConversationId: "c-private",
        sourceMessageId: "src-1",
        senderId: "u-1",
        senderName: "林舟",
        senderKind: "human",
        createdAt: "2026-10-18T09:00:00Z",
        body: "归档 Gamma 规范 <img src=x onerror=alert(1)>",
      },
    });
    const commentedSnapshotForward = makeMsg(
      "m-fwd-comment",
      "c-chan",
      41,
      "请大家查阅",
      {
        forwarded: {
          sourceConversationId: "c-private",
          sourceMessageId: "src-2",
          senderId: "u-1",
          senderName: "林舟",
          senderKind: "human",
          createdAt: "2026-10-18T09:30:00Z",
          body: "Gamma 核心决议草案",
        },
      },
    );
    const commentOnlyForward = makeMsg(
      "m-fwd-only-comment",
      "c-group",
      42,
      "跟进 gamma 排期",
      {
        forwarded: {
          sourceConversationId: "c-private",
          sourceMessageId: "src-3",
          senderId: "u-1",
          senderName: "林舟",
          senderKind: "human",
          createdAt: "2026-10-18T09:45:00Z",
          body: "原始背景不含关键词",
        },
      },
    );

    vi.spyOn(api, "searchGlobalMessages").mockResolvedValue({
      items: [
        toHit(commentOnlyForward, groupConv),
        toHit(commentedSnapshotForward, channelConv),
        toHit(commentlessForward, channelConv),
      ],
    });

    await renderSwitcher("ws-1");
    await selectSource("消息");

    await typeQuery("Gamma");
    await tick(300);

    const options = host.querySelectorAll('[role="option"]');
    expect(options).toHaveLength(3);
    expect(host.querySelector("img")).toBeNull();
    // Commentless forward renders forwarded snippet without an empty message body paragraph
    expect(options[2].querySelector(".global-search-snippet")).toBeNull();
    expect(options[2].querySelector(".global-search-forwarded")?.textContent).toContain(
      "转发自 林舟：归档 Gamma 规范 <img src=x onerror=alert(1)>",
    );
    // Commented snapshot forward renders both comment and forwarded snippet
    expect(options[1].textContent).toContain("请大家查阅");
    expect(options[1].textContent).toContain("转发自 林舟：Gamma 核心决议草案");
    expect(
      Array.from(host.querySelectorAll("mark")).map((m) => m.textContent),
    ).toEqual(["gamma", "Gamma", "Gamma"]);

    await act(async () => {
      chatStore.merge([
        {
          ...commentedSnapshotForward,
          body: "已补充评审意见",
          editedAt: "2026-10-18T12:10:00Z",
        },
        {
          ...commentOnlyForward,
          body: "跟进排期（已改）",
          editedAt: "2026-10-18T12:11:00Z",
        },
        {
          ...commentlessForward,
          body: "",
          forwarded: undefined,
          retractedAt: "2026-10-18T12:12:00Z",
        },
      ]);
    });

    const remaining = host.querySelectorAll('[role="option"]');
    expect(remaining).toHaveLength(1);
    expect(remaining[0].textContent).toContain("已补充评审意见");
    expect(remaining[0].textContent).toContain("转发自 林舟：Gamma 核心决议草案");

    await act(async () => {
      (remaining[0] as HTMLElement).click();
    });
    expect(onSelect).toHaveBeenCalledWith(
      "/app/w/ws-1/c/c-chan?message=m-fwd-comment",
    );
  });
});
