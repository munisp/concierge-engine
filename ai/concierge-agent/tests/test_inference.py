"""Phase 4 inference tests: Ollama (llama.cpp/Qwen) provider against a fake
daemon, redaction-before-inference, and the deterministic rule floor. No GPU,
no pulled model, no network — CI-safe.

Phase 12: OpenAI-compatible hosted provider tests (fake transport).
"""

from __future__ import annotations

import json
import threading
import urllib.error
from http.server import BaseHTTPRequestHandler, HTTPServer
from unittest.mock import patch

import pytest
from fastapi.testclient import TestClient

from concierge_agent.inference import (
    AIProviderError,
    ModelRouter,
    OllamaProvider,
    OpenAICompatibleProvider,
)
from concierge_agent.main import app


class _FakeResponse:
    def __init__(self, data: bytes, status: int = 200):
        self._data = data
        self.status = status

    def read(self):
        return self._data

    def __enter__(self):
        return self

    def __exit__(self, *args):
        pass


class _FakeTransport:
    """Injectable urllib replacement. Queue responses or exceptions."""

    def __init__(self, responses: list):
        self.responses = responses
        self.calls: list = []

    def __call__(self, req, timeout=None):
        self.calls.append(req)
        resp = self.responses.pop(0)
        if isinstance(resp, Exception):
            raise resp
        return resp


class _FakeOllama(BaseHTTPRequestHandler):
    """Minimal Ollama stand-in. Records the last request body; responds with
    the queued payloads. Modes: ok, garbage, down (connection refused by
    pointing the client at a closed port instead)."""

    queue: list[dict] = []
    seen: list[dict] = []

    def _handle(self):
        length = int(self.headers.get("Content-Length") or 0)
        body = self.rfile.read(length) if length else b""
        try:
            _FakeOllama.seen.append(json.loads(body or b"{}"))
        except json.JSONDecodeError:
            _FakeOllama.seen.append({})
        if self.path == "/api/tags":
            payload = {"models": [{"name": "qwen3:8b"}]}
        elif _FakeOllama.queue:
            payload = _FakeOllama.queue.pop(0)
        else:
            payload = {"choices": [{"message": {"content": "ok"}}]}
        data = json.dumps(payload).encode()
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)

    do_GET = _handle
    do_POST = _handle

    def log_message(self, *args):  # silence test noise
        pass


@pytest.fixture()
def fake_ollama():
    _FakeOllama.queue = []
    _FakeOllama.seen = []
    server = HTTPServer(("127.0.0.1", 0), _FakeOllama)
    threading.Thread(target=server.serve_forever, daemon=True).start()
    base = f"http://127.0.0.1:{server.server_address[1]}"
    provider = OllamaProvider(base=base, model="qwen3:8b", timeout=5)
    yield provider, _FakeOllama
    server.shutdown()


def test_chat_against_fake_daemon(fake_ollama):
    provider, fake = fake_ollama
    fake.queue.append({"choices": [{"message": {"content": "hello back"}}]})
    out = provider.chat("sys", "user text")
    assert out == "hello back"
    assert fake.seen[0]["model"] == "qwen3:8b"
    assert fake.seen[0]["messages"][0]["role"] == "system"


def test_triage_uses_qwen_and_redacts_first(fake_ollama):
    provider, fake = fake_ollama
    fake.queue.append({"choices": [{"message": {"content":
        '{"kind":"booking","priority":"P2","summary":"Airport run tonight","reason":"time-critical"}'}}]})
    router = ModelRouter(ollama=provider)
    out = router.triage("Need a car tonight, reach me at ada@example.com")
    assert out["kind"] == "booking" and out["priority"] == "P2"
    assert out["engine"] == "ollama/qwen3:8b"
    # the model never saw the raw email
    sent = json.dumps(fake.seen)
    assert "ada@example.com" not in sent
    assert "[EMAIL_REDACTED]" in sent
    assert "email" in out["redacted_kinds"]


def test_triage_rule_fallback_when_ollama_down():
    provider = OllamaProvider(base="http://127.0.0.1:9", model="qwen3:8b", timeout=1)
    router = ModelRouter(ollama=provider)
    out = router.triage("We need a helicopter transfer urgently")
    assert out["engine"] == "rules"
    assert out["kind"] in {"vip_request", "booking"}
    assert out["priority"] == "P2"


def test_triage_rule_fallback_on_garbage_json(fake_ollama):
    provider, fake = fake_ollama
    fake.queue.append({"choices": [{"message": {"content": "I cannot classify that, sorry!"}}]})
    router = ModelRouter(ollama=provider)
    out = router.triage("book me a ride tomorrow")
    assert out["engine"] == "rules" and out["kind"] == "booking"


def test_summarize_and_next_action_fallbacks():
    provider = OllamaProvider(base="http://127.0.0.1:9", model="qwen3:8b", timeout=1)
    router = ModelRouter(ollama=provider)
    assert "No activity" in router.summarize([])["summary"]
    assert "quote created" in router.summarize(["case opened", "quote created"])["summary"]
    assert router.summarize(["case opened"])["engine"] == "rules"
    nxt = router.next_action("WAITING_PARTNER", "partner silent 2h")
    assert nxt["engine"] == "rules" and "partner" in nxt["action"].lower()


def test_endpoints():
    from concierge_agent import main
    # pin to a dead daemon: this test asserts the rules-floor contract and
    # must hold whether or not the dev box has Ollama running
    main.router = ModelRouter(ollama=OllamaProvider(base="http://127.0.0.1:9", model="qwen3:8b", timeout=1))
    client = TestClient(app)
    # rules path (no ollama in CI) — contract stability for core-api
    r = client.post("/v1/ai/triage", json={"text": "need a quote for a transfer"})
    assert r.status_code == 200
    body = r.json()
    assert body["kind"] == "booking" and body["engine"] == "rules"
    r = client.post("/v1/ai/summarize", json={"timeline": ["opened", "quoted"]})
    assert r.status_code == 200 and r.json()["summary"] and r.json()["engine"] == "rules"
    r = client.post("/v1/ai/next-action", json={"case_state": "OPEN", "summary": "new case"})
    assert r.status_code == 200 and r.json()["action"]
    r = client.get("/v1/ai/health")
    assert r.status_code == 200 and "ollama" in r.json()
    # embed degrades to 503 without a daemon — core-api treats it as advisory
    r = client.post("/v1/ai/embed", json={"text": "airport transfer"})
    assert r.status_code == 503


def test_embed_against_fake_daemon(fake_ollama):
    provider, fake = fake_ollama
    fake.queue.append({"data": [{"embedding": [0.1, 0.2, 0.3]}]})
    router = ModelRouter(ollama=provider)
    vec, engine = router.embed("VIP client ada@example.com needs a car")
    assert vec == [0.1, 0.2, 0.3]
    assert engine.startswith("ollama/")
    # redaction applies to embeddings too — the daemon saw no raw email
    sent = json.dumps(fake.seen)
    assert "ada@example.com" not in sent


def test_triage_rules_override_complaint_miskind(fake_ollama):
    """Eval evidence (docs/eval-qwen3-ladder.md): small qwen3 models mis-kind
    service-recovery complaints as bookings. The deterministic safety/recovery
    signal must win over the model."""
    provider, fake = fake_ollama
    fake.queue.append({"choices": [{"message": {"content":
        '{"kind":"booking","priority":"P3","summary":"late car report","reason":"standard booking"}'}}]})
    router = ModelRouter(ollama=provider)
    out = router.triage("My chauffeur was 40 minutes late and I want a refund")
    assert out["kind"] == "incident" and out["priority"] == "P2"
    assert "rules-override" in out["reason"]
    assert out["engine"] == "ollama/qwen3:8b"  # provenance stays honest: model spoke, rules escalated


def test_draft_endpoint_rules_and_model():
    # rules floor: no daemon -> empty draft, honest engine
    r = TestClient(app).post("/v1/ai/draft", json={"intent": "case-reply", "text": "case: late driver"})
    assert r.status_code == 200
    body = r.json()
    assert body["engine"] == "rules" and body["draft"] == ""


def test_draft_against_fake_daemon(fake_ollama):
    provider, fake = fake_ollama
    fake.queue.append({"choices": [{"message": {"content": "So sorry — a replacement is en route."}}]})
    router = ModelRouter(ollama=provider)
    out = router.draft("case-reply", "case: late driver, client ada@example.com")
    assert out["engine"] == "ollama/qwen3:8b" and "replacement" in out["draft"]
    # redaction applies to drafting too
    assert "ada@example.com" not in json.dumps(fake.seen)


# ------------------------------------------------------------- hosted provider

def test_hosted_chat_payload_and_auth():
    transport = _FakeTransport([
        _FakeResponse(json.dumps({
            "choices": [{"message": {"content": "live reply"}}],
            "usage": {"prompt_tokens": 10, "completion_tokens": 5, "total_tokens": 15},
            "model": "gpt-4o",
        }).encode()),
    ])
    provider = OpenAICompatibleProvider(
        base_url="https://api.example.com",
        api_key="sk-test",
        model="gpt-4o",
        _urlopen=transport,
    )
    resp = provider.chat("system text", "user text", temperature=0.5, max_tokens=128)
    assert resp.content == "live reply"
    assert resp.model == "gpt-4o"
    assert resp.usage == {"prompt_tokens": 10, "completion_tokens": 5, "total_tokens": 15}

    req = transport.calls[0]
    assert req.full_url == "https://api.example.com/v1/chat/completions"
    assert req.get_header("Authorization") == "Bearer sk-test"
    assert req.get_header("Content-type") == "application/json"
    body = json.loads(req.data)
    assert body["model"] == "gpt-4o"
    assert body["temperature"] == 0.5
    assert body["max_tokens"] == 128
    assert body["messages"] == [
        {"role": "system", "content": "system text"},
        {"role": "user", "content": "user text"},
    ]


def test_hosted_chat_5xx_retries_once():
    transport = _FakeTransport([
        urllib.error.HTTPError("https://api.example.com/v1/chat/completions", 502, "Bad Gateway", {}, None),
        _FakeResponse(json.dumps({
            "choices": [{"message": {"content": "ok after retry"}}],
            "usage": {"prompt_tokens": 1, "completion_tokens": 1, "total_tokens": 2},
        }).encode()),
    ])
    provider = OpenAICompatibleProvider(
        base_url="https://api.example.com",
        _urlopen=transport,
    )
    resp = provider.chat("sys", "user")
    assert resp.content == "ok after retry"
    assert len(transport.calls) == 2


def test_hosted_chat_5xx_exhausted_raises_typed_error():
    transport = _FakeTransport([
        urllib.error.HTTPError("https://api.example.com/v1/chat/completions", 503, "Service Unavailable", {}, None),
        urllib.error.HTTPError("https://api.example.com/v1/chat/completions", 503, "Service Unavailable", {}, None),
    ])
    provider = OpenAICompatibleProvider(
        base_url="https://api.example.com",
        _urlopen=transport,
    )
    with pytest.raises(AIProviderError) as exc_info:
        provider.chat("sys", "user")
    assert exc_info.value.status_code == 503
    assert "retried" in str(exc_info.value)
    assert len(transport.calls) == 2


def test_hosted_chat_4xx_no_retry():
    transport = _FakeTransport([
        urllib.error.HTTPError("https://api.example.com/v1/chat/completions", 401, "Unauthorized", {}, None),
    ])
    provider = OpenAICompatibleProvider(
        base_url="https://api.example.com",
        _urlopen=transport,
    )
    with pytest.raises(AIProviderError) as exc_info:
        provider.chat("sys", "user")
    assert exc_info.value.status_code == 401
    assert len(transport.calls) == 1


def test_hosted_chat_oserror_raises_typed_error():
    transport = _FakeTransport([
        OSError("name or service not known"),
    ])
    provider = OpenAICompatibleProvider(
        base_url="https://api.example.com",
        _urlopen=transport,
    )
    with pytest.raises(AIProviderError) as exc_info:
        provider.chat("sys", "user")
    assert "unreachable" in str(exc_info.value)


# ------------------------------------------------------------- ModelRouter with hosted provider

def test_draft_reply_with_hosted_provider():
    import asyncio
    transport = _FakeTransport([
        _FakeResponse(json.dumps({
            "choices": [{"message": {"content": "hosted draft"}}],
            "usage": {"prompt_tokens": 5, "completion_tokens": 3, "total_tokens": 8},
            "model": "together-llama-3-70b",
        }).encode()),
    ])
    hosted = OpenAICompatibleProvider(
        base_url="https://api.together.xyz",
        api_key="sk-together",
        model="together-llama-3-70b",
        _urlopen=transport,
    )
    router = ModelRouter(ollama=OllamaProvider(base="http://127.0.0.1:9", timeout=1), hosted=hosted)
    out = asyncio.run(router.draft_reply("booking_intent", "Need a car to Schiphol"))
    assert out["reply"] == "hosted draft"
    assert out["engine"] == "live_llm/together-llama-3-70b"
    assert out["usage"]["total_tokens"] == 8


def test_draft_reply_unconfigured_returns_rules():
    import asyncio
    router = ModelRouter(ollama=OllamaProvider(base="http://127.0.0.1:9", timeout=1))
    out = asyncio.run(router.draft_reply("general", "Hello there"))
    assert out["reply"] == ""
    assert out["engine"] == "rules"


def test_draft_reply_hosted_5xx_falls_back_to_ollama_then_rules(fake_ollama):
    import asyncio
    provider, fake = fake_ollama
    # hosted will fail; ollama is healthy and should serve
    fake.queue.append({"choices": [{"message": {"content": "ollama fallback"}}]})
    transport = _FakeTransport([
        urllib.error.HTTPError("https://api.example.com/v1/chat/completions", 502, "Bad Gateway", {}, None),
        urllib.error.HTTPError("https://api.example.com/v1/chat/completions", 502, "Bad Gateway", {}, None),
    ])
    hosted = OpenAICompatibleProvider(
        base_url="https://api.example.com",
        _urlopen=transport,
    )
    router = ModelRouter(ollama=provider, hosted=hosted)
    out = asyncio.run(router.draft_reply("general", "Hello"))
    assert out["reply"] == "ollama fallback"
    assert out["engine"] == "ollama/qwen3:8b"


def test_draft_with_hosted_provider():
    transport = _FakeTransport([
        _FakeResponse(json.dumps({
            "choices": [{"message": {"content": "draft text"}}],
            "usage": {"prompt_tokens": 3, "completion_tokens": 2, "total_tokens": 5},
            "model": "groq-llama3",
        }).encode()),
    ])
    hosted = OpenAICompatibleProvider(
        base_url="https://api.groq.com",
        api_key="sk-groq",
        model="groq-llama3",
        _urlopen=transport,
    )
    router = ModelRouter(ollama=OllamaProvider(base="http://127.0.0.1:9", timeout=1), hosted=hosted)
    out = router.draft("case-reply", "case: late driver")
    assert out["draft"] == "draft text"
    assert out["engine"] == "live_llm/groq-llama3"
    assert out["usage"]["total_tokens"] == 5


# ------------------------------------------------------------- endpoint health

def test_ai_health_shows_hosted_config():
    from concierge_agent import main, config as cfg
    with patch.object(cfg, "MODEL_PROVIDER", "openai-compatible"), \
         patch.object(cfg, "MODEL_BASE_URL", "https://api.openai.com"), \
         patch.object(cfg, "MODEL_NAME", "gpt-4o"):
        main.router = ModelRouter()
        client = TestClient(app)
        r = client.get("/v1/ai/health")
        assert r.status_code == 200
        body = r.json()
        assert body["hosted"]["configured"] is True
        assert body["hosted"]["base"] == "https://api.openai.com"
        assert body["hosted"]["model"] == "gpt-4o"
