// @vitest-environment jsdom
import { act } from "react";
import { createRoot } from "react-dom/client";
import type { Root } from "react-dom/client";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { api, ApiError } from "@teamie/api-client";
import type {
  Conversation,
  ForwardedBundlePage,
  ForwardedBundleSummary,
  Member,
  Message,
} from "@teamie/api-client";
import { chatStore, reconcileMessages } from "./store";
import { MultiSelectBar } from "./chat/multi-select-bar";
import { BatchForwardModal } from "./chat/batch-forward-modal";
import { ForwardedBundleCard } from "./chat/forwarded-bundle-card";
import { useMessageSelection } from "./chat/use-message-selection";
import { QuickSwitcher } from "./quick-switcher";

vi.mock("./chat", async (original) => ({
  ...(await original<typeof import("./chat")>()),
  useChat: () => ({
    data: { conversations: [srcConv, dstConv], capabilities: {} },
    syncError: "",
    sync: vi.fn(),
    sendTyping: vi.fn(),
    typing: {},
  }),
}));

const makeMessage = (seq: number, overrides: Partial<Message> = {}): Message => ({
  id: `m-${seq}`,
  conversationId: "c-src",
  senderId: "u-1",
  senderName: "Alice",
  senderKind: "human",
  clientMessageId: `cm-${seq}`,
  seq,
  body: `Message #${seq}`,
  createdAt: `2026-12-15T10:00:${String(seq % 60).padStart(2, "0")}Z`,
  ...overrides,
});

const srcConv: Conversation = {
  id: "c-src",
  workspaceId: "ws-1",
  type: "group",
  name: "研发组",
  memberIds: ["u-1", "u-2"],
  lastSeq: 30,
  readSeq: 30,
  updatedAt: "2026-12-15T10:00:00Z",
  canManageMembers: true,
  notificationLevel: "all",
};

const dstConv: Conversation = {
  id: "c-dst",
  workspaceId: "ws-1",
  type: "channel",
  name: "general",
  memberIds: ["u-1", "u-2"],
  lastSeq: 5,
  readSeq: 5,
  updatedAt: "2026-12-15T10:05:00Z",
  canManageMembers: false,
  notificationLevel: "all",
};

const members: Member[] = [
  { userId: "u-1", displayName: "Alice", kind: "human", role: "owner" },
  { userId: "u-2", displayName: "Bob", kind: "human", role: "member" },
];

describe("PR 3 multi-select, merged/batch forward, and batch save", () => {
  let host: HTMLDivElement;
  let root: Root;

  beforeEach(() => {
    (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
    vi.restoreAllMocks();
    chatStore.clear();
    chatStore.begin("u-1");
    chatStore.replaceConversations([srcConv, dstConv]);
    host = document.createElement("div");
    document.body.appendChild(host);
    root = createRoot(host);
  });

  afterEach(async () => {
    await act(async () => {
      root.unmount();
    });
    host.remove();
    document.body.innerHTML = "";
  });

  it("clears forwardedBundle when a merged-forward message is retracted", () => {
    const bundle: ForwardedBundleSummary = {
      title: "研发组 的聊天记录",
      sourceConversationId: "c-src",
      sourceConversationType: "group",
      itemCount: 3,
      preview: [{ senderName: "Alice", senderKind: "human", preview: "hello" }],
    };
    const original = makeMessage(1, { body: "", forwardedBundle: bundle });
    const retracted = makeMessage(1, {
      body: "",
      retractedAt: "2026-12-15T10:02:00Z",
      forwardedBundle: bundle,
    });
    const reconciled = reconcileMessages([original], [retracted]);
    expect(reconciled[0].retractedAt).toBe("2026-12-15T10:02:00Z");
    expect(reconciled[0].forwardedBundle).toBeUndefined();
  });

  it("enforces the 20-message cap for individual forward in MultiSelectBar and updates store on batch save", async () => {
    const selected21 = Array.from({ length: 21 }, (_, idx) => makeMessage(idx + 1));
    const batchSaveSpy = vi.spyOn(api, "batchSaveMessages").mockResolvedValue({
      saved: [
        { conversationId: "c-src", messageId: "m-1", savedAt: "2026-12-15T11:00:00Z" },
        { conversationId: "c-src", messageId: "m-2", savedAt: "2026-12-15T11:00:00Z" },
      ],
      savedCount: 2,
      skippedCount: 19,
    });
    const onCancel = vi.fn();

    await act(async () => {
      root.render(
        <MultiSelectBar
          conversationId="c-src"
          selectedMessages={selected21}
          canForward
          canSave
          onForwardMerged={vi.fn()}
          onForwardIndividual={vi.fn()}
          onClear={vi.fn()}
          onCancel={onCancel}
        />,
      );
    });

    expect(host.textContent).toContain("已选 21 / 500 条");
    expect(host.textContent).toContain("超过 20 条请使用合并转发");
    const buttons = Array.from(host.querySelectorAll("button"));
    const mergedBtn = buttons.find((b) => b.textContent?.includes("合并转发"))!;
    const indivBtn = buttons.find((b) => b.textContent?.includes("逐条转发"))!;
    const saveBtn = buttons.find((b) => b.textContent?.includes("批量收藏"))!;
    expect(mergedBtn.disabled).toBe(false);
    expect(indivBtn.disabled).toBe(true);

    await act(async () => {
      saveBtn.click();
    });

    expect(batchSaveSpy).toHaveBeenCalledWith(
      "c-src",
      selected21.map((m) => m.id),
    );
    expect(chatStore.getSnapshot().savedByConversation["c-src"]).toContain("m-1");
    expect(chatStore.getSnapshot().savedByConversation["c-src"]).toContain("m-2");
    expect(onCancel).toHaveBeenCalled();
  });

  it("submits merged forward with forwardBatchOf and supports sequential individual forward with partial-failure retry", async () => {
    const msgs = [makeMessage(1), makeMessage(2)];
    const sendSpy = vi.spyOn(api, "send").mockResolvedValue({
      message: makeMessage(10, {
        id: "m-bundle",
        conversationId: "c-dst",
        forwardedBundle: {
          title: "研发组 的聊天记录",
          sourceConversationId: "c-src",
          sourceConversationType: "group",
          itemCount: 2,
          preview: [{ senderName: "Alice", senderKind: "human", preview: "Message #1" }],
        },
      }),
    });
    const onComplete = vi.fn();

    await act(async () => {
      root.render(
        <BatchForwardModal
          initialMode="merged"
          messages={msgs}
          currentConversation={srcConv}
          conversations={[srcConv, dstConv]}
          members={members}
          userId="u-1"
          mentionsEnabled={false}
          onClose={vi.fn()}
          onComplete={onComplete}
        />,
      );
    });

    const targetBtn = host.querySelector<HTMLButtonElement>('button[data-conversation-id="c-dst"]')!;
    await act(async () => {
      targetBtn.click();
    });
    const submitBtn = Array.from(host.querySelectorAll("button")).find((b) =>
      b.textContent?.includes("确认合并转发"),
    )!;
    await act(async () => {
      submitBtn.click();
    });

    expect(sendSpy).toHaveBeenCalledWith(
      "c-dst",
      expect.objectContaining({
        forwardBatchOf: { conversationId: "c-src", messageIds: ["m-1", "m-2"] },
      }),
    );
    expect(onComplete).toHaveBeenCalledTimes(1);

    // Individual mode: fails on 2nd message, retry skips already-sent 1st message.
    sendSpy.mockReset();
    sendSpy
      .mockResolvedValueOnce({ message: makeMessage(11, { id: "m-ind-1", conversationId: "c-dst" }) })
      .mockRejectedValueOnce(new ApiError(500, "internal", "boom"))
      .mockResolvedValueOnce({ message: makeMessage(12, { id: "m-ind-2", conversationId: "c-dst" }) });

    const onComplete2 = vi.fn();
    await act(async () => {
      root.render(
        <BatchForwardModal
          key="individual"
          initialMode="individual"
          messages={msgs}
          currentConversation={srcConv}
          conversations={[srcConv, dstConv]}
          members={members}
          userId="u-1"
          mentionsEnabled={false}
          onClose={vi.fn()}
          onComplete={onComplete2}
        />,
      );
    });

    const targetBtn2 = host.querySelector<HTMLButtonElement>('button[data-conversation-id="c-dst"]')!;
    await act(async () => {
      targetBtn2.click();
    });
    const submitInd = Array.from(host.querySelectorAll("button")).find((b) =>
      b.textContent?.includes("确认逐条转发"),
    )!;
    await act(async () => {
      submitInd.click();
    });
    expect(host.textContent).toContain("已转发 1 / 2 条，第 2 条失败");
    expect(onComplete2).not.toHaveBeenCalled();

    // Retry only sends m-2 (total 3 calls across both attempts).
    await act(async () => {
      submitInd.click();
    });
    expect(sendSpy).toHaveBeenCalledTimes(3);
    expect(sendSpy.mock.calls[2][1]).toMatchObject({
      forwardOf: { conversationId: "c-src", messageId: "m-2" },
    });
    expect(onComplete2).toHaveBeenCalledTimes(1);
  });

  it("paginates ForwardedBundleModal and lazy-loads attachments only when scrolled into view", async () => {
    const observers: Array<{
      cb: IntersectionObserverCallback;
      elements: Element[];
    }> = [];
    class MockIntersectionObserver {
      elements: Element[] = [];
      constructor(cb: IntersectionObserverCallback) {
        observers.push({ cb, elements: this.elements });
      }
      observe(el: Element) {
        this.elements.push(el);
      }
      disconnect() {}
      unobserve() {}
      takeRecords() {
        return [];
      }
      root = null;
      rootMargin = "";
      thresholds = [];
    }
    vi.stubGlobal("IntersectionObserver", MockIntersectionObserver);

    const summary: ForwardedBundleSummary = {
      title: "研发组 的聊天记录",
      sourceConversationId: "c-src",
      sourceConversationType: "group",
      itemCount: 3,
      attachmentCount: 1,
      preview: [
        { senderName: "Alice", senderKind: "human", preview: "第一条" },
        { senderName: "Bob", senderKind: "human", preview: "[附件] design.png" },
      ],
    };
    const page1: ForwardedBundlePage = {
      summary,
      items: [
        {
          itemIndex: 0,
          sourceMessageId: "m-1",
          senderId: "u-1",
          senderName: "Alice",
          senderKind: "human",
          createdAt: "2026-12-15T10:00:01Z",
          body: "第一条",
        },
        {
          itemIndex: 1,
          sourceMessageId: "m-2",
          senderId: "u-2",
          senderName: "Bob",
          senderKind: "human",
          createdAt: "2026-12-15T10:00:02Z",
          body: "看图",
          attachments: [
            {
              id: "att-copy-1",
              filename: "design.png",
              mediaType: "image/png",
              sizeBytes: 1234,
              sha256: "abc",
              image: { width: 100, height: 80 },
            },
          ],
        },
      ],
      hasMore: true,
      nextAfterIndex: 1,
    };
    const page2: ForwardedBundlePage = {
      summary,
      items: [
        {
          itemIndex: 2,
          sourceMessageId: "m-3",
          senderId: "u-1",
          senderName: "Alice",
          senderKind: "human",
          createdAt: "2026-12-15T10:00:03Z",
          body: "第三条收尾",
        },
      ],
      hasMore: false,
    };

    const listSpy = vi
      .spyOn(api, "listForwardedBundleItems")
      .mockResolvedValueOnce(page1)
      .mockResolvedValueOnce(page2);
    const thumbSpy = vi
      .spyOn(api, "attachmentThumbnail")
      .mockResolvedValue(new Blob(["png"], { type: "image/png" }));

    await act(async () => {
      root.render(
        <ForwardedBundleCard
          conversationId="c-dst"
          messageId="m-bundle"
          bundle={summary}
          userId="u-1"
        />,
      );
    });

    const cardBtn = host.querySelector<HTMLButtonElement>(".forwarded-bundle-trigger")!;
    expect(cardBtn.textContent).toContain("研发组 的聊天记录");
    expect(cardBtn.textContent).toContain("共 3 条");
    expect(cardBtn.textContent).toContain("1 个附件");

    // Open detail modal -> fetches page 1 ONLY, attachment stays deferred until visible!
    await act(async () => {
      cardBtn.click();
    });
    expect(listSpy).toHaveBeenCalledTimes(1);
    expect(listSpy).toHaveBeenCalledWith(
      "c-dst",
      "m-bundle",
      { afterIndex: -1, limit: 50 },
      expect.any(AbortSignal),
    );
    expect(document.body.textContent).toContain("design.png");
    expect(document.body.textContent).toContain("点击或滚动加载");
    expect(thumbSpy).not.toHaveBeenCalled();

    // Trigger IntersectionObserver for the lazy attachment slot -> mounts MessageAttachments & requests thumbnail!
    const attObserver = observers.find((o) =>
      o.elements.some((el) => el.classList.contains("forwarded-bundle-attachments")),
    );
    expect(attObserver).toBeDefined();
    await act(async () => {
      attObserver!.cb(
        [{ isIntersecting: true, target: attObserver!.elements[0] } as IntersectionObserverEntry],
        {} as IntersectionObserver,
      );
    });
    expect(thumbSpy).toHaveBeenCalledWith("c-dst", "att-copy-1", expect.any(AbortSignal));

    // Load page 2 via button.
    const moreBtn = Array.from(document.body.querySelectorAll("button")).find((b) =>
      b.textContent?.includes("加载更多（已加载 2 / 3 条）"),
    )!;
    await act(async () => {
      moreBtn.click();
    });
    expect(listSpy).toHaveBeenCalledTimes(2);
    expect(listSpy).toHaveBeenLastCalledWith(
      "c-dst",
      "m-bundle",
      { afterIndex: 1, limit: 50 },
      expect.any(AbortSignal),
    );
    expect(document.body.textContent).toContain("第三条收尾");
  });

  it("orders selected messages chronologically and prunes retracted messages in useMessageSelection", async () => {
    const initial = [makeMessage(3), makeMessage(1), makeMessage(2)];
    let latestHook!: ReturnType<typeof useMessageSelection>;
    function Harness({ list }: { list: Message[] }) {
      latestHook = useMessageSelection("c-src", list, false);
      return null;
    }

    await act(async () => {
      root.render(<Harness list={initial} />);
    });
    await act(async () => {
      latestHook.enter(initial[0]); // seq 3
      latestHook.toggle(initial[1]); // seq 1
    });
    expect(latestHook.active).toBe(true);
    expect(latestHook.selectedMessages.map((m) => m.seq)).toEqual([1, 3]);

    // Retract seq 1 -> pruned automatically from selection!
    const updated = [
      initial[0],
      makeMessage(1, { retractedAt: "2026-12-15T10:10:00Z" }),
      initial[2],
    ];
    await act(async () => {
      root.render(<Harness list={updated} />);
    });
    expect(latestHook.selectedMessages.map((m) => m.seq)).toEqual([3]);

    // Escape exits multi-select during capture phase even when a message row stops bubbling.
    const row = document.createElement("article");
    row.addEventListener("keydown", (e) => e.stopPropagation());
    host.appendChild(row);
    await act(async () => {
      row.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true }));
    });
    expect(latestHook.active).toBe(false);
  });

  it("preserves server-confirmed merged-forward bundle hits in unified search even when match is outside DTO preview", async () => {
    vi.useFakeTimers();
    try {
      const bundleHit = makeMessage(12, {
        id: "m-bundle-hit",
        conversationId: "c-dst",
        body: "",
        forwardedBundle: {
          title: "研发组 的聊天记录",
          sourceConversationId: "c-src",
          sourceConversationType: "group",
          itemCount: 8,
          preview: [{ senderName: "Alice", senderKind: "human", preview: "开场白" }],
        },
      });
      vi.spyOn(api, "members").mockResolvedValue({ members });
      vi.spyOn(api, "searchGlobalMessages").mockResolvedValue({
        items: [
          {
            message: bundleHit,
            conversation: {
              id: dstConv.id,
              workspaceId: dstConv.workspaceId,
              name: dstConv.name,
              type: dstConv.type,
            },
            workspaceName: "研发空间",
          },
        ],
      });

      await act(async () => {
        root.render(
          <QuickSwitcher
            workspaces={[]}
            conversations={[srcConv, dstConv]}
            currentWorkspaceId="ws-1"
            initialConversationId="c-dst"
            members={members}
            userId="u-1"
            recentConversationIds={[]}
            onSelect={vi.fn()}
            onLocate={vi.fn()}
            onClose={vi.fn()}
          />,
        );
      });

      const input = host.querySelector<HTMLInputElement>('input[type="search"]')!;
      await act(async () => {
        const setter = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value")!.set!;
        setter.call(input, "hidden-item-keyword");
        input.dispatchEvent(new Event("input", { bubbles: true }));
      });
      await act(async () => {
        await vi.advanceTimersByTimeAsync(350);
      });

      expect(host.textContent).toContain("[聊天记录] 研发组 的聊天记录（共 8 条）");
    } finally {
      vi.useRealTimers();
    }
  });

  it("preserves merged-forward bundle attachment hits in unified search files mode", async () => {
    vi.useFakeTimers();
    try {
      const bundleFileHit = makeMessage(14, {
        id: "m-bundle-file-hit",
        conversationId: "c-dst",
        body: "",
        forwardedBundle: {
          title: "研发组 的聊天记录",
          sourceConversationId: "c-src",
          sourceConversationType: "group",
          itemCount: 4,
          attachmentCount: 2,
          preview: [{ senderName: "Alice", senderKind: "human", preview: "[附件] spec.pdf" }],
        },
      });
      vi.spyOn(api, "members").mockResolvedValue({ members });
      vi.spyOn(api, "searchGlobalMessages").mockResolvedValue({
        items: [
          {
            message: bundleFileHit,
            conversation: {
              id: dstConv.id,
              workspaceId: dstConv.workspaceId,
              name: dstConv.name,
              type: dstConv.type,
            },
            workspaceName: "研发空间",
          },
        ],
      });

      await act(async () => {
        root.render(
          <QuickSwitcher
            workspaces={[]}
            conversations={[srcConv, dstConv]}
            currentWorkspaceId="ws-1"
            initialConversationId="c-dst"
            members={members}
            userId="u-1"
            recentConversationIds={[]}
            onSelect={vi.fn()}
            onLocate={vi.fn()}
            onClose={vi.fn()}
          />,
        );
      });

      const filesTab = Array.from(
        host.querySelectorAll<HTMLButtonElement>(".unified-search-chip"),
      ).find((b) => b.textContent?.trim() === "文件")!;
      await act(async () => {
        filesTab.click();
      });
      const input = host.querySelector<HTMLInputElement>('input[type="search"]')!;
      await act(async () => {
        const setter = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value")!.set!;
        setter.call(input, "spec.pdf");
        input.dispatchEvent(new Event("input", { bubbles: true }));
      });
      await act(async () => {
        await vi.advanceTimersByTimeAsync(350);
      });

      expect(host.textContent).toContain("[聊天记录] 研发组 的聊天记录（含 2 个附件）");
    } finally {
      vi.useRealTimers();
    }
  });
});
