#!/usr/bin/env python3
"""Deterministic CI mock-upstream-LLM live Agent turn acceptance harness.

Runs against the fresh disposable stack spun up by ops/ci-agent-acceptance.sh on
Linux using an in-process HTTPS OpenAI-compatible mock server bound to an
ephemeral loopback alias (192.88.99.1) with a scratch CA/leaf cert passed only to
llm-gateway via SSL_CERT_FILE. Never calls any external LLM provider.

Verifies the full live Agent TurnLoop end-to-end across Identity, Chat,
Realtime, Agent Control Plane, Agent Runtime (Eino v0.10.0-alpha.35), and
LLM Gateway (Hertz SSE + OpenAI streaming codec + gateway_usage accounting):
1. Step 1 streams private assistant text + an `im_send_message` tool call
   targeting the active DM with `replyToId`.
2. Step 2 receives the committed `im_send_message` tool observation and streams
   final private assistant text with `finish_reason: "stop"`.
3. Only the explicit `im_send_message` body reaches IM (zero private model text
   leakage) with the exact `replyToId`.
4. `GET /api/v1/admin/model-gateway/usage?window=1h` records 2 successful calls,
   106 prompt tokens (42 + 64), and 25 completion tokens (18 + 7).
"""
from __future__ import annotations

import http.cookiejar
import http.server
import ipaddress
import json
import os
from pathlib import Path
import re
import secrets
import ssl
import stat
import threading
import time
import urllib.error
import urllib.parse
import urllib.request
import uuid


ORIGIN = os.environ.get("TEAMIE_ACCEPTANCE_URL", "http://127.0.0.1:8080").rstrip("/")
IDENTITY = os.environ.get("TEAMIE_IDENTITY_URL", ORIGIN).rstrip("/")
CHAT = os.environ.get("TEAMIE_CHAT_URL", ORIGIN).rstrip("/")
CONTROL = os.environ.get("TEAMIE_CONTROL_URL", ORIGIN).rstrip("/")
GATEWAY = os.environ.get("TEAMIE_GATEWAY_URL", ORIGIN).rstrip("/")
TIMEOUT = min(120.0, max(10.0, float(os.environ.get("TEAMIE_LIVE_TURN_TIMEOUT", "60"))))


def require(condition: bool, message: str) -> None:
    if not condition:
        raise AssertionError(message)


def loopback_url(value: str) -> None:
    url = urllib.parse.urlsplit(value)
    require(url.scheme in ("http", "https") and bool(url.hostname), "Loopback service URL required")
    host = url.hostname or ""
    if host != "localhost":
        require(ipaddress.ip_address(host).is_loopback, "Remote service URLs are forbidden")


def base_for(path: str) -> str:
    if path.startswith("/api/v1/auth/"):
        return IDENTITY
    if path.startswith("/api/v1/admin/model-gateway") or path.startswith("/api/v1/model-gateway"):
        return GATEWAY
    if path.startswith("/api/v1/agents") or re.match(r"^/api/v1/workspaces/[^/]+/agents(?:[/?]|$)", path):
        return CONTROL
    return CHAT


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, request, response, code, message, headers, target):
        raise AssertionError("Disposable service redirects are forbidden")


class Client:
    def __init__(self) -> None:
        self.cookies = http.cookiejar.CookieJar()
        self.opener = urllib.request.build_opener(NoRedirect(), urllib.request.HTTPCookieProcessor(self.cookies))
        self.csrf = ""
        self.user: dict = {}

    def call(
        self,
        method: str,
        path: str,
        body: dict | None = None,
        status: int | tuple[int, ...] = 200,
    ) -> dict:
        headers = {"Origin": ORIGIN, "Accept": "application/json"}
        if method not in ("GET", "HEAD") and self.csrf:
            headers["X-CSRF-Token"] = self.csrf
        if method == "POST" and path == "/api/v1/agents":
            headers["Idempotency-Key"] = secrets.token_hex(16)
        payload = None
        if body is not None:
            payload = json.dumps(body).encode("utf-8")
            headers["Content-Type"] = "application/json"
        req = urllib.request.Request(base_for(path) + path, data=payload, method=method, headers=headers)
        try:
            resp = self.opener.open(req, timeout=20)
        except urllib.error.HTTPError as err:
            resp = err
        with resp:
            raw = resp.read()
            result = json.loads(raw) if raw else {}
            expected = (status,) if isinstance(status, int) else status
            code = result.get("error", {}).get("code", "") if isinstance(result, dict) else ""
            require(
                resp.status in expected,
                f"{method} {path} expected {expected}, got {resp.status} (code={code})",
            )
            return result

    def login_fixture(self, account: dict) -> None:
        res = self.call("POST", "/api/v1/auth/login", {"email": account["email"], "password": account["password"]})
        self.user, self.csrf = res["user"], res["csrfToken"]
        require(bool(self.csrf) and self.user.get("id") == account.get("id"), "Fixture login failed")


def wait_until(description: str, check, timeout: float = TIMEOUT):
    deadline = time.monotonic() + timeout
    while time.monotonic() < deadline:
        val = check()
        if val:
            return val
        time.sleep(0.25)
    raise AssertionError(description + " did not become true within deadline")


class MockOpenAIState:
    def __init__(self, expected_key: str, model_name: str, nonce: str) -> None:
        self.expected_key = expected_key
        self.model_name = model_name
        self.nonce = nonce
        self.private_thought_1 = f"PRIVATE_THOUGHT_NEVER_LEAK_{nonce}"
        self.private_thought_2 = f"PRIVATE_FINAL_NEVER_LEAK_{nonce}"
        self.expected_reply = f"Live turn ack {nonce}"
        self.trigger_ready = threading.Event()
        self.conversation_id = ""
        self.trigger_message_id = ""
        self.lock = threading.Lock()
        self.step_requests: list[dict] = []
        self.errors: list[str] = []


def start_mock_openai_server(
    bind_host: str,
    cert_path: str,
    key_path: str,
    state: MockOpenAIState,
) -> tuple[http.server.ThreadingHTTPServer, int]:
    class Handler(http.server.BaseHTTPRequestHandler):
        protocol_version = "HTTP/1.1"

        def log_message(self, format: str, *args) -> None:  # noqa: A002
            return

        def do_POST(self) -> None:  # noqa: N802
            if self.path != "/v1/chat/completions":
                self.send_response(404)
                self.send_header("Content-Length", "0")
                self.end_headers()
                return
            if self.headers.get("Authorization") != f"Bearer {state.expected_key}":
                self.send_response(401)
                self.send_header("Content-Length", "0")
                self.end_headers()
                return
            length = int(self.headers.get("Content-Length") or "0")
            raw = self.rfile.read(length)
            try:
                req = json.loads(raw)
            except json.JSONDecodeError as exc:
                with state.lock:
                    state.errors.append(f"invalid json: {exc}")
                self.send_response(400)
                self.send_header("Content-Length", "0")
                self.end_headers()
                return

            messages = req.get("messages") or []
            has_tool_result = any(
                isinstance(m, dict) and m.get("role") == "tool"
                for m in messages
            )
            is_stream = bool(req.get("stream"))
            with state.lock:
                state.step_requests.append(
                    {
                        "stream": is_stream,
                        "has_tool_result": has_tool_result,
                        "raw_text": raw.decode("utf-8", errors="replace"),
                    }
                )

            if not is_stream:
                payload = json.dumps(
                    {
                        "id": "chatcmpl-live-unary",
                        "object": "chat.completion",
                        "created": 1700000000,
                        "model": state.model_name,
                        "choices": [
                            {
                                "index": 0,
                                "message": {"role": "assistant", "content": "OK"},
                                "finish_reason": "stop",
                            }
                        ],
                        "usage": {"prompt_tokens": 10, "completion_tokens": 2, "total_tokens": 12},
                    }
                ).encode("utf-8")
                self.send_response(200)
                self.send_header("Content-Type", "application/json")
                self.send_header("Content-Length", str(len(payload)))
                self.end_headers()
                self.wfile.write(payload)
                return

            if not has_tool_result:
                if not state.trigger_ready.wait(timeout=10.0):
                    with state.lock:
                        state.errors.append("trigger metadata not set before step 1")
                    self.send_response(500)
                    self.send_header("Content-Length", "0")
                    self.end_headers()
                    return
                tool_args = json.dumps(
                    {
                        "conversationId": state.conversation_id,
                        "body": state.expected_reply,
                        "replyToId": state.trigger_message_id,
                    },
                    separators=(",", ":"),
                )
                chunks = [
                    {
                        "id": "chatcmpl-live-step1",
                        "object": "chat.completion.chunk",
                        "created": 1700000000,
                        "model": state.model_name,
                        "choices": [
                            {
                                "index": 0,
                                "delta": {
                                    "role": "assistant",
                                    "content": state.private_thought_1,
                                },
                                "finish_reason": None,
                            }
                        ],
                    },
                    {
                        "id": "chatcmpl-live-step1",
                        "object": "chat.completion.chunk",
                        "created": 1700000000,
                        "model": state.model_name,
                        "choices": [
                            {
                                "index": 0,
                                "delta": {
                                    "tool_calls": [
                                        {
                                            "index": 0,
                                            "id": f"call_live_{state.nonce}",
                                            "type": "function",
                                            "function": {
                                                "name": "im_send_message",
                                                "arguments": tool_args,
                                            },
                                        }
                                    ]
                                },
                                "finish_reason": None,
                            }
                        ],
                    },
                    {
                        "id": "chatcmpl-live-step1",
                        "object": "chat.completion.chunk",
                        "created": 1700000000,
                        "model": state.model_name,
                        "choices": [
                            {
                                "index": 0,
                                "delta": {},
                                "finish_reason": "tool_calls",
                            }
                        ],
                    },
                    {
                        "id": "chatcmpl-live-step1",
                        "object": "chat.completion.chunk",
                        "created": 1700000000,
                        "model": state.model_name,
                        "choices": [],
                        "usage": {
                            "prompt_tokens": 42,
                            "completion_tokens": 18,
                            "total_tokens": 60,
                        },
                    },
                ]
            else:
                chunks = [
                    {
                        "id": "chatcmpl-live-step2",
                        "object": "chat.completion.chunk",
                        "created": 1700000001,
                        "model": state.model_name,
                        "choices": [
                            {
                                "index": 0,
                                "delta": {
                                    "role": "assistant",
                                    "content": state.private_thought_2,
                                },
                                "finish_reason": None,
                            }
                        ],
                    },
                    {
                        "id": "chatcmpl-live-step2",
                        "object": "chat.completion.chunk",
                        "created": 1700000001,
                        "model": state.model_name,
                        "choices": [
                            {
                                "index": 0,
                                "delta": {},
                                "finish_reason": "stop",
                            }
                        ],
                    },
                    {
                        "id": "chatcmpl-live-step2",
                        "object": "chat.completion.chunk",
                        "created": 1700000001,
                        "model": state.model_name,
                        "choices": [],
                        "usage": {
                            "prompt_tokens": 64,
                            "completion_tokens": 7,
                            "total_tokens": 71,
                        },
                    },
                ]

            body = "".join(
                f"data: {json.dumps(chunk, separators=(',', ':'))}\n\n"
                for chunk in chunks
            ) + "data: [DONE]\n\n"
            encoded = body.encode("utf-8")
            self.send_response(200)
            self.send_header("Content-Type", "text/event-stream; charset=utf-8")
            self.send_header("Cache-Control", "no-cache")
            self.send_header("Content-Length", str(len(encoded)))
            self.end_headers()
            self.wfile.write(encoded)
            self.wfile.flush()

    server = http.server.ThreadingHTTPServer((bind_host, 0), Handler)
    ctx = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
    ctx.minimum_version = ssl.TLSVersion.TLSv1_2
    ctx.load_cert_chain(certfile=cert_path, keyfile=key_path)
    server.socket = ctx.wrap_socket(server.socket, server_side=True)
    port = server.server_address[1]
    thread = threading.Thread(target=server.serve_forever, daemon=True)
    thread.start()
    return server, port


def main() -> None:
    require(
        os.environ.get("TEAMIE_AGENT_ACCEPTANCE_DISPOSABLE") == "1",
        "Set TEAMIE_AGENT_ACCEPTANCE_DISPOSABLE=1 only for a fresh disposable stack",
    )
    for base in (ORIGIN, IDENTITY, CHAT, CONTROL, GATEWAY):
        loopback_url(base)

    receipt_path = os.environ.get("TEAMIE_AGENT_ACCEPTANCE_REUSE_AUTH_RECEIPT", "")
    require(bool(receipt_path), "TEAMIE_AGENT_ACCEPTANCE_REUSE_AUTH_RECEIPT is required")
    path = Path(receipt_path)
    info = path.lstat()
    require(
        stat.S_ISREG(info.st_mode) and info.st_uid == os.getuid() and not (info.st_mode & 0o077),
        "Auth receipt must be a private regular file owned by the current user",
    )
    receipt = json.loads(path.read_text())
    require(
        receipt.get("disposableOnly") is True and receipt.get("origin") == ORIGIN,
        "Auth receipt must match disposable stack origin",
    )
    accounts = {acc["displayName"]: acc for acc in receipt.get("accounts", [])}
    admin, owner = Client(), Client()
    admin.login_fixture(accounts["Admin"])
    owner.login_fixture(accounts["Owner"])

    bind_host = os.environ.get("TEAMIE_LIVE_TURN_BIND_HOST", "192.88.99.1")
    cert_path = os.environ["TEAMIE_LIVE_TURN_CERT"]
    key_path = os.environ["TEAMIE_LIVE_TURN_KEY"]

    nonce = uuid.uuid4().hex[:10]
    mock_api_key = "ci-mock-upstream-key-" + secrets.token_hex(12)
    provider_id = "ci-live-mock-provider"
    model_id = "ci-live-mock-model"
    model_name = "ci-mock-model-v1"

    state = MockOpenAIState(mock_api_key, model_name, nonce)
    server, port = start_mock_openai_server(bind_host, cert_path, key_path, state)
    gateway_path = "/api/v1/admin/model-gateway"
    agent_id = ""

    try:
        base_url = f"https://{bind_host}:{port}/v1"
        admin.call(
            "POST",
            gateway_path + "/providers",
            {
                "id": provider_id,
                "displayName": "CI Mock OpenAI",
                "baseUrl": base_url,
                "apiKey": mock_api_key,
                "enabled": True,
            },
            status=201,
        )
        admin.call(
            "POST",
            gateway_path + "/models",
            {
                "id": model_id,
                "providerId": provider_id,
                "displayName": "CI Mock Model",
                "model": model_name,
                "enabled": True,
                "contextWindowTokens": 32768,
            },
            status=201,
        )
        routing = admin.call(
            "PUT",
            gateway_path + "/routing",
            {"defaultModelId": model_id},
        )
        require(routing.get("status") == "ready", f"Expected gateway status=ready, got {routing.get('status')}")

        ws = owner.call("POST", "/api/v1/workspaces", {"name": f"Live Turn {nonce}"}, status=201)
        wid = ws["workspace"]["id"]
        agent = owner.call(
            "POST",
            "/api/v1/agents",
            {
                "name": f"Live Turn Agent {nonce}",
                "description": "Disposable live turn CI verification participant",
                "workspaceIds": [wid],
                "enabled": True,
            },
            status=201,
        )["agent"]
        agent_id = agent["id"]

        wait_until(
            "Agent IM membership",
            lambda: any(
                m["userId"] == agent_id
                for m in owner.call("GET", f"/api/v1/workspaces/{wid}/members")["members"]
            ),
        )

        dm = owner.call(
            "POST",
            f"/api/v1/workspaces/{wid}/conversations",
            {"type": "direct", "memberIds": [agent_id]},
            status=(200, 201),
        )["conversation"]
        conv_id = dm["id"]
        state.conversation_id = conv_id

        trigger_body = f"Please reply cleanly to live turn {nonce}"
        trigger_msg = owner.call(
            "POST",
            f"/api/v1/conversations/{conv_id}/messages",
            {"clientMessageId": str(uuid.uuid4()), "body": trigger_body},
            status=201,
        )["message"]
        state.trigger_message_id = trigger_msg["id"]
        state.trigger_ready.set()

        def find_agent_reply():
            msgs = owner.call("GET", f"/api/v1/conversations/{conv_id}/messages")["messages"]
            for m in msgs:
                if m.get("senderId") == agent_id:
                    return m, msgs
            return None

        reply_msg, all_msgs = wait_until("Agent live turn IM reply", find_agent_reply)
        require(
            reply_msg.get("body") == state.expected_reply,
            f"Agent reply body mismatch: got {reply_msg.get('body')!r}, want {state.expected_reply!r}",
        )
        require(
            reply_msg.get("replyToId") == trigger_msg["id"],
            f"Agent replyToId mismatch: got {reply_msg.get('replyToId')!r}, want {trigger_msg['id']!r}",
        )

        # Wait for Step 2 (stop) to settle and usage audit rows to commit.
        def settled_usage():
            usage = admin.call("GET", gateway_path + "/usage?window=1h")
            summary = usage.get("summary") or {}
            if summary.get("totalCalls", 0) >= 2:
                return usage
            return None

        usage = wait_until("gateway_usage 2 committed calls", settled_usage)

        # Re-read conversation after Step 2 to confirm zero private model output leaked.
        final_msgs = owner.call("GET", f"/api/v1/conversations/{conv_id}/messages")["messages"]
        agent_msgs = [m for m in final_msgs if m.get("senderId") == agent_id]
        require(len(agent_msgs) == 1, f"Expected exactly 1 Agent IM message, got {len(agent_msgs)}")
        serialized_msgs = json.dumps(final_msgs)
        require(
            state.private_thought_1 not in serialized_msgs and state.private_thought_2 not in serialized_msgs,
            "Private assistant model output leaked into IM messages",
        )

        with state.lock:
            require(not state.errors, f"Mock LLM server errors: {state.errors}")
            require(
                len(state.step_requests) == 2,
                f"Expected 2 upstream streaming calls, got {len(state.step_requests)}",
            )
            require(
                state.step_requests[0]["stream"] and not state.step_requests[0]["has_tool_result"],
                "Step 1 must be a streaming model call before tool observation",
            )
            require(
                nonce in state.step_requests[0]["raw_text"] and conv_id in state.step_requests[0]["raw_text"],
                "Step 1 prompt did not include trigger message nonce and conversationId",
            )
            require(
                state.step_requests[1]["stream"] and state.step_requests[1]["has_tool_result"],
                "Step 2 must be a streaming model call containing the tool observation",
            )

        summary = usage["summary"]
        require(summary["totalCalls"] == 2, f"Expected totalCalls=2, got {summary['totalCalls']}")
        require(summary["successCalls"] == 2, f"Expected successCalls=2, got {summary['successCalls']}")
        require(summary["errorCalls"] == 0, f"Expected errorCalls=0, got {summary['errorCalls']}")
        require(summary["promptTokens"] == 106, f"Expected promptTokens=106, got {summary['promptTokens']}")
        require(summary["completionTokens"] == 25, f"Expected completionTokens=25, got {summary['completionTokens']}")
        require(summary["totalTokens"] == 131, f"Expected totalTokens=131, got {summary['totalTokens']}")

        print(
            "PASS live mock-upstream-LLM Agent turn E2E (2 streaming calls, im_send_message with replyToId, zero private output leakage, gateway_usage 106+25 tokens)",
            flush=True,
        )
    finally:
        if agent_id:
            try:
                owner.call("DELETE", f"/api/v1/agents/{agent_id}", status=(204, 404))
            except Exception:
                pass
        try:
            admin.call("DELETE", f"{gateway_path}/models/{model_id}", status=(200, 404))
        except Exception:
            pass
        try:
            admin.call("DELETE", f"{gateway_path}/providers/{provider_id}", status=(200, 404))
        except Exception:
            pass
        server.shutdown()
        server.server_close()


if __name__ == "__main__":
    main()
