"""Self-hosted inference via Ollama (llama.cpp) running Qwen (Phase 4).

Un-defers the deferred-register item "self-hosted open-weight models":
tenant data-locality mandates (UAE residency) and inference-spend economics
both point at owning the model runtime. Ollama exposes an OpenAI-compatible
endpoint (/v1/chat/completions) over llama.cpp; the default model is Qwen
(qwen3:8b) — strong multilingual + instruction following at laptop scale.

Phase 12 (live inference): OpenAI-compatible hosted provider added.
Works for OpenAI, Together, Groq, vLLM, or any compatible endpoint.
"""

from __future__ import annotations

import json
import re
import time
import urllib.error
import urllib.request
from dataclasses import dataclass, field
from typing import Any, Callable, Optional

from . import config
from .redact import prepare_for_inference


class InferenceError(RuntimeError):
    pass


class AIProviderError(InferenceError):
    """Typed error raised when a hosted LLM provider returns an error or is
    unreachable. Carries the HTTP status code when available so callers can
    decide whether to retry or fall back to deterministic rules."""

    def __init__(self, message: str, status_code: Optional[int] = None) -> None:
        super().__init__(message)
        self.status_code = status_code


# ------------------------------------------------------------- OpenAI-compatible provider

@dataclass
class ChatResponse:
    """Structured response from a chat-completions call."""
    content: str
    model: str
    usage: dict[str, int] = field(default_factory=dict)


class OpenAICompatibleProvider:
    """OpenAI-compatible chat-completions client (std-lib urllib only).

    Configurable via CE_MODEL_BASE_URL, CE_MODEL_API_KEY, CE_MODEL_NAME.
    Timeout, retry-once-on-5xx with 1s backoff, usage capture.
    """

    def __init__(
        self,
        base_url: Optional[str] = None,
        api_key: Optional[str] = None,
        model: Optional[str] = None,
        timeout: float = 0,
        _urlopen: Optional[Callable[..., Any]] = None,
    ) -> None:
        self.base_url = (base_url or config.MODEL_BASE_URL).rstrip("/")
        self.api_key = api_key or config.MODEL_API_KEY
        self.model = model or config.MODEL_NAME
        self.timeout = timeout or 30.0
        self._urlopen = _urlopen or urllib.request.urlopen

    def chat(
        self,
        system: str,
        user: str,
        *,
        temperature: float = 0.2,
        max_tokens: int = 512,
    ) -> ChatResponse:
        """One round-trip with retry-once-on-5xx.

        Raises AIProviderError on any failure so callers can fall back.
        """
        body = json.dumps({
            "model": self.model,
            "messages": [
                {"role": "system", "content": system},
                {"role": "user", "content": user},
            ],
            "stream": False,
            "temperature": temperature,
            "max_tokens": max_tokens,
            **({"reasoning_effort": config.MODEL_REASONING_EFFORT}
               if config.MODEL_REASONING_EFFORT else {}),
        }).encode()

        headers = {"Content-Type": "application/json"}
        if self.api_key:
            headers["Authorization"] = f"Bearer {self.api_key}"

        req = urllib.request.Request(
            f"{self.base_url}/v1/chat/completions",
            data=body,
            headers=headers,
            method="POST",
        )

        for attempt in range(2):
            try:
                with self._urlopen(req, timeout=self.timeout) as resp:
                    data = json.loads(resp.read())
            except urllib.error.HTTPError as e:
                if 500 <= e.code < 600 and attempt == 0:
                    time.sleep(1.0)
                    continue
                msg = f"provider {e.code}"
                if 500 <= e.code < 600:
                    msg += " (retried)"
                raise AIProviderError(msg, status_code=e.code) from e
            except OSError as e:
                raise AIProviderError(f"provider unreachable: {e}") from e

            choices = data.get("choices") or []
            if not choices:
                raise AIProviderError("provider returned no choices")

            content = str(choices[0].get("message", {}).get("content", "")).strip()
            usage = data.get("usage") or {}
            return ChatResponse(
                content=content,
                model=data.get("model", self.model),
                usage={
                    "prompt_tokens": usage.get("prompt_tokens", 0),
                    "completion_tokens": usage.get("completion_tokens", 0),
                    "total_tokens": usage.get("total_tokens", 0),
                },
            )


# ------------------------------------------------------------- Ollama provider (unchanged)

class OllamaProvider:
    """OpenAI-compatible chat completions against a local Ollama daemon."""

    def __init__(self, base: Optional[str] = None, model: Optional[str] = None,
                 timeout: float = 0) -> None:
        self.base = (base or config.OLLAMA_BASE_URL).rstrip("/")
        self.model = model or config.OLLAMA_MODEL
        self.timeout = timeout or config.OLLAMA_TIMEOUT
        self._healthy_until = 0.0
        self._healthy = False

    def healthy(self) -> bool:
        """Cached health probe (10s) — /api/tags lists pulled models."""
        now = time.monotonic()
        if now < self._healthy_until:
            return self._healthy
        try:
            with urllib.request.urlopen(f"{self.base}/api/tags", timeout=3) as resp:
                self._healthy = resp.status == 200
        except OSError:
            self._healthy = False
        self._healthy_until = now + 10
        return self._healthy

    def chat(self, system: str, user: str, *, temperature: float = 0.2,
             max_tokens: int = 512) -> str:
        """One round-trip. Caller owns redaction; this refuses nothing but
        raises on transport/API errors so the router can fall back."""
        body = json.dumps({
            "model": self.model,
            "messages": [
                {"role": "system", "content": system},
                {"role": "user", "content": user},
            ],
            "stream": False,
            # Structured tasks (triage/next-action) must not burn the token
            # budget on qwen3 thinking traces; ignored by models without it.
            "think": False,
            # The /v1 endpoint ignores `think`; this is the switch it honours.
            "reasoning_effort": "none",
            "options": {"temperature": temperature, "num_predict": max_tokens},
        }).encode()
        req = urllib.request.Request(
            f"{self.base}/v1/chat/completions", data=body,
            headers={"Content-Type": "application/json"}, method="POST")
        try:
            with urllib.request.urlopen(req, timeout=self.timeout) as resp:
                data = json.loads(resp.read())
        except urllib.error.HTTPError as e:
            raise InferenceError(f"ollama {e.code}") from e
        except OSError as e:
            raise InferenceError(f"ollama unreachable: {e}") from e
        choices = data.get("choices") or []
        if not choices:
            raise InferenceError("ollama returned no choices")
        return str(choices[0].get("message", {}).get("content", "")).strip()

    def embed(self, text: str, model: Optional[str] = None) -> list[float]:
        """OpenAI-compatible embeddings (CE_OLLAMA_EMBED_MODEL, default
        nomic-embed-text). Raises InferenceError on any failure — semantic
        memory is advisory, callers degrade silently."""
        body = json.dumps({
            "model": model or config.OLLAMA_EMBED_MODEL,
            "input": text,
        }).encode()
        req = urllib.request.Request(
            f"{self.base}/v1/embeddings", data=body,
            headers={"Content-Type": "application/json"}, method="POST")
        try:
            with urllib.request.urlopen(req, timeout=self.timeout) as resp:
                data = json.loads(resp.read())
        except urllib.error.HTTPError as e:
            raise InferenceError(f"ollama embed {e.code}") from e
        except OSError as e:
            raise InferenceError(f"ollama unreachable: {e}") from e
        rows = data.get("data") or []
        if not rows or not rows[0].get("embedding"):
            raise InferenceError("ollama returned no embedding")
        return [float(x) for x in rows[0]["embedding"]]


# ------------------------------------------------------------- task router

TRIAGE_SYSTEM = (
    "You are the triage engine of a VIP concierge platform. Classify the "
    "inbound request. Reply with STRICT JSON only, no prose: "
    '{"kind": one of "booking|incident|inquiry|vip_request", '
    '"priority": one of "P1|P2|P3|P4", '
    '"summary": one sentence, '
    '"reason": short}. '
    "P1 = safety/legal/celebrity exposure; P2 = time-critical travel (<4h) "
    "or VIP; P3 = standard booking/inquiry; P4 = FYI/feedback."
)

SUMMARIZE_SYSTEM = (
    "You summarize concierge case timelines for busy operators. 3 bullets "
    "max: current state, blockers, next step. No invented facts — only what "
    "the timeline states."
)

NEXT_ACTION_SYSTEM = (
    "You advise concierge operators on the single best next action for a "
    "case. Reply with STRICT JSON only: "
    '{"action": short imperative, "rationale": one sentence}.'
)

DRAFT_SYSTEM = (
    "You are a VIP concierge assistant for a luxury travel platform. "
    "Draft a brief, warm, precise reply to the client's message. "
    "Never invent prices, availability, or facts not provided in the context. "
    "Use the stated intent and conversation state to guide your tone. "
    "Keep replies under 150 words."
)

# Website copy for Site Studio (core-api asks for each piece with intent
# "site-content <kind> <locale>"). Not a client reply: no greeting, no sign-off.
SITE_COPY_SYSTEM = (
    "You write website copy for a premium chauffeur and concierge business. "
    "Use only facts given in the context (the business case, the business name, its services and areas). "
    "Never invent numbers, years, awards, fleet sizes, prices, ratings or guarantees. "
    "Write the copy itself and nothing else: no greeting, no sign-off, no subject line, no quotation marks, "
    "no markdown, no emoji, no options or questions to the reader of these instructions."
)
SITE_COPY_KINDS = {
    "tagline": ("A tagline for the top of the home page: one line, at most 10 words.", 40, 90),
    "description": ("The introduction under the headline: 2 or 3 sentences, at most 60 words.", 160, 480),
    "service-description": ("A description of the one service named last in the context: 1 or 2 sentences, "
                            "at most 35 words. Do not state its price.", 100, 280),
    "story-title": ("A title for the 'our story' section: at most 6 words.", 30, 60),
    "story-body": ("The 'our story' section: one paragraph of 60 to 110 words.", 240, 900),
}
_LOCALE_NAMES = {"pt": "European Portuguese", "en": "British English", "fr": "French", "es": "Spanish",
                 "de": "German", "it": "Italian"}
_LETTERISH = re.compile(r"(?im)^(subject:|dear\b|warm regards|kind regards|best regards|sincerely)|your vip concierge")


def site_copy_spec(intent: str) -> Optional[tuple[str, int, int]]:
    """(system prompt, max_tokens, max_chars) for a "site-content <kind> <locale>" intent, else None.
    max_chars is negative for one-line pieces (tagline, story title)."""
    parts = intent.split()
    if len(parts) < 2 or parts[0] != "site-content" or parts[1] not in SITE_COPY_KINDS:
        return None
    rule, max_tokens, max_chars = SITE_COPY_KINDS[parts[1]]
    locale = (parts[2] if len(parts) > 2 else "en").split("-")[0].lower()
    lang = _LOCALE_NAMES.get(locale, "the language with code " + locale)
    one_line = parts[1] in ("tagline", "story-title")
    return f"{SITE_COPY_SYSTEM} {rule} Write in {lang}.", max_tokens, -max_chars if one_line else max_chars


def clean_site_copy(text: str, max_chars: int, one_line: bool = False) -> str:
    """Model output -> one piece of site copy, or "" when it reads like a letter (core-api then uses its template).
    One-line pieces keep the first line; longer ones drop a leading heading line and end on a whole sentence."""
    if _LETTERISH.search(text or ""):
        return ""
    lines = [ln.strip().strip('"\u201c\u201d*_#` ').strip() for ln in (text or "").splitlines()]
    if not any(lines):
        return ""
    if one_line:
        t = next(ln for ln in lines if ln)
    else:
        # Paragraphs; headings the model added (short, no full stop) are dropped; the first real one is kept.
        paras, cur = [], []
        for ln in lines + [""]:
            if ln:
                cur.append(ln)
            elif cur:
                paras.append(cur); cur = []
        paras = [[ln for i, ln in enumerate(p) if not (len(ln) < 60 and not ln.endswith((".", "!", "?"))
                                                       and (len(p) > 1 or len(paras) > 1))] for p in paras]
        paras = [p for p in paras if p]
        if not paras:
            return ""
        t = " ".join(paras[0])
    t = re.sub(r"[*_#`]+", "", " ".join(t.split()))
    if len(t) <= max_chars:
        return t
    cut = t[:max_chars]
    end = max(cut.rfind(". "), cut.rfind("! "), cut.rfind("? "))
    return cut[:end + 1] if end > max_chars // 3 else cut.rsplit(" ", 1)[0]


class ModelRouter:
    """Per-task routing: hosted frontier when configured, local Qwen next
    (data-locality + cost), deterministic rules as the always-available floor.
    Everything flows through PII redaction."""

    def __init__(self, ollama: Optional[OllamaProvider] = None,
                 hosted: Optional[OpenAICompatibleProvider] = None) -> None:
        self.ollama = ollama or OllamaProvider()
        self.hosted = hosted
        if self.hosted is None and config.MODEL_PROVIDER == "openai-compatible" and config.MODEL_BASE_URL:
            self.hosted = OpenAICompatibleProvider()

    # ---- public task APIs (used by case management + the orchestrator)

    def triage(self, text: str) -> dict[str, Any]:
        """Classify kind/priority/summary. LLM first, rules on any failure.
        Deterministic escalation: when the rules detect a safety/legal or
        service-recovery signal (incident at P1/P2), their kind wins and
        priority can only escalate — small models are observed to mis-kind
        complaints as bookings (see docs/eval-qwen3-ladder.md)."""
        safe, mapping = prepare_for_inference(text)
        rule = _rule_triage(text)
        if self.ollama.healthy():
            try:
                raw = self.ollama.chat(TRIAGE_SYSTEM, safe, temperature=0.0, max_tokens=200)
                parsed = _parse_json_object(raw)
                if parsed and parsed.get("kind") in {"booking", "incident", "inquiry", "vip_request"} \
                        and parsed.get("priority") in {"P1", "P2", "P3", "P4"}:
                    if rule["kind"] == "incident" and rule["priority"] in ("P1", "P2"):
                        if parsed["kind"] != "incident" or parsed["priority"] > rule["priority"]:
                            parsed["kind"] = "incident"
                            parsed["priority"] = min(parsed["priority"], rule["priority"])
                            parsed["reason"] = (parsed.get("reason", "") +
                                                " [rules-override: safety/recovery signal]").strip()
                    parsed["engine"] = f"ollama/{self.ollama.model}"
                    parsed["redacted_kinds"] = sorted({m["kind"] for m in mapping})
                    return parsed
            except (InferenceError, ValueError):
                pass  # fall through to rules
        out = rule
        out["engine"] = "rules"
        out["redacted_kinds"] = sorted({m["kind"] for m in mapping})
        return out

    def summarize(self, timeline: list[str]) -> dict[str, str]:
        safe, _ = prepare_for_inference("\n".join(timeline))
        if self.ollama.healthy():
            try:
                out = self.ollama.chat(SUMMARIZE_SYSTEM, safe, max_tokens=256)
                if out:
                    return {"summary": out, "engine": f"ollama/{self.ollama.model}"}
            except InferenceError:
                pass
        return {"summary": _rule_summary(timeline), "engine": "rules"}

    def next_action(self, case_state: str, summary: str) -> dict[str, str]:
        safe, _ = prepare_for_inference(f"state: {case_state}\n{summary}")
        if self.ollama.healthy():
            try:
                parsed = _parse_json_object(
                    self.ollama.chat(NEXT_ACTION_SYSTEM, safe, temperature=0.0, max_tokens=120))
                if parsed and parsed.get("action"):
                    parsed["engine"] = f"ollama/{self.ollama.model}"
                    return parsed
            except (InferenceError, ValueError):
                pass
        return {"action": _rule_next_action(case_state),
                "rationale": "deterministic fallback", "engine": "rules"}

    def embed(self, text: str) -> tuple[list[float], str]:
        """Semantic vector for case recall. Redaction still applies — the
        embed model is inference too. Raises when the daemon is down so
        callers can skip semantic memory rather than store junk."""
        safe, _ = prepare_for_inference(text)
        vec = self.ollama.embed(safe)
        return vec, f"ollama/{config.OLLAMA_EMBED_MODEL}"

    def draft(self, intent: str, text: str) -> dict[str, str]:
        """Sync drafting for operator-approved replies. Returns the draft and
        its engine; an empty draft with engine 'rules' means the model was
        unavailable and the operator writes from scratch."""
        safe, _ = prepare_for_inference(text)
        spec = site_copy_spec(intent)
        if spec is not None:
            return self._site_copy(spec, safe)
        if self.hosted:
            try:
                resp = self.hosted.chat(
                    f"{DRAFT_SYSTEM} Intent: {intent}", safe, max_tokens=300)
                if resp.content:
                    return {"draft": resp.content,
                            "engine": f"live_llm/{resp.model}",
                            "usage": resp.usage}
            except AIProviderError:
                pass
        if self.ollama.healthy():
            try:
                out = self.ollama.chat(
                    f"{DRAFT_SYSTEM} Intent: {intent}", safe, max_tokens=300)
                if out:
                    return {"draft": out, "engine": f"ollama/{self.ollama.model}"}
            except InferenceError:
                pass
        return {"draft": "", "engine": "rules"}

    def _site_copy(self, spec: tuple[str, int, int], text: str) -> dict[str, str]:
        system, max_tokens, max_chars = spec
        try:
            if self.hosted:
                resp = self.hosted.chat(system, text, max_tokens=max_tokens)
                out, engine = resp.content, f"live_llm/{resp.model}"
            elif self.ollama.healthy():
                out, engine = self.ollama.chat(system, text, temperature=0.5, max_tokens=max_tokens), \
                    f"ollama/{self.ollama.model}"
            else:
                return {"draft": "", "engine": "rules"}
        except InferenceError:
            return {"draft": "", "engine": "rules"}
        copy = clean_site_copy(out or "", abs(max_chars), one_line=max_chars < 0)
        return {"draft": copy, "engine": engine if copy else "rules"}

    async def draft_reply(self, intent: str, text: str) -> dict[str, Any]:
        """Orchestrator drafting path: hosted > local Qwen > mock rules.

        Returns a dict with ``reply`` (str), ``engine`` (str), and
        optionally ``usage`` (dict) so the orchestrator can record provenance.
        """
        safe, _ = prepare_for_inference(text)
        if self.hosted:
            try:
                resp = self.hosted.chat(
                    f"{DRAFT_SYSTEM} Intent: {intent}", safe, max_tokens=300)
                if resp.content:
                    return {
                        "reply": resp.content,
                        "engine": f"live_llm/{resp.model}",
                        "usage": resp.usage,
                    }
            except AIProviderError:
                pass  # fall through to ollama / rules
        if self.ollama.healthy():
            try:
                out = self.ollama.chat(
                    f"{DRAFT_SYSTEM} Intent: {intent}", safe, max_tokens=300)
                if out:
                    return {"reply": out, "engine": f"ollama/{self.ollama.model}"}
            except InferenceError:
                pass
        return {"reply": "", "engine": "rules"}


# ------------------------------------------------------------- deterministic floor

def _rule_triage(text: str) -> dict[str, str]:
    t = text.lower()
    if any(w in t for w in ("safety", "threat", "legal", "lawyer", "press", "leak")):
        return {"kind": "incident", "priority": "P1",
                "summary": text[:140], "reason": "safety/legal keyword"}
    if any(w in t for w in ("jet", "helicopter", "yacht", "vip", "celebrity", "royal")):
        return {"kind": "vip_request", "priority": "P2",
                "summary": text[:140], "reason": "high-value vertical"}
    if any(w in t for w in ("urgent", "asap", "immediately", "tonight", "within the hour")):
        return {"kind": "booking", "priority": "P2",
                "summary": text[:140], "reason": "time-critical wording"}
    if any(w in t for w in ("book", "quote", "price", "ride", "car", "transfer", "arrange")):
        return {"kind": "booking", "priority": "P3",
                "summary": text[:140], "reason": "booking vocabulary"}
    if any(w in t for w in ("complaint", "broken", "wrong", "late", "refund")):
        return {"kind": "incident", "priority": "P2",
                "summary": text[:140], "reason": "service-recovery signal"}
    return {"kind": "inquiry", "priority": "P3",
            "summary": text[:140], "reason": "default"}


def _rule_summary(timeline: list[str]) -> str:
    if not timeline:
        return "No activity yet."
    recent = timeline[-3:]
    return " | ".join(t[:120] for t in recent)


def _rule_next_action(case_state: str) -> str:
    return {
        "OPEN": "Triage and assign an owner",
        "TRIAGED": "Assign an owner and acknowledge the client",
        "IN_PROGRESS": "Check SLA clock and push the oldest open task",
        "WAITING_CLIENT": "Send a polite nudge; prepare options for their reply",
        "WAITING_PARTNER": "Chase the partner; line up a fallback supplier",
        "RESOLVED": "Confirm client satisfaction and close",
        "CLOSED": "No action — case closed",
    }.get(case_state, "Review the case")


def _parse_json_object(raw: str) -> Optional[dict[str, Any]]:
    """Models wrap JSON in prose or fences — extract the first object."""
    start = raw.find("{")
    end = raw.rfind("}")
    if start == -1 or end <= start:
        return None
    try:
        obj = json.loads(raw[start:end + 1])
    except json.JSONDecodeError:
        return None
    return obj if isinstance(obj, dict) else None
