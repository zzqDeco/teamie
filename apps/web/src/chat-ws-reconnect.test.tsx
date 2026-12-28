// @vitest-environment jsdom
import { act, useEffect } from "react";
import { createRoot } from "react-dom/client";
import type { Root } from "react-dom/client";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { api } from "@teamie/api-client";
import type { Bootstrap, User } from "@teamie/api-client";
import { ChatProvider, useChat } from "./chat";
import { chatStore } from "./store";

const auth = vi.hoisted(() => ({
  user: {
    id: "ws-user",
    email: "ws@example.test",
    displayName: "WS User",
    kind: "human" as const,
    platformRole: "user" as const,
    createdAt: "2026-12-28T00:00:00Z",
  } as User,
  reconcileSession: vi.fn(),
  updateUser: vi.fn(),
}));
vi.mock("./auth", () => ({ useAuth: () => auth }));

class FakeSocket {
  static CONNECTING = 0;
  static OPEN = 1;
  static CLOSED = 3;
  static instances: FakeSocket[] = [];
  readyState = FakeSocket.CONNECTING;
  closed = false;
  url: string;
  onopen: (() => void) | null = null;
  onmessage: ((ev: { data: string }) => void) | null = null;
  onclose: (() => void) | null = null;
  onerror: (() => void) | null = null;
  constructor(url: string) {
    this.url = url;
    FakeSocket.instances.push(this);
  }
  close() {
    this.closed = true;
    this.readyState = FakeSocket.CLOSED;
  }
  open() {
    this.readyState = FakeSocket.OPEN;
    this.onopen?.();
  }
  send() {}
}

let container: HTMLDivElement;
let root: Root;
let client: QueryClient;
let latestConnection = "";

function Probe() {
  const { connection } = useChat();
  useEffect(() => {
    latestConnection = connection;
  }, [connection]);
  return null;
}

const sampleBootstrap: Bootstrap = {
  user: auth.user,
  workspaces: [
    {
      id: "w-1",
      name: "研发空间",
      createdBy: auth.user.id,
      createdAt: auth.user.createdAt,
    },
  ],
  conversations: [],
  capabilities: {},
  flagsRevision: "ws-test",
  syncCursor: "0",
};

async function flush() {
  await act(async () => {
    await new Promise((r) => setTimeout(r, 0));
  });
}

beforeEach(() => {
  vi.stubGlobal("IS_REACT_ACT_ENVIRONMENT", true);
  FakeSocket.instances = [];
  vi.stubGlobal("WebSocket", FakeSocket);
  latestConnection = "";
  api.csrfToken = "csrf-token";
  chatStore.clear();
  chatStore.begin(auth.user.id);
  vi.spyOn(api, "bootstrap").mockResolvedValue(sampleBootstrap);
  vi.spyOn(api, "sync").mockResolvedValue({ events: [], cursor: "0", hasMore: false });
  container = document.createElement("div");
  document.body.append(container);
  root = createRoot(container);
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
});

afterEach(async () => {
  await act(async () => {
    root.unmount();
  });
  client.clear();
  chatStore.clear();
  api.csrfToken = "";
  container.remove();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

describe("ChatProvider WebSocket reconnect lifecycle", () => {
  it("prevents a late error on an aborted CONNECTING socket from killing the newly opened socket", async () => {
    await act(async () => {
      root.render(
        <QueryClientProvider client={client}>
          <ChatProvider>
            <Probe />
          </ChatProvider>
        </QueryClientProvider>,
      );
    });
    await flush();
    expect(FakeSocket.instances).toHaveLength(1);
    const ws1 = FakeSocket.instances[0]!;
    const oldOnError = ws1.onerror;

    // Trigger online while ws1 is still CONNECTING -> creates ws2.
    await act(async () => {
      window.dispatchEvent(new Event("online"));
    });
    expect(ws1.closed).toBe(true);
    expect(FakeSocket.instances).toHaveLength(2);
    const ws2 = FakeSocket.instances[1]!;

    // Open ws2, then simulate the browser firing a delayed error from aborted ws1.
    await act(async () => {
      ws2.open();
      oldOnError?.();
      ws1.onerror?.();
    });
    expect(ws2.closed).toBe(false);
    expect(latestConnection).toBe("connected");
  });

  it("cancels pending reconnect backoff timers when going offline", async () => {
    vi.useFakeTimers();
    try {
      await act(async () => {
        root.render(
          <QueryClientProvider client={client}>
            <ChatProvider>
              <Probe />
            </ChatProvider>
          </QueryClientProvider>,
        );
      });
      await act(async () => {
        await vi.advanceTimersByTimeAsync(10);
      });
      expect(FakeSocket.instances).toHaveLength(1);
      const ws1 = FakeSocket.instances[0]!;

      // Drop ws1 so a reconnect backoff timer is scheduled.
      await act(async () => {
        ws1.onclose?.();
      });
      expect(latestConnection).toBe("reconnecting");

      // Going offline must cancel the scheduled timer and not spawn a new socket.
      await act(async () => {
        window.dispatchEvent(new Event("offline"));
        await vi.advanceTimersByTimeAsync(60_000);
      });
      expect(latestConnection).toBe("offline");
      expect(FakeSocket.instances).toHaveLength(1);
    } finally {
      vi.useRealTimers();
    }
  });
});
