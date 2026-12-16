// @vitest-environment jsdom
import { act } from "react";
import type { ReactElement } from "react";
import { createRoot } from "react-dom/client";
import type { Root } from "react-dom/client";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { api, ApiError, isWorkspaceOwner } from "@teamie/api-client";
import type { Bootstrap, Conversation, Workspace } from "@teamie/api-client";
import {
  ArchivedChannelBanner,
  ChannelLifecycleModal,
  EditConversationModal,
  WorkspaceSettingsModal,
} from "./workspace-management-modals";
import { sortForwardConversations } from "./member-picker";
import { applyWorkspaceUpdatedEvents, sortWorkspaceChannels } from "./shell/workspace-sync";
import type { Participant } from "./participants";

const refreshMock = vi.fn().mockResolvedValue(undefined);
vi.mock("./chat", () => ({
  useChat: () => ({ refresh: refreshMock }),
}));

const baseWorkspace: Workspace = {
  id: "ws-1",
  name: "研发空间",
  createdBy: "u-owner",
  ownerId: "u-owner",
  createdAt: "2026-12-01T00:00:00Z",
};

const sampleMembers: Participant[] = [
  { userId: "u-owner", displayName: "Alice", role: "owner", kind: "human" },
  { userId: "u-bob", displayName: "Bob", role: "member", kind: "human" },
  { userId: "u-bot", displayName: "HelperBot", role: "member", kind: "agent" },
];

const activeChannel: Conversation = {
  id: "ch-1",
  workspaceId: "ws-1",
  type: "channel",
  name: "general",
  topic: "日常同步",
  memberIds: ["u-owner", "u-bob"],
  lastSeq: 5,
  readSeq: 5,
  updatedAt: "2026-12-10T00:00:00Z",
  canManageMembers: false,
  notificationLevel: "all",
};

function setNativeValue(el: HTMLInputElement | HTMLSelectElement, value: string) {
  const proto = el instanceof HTMLSelectElement ? HTMLSelectElement.prototype : HTMLInputElement.prototype;
  const setter = Object.getOwnPropertyDescriptor(proto, "value")?.set;
  setter?.call(el, value);
  el.dispatchEvent(new Event("input", { bubbles: true }));
  el.dispatchEvent(new Event("change", { bubbles: true }));
}

describe("PR 1 workspace, channel, and group management", () => {
  let host: HTMLDivElement;
  let root: Root | null = null;

  beforeEach(() => {
    (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
    vi.restoreAllMocks();
    refreshMock.mockClear();
    host = document.createElement("div");
    document.body.appendChild(host);
  });

  afterEach(async () => {
    if (root) {
      await act(async () => {
        root?.unmount();
      });
      root = null;
    }
    host.remove();
  });

  async function mount(ui: ReactElement) {
    const client = new QueryClient();
    root = createRoot(host);
    await act(async () => {
      root!.render(<QueryClientProvider client={client}>{ui}</QueryClientProvider>);
    });
    return client;
  }

  it("evaluates workspace ownership from ownerId with createdBy fallback", () => {
    expect(isWorkspaceOwner(baseWorkspace, "u-owner")).toBe(true);
    expect(isWorkspaceOwner({ ...baseWorkspace, ownerId: "u-bob" }, "u-owner")).toBe(false);
    expect(isWorkspaceOwner({ ...baseWorkspace, ownerId: "u-bob" }, "u-bob")).toBe(true);
    expect(isWorkspaceOwner({ ...baseWorkspace, ownerId: undefined }, "u-owner")).toBe(true);
  });

  it("sorts archived channels after active channels and excludes archived channels from forward picker", () => {
    const archived: Conversation = {
      ...activeChannel,
      id: "ch-archived",
      name: "aaa-legacy",
      archivedAt: "2026-12-11T00:00:00Z",
      archivedBy: "u-owner",
    };
    const engineering: Conversation = {
      ...activeChannel,
      id: "ch-eng",
      name: "engineering",
    };
    const sorted = sortWorkspaceChannels([archived, activeChannel, engineering]);
    expect(sorted.map((c) => c.id)).toEqual(["ch-eng", "ch-1", "ch-archived"]);

    const targets = sortForwardConversations(
      [activeChannel, archived, engineering],
      activeChannel,
      "u-owner",
    );
    expect(targets.map((c) => c.id)).toEqual(["ch-eng", "ch-1"]);
  });

  it("applies workspace.updated sync events into bootstrap cache", () => {
    const client = new QueryClient();
    const initial: Bootstrap = {
      user: {
        id: "u-owner",
        email: "alice@example.test",
        displayName: "Alice",
        kind: "human",
        platformRole: "user",
        createdAt: "2026-12-01T00:00:00Z",
      },
      workspaces: [baseWorkspace],
      conversations: [activeChannel],
      capabilities: {},
      flagsRevision: "v1",
      syncCursor: "1",
    };
    client.setQueryData(["bootstrap", "u-owner"], initial);
    applyWorkspaceUpdatedEvents(client, "u-owner", [
      {
        id: "2",
        type: "workspace.updated",
        workspaceId: "ws-1",
        workspace: { ...baseWorkspace, name: "核心空间" },
        createdAt: "2026-12-12T00:00:00Z",
      },
    ]);
    const updated = client.getQueryData<Bootstrap>(["bootstrap", "u-owner"]);
    expect(updated?.workspaces[0]?.name).toBe("核心空间");
  });

  it("renames workspace and transfers ownership only to human members after confirmation", async () => {
    const updateSpy = vi
      .spyOn(api, "updateWorkspace")
      .mockResolvedValue({ workspace: { ...baseWorkspace, name: "新空间" } });
    const transferSpy = vi
      .spyOn(api, "transferWorkspaceOwner")
      .mockResolvedValue({ workspace: { ...baseWorkspace, ownerId: "u-bob" } });
    const onClose = vi.fn();

    await mount(
      <WorkspaceSettingsModal
        workspace={baseWorkspace}
        userId="u-owner"
        members={sampleMembers}
        onClose={onClose}
      />,
    );

    const select = document.querySelector('select[aria-label="选择新所有者"]') as HTMLSelectElement;
    const optionTexts = Array.from(select.options).map((o) => o.text);
    expect(optionTexts).toContain("Bob");
    expect(optionTexts).not.toContain("HelperBot");

    const nameInput = document.querySelector('input[placeholder="例如：产品研发中心"]') as HTMLInputElement;
    await act(async () => {
      setNativeValue(nameInput, "新空间");
    });
    const saveBtn = Array.from(document.querySelectorAll("button")).find((b) => b.textContent?.includes("保存名称"))!;
    await act(async () => {
      saveBtn.click();
    });
    expect(updateSpy).toHaveBeenCalledWith("ws-1", "新空间");

    await act(async () => {
      setNativeValue(select, "u-bob");
    });
    const transferBtn = Array.from(document.querySelectorAll("button")).find((b) =>
      b.textContent?.includes("确认转让"),
    ) as HTMLButtonElement;
    expect(transferBtn.disabled).toBe(true);

    const checkbox = document.querySelector('input[type="checkbox"]') as HTMLInputElement;
    await act(async () => {
      checkbox.click();
    });
    expect(transferBtn.disabled).toBe(false);
    await act(async () => {
      transferBtn.click();
    });
    expect(transferSpy).toHaveBeenCalledWith("ws-1", "u-bob");
  });

  it("updates channel name and topic", async () => {
    const updateConvSpy = vi.spyOn(api, "updateConversation").mockResolvedValue({
      conversation: { ...activeChannel, name: "release", topic: "发版频道" },
    });
    const onClose = vi.fn();
    await mount(<EditConversationModal conversation={activeChannel} onClose={onClose} />);
    const inputs = document.querySelectorAll("form input") as NodeListOf<HTMLInputElement>;
    await act(async () => {
      setNativeValue(inputs[0], "release");
      setNativeValue(inputs[1], "发版频道");
    });
    const saveBtn = Array.from(document.querySelectorAll("button")).find((b) => b.textContent?.includes("保存修改"))!;
    await act(async () => {
      saveBtn.click();
    });
    expect(updateConvSpy).toHaveBeenCalledWith("ch-1", { name: "release", topic: "发版频道" });
    expect(onClose).toHaveBeenCalled();
  });

  it("surfaces last_active_channel error on archive and renders archived banner unarchive button", async () => {
    vi.spyOn(api, "archiveConversation").mockRejectedValue(
      new ApiError(409, "last_active_channel", "A workspace must keep at least one active channel"),
    );
    await mount(
      <ChannelLifecycleModal
        action="archive"
        conversation={activeChannel}
        onClose={vi.fn()}
        onDeleted={vi.fn().mockResolvedValue(undefined)}
      />,
    );
    const confirmBtn = Array.from(document.querySelectorAll("button")).find((b) =>
      b.textContent?.includes("确认归档"),
    )!;
    await act(async () => {
      confirmBtn.click();
    });
    expect(document.body.textContent).toContain("工作空间至少需要保留一个活跃频道。");

    const onUnarchive = vi.fn();
    await act(async () => {
      root!.render(<ArchivedChannelBanner canUnarchive onUnarchive={onUnarchive} />);
    });
    const restoreBtn = Array.from(host.querySelectorAll("button")).find((b) =>
      b.textContent?.includes("取消归档"),
    )!;
    await act(async () => {
      restoreBtn.click();
    });
    expect(onUnarchive).toHaveBeenCalledTimes(1);
  });
});
