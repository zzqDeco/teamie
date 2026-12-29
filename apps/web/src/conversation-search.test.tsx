// @vitest-environment jsdom
import { act } from "react";
import { createRoot } from "react-dom/client";
import type { Root } from "react-dom/client";
import type { ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { api, ApiError } from "@teamie/api-client";
import type {
  Bootstrap,
  Conversation,
  GlobalSearchItem,
  GlobalSearchPage,
  Message,
  User,
} from "@teamie/api-client";
import { QuickSwitcher } from "./quick-switcher";
import { ConversationView } from "./messages";
import { chatStore } from "./store";

const user: User = {
  id: "human",
  email: "member@example.test",
  displayName: "林舟",
  kind: "human",
  platformRole: "user",
  createdAt: "2026-10-17T00:00:00Z",
};
const conversation: Conversation = {
  id: "channel",
  workspaceId: "workspace",
  name: "项目协作",
  type: "channel",
  memberIds: [user.id, "agent"],
  lastSeq: 90,
  readSeq: 90,
  updatedAt: user.createdAt,
};
const bootstrap: Bootstrap = {
  user,
  workspaces: [],
  conversations: [conversation],
  capabilities: {},
  flagsRevision: "fixture",
  syncCursor: "0",
};
const sendTyping = vi.fn();
vi.mock("./auth", () => ({ useAuth: () => ({ user }) }));
vi.mock("./chat", async (original) => ({
  ...(await original<typeof import("./chat")>()),
  useChat: () => ({
    data: bootstrap,
    syncError: "",
    sync: vi.fn(),
    sendTyping,
    typing: {},
  }),
}));
const message = (
  seq: number,
  body = "Needle 10%_ <img src=x onerror=alert(1)>",
  conversationId = "channel",
): Message => ({
  id: `message-${seq}`,
  clientMessageId: `client-${seq}`,
  conversationId,
  senderId: "agent",
  senderName: "小助手",
  senderKind: "agent",
  seq,
  body,
  createdAt: user.createdAt,
});
const fileMessage = (seq: number): Message => ({
  ...message(seq, "交付完成"),
  attachments: [
    {
      id: `report-${seq}`,
      filename: "Report 10%_.txt",
      mediaType: "text/plain",
      sha256: "fixture",
      sizeBytes: 3,
    },
    {
      id: `other-${seq}`,
      filename: "其他文件.pdf",
      mediaType: "application/pdf",
      sha256: "fixture",
      sizeBytes: 7,
    },
  ],
});
const toHit = (msg: Message, conv = conversation): GlobalSearchItem => ({
  message: msg,
  conversation: {
    id: conv.id,
    workspaceId: conv.workspaceId,
    name: conv.name,
    type: conv.type,
  },
  workspaceName: "工作空间",
});

let host: HTMLDivElement, root: Root;
const onClose = vi.fn(),
  onLocate = vi.fn(),
  onSelect = vi.fn();
const view = (id = "channel") => {
  const conv =
    id === conversation.id
      ? conversation
      : { ...conversation, id, name: `频道 ${id}` };
  return (
    <QuickSwitcher
      key={id}
      workspaces={[]}
      conversations={[conv]}
      currentWorkspaceId={conv.workspaceId}
      initialWorkspaceId={conv.workspaceId}
      initialConversationId={conv.id}
      members={[]}
      userId={user.id}
      recentConversationIds={[]}
      onSelect={onSelect}
      onClose={onClose}
      onLocate={onLocate}
    />
  );
};

async function render(node: ReactNode) {
  await act(async () => {
    root.render(node);
  });
}
async function tick(ms = 300) {
  await act(async () => {
    await vi.advanceTimersByTimeAsync(ms);
  });
}
async function type(value: string) {
  await act(async () => {
    const input = host.querySelector<HTMLInputElement>('input[type="search"]')!;
    Object.getOwnPropertyDescriptor(
      HTMLInputElement.prototype,
      "value",
    )!.set!.call(input, value);
    input.dispatchEvent(new Event("input", { bubbles: true }));
  });
}
async function click(selector: string) {
  await act(async () => {
    host.querySelector<HTMLElement>(selector)!.click();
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
const deferred = () => {
  let resolve!: (page: GlobalSearchPage) => void;
  const promise = new Promise<GlobalSearchPage>((done) => {
    resolve = done;
  });
  return { promise, resolve };
};

beforeEach(() => {
  vi.useFakeTimers();
  vi.stubGlobal("IS_REACT_ACT_ENVIRONMENT", true);
  vi.stubGlobal("matchMedia", () => ({ matches: false }));
  vi.stubGlobal(
    "ResizeObserver",
    class {
      observe() {}
      disconnect() {}
    },
  );
  vi.stubGlobal("requestAnimationFrame", (callback: FrameRequestCallback) =>
    setTimeout(() => callback(16), 16),
  );
  Object.defineProperty(HTMLElement.prototype, "scrollTo", {
    configurable: true,
    value: vi.fn(),
  });
  Object.defineProperty(HTMLElement.prototype, "scrollIntoView", {
    configurable: true,
    value: vi.fn(),
  });
  host = document.createElement("div");
  document.body.append(host);
  root = createRoot(host);
  bootstrap.conversations = [conversation];
  chatStore.begin(user.id);
  chatStore.replaceConversations([conversation]);
  vi.spyOn(api, "searchGlobalMessages").mockResolvedValue({
    items: [],
  });
  vi.spyOn(api, "messages").mockResolvedValue({
    messages: [message(90, "最新消息")],
    hasMore: true,
  });
  vi.spyOn(api, "read").mockResolvedValue({ readSeq: 90 });
  onClose.mockClear();
  onLocate.mockClear();
  onSelect.mockClear();
});

afterEach(async () => {
  await act(async () => root.unmount());
  host.remove();
  chatStore.clear();
  vi.useRealTimers();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

describe("conversation-scoped unified search", () => {
  it("searches literal text, highlights escaped content, and keeps result pages outside the timeline", async () => {
    vi.mocked(api.searchGlobalMessages).mockResolvedValue({
      items: [toHit(message(2))],
    });
    await render(view());
    await tick();
    expect(api.searchGlobalMessages).not.toHaveBeenCalled();
    expect(document.activeElement).toBe(host.querySelector("input"));
    await type("  10%_  ");
    await tick();
    expect(api.searchGlobalMessages).toHaveBeenCalledWith(
      { q: "10%_", conversationId: "channel", limit: 20 },
      expect.any(AbortSignal),
    );
    expect(host.querySelector("mark")?.textContent).toBe("10%_");
    expect(host.querySelector("img")).toBeNull();
    expect(host.textContent).toContain("<img src=x onerror=alert(1)>");
    expect(host.textContent).toContain("Agent");
    expect(chatStore.getSnapshot().messages.channel).toBeUndefined();
    await click(".global-search-card");
    expect(onLocate).toHaveBeenCalledWith("message-2");
    expect(api.read).not.toHaveBeenCalled();
  });

  it("browses files without a keyword, pages via cursor, searches filenames, and locates the source message", async () => {
    vi.mocked(api.searchGlobalMessages)
      .mockResolvedValueOnce({
        items: [toHit(fileMessage(65))],
        cursor: "cursor-65",
      })
      .mockResolvedValueOnce({
        items: [toHit(fileMessage(2))],
      });
    await render(view());
    await selectSource("文件");
    await tick();
    expect(api.searchGlobalMessages).toHaveBeenLastCalledWith(
      { conversationId: "channel", hasFiles: true, limit: 20 },
      expect.any(AbortSignal),
    );
    expect(host.querySelectorAll(".global-search-file-pill")).toHaveLength(2);
    await click(".global-search-more");
    expect(api.searchGlobalMessages).toHaveBeenLastCalledWith(
      {
        conversationId: "channel",
        hasFiles: true,
        cursor: "cursor-65",
        limit: 20,
      },
      expect.any(AbortSignal),
    );
    expect(host.querySelectorAll(".global-search-card")).toHaveLength(2);

    vi.mocked(api.searchGlobalMessages).mockResolvedValue({
      items: [toHit(fileMessage(2))],
    });
    await type("REPORT");
    await tick();
    expect(api.searchGlobalMessages).toHaveBeenLastCalledWith(
      { q: "REPORT", conversationId: "channel", hasFiles: true, limit: 20 },
      expect.any(AbortSignal),
    );
    expect(host.querySelector("mark")?.textContent).toBe("Report");
    await click(".global-search-card");
    expect(onLocate).toHaveBeenCalledWith("message-2");
  });

  it("removes edited and retracted matches using sync, including a retraction before a stale search response", async () => {
    const pending = deferred();
    vi.mocked(api.searchGlobalMessages).mockReturnValue(pending.promise);
    await render(view());
    await type("needle");
    await tick();
    await act(async () => {
      chatStore.merge([
        { ...message(2), retractedAt: "2026-10-17T00:01:00Z" },
      ]);
      pending.resolve({ items: [toHit(message(2)), toHit(message(3))] });
    });
    expect(host.querySelectorAll(".global-search-card")).toHaveLength(1);
    await act(async () => {
      chatStore.merge([
        {
          ...message(3, "已经改成其他内容"),
          editedAt: "2026-10-17T00:02:00Z",
        },
      ]);
    });
    expect(host.querySelectorAll(".global-search-card")).toHaveLength(0);
    expect(host.textContent).not.toContain("<img");
    expect(host.textContent).toContain("没有找到匹配的消息");
  });

  it("aborts old queries and ignores late results after query, source and conversation changes", async () => {
    const first = deferred();
    vi.mocked(api.searchGlobalMessages).mockReturnValueOnce(first.promise);
    await render(view());
    await type("old");
    await tick();
    const oldSignal = vi.mocked(api.searchGlobalMessages).mock.calls[0][1]!;
    vi.mocked(api.searchGlobalMessages).mockResolvedValue({
      items: [toHit(message(4, "new result"))],
    });
    await type("new");
    await tick();
    expect(oldSignal.aborted).toBe(true);
    await act(async () =>
      first.resolve({ items: [toHit(message(2, "old private result"))] }),
    );
    expect(host.textContent).toContain("new result");
    expect(host.textContent).not.toContain("old private result");

    const second = deferred();
    vi.mocked(api.searchGlobalMessages).mockReturnValueOnce(second.promise);
    await type("report");
    await tick();
    vi.mocked(api.searchGlobalMessages).mockResolvedValue({
      items: [toHit(fileMessage(5))],
    });
    await selectSource("文件");
    await tick();
    await act(async () =>
      second.resolve({ items: [toHit(message(2, "report private text"))] }),
    );
    expect(host.textContent).not.toContain("report private text");

    const third = deferred();
    vi.mocked(api.searchGlobalMessages).mockReturnValueOnce(third.promise);
    await type("late");
    await tick();
    await render(view("another-channel"));
    await act(async () =>
      third.resolve({
        items: [toHit(message(2, "late old conversation"))],
      }),
    );
    expect(host.textContent).not.toContain("late old conversation");
  });

  it("discards outstanding search and pagination across an account change or close", async () => {
    const pending = deferred();
    vi.mocked(api.searchGlobalMessages).mockReturnValueOnce(pending.promise);
    await render(view());
    await type("secret");
    await tick();
    vi.mocked(api.searchGlobalMessages).mockResolvedValue({ items: [] });
    await act(async () => {
      chatStore.begin("another-human");
      chatStore.replaceConversations([conversation]);
      pending.resolve({ items: [toHit(message(2, "secret old account"))] });
    });
    await tick();
    expect(host.textContent).not.toContain("secret old account");

    vi.mocked(api.searchGlobalMessages).mockResolvedValueOnce({
      items: [toHit(message(10, "secret new account"))],
      cursor: "next-1",
    });
    await type("secret2");
    await tick();
    const next = deferred();
    vi.mocked(api.searchGlobalMessages).mockReturnValueOnce(next.promise);
    await click(".global-search-more");
    const signal = vi.mocked(api.searchGlobalMessages).mock.calls.at(-1)![1]!;
    await render(<p>已关闭搜索</p>);
    expect(signal.aborted).toBe(true);
    await act(async () =>
      next.resolve({ items: [toHit(message(2, "secret late page"))] }),
    );
    expect(host.textContent).toBe("已关闭搜索");
  });

  it("handles authorization failures, retries and rejects overlong Unicode queries before sending", async () => {
    vi.mocked(api.searchGlobalMessages).mockRejectedValueOnce(
      new ApiError(404, "not_found", "Conversation not found"),
    );
    await render(view());
    await type("报告");
    await tick();
    expect(host.querySelector('[role="alert"]')?.textContent).toBe(
      "内容不存在或已无法访问。",
    );
    expect(host.querySelectorAll(".global-search-card")).toHaveLength(0);

    vi.mocked(api.searchGlobalMessages).mockResolvedValue({
      items: [toHit(message(2, "报告"))],
    });
    const retryBtn = Array.from(
      host.querySelectorAll<HTMLButtonElement>(".global-search-error button"),
    ).find((b) => b.textContent?.trim() === "重试")!;
    await act(async () => {
      retryBtn.click();
    });
    await tick();
    expect(host.querySelectorAll(".global-search-card")).toHaveLength(1);

    const count = vi.mocked(api.searchGlobalMessages).mock.calls.length;
    await type("😀".repeat(201));
    await tick();
    expect(host.textContent).toContain("关键词最多 200 个字符");
    expect(api.searchGlobalMessages).toHaveBeenCalledTimes(count);
  });

  it("locates an unloaded search result through ConversationView and restores focus after the dialog closes", async () => {
    const original = message(2, "old requested file");
    vi.mocked(api.searchGlobalMessages).mockResolvedValue({
      items: [toHit(original)],
    });
    const single = vi
      .spyOn(api, "message")
      .mockResolvedValue({ message: original });
    const around = vi
      .spyOn(api, "messagesAround")
      .mockResolvedValue({ messages: [original], hasMore: false });
    await render(
      <ConversationView
        conversation={conversation}
        members={[]}
        onMembers={vi.fn()}
        membersOpen={false}
        onMenu={vi.fn()}
      />,
    );
    await click('[aria-label="搜索会话"]');
    expect(host.querySelector(".unified-search-scope-pill")?.textContent).toContain(
      "项目协作",
    );
    await type("old");
    await tick();
    await click(".global-search-card");
    await tick(30);
    expect(host.querySelector('[role="dialog"]')).toBeNull();
    expect(single).toHaveBeenCalledWith("channel", original.id);
    expect(around).toHaveBeenCalledWith("channel", 2);
    expect(document.activeElement?.id).toBe("message-message-2");
    expect(chatStore.getSnapshot().messages.channel).toHaveLength(1);
    expect(api.read).not.toHaveBeenCalled();
  });

  it("pauses timeline read acknowledgements while unified search covers unread messages", async () => {
    const unread = { ...conversation, readSeq: 89 };
    bootstrap.conversations = [unread];
    chatStore.clear();
    chatStore.begin(user.id);
    chatStore.replaceConversations([unread]);
    await render(
      <ConversationView
        conversation={unread}
        members={[]}
        onMembers={vi.fn()}
        membersOpen={false}
        onMenu={vi.fn()}
      />,
    );
    await click('[aria-label="搜索会话"]');
    await tick(1100);
    expect(api.read).not.toHaveBeenCalled();
    await click('[aria-label="关闭弹窗"]');
    await tick(650);
    expect(api.read).toHaveBeenCalledWith("channel", 90);
  });

  it("lists, highlights, locates, and reconciles forwarded attachments and snapshot bodies", async () => {
    const forwardedFileMsg: Message = {
      ...message(70, ""),
      attachments: [],
      forwarded: {
        sourceConversationId: "inaccessible-private-conv",
        sourceMessageId: "source-msg-1",
        senderId: "other-user",
        senderName: "外部门同事",
        senderKind: "human",
        createdAt: "2026-10-16T08:00:00Z",
        body: "快照正文 SnapshotKey <script>alert(1)</script>",
        attachments: [
          {
            id: "copied-spec-70",
            filename: "Architecture Spec.pdf",
            mediaType: "application/pdf",
            sha256: "fixture-spec",
            sizeBytes: 1024,
          },
        ],
      },
    };
    const commentedSnapshotForward: Message = {
      ...message(50, "请大家评估这条方案"),
      forwarded: {
        sourceConversationId: "private-source-conv",
        sourceMessageId: "src-50",
        senderId: "u-author",
        senderName: "陈工",
        senderKind: "human",
        createdAt: "2026-10-16T10:00:00Z",
        body: "核心结论包含 snapshotkey 指标",
      },
    };
    const commentOnlyForward: Message = {
      ...message(60, "转发说明里提到 SnapshotKey"),
      forwarded: {
        sourceConversationId: "private-source-conv",
        sourceMessageId: "src-60",
        senderId: "u-author",
        senderName: "陈工",
        senderKind: "human",
        createdAt: "2026-10-16T11:00:00Z",
        body: "这段原消息不含搜索词",
      },
    };

    vi.mocked(api.searchGlobalMessages).mockResolvedValue({
      items: [
        toHit(forwardedFileMsg),
        toHit(commentOnlyForward),
        toHit(commentedSnapshotForward),
      ],
    });

    await render(view());
    await type("SnapshotKey");
    await tick();

    const cards = host.querySelectorAll<HTMLElement>(".global-search-card");
    expect(cards).toHaveLength(3);
    expect(host.querySelector("script")).toBeNull();
    expect(cards[0].textContent).toContain("Architecture Spec.pdf");
    expect(cards[0].textContent).toContain("<script>alert(1)</script>");
    expect(
      Array.from(host.querySelectorAll("mark")).map((el) => el.textContent),
    ).toEqual(["SnapshotKey", "SnapshotKey", "snapshotkey"]);

    await act(async () => {
      cards[0].click();
    });
    expect(onLocate).toHaveBeenCalledWith("message-70");

    // Live edits/retractions reconcile forwarded messages accurately
    await act(async () => {
      chatStore.merge([
        {
          ...commentOnlyForward,
          body: "已移除该词的转发说明",
          editedAt: "2026-10-17T00:02:00Z",
        },
        {
          ...commentedSnapshotForward,
          body: "更新后的转发留言",
          editedAt: "2026-10-17T00:02:30Z",
        },
        {
          ...forwardedFileMsg,
          body: "",
          forwarded: undefined,
          retractedAt: "2026-10-17T00:03:00Z",
        },
      ]);
    });
    expect(host.querySelectorAll(".global-search-card")).toHaveLength(1);
    expect(host.textContent).toContain("更新后的转发留言");
    expect(host.textContent).not.toContain("已移除该词的转发说明");
    expect(host.textContent).not.toContain("<script>alert(1)</script>");
  });
});

describe("unified search readability and keyboard", () => {
  it("shows a Markdown-free snippet centred on a match deep in a long message", async () => {
    const lines = Array.from(
      { length: 12 },
      (_, i) =>
        `第 ${i + 1} 行 **很长的** 说明文字，用来把命中词推到很后面。`,
    );
    lines.splice(9, 0, "这里有 [关键词](https://a.example) 出现");
    const first = message(5, lines.join("\n"));
    vi.mocked(api.searchGlobalMessages).mockResolvedValue({
      items: [toHit(first)],
    });
    await render(view());
    await type("关键词");
    await tick();
    const snippet = host.querySelector<HTMLElement>(".global-search-snippet")!;
    expect(snippet.querySelector("mark")?.textContent).toBe("关键词");
    expect(snippet.textContent).not.toContain("**");
    expect(snippet.textContent).not.toContain("](");
    expect(snippet.textContent!.startsWith("…")).toBe(true);
  });

  it("moves between results with ArrowUp/ArrowDown via aria-activedescendant and activates with Enter", async () => {
    vi.mocked(api.searchGlobalMessages).mockResolvedValue({
      items: [
        toHit(message(3, "needle three")),
        toHit(message(2, "needle two")),
        toHit(message(1, "needle one")),
      ],
    });
    await render(view());
    await type("needle");
    await tick();
    const input = host.querySelector<HTMLInputElement>('input[type="search"]')!;
    expect(input.getAttribute("aria-activedescendant")).toBe(
      "quick-switcher-opt-msg:message-3",
    );
    const key = async (k: string) =>
      act(async () => {
        input.dispatchEvent(new KeyboardEvent("keydown", { key: k, bubbles: true }));
      });
    await key("ArrowDown");
    expect(input.getAttribute("aria-activedescendant")).toBe(
      "quick-switcher-opt-msg:message-2",
    );
    await key("ArrowUp");
    expect(input.getAttribute("aria-activedescendant")).toBe(
      "quick-switcher-opt-msg:message-3",
    );
    await key("Enter");
    expect(onLocate).toHaveBeenCalledWith("message-3");
  });

  it("ignores Safari/CJK IME composition Enter and ArrowDown in the search input", async () => {
    vi.mocked(api.searchGlobalMessages).mockResolvedValue({
      items: [
        toHit(message(2, "规划方案")),
        toHit(message(1, "规划")),
      ],
    });
    await render(view());
    await type("规划");
    await tick();
    const input = host.querySelector<HTMLInputElement>('input[type="search"]')!;
    input.focus();
    const composingEnter = new KeyboardEvent("keydown", {
      key: "Enter",
      bubbles: true,
      cancelable: true,
      isComposing: true,
    });
    Object.defineProperty(composingEnter, "keyCode", { value: 229 });
    await act(async () => {
      input.dispatchEvent(composingEnter);
    });
    expect(onLocate).not.toHaveBeenCalled();

    const composingDown = new KeyboardEvent("keydown", {
      key: "ArrowDown",
      bubbles: true,
      cancelable: true,
      isComposing: true,
    });
    Object.defineProperty(composingDown, "keyCode", { value: 229 });
    await act(async () => {
      input.dispatchEvent(composingDown);
    });
    expect(input.getAttribute("aria-activedescendant")).toBe(
      "quick-switcher-opt-msg:message-2",
    );
  });
});
