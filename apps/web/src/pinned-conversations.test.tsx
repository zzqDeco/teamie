// @vitest-environment jsdom
import { beforeEach, describe, expect, it, vi } from "vitest";
import { api } from "@teamie/api-client";
import type { Conversation } from "@teamie/api-client";
import { ChatStore, chatStore, compareTimestampsDesc } from "./store";
import {
  filterMembershipRefreshedEvents,
  sortDirectConversations,
  sortWorkspaceChannels,
} from "./shell/workspace-sync";
import { toggleConversationPin } from "./workspace-management-modals";

const baseConv = (overrides: Partial<Conversation>): Conversation => ({
  id: "c-1",
  workspaceId: "ws-1",
  type: "channel",
  name: "general",
  memberIds: ["u-1", "u-2"],
  lastSeq: 1,
  readSeq: 1,
  updatedAt: "2026-12-10T00:00:00Z",
  canManageMembers: false,
  notificationLevel: "all",
  ...overrides,
});

describe("PR 2 personal pinned conversations", () => {
  beforeEach(() => {
    vi.restoreAllMocks();
    chatStore.clear();
  });

  it("pins channels inside the channels list ordered by pinnedAt DESC while keeping archived channels last", () => {
    const general = baseConv({ id: "ch-general", name: "general" });
    const design = baseConv({ id: "ch-design", name: "design", pinnedAt: "2026-12-12T08:00:00Z" });
    const ops = baseConv({ id: "ch-ops", name: "ops", pinnedAt: "2026-12-12T09:00:00Z" });
    const archivedPinned = baseConv({
      id: "ch-arch-pin",
      name: "zeta",
      archivedAt: "2026-12-11T00:00:00Z",
      pinnedAt: "2026-12-12T10:00:00Z",
    });
    const archivedPlain = baseConv({
      id: "ch-arch-plain",
      name: "alpha",
      archivedAt: "2026-12-11T00:00:00Z",
    });

    const sorted = sortWorkspaceChannels([
      archivedPlain,
      general,
      design,
      archivedPinned,
      ops,
    ]);
    expect(sorted.map((c) => c.id)).toEqual([
      "ch-ops",
      "ch-design",
      "ch-general",
      "ch-arch-pin",
      "ch-arch-plain",
    ]);
  });

  it("pins direct/group conversations at the top of the direct list by pinnedAt DESC", () => {
    const recent = baseConv({ id: "dm-recent", type: "direct", updatedAt: "2026-12-12T12:00:00Z" });
    const oldPinned = baseConv({
      id: "dm-old-pin",
      type: "direct",
      updatedAt: "2026-12-01T00:00:00Z",
      pinnedAt: "2026-12-12T11:00:00Z",
    });
    const groupPinned = baseConv({
      id: "grp-pin",
      type: "group",
      name: "Core",
      updatedAt: "2026-12-02T00:00:00Z",
      pinnedAt: "2026-12-12T11:30:00Z",
    });
    const sorted = sortDirectConversations([recent, oldPinned, groupPinned], compareTimestampsDesc);
    expect(sorted.map((c) => c.id)).toEqual(["grp-pin", "dm-old-pin", "dm-recent"]);
  });

  it("applies conversation.pinned sync events for pin and unpin", () => {
    const store = new ChatStore();
    store.begin("u-1");
    store.replaceConversations([baseConv({ id: "c-1" })]);

    store.apply({
      cursor: "10",
      hasMore: false,
      events: [
        {
          id: "10",
          type: "conversation.pinned",
          workspaceId: "ws-1",
          conversationId: "c-1",
          pinned: true,
          pinnedAt: "2026-12-12T10:00:00Z",
          createdAt: "2026-12-12T10:00:00Z",
        },
      ],
    });
    expect(store.getSnapshot().conversations["c-1"]?.pinnedAt).toBe("2026-12-12T10:00:00Z");

    store.apply({
      cursor: "11",
      hasMore: false,
      events: [
        {
          id: "11",
          type: "conversation.pinned",
          workspaceId: "ws-1",
          conversationId: "c-1",
          pinned: false,
          createdAt: "2026-12-12T10:05:00Z",
        },
      ],
    });
    expect(store.getSnapshot().conversations["c-1"]?.pinnedAt).toBeUndefined();
  });

  it("toggles pin and unpin via API and updates chatStore", async () => {
    const conv = baseConv({ id: "c-pin" });
    chatStore.begin("u-1");
    chatStore.replaceConversations([conv]);

    const pinSpy = vi.spyOn(api, "pinConversation").mockResolvedValue({
      conversationId: "c-pin",
      pinnedAt: "2026-12-12T15:00:00Z",
    });
    const unpinSpy = vi.spyOn(api, "unpinConversation").mockResolvedValue(undefined);

    await toggleConversationPin(conv);
    expect(pinSpy).toHaveBeenCalledWith("c-pin");
    expect(chatStore.getSnapshot().conversations["c-pin"]?.pinnedAt).toBe("2026-12-12T15:00:00Z");

    await toggleConversationPin(chatStore.getSnapshot().conversations["c-pin"]);
    expect(unpinSpy).toHaveBeenCalledWith("c-pin");
    expect(chatStore.getSnapshot().conversations["c-pin"]?.pinnedAt).toBeUndefined();
  });

  it("preserves newer synced unpin state when a delayed HTTP pin response arrives", async () => {
    const conv = baseConv({ id: "c-race" });
    chatStore.begin("u-1");
    chatStore.replaceConversations([conv]);

    let resolvePin!: (value: { conversationId: string; pinnedAt: string }) => void;
    vi.spyOn(api, "pinConversation").mockImplementation(
      () => new Promise((resolve) => { resolvePin = resolve; }),
    );

    const pending = toggleConversationPin(conv);

    // Another device pins then unpins via durable sync before the delayed HTTP response returns.
    chatStore.apply({
      cursor: "20",
      hasMore: false,
      events: [
        {
          id: "19",
          type: "conversation.pinned",
          workspaceId: "ws-1",
          conversationId: "c-race",
          pinned: true,
          pinnedAt: "2026-12-12T15:00:00Z",
          createdAt: "2026-12-12T15:00:00Z",
        },
        {
          id: "20",
          type: "conversation.pinned",
          workspaceId: "ws-1",
          conversationId: "c-race",
          pinned: false,
          createdAt: "2026-12-12T15:01:00Z",
        },
      ],
    });
    expect(chatStore.getSnapshot().conversations["c-race"]?.pinnedAt).toBeUndefined();

    // Delayed HTTP response resolves after sync already unpinned: must NOT resurrect stale pin.
    resolvePin({ conversationId: "c-race", pinnedAt: "2026-12-12T15:00:00Z" });
    await pending;
    expect(chatStore.getSnapshot().conversations["c-race"]?.pinnedAt).toBeUndefined();
  });

  it("sorts variable-precision RFC3339Nano pin timestamps chronologically rather than lexically", () => {
    const earlier = baseConv({ id: "ch-earlier", name: "a", pinnedAt: "2026-12-16T10:00:00.1Z" });
    const later = baseConv({ id: "ch-later", name: "b", pinnedAt: "2026-12-16T10:00:00.123456Z" });
    expect(sortWorkspaceChannels([earlier, later]).map((c) => c.id)).toEqual([
      "ch-later",
      "ch-earlier",
    ]);
    const dmEarlier = baseConv({ id: "dm-earlier", type: "direct", pinnedAt: "2026-12-16T10:00:00.1Z" });
    const dmLater = baseConv({ id: "dm-later", type: "direct", pinnedAt: "2026-12-16T10:00:00.123456Z" });
    expect(
      sortDirectConversations([dmEarlier, dmLater], compareTimestampsDesc).map((c) => c.id),
    ).toEqual(["dm-later", "dm-earlier"]);
  });

  it("drops historical conversation.pinned events predating a membership-refreshed bootstrap cursor", () => {
    const filtered = filterMembershipRefreshedEvents(
      [
        {
          id: "15",
          type: "conversation.pinned",
          workspaceId: "ws-1",
          conversationId: "c-rejoined",
          pinned: true,
          pinnedAt: "2026-12-16T10:00:00Z",
          createdAt: "2026-12-16T10:00:00Z",
        },
        {
          id: "25",
          type: "conversation.pinned",
          workspaceId: "ws-1",
          conversationId: "c-rejoined",
          pinned: true,
          pinnedAt: "2026-12-16T10:05:00Z",
          createdAt: "2026-12-16T10:05:00Z",
        },
      ],
      new Set(["c-rejoined"]),
      "20",
    );
    expect(filtered.map((e) => e.id)).toEqual(["25"]);
  });

  it("preserves personal pinnedAt when broadcast conversation.created or conversation.updated events arrive", () => {
    const store = new ChatStore();
    store.begin("u-1");
    store.replaceConversations([
      baseConv({ id: "c-1", name: "general", pinnedAt: "2026-12-16T10:00:00Z" }),
    ]);

    store.apply({
      cursor: "30",
      hasMore: false,
      events: [
        {
          id: "30",
          type: "conversation.updated",
          workspaceId: "ws-1",
          conversationId: "c-1",
          conversation: baseConv({ id: "c-1", name: "renamed-general" }),
          createdAt: "2026-12-16T10:05:00Z",
        },
      ],
    });
    expect(store.getSnapshot().conversations["c-1"]?.name).toBe("renamed-general");
    expect(store.getSnapshot().conversations["c-1"]?.pinnedAt).toBe("2026-12-16T10:00:00Z");

    // Conversely, an unpinned conversation must NOT be re-pinned by a historical conversation snapshot carrying pinnedAt.
    store.replaceConversations([baseConv({ id: "c-2", name: "design" })]);
    store.apply({
      cursor: "31",
      hasMore: false,
      events: [
        {
          id: "31",
          type: "conversation.updated",
          workspaceId: "ws-1",
          conversationId: "c-2",
          conversation: baseConv({ id: "c-2", name: "design-v2", pinnedAt: "2026-12-16T09:00:00Z" }),
          createdAt: "2026-12-16T10:06:00Z",
        },
      ],
    });
    expect(store.getSnapshot().conversations["c-2"]?.name).toBe("design-v2");
    expect(store.getSnapshot().conversations["c-2"]?.pinnedAt).toBeUndefined();
  });
});
