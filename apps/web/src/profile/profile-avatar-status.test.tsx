// @vitest-environment jsdom
import { act } from "react";
import { createRoot } from "react-dom/client";
import type { Root } from "react-dom/client";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { api, userAvatarUrl } from "@teamie/api-client";
import type { Bootstrap, Member, User } from "@teamie/api-client";
import { Avatar } from "../ui";
import {
  activeStatus,
  applyProfileUpdatedHint,
  computeStatusExpiresAt,
  statusSummaryText,
} from "./status-format";
import { StatusEditor } from "./status-picker";
import { ProfileAvatarEditor } from "./profile-avatar-editor";
import { UserProfileModal, UserStatusBadge } from "./user-profile-popover";

const mockUpdateUser = vi.fn();
let mockCurrentUser: User = {
  id: "u1",
  email: "alice@example.com",
  displayName: "Alice",
  kind: "human",
  platformRole: "user",
  createdAt: "2026-01-01T00:00:00Z",
};

vi.mock("../auth", () => ({
  useAuth: () => ({
    user: mockCurrentUser,
    updateUser: mockUpdateUser,
  }),
}));

vi.mock("../toast", () => ({
  toast: {
    success: vi.fn(),
    error: vi.fn(),
    info: vi.fn(),
  },
}));

describe("User avatar & personal status UI", () => {
  let container: HTMLDivElement;
  let root: Root;

  beforeEach(() => {
    (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
    container = document.createElement("div");
    document.body.appendChild(container);
    root = createRoot(container);
    mockCurrentUser = {
      id: "u1",
      email: "alice@example.com",
      displayName: "Alice",
      kind: "human",
      platformRole: "user",
      createdAt: "2026-01-01T00:00:00Z",
    };
    mockUpdateUser.mockReset();
  });

  afterEach(async () => {
    await act(async () => {
      root.unmount();
    });
    container.remove();
    vi.restoreAllMocks();
  });

  it("renders avatar image, falls back to initials on error, and retries when version changes", async () => {
    const urlV1 = userAvatarUrl("u1", "aaaaaaaaaaaaaaaa");
    const urlV2 = userAvatarUrl("u1", "bbbbbbbbbbbbbbbb");
    expect(urlV1).toBe("/api/v1/auth/users/u1/avatar?v=aaaaaaaaaaaaaaaa");
    expect(userAvatarUrl("u1", "")).toBe("");

    await act(async () => {
      root.render(<Avatar name="Alice" seed="u1" avatarUrl={urlV1} />);
    });
    const img1 = container.querySelector("img.avatar-img") as HTMLImageElement | null;
    expect(img1).not.toBeNull();
    expect(img1?.getAttribute("src")).toBe(urlV1);

    // Trigger image error -> falls back to initial letter "A".
    await act(async () => {
      img1?.dispatchEvent(new Event("error"));
    });
    expect(container.querySelector("img.avatar-img")).toBeNull();
    expect(container.textContent).toBe("A");

    // Version bumps -> retries rendering new immutable image URL.
    await act(async () => {
      root.render(<Avatar name="Alice" seed="u1" avatarUrl={urlV2} />);
    });
    const img2 = container.querySelector("img.avatar-img") as HTMLImageElement | null;
    expect(img2).not.toBeNull();
    expect(img2?.getAttribute("src")).toBe(urlV2);
  });

  it("evaluates active status expiry and computes expiry presets", () => {
    const now = new Date("2026-12-14T10:00:00.000Z");
    expect(
      activeStatus(
        { emoji: "💻", text: "专注中", availability: "busy", expiresAt: "2026-12-14T09:59:00.000Z" },
        now.getTime(),
      ),
    ).toBeUndefined();
    const valid = activeStatus(
      { emoji: "🔕", text: "请勿打扰", availability: "dnd", expiresAt: "2026-12-14T11:00:00.000Z" },
      now.getTime(),
    );
    expect(valid?.availability).toBe("dnd");
    expect(statusSummaryText(valid, now.getTime())).toBe("🔕 请勿打扰");
    expect(computeStatusExpiresAt("none", now)).toBeUndefined();
    expect(computeStatusExpiresAt("30m", now)).toBe("2026-12-14T10:30:00.000Z");
    expect(computeStatusExpiresAt("1h", now)).toBe("2026-12-14T11:00:00.000Z");
    expect(computeStatusExpiresAt("4h", now)).toBe("2026-12-14T14:00:00.000Z");
  });

  it("patches cached workspace members and self bootstrap on profile.updated WS frames", () => {
    const queryClient = new QueryClient();
    const members: Member[] = [
      { userId: "u1", displayName: "Alice", role: "owner", kind: "human" },
      { userId: "u2", displayName: "Bob", role: "member", kind: "human" },
    ];
    queryClient.setQueryData(["members", "u1", "w1"], { members });
    const bootstrap: Bootstrap = {
      user: mockCurrentUser,
      workspaces: [],
      conversations: [],
      capabilities: {},
      flagsRevision: "rev-1",
      syncCursor: "0",
    };
    queryClient.setQueryData(["bootstrap", "u1"], bootstrap);

    const onSelfUpdate = vi.fn();
    applyProfileUpdatedHint(
      {
        type: "profile.updated",
        userId: "u2",
        displayName: "Bob Updated",
        avatarVersion: "1122334455667788",
        status: { emoji: "🗓", text: "会议中", availability: "busy" },
      },
      "u1",
      queryClient,
      onSelfUpdate,
    );
    expect(onSelfUpdate).not.toHaveBeenCalled();
    const patchedMembers = queryClient.getQueryData<{ members: Member[] }>([
      "members",
      "u1",
      "w1",
    ])?.members;
    expect(patchedMembers?.[1]).toMatchObject({
      displayName: "Bob Updated",
      avatarVersion: "1122334455667788",
      status: { emoji: "🗓", text: "会议中", availability: "busy" },
    });

    // Self avatar cleared ("") and status cleared (undefined).
    applyProfileUpdatedHint(
      {
        type: "profile.updated",
        userId: "u1",
        displayName: "Alice",
        avatarVersion: "",
      },
      "u1",
      queryClient,
      onSelfUpdate,
    );
    expect(onSelfUpdate).toHaveBeenCalledTimes(1);
    expect(onSelfUpdate.mock.calls[0]?.[0]?.avatarVersion).toBeUndefined();
    expect(onSelfUpdate.mock.calls[0]?.[0]?.status).toBeUndefined();
  });

  it("submits and clears personal status via StatusEditor presets", async () => {
    const queryClient = new QueryClient();
    const updateSpy = vi.spyOn(api, "updateStatus").mockResolvedValue({
      user: {
        ...mockCurrentUser,
        status: { emoji: "🔕", text: "请勿打扰", availability: "dnd" },
      },
    });

    await act(async () => {
      root.render(
        <QueryClientProvider client={queryClient}>
          <StatusEditor />
        </QueryClientProvider>,
      );
    });

    const dndPreset = Array.from(container.querySelectorAll("button")).find((btn) =>
      btn.textContent?.includes("请勿打扰"),
    );
    expect(dndPreset).toBeTruthy();
    await act(async () => {
      dndPreset?.click();
    });

    const form = container.querySelector("form.status-editor") as HTMLFormElement;
    await act(async () => {
      form.dispatchEvent(new Event("submit", { bubbles: true, cancelable: true }));
    });

    expect(updateSpy).toHaveBeenCalledTimes(1);
    expect(updateSpy.mock.calls[0]?.[0]).toMatchObject({
      emoji: "🔕",
      text: "请勿打扰",
      availability: "dnd",
    });
    expect(typeof updateSpy.mock.calls[0]?.[0]?.expiresAt).toBe("string");
    expect(mockUpdateUser).toHaveBeenCalledTimes(1);
  });

  it("validates avatar file type and calls deleteAvatar when removing avatar", async () => {
    mockCurrentUser = {
      ...mockCurrentUser,
      avatarVersion: "0123456789abcdef",
    };
    const queryClient = new QueryClient();
    const deleteSpy = vi.spyOn(api, "deleteAvatar").mockResolvedValue({
      user: { ...mockCurrentUser, avatarVersion: undefined },
    });

    await act(async () => {
      root.render(
        <QueryClientProvider client={queryClient}>
          <ProfileAvatarEditor />
        </QueryClientProvider>,
      );
    });

    const input = container.querySelector("input[type='file']") as HTMLInputElement;
    const badFile = new File(["not-image"], "notes.txt", { type: "text/plain" });
    Object.defineProperty(input, "files", { value: [badFile], configurable: true });
    await act(async () => {
      input.dispatchEvent(new Event("change", { bubbles: true }));
    });
    expect(container.textContent).toContain("仅支持 PNG、JPEG 或 WebP 格式的图片");

    const removeBtn = Array.from(container.querySelectorAll("button")).find((btn) =>
      btn.textContent?.includes("移除头像"),
    );
    expect(removeBtn).toBeTruthy();
    await act(async () => {
      removeBtn?.click();
    });
    expect(deleteSpy).toHaveBeenCalledTimes(1);
    expect(mockUpdateUser).toHaveBeenCalledTimes(1);
  });

  it("renders UserProfileModal with status, DND badge, and one-click DM action", async () => {
    const onStartDirect = vi.fn();
    const onClose = vi.fn();
    await act(async () => {
      root.render(
        <>
          <UserStatusBadge
            status={{ emoji: "🔕", text: "勿扰", availability: "dnd" }}
          />
          <UserProfileModal
            member={{
              userId: "u2",
              displayName: "Bob",
              kind: "human",
              role: "member",
              avatarVersion: "fedcba9876543210",
              status: { emoji: "💻", text: "编码中", availability: "dnd" },
            }}
            onStartDirect={onStartDirect}
            onClose={onClose}
          />
        </>,
      );
    });

    expect(container.querySelector(".user-status-badge.user-status-dnd")).not.toBeNull();
    expect(container.textContent).toContain("Bob");
    expect(container.textContent).toContain("编码中");
    expect(container.textContent).toContain("勿扰");

    const dmBtn = Array.from(container.querySelectorAll("button")).find((btn) =>
      btn.textContent?.includes("发起私信"),
    );
    expect(dmBtn).toBeTruthy();
    await act(async () => {
      dmBtn?.click();
    });
    expect(onClose).toHaveBeenCalledTimes(1);
    expect(onStartDirect).toHaveBeenCalledTimes(1);
  });
});
