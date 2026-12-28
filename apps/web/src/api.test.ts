import { execFileSync } from "node:child_process";
import fs from "node:fs";
import path from "node:path";
import { afterEach, describe, expect, it, vi } from "vitest";
import { ApiError, IDL_ROUTES, TeamieClient } from "@teamie/api-client";
import type {
  Agent,
  BootstrapResp,
  MessageDTO,
  PublicAgentDTO,
  RealtimeClientFrame,
  RealtimeServerFrame,
  SessionResp,
  UserDTO,
} from "@teamie/api-client";
afterEach(() => {
  vi.unstubAllGlobals();
});
describe("account-bound transport", () => {
  it("cancels ordinary single-message reads with the caller's account binding", async () => {
    const fetch = vi
      .fn()
      .mockResolvedValue(new Response(JSON.stringify({ message: {} })));
    vi.stubGlobal("fetch", fetch);
    const client = new TeamieClient();
    client.csrfToken = "current-account";
    const controller = new AbortController();
    await client.message("conversation/id", "message/id", controller.signal);
    const [url, options] = fetch.mock.calls[0];
    expect(url).toBe(
      "/api/v1/conversations/conversation%2Fid/messages/message%2Fid",
    );
    expect(options.headers.get("X-CSRF-Token")).toBe("current-account");
    expect(options.signal).toBe(controller.signal);
    expect(options.cache).toBe("no-store");
  });
  it("binds attention pages to the current account and encodes only paging/filter options", async () => {
    const fetch = vi
      .fn()
      .mockResolvedValue(
        new Response(JSON.stringify({ items: [], unreadCount: 0 })),
      );
    vi.stubGlobal("fetch", fetch);
    const client = new TeamieClient();
    client.csrfToken = "current-account";
    const controller = new AbortController();
    await client.attention(
      { cursor: "opaque+cursor", limit: 20, unreadOnly: true },
      controller.signal,
    );
    const [url, options] = fetch.mock.calls[0];
    expect(new URL(url, "https://example.test").pathname).toBe(
      "/api/v1/attention",
    );
    expect(
      Object.fromEntries(new URL(url, "https://example.test").searchParams),
    ).toEqual({ cursor: "opaque+cursor", limit: "20", unreadOnly: "true" });
    expect(options.headers.get("X-CSRF-Token")).toBe("current-account");
    expect(options.signal).toBe(controller.signal);
    expect(options.cache).toBe("no-store");
  });
  it("encodes literal history searches and file filters with current read authentication and cancellation", async () => {
    const fetch = vi
      .fn()
      .mockResolvedValue(
        new Response(JSON.stringify({ messages: [], hasMore: false })),
      );
    vi.stubGlobal("fetch", fetch);
    const client = new TeamieClient();
    client.csrfToken = "current-account";
    const controller = new AbortController();
    await client.searchMessages(
      "conversation/id",
      { q: "10%_ & 报告", content: "files", beforeSeq: 65 },
      controller.signal,
    );
    const [url, options] = fetch.mock.calls[0];
    const params = new URL(url, "https://example.test").searchParams;
    expect(url).toContain("/conversations/conversation%2Fid/messages?");
    expect(Object.fromEntries(params)).toEqual({
      limit: "50",
      q: "10%_ & 报告",
      content: "files",
      beforeSeq: "65",
    });
    expect(options.headers.get("X-CSRF-Token")).toBe("current-account");
    expect(options.credentials).toBe("same-origin");
    expect(options.cache).toBe("no-store");
    expect(options.signal).toBe(controller.signal);
  });
  it("sends Idempotency-Key on attachment uploads and queries attachment-uploads recovery with CSRF", async () => {
    const attachment = {
      id: "att-1",
      filename: "report.pdf",
      mediaType: "application/pdf",
      sizeBytes: 4,
      sha256: "a".repeat(64),
    };
    const fetch = vi
      .fn()
      .mockResolvedValueOnce(
        new Response(JSON.stringify({ attachment }), { status: 201 }),
      )
      .mockResolvedValueOnce(
        new Response(JSON.stringify({ attachment }), { status: 200 }),
      );
    vi.stubGlobal("fetch", fetch);
    const client = new TeamieClient();
    client.csrfToken = "current-account";
    const controller = new AbortController();
    await client.uploadAttachment(
      "conversation/id",
      new File(["data"], "report.pdf"),
      controller.signal,
      "upload-key:1",
    );
    expect(fetch.mock.calls[0][0]).toBe(
      "/api/v1/conversations/conversation%2Fid/attachments",
    );
    expect(fetch.mock.calls[0][1].headers.get("Idempotency-Key")).toBe(
      "upload-key:1",
    );
    expect(fetch.mock.calls[0][1].headers.get("X-CSRF-Token")).toBe(
      "current-account",
    );
    expect(fetch.mock.calls[0][1].signal).toBe(controller.signal);

    const recovered = await client.attachmentUpload(
      "conversation/id",
      "upload-key:1",
    );
    expect(recovered).toEqual({ attachment });
    expect(fetch.mock.calls[1][0]).toBe(
      "/api/v1/conversations/conversation%2Fid/attachment-uploads/upload-key%3A1",
    );
    expect(fetch.mock.calls[1][1].headers.get("X-CSRF-Token")).toBe(
      "current-account",
    );
  });
  it("binds protected reads to the browser nonce while leaving session discovery unbound", async () => {
    const fetch = vi.fn().mockResolvedValue(new Response("{}"));
    vi.stubGlobal("fetch", fetch);
    const client = new TeamieClient();
    client.csrfToken = "browser-account";
    await client.bootstrap();
    fetch.mockResolvedValue(new Response("{}"));
    await client.session();
    expect(fetch.mock.calls[0][1].headers.get("X-CSRF-Token")).toBe(
      "browser-account",
    );
    expect(fetch.mock.calls[1][1].headers.has("X-CSRF-Token")).toBe(false);
  });
  it.each([
    [401, "session_changed"],
    [403, "csrf_failed"],
    [403, "invalid_csrf"],
  ])(
    "reconciles a cookie/session mismatch without clearing it as an ordinary denial: %s %s",
    async (status, code) => {
      vi.stubGlobal(
        "fetch",
        vi
          .fn()
          .mockResolvedValue(
            new Response(
              JSON.stringify({ error: { code, message: "session changed" } }),
              { status: status as number },
            ),
          ),
      );
      const client = new TeamieClient();
      client.csrfToken = "browser-account";
      client.onSessionChanged = vi.fn();
      client.onUnauthorized = vi.fn();
      client.onForbidden = vi.fn();
      await expect(client.messages("c1")).rejects.toMatchObject({
        status,
        code,
      });
      expect(client.onSessionChanged).toHaveBeenCalledOnce();
      expect(client.onUnauthorized).not.toHaveBeenCalled();
      expect(client.onForbidden).not.toHaveBeenCalled();
    },
  );
  it("discards an old protected success even when the session changes during body decoding", async () => {
    let finish!: (value: unknown) => void;
    const json = vi.fn(
      () =>
        new Promise((resolve) => {
          finish = resolve;
        }),
    );
    vi.stubGlobal(
      "fetch",
      vi.fn().mockResolvedValue({ ok: true, status: 200, json }),
    );
    const client = new TeamieClient();
    client.csrfToken = "previous-account";
    const pending = client.bootstrap();
    await vi.waitFor(() => expect(json).toHaveBeenCalledOnce());
    client.csrfToken = "current-account";
    finish({ conversations: [{ id: "previous-private-conversation" }] });
    await expect(pending).rejects.toMatchObject({
      status: 409,
      code: "stale_session",
    });
  });
  it("changes the password using the authenticated CSRF-protected endpoint and handles an empty 204", async () => {
    const fetch = vi
      .fn()
      .mockResolvedValue(new Response(null, { status: 204 }));
    vi.stubGlobal("fetch", fetch);
    const client = new TeamieClient();
    client.csrfToken = "current-session";
    expect(
      await client.changePassword(
        "example-old-password",
        "example-new-password",
      ),
    ).toBeUndefined();
    expect(fetch.mock.calls[0][0]).toBe("/api/v1/auth/password");
    const options = fetch.mock.calls[0][1];
    expect(options.method).toBe("POST");
    expect(options.credentials).toBe("same-origin");
    expect(options.cache).toBe("no-store");
    expect(options.headers.get("X-CSRF-Token")).toBe("current-session");
    expect(options.headers.get("Content-Type")).toBe("application/json");
    expect(JSON.parse(options.body)).toEqual({
      currentPassword: "example-old-password",
      newPassword: "example-new-password",
    });
  });
  it.each([
    [400, "invalid_current_password", false],
    [400, "invalid_password", false],
    [429, "rate_limited", false],
    [401, "unauthorized", true],
  ])(
    "only invalidates a password-change session for an actual 401: %s %s",
    async (status, code, unauthorized) => {
      vi.stubGlobal(
        "fetch",
        vi
          .fn()
          .mockResolvedValue(
            new Response(
              JSON.stringify({ error: { code, message: "example error" } }),
              { status: status as number },
            ),
          ),
      );
      const client = new TeamieClient();
      client.csrfToken = "current-session";
      client.onUnauthorized = vi.fn();
      await expect(
        client.changePassword("example-old-password", "example-new-password"),
      ).rejects.toMatchObject({ status, code });
      expect(client.onUnauthorized).toHaveBeenCalledTimes(unauthorized ? 1 : 0);
      expect(client.csrfToken).toBe("current-session");
    },
  );
  it("sends relative same-origin writes with the current CSRF token", async () => {
    const fetch = vi
      .fn()
      .mockResolvedValue(
        new Response(JSON.stringify({ readSeq: 1 }), { status: 200 }),
      );
    vi.stubGlobal("fetch", fetch);
    const client = new TeamieClient();
    client.csrfToken = "current-session";
    await client.read("conversation/id", 1);
    expect(fetch.mock.calls[0][0]).toBe(
      "/api/v1/conversations/conversation%2Fid/read",
    );
    const options = fetch.mock.calls[0][1];
    expect(options.credentials).toBe("same-origin");
    expect(options.headers.get("X-CSRF-Token")).toBe("current-session");
    expect(JSON.parse(options.body)).toEqual({ seq: 1 });
  });
  it("does not let a late unauthorized response from the previous account log out the new account", async () => {
    let finish!: (response: Response) => void;
    vi.stubGlobal(
      "fetch",
      vi.fn(
        () =>
          new Promise<Response>((resolve) => {
            finish = resolve;
          }),
      ),
    );
    const client = new TeamieClient();
    client.csrfToken = "old-session";
    client.onUnauthorized = vi.fn();
    const request = client.bootstrap();
    client.csrfToken = "new-session";
    finish(
      new Response(
        JSON.stringify({ error: { code: "unauthorized", message: "expired" } }),
        { status: 401 },
      ),
    );
    await expect(request).rejects.toBeInstanceOf(ApiError);
    expect(client.onUnauthorized).not.toHaveBeenCalled();
  });
  it.each(["profile", "password"] as const)(
    "does not invalidate a new session for an old %s response with 401",
    async (endpoint) => {
      let finish!: (response: Response) => void;
      vi.stubGlobal(
        "fetch",
        vi.fn(
          () =>
            new Promise<Response>((resolve) => {
              finish = resolve;
            }),
        ),
      );
      const client = new TeamieClient();
      client.csrfToken = "old-session";
      client.onUnauthorized = vi.fn();
      const request =
        endpoint === "profile"
          ? client.profile("旧会话的资料")
          : client.changePassword(
              "example-old-password",
              "example-new-password",
            );
      client.csrfToken = "new-session";
      finish(
        new Response(
          JSON.stringify({
            error: { code: "unauthorized", message: "expired" },
          }),
          { status: 401 },
        ),
      );
      await expect(request).rejects.toMatchObject({ status: 401 });
      expect(client.onUnauthorized).not.toHaveBeenCalled();
      expect(client.csrfToken).toBe("new-session");
    },
  );
  it("rechecks the session after parsing an old unauthorized response", async () => {
    let finishBody!: (value: unknown) => void;
    const json = vi.fn(
      () =>
        new Promise((resolve) => {
          finishBody = resolve;
        }),
    );
    vi.stubGlobal(
      "fetch",
      vi.fn().mockResolvedValue({ ok: false, status: 401, json }),
    );
    const client = new TeamieClient();
    client.csrfToken = "old-session";
    client.onUnauthorized = vi.fn();
    const request = client.profile("旧会话的资料");
    await vi.waitFor(() => expect(json).toHaveBeenCalledOnce());
    client.csrfToken = "new-session";
    finishBody({ error: { code: "unauthorized", message: "expired" } });
    await expect(request).rejects.toMatchObject({ status: 401 });
    expect(client.onUnauthorized).not.toHaveBeenCalled();
  });
  it("invalidates protected cache on a current-account membership denial", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn().mockResolvedValue(
        new Response(
          JSON.stringify({
            error: { code: "forbidden", message: "removed" },
          }),
          { status: 403 },
        ),
      ),
    );
    const client = new TeamieClient();
    client.onForbidden = vi.fn();
    await expect(client.messages("c1")).rejects.toBeInstanceOf(ApiError);
    expect(client.onForbidden).toHaveBeenCalledOnce();
  });
});

describe("platform registration invitation transport", () => {
  it("fetches the public invite-only policy without caching initialization state", async () => {
    const fetch = vi
      .fn()
      .mockResolvedValue(
        new Response(
          JSON.stringify({ mode: "invite", bootstrapRequired: true }),
          { status: 200 },
        ),
      );
    vi.stubGlobal("fetch", fetch);
    const client = new TeamieClient();
    expect(await client.registration()).toEqual({
      mode: "invite",
      bootstrapRequired: true,
    });
    expect(fetch.mock.calls[0][0]).toBe("/api/v1/auth/registration");
    expect(fetch.mock.calls[0][1].cache).toBe("no-store");
    expect(fetch.mock.calls[0][1].body).toBeUndefined();
  });
  it("preserves the server-selected account role and does not send a registration role", async () => {
    const user = {
      id: "u1",
      displayName: "First partner",
      email: "first@example.test",
      kind: "human",
      platformRole: "admin",
      createdAt: "2026-10-16T07:00:00Z",
    };
    const fetch = vi.fn().mockResolvedValue(
      new Response(JSON.stringify({ user, csrfToken: "session-token" }), {
        status: 201,
      }),
    );
    vi.stubGlobal("fetch", fetch);
    const client = new TeamieClient();
    const session = await client.register({
      email: user.email,
      displayName: user.displayName,
      password: "example-only-password",
      inviteCode: "example-single-use-invite",
    });
    expect(session.user.platformRole).toBe("admin");
    expect(JSON.parse(fetch.mock.calls[0][1].body)).toEqual({
      email: user.email,
      displayName: user.displayName,
      password: "example-only-password",
      inviteCode: "example-single-use-invite",
    });
    expect(JSON.parse(fetch.mock.calls[0][1].body)).not.toHaveProperty(
      "platformRole",
    );
  });
  it("creates and revokes registration invitations through Identity with CSRF", async () => {
    const created = {
      invite: {
        id: "invite/id",
        code: "example-one-time-code",
        createdAt: "2026-10-16T07:00:00Z",
        expiresAt: "2026-10-23T07:00:00Z",
      },
      url: "/login?mode=register&inviteCode=example-one-time-code",
    };
    const fetch = vi
      .fn()
      .mockResolvedValueOnce(
        new Response(JSON.stringify(created), { status: 201 }),
      )
      .mockResolvedValueOnce(new Response(null, { status: 204 }));
    vi.stubGlobal("fetch", fetch);
    const client = new TeamieClient();
    client.csrfToken = "admin-session";
    expect(await client.createRegistrationInvite()).toEqual(created);
    expect(fetch.mock.calls[0][0]).toBe("/api/v1/auth/admin/invites");
    expect(fetch.mock.calls[0][1].method).toBe("POST");
    expect(fetch.mock.calls[0][1].body).toBe("{}");
    expect(fetch.mock.calls[0][1].headers.get("X-CSRF-Token")).toBe(
      "admin-session",
    );
    await client.revokeRegistrationInvite("invite/id");
    expect(fetch.mock.calls[1][0]).toBe(
      "/api/v1/auth/admin/invites/invite%2Fid",
    );
    expect(fetch.mock.calls[1][1].method).toBe("DELETE");
    expect(fetch.mock.calls[1][1].headers.get("X-CSRF-Token")).toBe(
      "admin-session",
    );
  });
  it("surfaces server administrator denial without granting workspace access or clearing membership data", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn().mockResolvedValue(
        new Response(
          JSON.stringify({
            error: { code: "forbidden", message: "admin required" },
          }),
          { status: 403 },
        ),
      ),
    );
    const client = new TeamieClient();
    client.onForbidden = vi.fn();
    await expect(client.registrationInvites()).rejects.toMatchObject({
      status: 403,
      code: "forbidden",
    });
    expect(client.onForbidden).not.toHaveBeenCalled();
  });
});

describe("Agent and model gateway boundaries", () => {
  const profile: Agent = {
    id: "agent-profile",
    principalId: "agent-profile",
    ownerId: "owner",
    ownerName: "创建者",
    name: "团队伙伴",
    description: "整理团队想法",
    workspaceIds: ["visible-team", "private-team"],
    enabled: true,
    createdAt: "2026-10-16T07:00:00Z",
    updatedAt: "2026-10-16T07:00:00Z",
  };
  const unsafeProfile = {
    ...profile,
    revision: 42,
    runtimeState: "running",
    sessionId: "SESSION-SENTINEL",
    lastActiveAt: "ACTIVITY-SENTINEL",
    lastError: "ERROR-SENTINEL",
    deletedAt: "DELETE-SENTINEL",
    activeRunId: "RUN-ID-SENTINEL",
    runs: [{ id: "RUN-ID-SENTINEL", inputCount: 111 }],
    tasks: [
      { id: "TASK-ID-SENTINEL", description: "TASK-DESCRIPTION-SENTINEL" },
    ],
    events: [{ toolName: "TOOL-SENTINEL", errorCode: "ERROR-CODE-SENTINEL" }],
  };
  it("projects only public Agent profile fields from every list/read/write response", async () => {
    const fetch = vi.fn(
      async (url: string) =>
        new Response(
          JSON.stringify(
            url.endsWith("/agents")
              ? { agents: [unsafeProfile], agent: unsafeProfile }
              : { agent: unsafeProfile },
          ),
          { status: 200 },
        ),
    );
    vi.stubGlobal("fetch", fetch);
    const client = new TeamieClient();
    const values = [
      (await client.agents()).agents[0],
      (await client.agent(profile.id)).agent,
      (
        await client.createAgent({
          name: profile.name,
          workspaceIds: profile.workspaceIds,
        }, "create-profile-test")
      ).agent,
      (await client.updateAgent(profile.id, { enabled: false })).agent,
    ];
    for (const value of values) {
      expect(value).toEqual(profile);
      expect(JSON.stringify(value)).not.toContain("SENTINEL");
    }
    expect(fetch.mock.calls.map(([url]) => url)).toEqual([
      "/api/v1/agents",
      "/api/v1/agents/agent-profile",
      "/api/v1/agents",
      "/api/v1/agents/agent-profile",
    ]);
  });
  it("limits discovery metadata to the current workspace even if another selected team is returned", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(
        async () =>
          new Response(JSON.stringify({ agents: [unsafeProfile] }), {
            status: 200,
          }),
      ),
    );
    const discovered = await new TeamieClient().workspaceAgents("visible-team");
    expect(discovered.agents[0]).toEqual({
      ...profile,
      workspaceIds: ["visible-team"],
    });
    expect(JSON.stringify(discovered)).not.toMatch(/private-team|SENTINEL/);
  });
  it("does not provide runtime, task, event or recovery browser methods or a public arbitrary-path transport", () => {
    const client = new TeamieClient();
    for (const method of [
      "request",
      "agentRuntime",
      "agentRuns",
      "agentRun",
      "agentTasks",
      "agentTask",
      "agentEvents",
      "agentEventsURL",
      "cancelAgentRun",
      "cancelAgentTask",
      "retryAgentRun",
    ]) {
      expect(client).not.toHaveProperty(method);
    }
  });
  it("sends only basic profile changes even when an input object includes internal metadata", async () => {
    const fetch = vi.fn<typeof globalThis.fetch>(
      async () =>
        new Response(JSON.stringify({ agent: unsafeProfile }), { status: 200 }),
    );
    vi.stubGlobal("fetch", fetch);
    const client = new TeamieClient();
    await client.createAgent(unsafeProfile, "create-unsafe-test");
    await client.updateAgent(profile.id, { ...unsafeProfile, enabled: false });
    for (const call of fetch.mock.calls) {
      const options = call[1] as RequestInit;
      const body = JSON.parse(options.body as string);
      expect(Object.keys(body).sort()).toEqual([
        "description",
        "enabled",
        "name",
        "workspaceIds",
      ]);
      expect(JSON.stringify(body)).not.toContain("SENTINEL");
      expect(body).not.toHaveProperty("ownerId");
    }
  });
  it("strips any accidentally returned credential fields from gateway read and save results", async () => {
    const response = {
      routing: { defaultModelId: "default", effectiveModelId: "default" },
      webSearch: {
        provider: "tavily",
        hasApiKey: true,
        enabled: true,
        configured: true,
        apiKey: "example-never-returned-tavily-key",
      },
      config: {
        baseUrl: "https://model.example.test/v1",
        model: "model-id",
        hasApiKey: true,
        apiKey: "example-never-returned-key",
        encryptedApiKey: "example-ciphertext",
        enabled: true,
        configured: true,
        updatedAt: "2026-10-16T07:00:00Z",
        webSearch: {
          provider: "tavily",
          hasApiKey: true,
          enabled: true,
          configured: true,
          apiKey: "example-never-returned-tavily-key",
        },
      },
      status: "ready",
      apiKey: "example-top-level-secret",
    };
    const fetch = vi
      .fn()
      .mockImplementation(
        async () => new Response(JSON.stringify(response), { status: 200 }),
      );
    vi.stubGlobal("fetch", fetch);
    const client = new TeamieClient();
    client.csrfToken = "admin-session";
    const read = await client.modelGateway();
    const saved = await client.saveWebSearch({
      enabled: true,
      apiKey: "example-tavily-request-key",
    });
    const searchCall = fetch.mock.calls.at(-1)!;
    expect(searchCall[0]).toBe("/api/v1/admin/model-gateway/web-search");
    expect(JSON.parse((searchCall[1] as RequestInit).body as string)).toEqual({
      enabled: true,
      apiKey: "example-tavily-request-key",
    });
    for (const value of [read, saved]) {
      expect(JSON.stringify(value)).not.toContain("example-never-returned-key");
      expect(JSON.stringify(value)).not.toContain(
        "example-never-returned-tavily-key",
      );
      expect(JSON.stringify(value)).not.toContain("example-ciphertext");
      expect(JSON.stringify(value)).not.toContain("example-top-level-secret");
      expect(value.config).not.toHaveProperty("apiKey");
      expect(value.config.webSearch).toEqual({
        provider: "tavily",
        hasApiKey: true,
        enabled: true,
        configured: true,
      });
    }
    expect(fetch.mock.calls[1][0]).toBe(
      "/api/v1/admin/model-gateway/web-search",
    );
    expect(fetch.mock.calls[1][0]).not.toContain("example-request-key");
    expect(fetch.mock.calls[1][1].method).toBe("PATCH");
    expect(fetch.mock.calls[1][1].headers.get("X-CSRF-Token")).toBe(
      "admin-session",
    );
  });
  it("keeps Agent ownership checks on the server and creates group members through the shared IM endpoint", async () => {
    const fetch = vi
      .fn()
      .mockResolvedValueOnce(
        new Response(
          JSON.stringify({
            error: { code: "forbidden", message: "owner only" },
          }),
          { status: 403 },
        ),
      )
      .mockResolvedValueOnce(
        new Response(JSON.stringify({ conversation: { id: "group-1" } }), {
          status: 200,
        }),
      );
    vi.stubGlobal("fetch", fetch);
    const client = new TeamieClient();
    client.csrfToken = "human-session";
    client.onForbidden = vi.fn();
    await expect(
      client.updateAgent("other-agent", { enabled: false }),
    ).rejects.toMatchObject({ status: 403 });
    expect(client.onForbidden).not.toHaveBeenCalled();
    await client.addConversationMember("group-1", "agent-1");
    expect(fetch.mock.calls[1][0]).toBe(
      "/api/v1/conversations/group-1/members",
    );
    expect(JSON.parse(fetch.mock.calls[1][1].body)).toEqual({
      userId: "agent-1",
    });
    expect(fetch.mock.calls[1][1].headers.get("X-CSRF-Token")).toBe(
      "human-session",
    );
  });
  it("only tests the saved model through an explicit dedicated POST without credentials", async () => {
    const fetch = vi
      .fn()
      .mockResolvedValue(
        new Response(
          JSON.stringify({ ok: true, model: "saved-model", latencyMs: 32 }),
          { status: 200 },
        ),
      );
    vi.stubGlobal("fetch", fetch);
    const client = new TeamieClient();
    client.csrfToken = "admin-session";
    expect(await client.testModelGateway()).toMatchObject({
      ok: true,
      model: "saved-model",
    });
    expect(fetch.mock.calls[0][0]).toBe("/api/v1/admin/model-gateway/test");
    expect(JSON.parse(fetch.mock.calls[0][1].body)).toEqual({});
  });
  it("exposes a public model catalog without provider URLs or secrets and supports admin provider + model profile CRUD", async () => {
    const unsafeCatalog = {
      defaultModelId: "deepseek-r1",
      models: [
        {
          id: "deepseek-r1",
          displayName: "DeepSeek R1",
          description: "推理模型",
          contextWindowTokens: 65536,
          supportsVision: true,
          isDefault: true,
          baseUrl: "https://never-returned-base-url.example.test/v1",
          apiKey: "sk-never-returned-secret",
          model: "deepseek-reasoner",
        },
      ],
    };
    const adminGatewayPayload = {
      routing: {
        defaultModelId: "deepseek-r1",
        effectiveModelId: "deepseek-r1",
      },
      webSearch: {
        provider: "tavily",
        hasApiKey: false,
        enabled: false,
        configured: false,
      },
      config: {
        baseUrl: "https://model.example.test/v1",
        model: "deepseek-reasoner",
        hasApiKey: true,
        enabled: true,
        configured: true,
        updatedAt: "2026-10-16T07:00:00Z",
      },
      status: "ready",
      defaultModelId: "deepseek-r1",
      providers: [
        {
          id: "deepseek-prov",
          displayName: "DeepSeek 官方",
          baseUrl: "https://model.example.test/v1",
          hasApiKey: true,
          enabled: true,
          configured: true,
          modelCount: 1,
          updatedAt: "2026-10-16T07:00:00Z",
          apiKey: "sk-never-returned-provider-secret",
        },
      ],
      models: [
        {
          id: "deepseek-r1",
          providerId: "deepseek-prov",
          providerDisplayName: "DeepSeek 官方",
          providerEnabled: true,
          displayName: "DeepSeek R1",
          description: "推理模型",
          baseUrl: "https://model.example.test/v1",
          model: "deepseek-reasoner",
          contextWindowTokens: 65536,
          supportsVision: true,
          hasApiKey: true,
          enabled: true,
          effectiveEnabled: true,
          configured: true,
          isDefault: true,
          updatedAt: "2026-10-16T07:00:00Z",
          apiKey: "sk-never-returned-secret",
        },
      ],
    };
    const fetch = vi
      .fn()
      .mockResolvedValueOnce(
        new Response(JSON.stringify(unsafeCatalog), { status: 200 }),
      )
      .mockResolvedValueOnce(
        new Response(JSON.stringify(adminGatewayPayload), { status: 201 }),
      )
      .mockResolvedValueOnce(
        new Response(JSON.stringify(adminGatewayPayload), { status: 201 }),
      )
      .mockResolvedValueOnce(
        new Response(JSON.stringify(adminGatewayPayload), { status: 200 }),
      )
      .mockResolvedValueOnce(
        new Response(JSON.stringify(adminGatewayPayload), { status: 200 }),
      );
    vi.stubGlobal("fetch", fetch);
    const client = new TeamieClient();
    client.csrfToken = "admin-session";
    const catalog = await client.modelCatalog();
    expect(catalog).toEqual({
      defaultModelId: "deepseek-r1",
      models: [
        {
          id: "deepseek-r1",
          displayName: "DeepSeek R1",
          description: "推理模型",
          contextWindowTokens: 65536,
          supportsVision: true,
          isDefault: true,
        },
      ],
    });
    expect(JSON.stringify(catalog)).not.toContain("never-returned");
    const createdProvider = await client.createModelProvider({
      id: "deepseek-prov",
      displayName: "DeepSeek 官方",
      baseUrl: "https://model.example.test/v1",
      apiKey: "sk-write-only",
      enabled: true,
    });
    expect(JSON.stringify(createdProvider)).not.toContain(
      "sk-never-returned-provider-secret",
    );
    expect(createdProvider.providers?.[0]?.id).toBe("deepseek-prov");
    const created = await client.createModelProfile({
      id: "deepseek-r1",
      providerId: "deepseek-prov",
      displayName: "DeepSeek R1",
      model: "deepseek-reasoner",
      enabled: true,
      contextWindowTokens: 65536,
    });
    expect(JSON.stringify(created)).not.toContain("sk-never-returned-secret");
    expect(created.models?.[0]?.id).toBe("deepseek-r1");
    expect(created.models?.[0]?.providerId).toBe("deepseek-prov");
    expect(created.models?.[0]?.supportsVision).toBe(true);
    await client.updateModelProvider("deepseek-prov", { enabled: false });
    await client.deleteModelProvider("deepseek-prov");
    expect(fetch.mock.calls[0][0]).toBe("/api/v1/model-gateway/catalog");
    expect(fetch.mock.calls[1][0]).toBe(
      "/api/v1/admin/model-gateway/providers",
    );
    expect(fetch.mock.calls[2][0]).toBe("/api/v1/admin/model-gateway/models");
    expect(fetch.mock.calls[3][0]).toBe(
      "/api/v1/admin/model-gateway/providers/deepseek-prov",
    );
    expect(fetch.mock.calls[3][1].method).toBe("PATCH");
    expect(fetch.mock.calls[4][0]).toBe(
      "/api/v1/admin/model-gateway/providers/deepseek-prov",
    );
    expect(fetch.mock.calls[4][1].method).toBe("DELETE");
  });
});

describe("IDL_ROUTES and generated Thrift DTO contracts", () => {
  it("exports typed route metadata for Identity, Chat, Realtime, AgentControl, and ModelGateway services", () => {
    expect(IDL_ROUTES.GetSession).toEqual({
      service: "IdentityHTTPService",
      namespace: "im.identity",
      method: "GET",
      path: "/api/v1/auth/session",
      clientPath: "/auth/session",
      requestType: "GetSessionReq",
      responseType: "SessionResp",
    });
    expect(IDL_ROUTES.GetBootstrap).toEqual({
      service: "ChatHTTPService",
      namespace: "im.chat",
      method: "GET",
      path: "/api/v1/bootstrap",
      clientPath: "/bootstrap",
      requestType: "GetBootstrapReq",
      responseType: "BootstrapResp",
    });
    expect(IDL_ROUTES.SendMessage).toEqual({
      service: "ChatHTTPService",
      namespace: "im.chat",
      method: "POST",
      path: "/api/v1/conversations/:id/messages",
      clientPath: "/conversations/:id/messages",
      requestType: "SendMessageReq",
      responseType: "MessageResp",
    });
    expect(IDL_ROUTES.ConnectWS).toEqual({
      service: "RealtimeWSService",
      namespace: "im.realtime",
      method: "GET",
      path: "/api/v1/ws",
      clientPath: "/ws",
      requestType: "ConnectWSReq",
      responseType: "EmptyResp",
    });
    expect(IDL_ROUTES.ListOwnedAgents).toEqual({
      service: "AgentControlHTTPService",
      namespace: "agent.control",
      method: "GET",
      path: "/api/v1/agents",
      clientPath: "/agents",
      requestType: "ListOwnedAgentsReq",
      responseType: "AgentListResp",
    });
    expect(IDL_ROUTES.UpdateAdminModelConfig).toEqual({
      service: "ModelGatewayHTTPService",
      namespace: "agent.gateway",
      method: "PUT",
      path: "/api/v1/admin/model-gateway",
      clientPath: "/admin/model-gateway",
      requestType: "UpdateAdminModelConfigReq",
      responseType: "AdminModelConfigResp",
    });
    expect("GenerateChat" in IDL_ROUTES).toBe(false);
    expect("WebSearch" in IDL_ROUTES).toBe(false);
    expect("WebExtract" in IDL_ROUTES).toBe(false);
    for (const route of Object.values(IDL_ROUTES)) {
      expect(route.path.startsWith("/internal/")).toBe(false);
    }
  });

  it("verifies generated.ts is in sync with contracts/*.thrift and excludes internal runtime DTOs", () => {
    const repoRoot = path.resolve(process.cwd(), "../..");
    const codegenScript = path.join(
      repoRoot,
      "tools/thrift-ts-codegen/index.mjs",
    );
    const generatedFile = path.join(
      repoRoot,
      "packages/api-client/src/generated.ts",
    );
    execFileSync(process.execPath, [codegenScript, "--check"], {
      stdio: "pipe",
    });
    const source = fs.readFileSync(generatedFile, "utf8");
    expect(source).not.toContain("ChatCallReq");
    expect(source).not.toContain("StreamEventFrameDTO");
    expect(source).not.toContain("WebSearchReq");
    expect(source).not.toContain("WebExtractReq");
    expect(source).toContain("export type LogoutReq = Record<string, never>;");
  });

  it("aligns TeamieClient transport requests with generated IDL_ROUTES and Thrift DTO contracts", async () => {
    const userDto: UserDTO = {
      id: "u-1",
      email: "member@example.test",
      displayName: "Member",
      kind: "human",
      platformRole: "user",
      createdAt: "2026-10-23T00:00:00Z",
    };
    const sessionDto: SessionResp = {
      user: userDto,
      csrfToken: "csrf-1",
    };
    const bootstrapDto: BootstrapResp = {
      user: userDto,
      workspaces: [],
      conversations: [],
      capabilities: { chat: true },
      flagsRevision: "r1",
      syncCursor: "0",
      attachmentLimits: { maxFileBytes: 1024, maxFilesPerMessage: 4 },
    };
    const messageDto: MessageDTO = {
      id: "m-1",
      conversationId: "c-1",
      senderId: "u-1",
      senderName: "Member",
      senderKind: "human",
      clientMessageId: "cm-1",
      seq: 1,
      body: "hello",
      createdAt: "2026-10-23T00:00:00Z",
    };
    const agentDto: PublicAgentDTO = {
      id: "a-1",
      principalId: "a-1",
      ownerId: "u-1",
      ownerName: "Member",
      name: "Helper",
      description: "Desc",
      workspaceIds: ["w-1"],
      enabled: true,
      createdAt: "2026-10-23T00:00:00Z",
      updatedAt: "2026-10-23T00:00:00Z",
    };
    const wsClientFrame: RealtimeClientFrame = {
      type: "typing",
      conversationId: "c-1",
      isTyping: true,
    };
    const wsServerFrame: RealtimeServerFrame = {
      type: "typing.updated",
      conversationId: "c-1",
      userId: "u-1",
      displayName: "Member",
      isTyping: true,
    };
    expect(wsClientFrame.type).toBe("typing");
    expect(wsServerFrame.type).toBe("typing.updated");

    const fetch = vi
      .fn()
      .mockResolvedValueOnce(
        new Response(JSON.stringify(sessionDto), { status: 200 }),
      )
      .mockResolvedValueOnce(
        new Response(JSON.stringify(bootstrapDto), { status: 200 }),
      )
      .mockResolvedValueOnce(
        new Response(JSON.stringify({ message: messageDto }), { status: 201 }),
      )
      .mockResolvedValueOnce(
        new Response(JSON.stringify({ agents: [agentDto] }), { status: 200 }),
      );
    vi.stubGlobal("fetch", fetch);

    const client = new TeamieClient();
    client.csrfToken = sessionDto.csrfToken;
    await client.session();
    await client.bootstrap();
    await client.send("c-1", { clientMessageId: "cm-1", body: "hello" });
    await client.agents();

    expect(fetch.mock.calls[0][0]).toBe(IDL_ROUTES.GetSession.path);
    expect(fetch.mock.calls[1][0]).toBe(IDL_ROUTES.GetBootstrap.path);
    expect(fetch.mock.calls[2][0]).toBe(
      IDL_ROUTES.SendMessage.path.replace(":id", "c-1"),
    );
    expect(fetch.mock.calls[2][1].method).toBe(IDL_ROUTES.SendMessage.method);
    expect(fetch.mock.calls[3][0]).toBe(IDL_ROUTES.ListOwnedAgents.path);
  });
});

it("passes attachment cancellation and preserves Retry-After for transfer saturation", async () => {
  const client = new TeamieClient();
  const controller = new AbortController();
  const fetch = vi
    .fn()
    .mockResolvedValue(
      new Response(JSON.stringify({ error: { code: "attachment_busy" } }), {
        status: 429,
        headers: { "Retry-After": "2" },
      }),
    );
  vi.stubGlobal("fetch", fetch);
  await expect(
    client.attachmentContent("c", "f", controller.signal),
  ).rejects.toMatchObject({ status: 429, retryAfterMs: 2000 });
  expect(fetch.mock.calls[0][1].signal).toBe(controller.signal);
});

describe("model gateway ops & usage endpoints", () => {
  it("queries /api/v1/admin/model-gateway/ops and /usage with CSRF and encoded filters", async () => {
    const fetch = vi
      .fn()
      .mockResolvedValueOnce(
        new Response(
          JSON.stringify({
            capturedAt: "2026-12-14T10:00:00Z",
            capacity: {
              globalSlotsUsed: 1,
              globalSlotsMax: 8,
              webSlotsUsed: 0,
              webSlotsMax: 4,
              activeCallsTotal: 1,
              queuedTotal: 0,
            },
            providers: [],
            models: [],
          }),
          { status: 200 },
        ),
      )
      .mockResolvedValueOnce(
        new Response(
          JSON.stringify({
            window: "7d",
            from: "2026-12-07T10:00:00Z",
            to: "2026-12-14T10:00:00Z",
            bucketSeconds: 21600,
            retentionDays: 30,
            retentionMaxRows: 100000,
            summary: {
              totalCalls: 0,
              successCalls: 0,
              errorCalls: 0,
              canceledCalls: 0,
              successRate: 0,
              promptTokens: 0,
              completionTokens: 0,
              totalTokens: 0,
              avgLatencyMs: 0,
              p50LatencyMs: 0,
              p95LatencyMs: 0,
              avgQueueWaitMs: 0,
              p95FirstTokenMs: 0,
              rateLimitedCalls: 0,
              busyRejectedCalls: 0,
              retriedCalls: 0,
              retryRecoveredCalls: 0,
              fallbackCalls: 0,
            },
            timeseries: [],
            byModel: [],
            byProvider: [],
            errors: [],
          }),
          { status: 200 },
        ),
      );
    vi.stubGlobal("fetch", fetch);
    const client = new TeamieClient();
    client.csrfToken = "admin-token";

    await client.modelGatewayOps();
    await client.modelGatewayUsage({
      window: "7d",
      providerId: "prov-1",
      modelId: "mod-1",
      includeAdminTests: true,
    });

    expect(fetch.mock.calls[0][0]).toBe(IDL_ROUTES.GetAdminModelGatewayOps.path);
    expect(fetch.mock.calls[0][1].headers.get("X-CSRF-Token")).toBe(
      "admin-token",
    );

    const usageUrl = new URL(fetch.mock.calls[1][0], "https://example.test");
    expect(usageUrl.pathname).toBe(IDL_ROUTES.GetAdminModelGatewayUsage.path);
    expect(Object.fromEntries(usageUrl.searchParams)).toEqual({
      window: "7d",
      providerId: "prov-1",
      modelId: "mod-1",
      includeAdminTests: "true",
    });
    expect(fetch.mock.calls[1][1].headers.get("X-CSRF-Token")).toBe(
      "admin-token",
    );
  });

  it("encodes fileType filter on global message search", async () => {
    const fetch = vi
      .fn()
      .mockResolvedValueOnce(
        new Response(JSON.stringify({ items: [] }), { status: 200 }),
      );
    vi.stubGlobal("fetch", fetch);
    const client = new TeamieClient();
    client.csrfToken = "user-token";

    await client.searchGlobalMessages({
      conversationId: "c-1",
      senderId: "u-2",
      fileType: "document",
      limit: 20,
    });

    const url = new URL(fetch.mock.calls[0][0], "https://example.test");
    expect(url.pathname).toBe(IDL_ROUTES.SearchMessages.path);
    expect(Object.fromEntries(url.searchParams)).toEqual({
      conversationId: "c-1",
      senderId: "u-2",
      fileType: "document",
      limit: "20",
    });
  });

  it("calls avatar and status endpoints and builds versioned avatar URLs", async () => {
    const user = {
      id: "u-1",
      email: "a@example.com",
      displayName: "Alice",
      kind: "human",
      platformRole: "user",
      createdAt: "2026-01-01T00:00:00Z",
      avatarVersion: "0123456789abcdef",
      status: { emoji: "💻", text: "专注中", availability: "dnd" },
    };
    const fetch = vi
      .fn()
      .mockResolvedValueOnce(
        new Response(JSON.stringify({ user }), { status: 200 }),
      )
      .mockResolvedValueOnce(
        new Response(JSON.stringify({ user }), { status: 200 }),
      )
      .mockResolvedValueOnce(
        new Response(JSON.stringify({ user: { ...user, avatarVersion: undefined } }), { status: 200 }),
      );
    vi.stubGlobal("fetch", fetch);
    const client = new TeamieClient();
    client.csrfToken = "user-token";

    expect(client.userAvatarUrl("u/1", "0123456789abcdef")).toBe(
      "/api/v1/auth/users/u%2F1/avatar?v=0123456789abcdef",
    );
    expect(client.userAvatarUrl("u-1", "")).toBe("");

    await client.updateStatus({ emoji: "💻", text: "专注中", availability: "dnd" });
    expect(fetch.mock.calls[0][0]).toBe(IDL_ROUTES.UpdateStatus.path);
    expect(fetch.mock.calls[0][1].method).toBe("PUT");
    expect(JSON.parse(fetch.mock.calls[0][1].body)).toEqual({
      emoji: "💻",
      text: "专注中",
      availability: "dnd",
    });

    await client.uploadAvatar(new Blob(["png"], { type: "image/png" }), "a.png");
    expect(fetch.mock.calls[1][0]).toBe(IDL_ROUTES.UploadAvatar.path);
    expect(fetch.mock.calls[1][1].method).toBe("PUT");
    expect(fetch.mock.calls[1][1].body).toBeInstanceOf(FormData);

    await client.deleteAvatar();
    expect(fetch.mock.calls[2][0]).toBe(IDL_ROUTES.DeleteAvatar.path);
    expect(fetch.mock.calls[2][1].method).toBe("DELETE");
  });

  it("preserves optional avatarVersion and status when normalizing users", async () => {
    const fetch = vi.fn().mockResolvedValueOnce(
      new Response(
        JSON.stringify({
          users: [
            {
              id: "u-avatar",
              email: "avatar@example.com",
              displayName: "Avatar User",
              kind: "human",
              platformRole: "member",
              createdAt: "2026-12-28T00:00:00Z",
              avatarVersion: "0123456789abcdef",
              status: {
                emoji: "🎯",
                text: "Deep work",
                availability: "busy",
                expiresAt: "2026-12-28T09:00:00Z",
              },
            },
          ],
        }),
        { status: 200 },
      ),
    );
    vi.stubGlobal("fetch", fetch);
    const client = new TeamieClient();
    const res = await client.platformUsers();
    expect(res.users).toHaveLength(1);
    expect(res.users[0].avatarVersion).toBe("0123456789abcdef");
    expect(res.users[0].status).toEqual({
      emoji: "🎯",
      text: "Deep work",
      availability: "busy",
      expiresAt: "2026-12-28T09:00:00Z",
    });
  });
});
