"""Orchestrator (AI spec 2): one orchestrator agent per conversation.
Maintains intent state, decides tool calls, drafts replies in tenant voice,
escalates when judgment/value/sensitivity demands it.

Model access goes through the model gateway (per-task routing; swapping
providers is config, not code). Default provider is `mock` — a deterministic
rule-based responder used for dev/evals without external credentials.
"""

from __future__ import annotations

import json
import re
from dataclasses import dataclass, field
from typing import Any, Optional

from . import config
from .redact import prepare_for_inference
from .reply_pipeline import run_pipeline
from .tools import ToolExecutor

# Trigger taxonomy (AI spec 5.1)
TRIGGER_VALUE = "VALUE"
TRIGGER_CONFIDENCE = "CONFIDENCE"
TRIGGER_SENTIMENT = "SENTIMENT"
TRIGGER_POLICY = "POLICY"
TRIGGER_SLA = "SLA"

_NEGATIVE_SENTIMENT = ("terrible", "unacceptable", "complaint", "angry", "furious",
                       "disappointed", "refund", "cancel everything")

_INTENT_PATTERNS = [
    (("quote", "price", "cost", "how much", "book", "arrange", "need a car", "need a ride"),
     "booking_intent"),
    (("jet", "helicopter", "yacht", "charter"), "high_value_intent"),
    (("status", "where is", "eta", "driver"), "status_inquiry"),
    (("cancel",), "cancellation"),
    (("prefer", "always", "usually", "i like"), "preference_signal"),
]


@dataclass
class TurnContext:
    tenant_id: str
    conversation_id: str
    state: str = "NEW"
    turn: int = 0
    client_id: Optional[str] = None
    client_phone: str = ""
    vip_flagged: bool = False
    allowed_values: list[str] = field(default_factory=list)  # verbatim tool outputs
    spend_cents: int = 0


@dataclass
class OrchestratorResult:
    reply: str
    state: str
    escalated: bool = False
    handoff_id: Optional[str] = None
    actions: list[dict[str, Any]] = field(default_factory=list)
    source: str = "rules"          # "rules" | "live_llm/<model>"
    ai_live: bool = False
    usage: Optional[dict[str, Any]] = None


class ModelGateway:
    """Per-task model routing behind one gateway — swapping is config."""

    def __init__(self, router: Optional[Any] = None) -> None:
        self.provider = config.MODEL_PROVIDER
        self._router = router

    def _router_instance(self) -> Any:
        if self._router is None:
            from .inference import ModelRouter
            self._router = ModelRouter()
        return self._router

    async def draft_reply(self, ctx: TurnContext, intent: str,
                          details: dict[str, Any]) -> dict[str, Any]:
        """Return a dict with ``reply`` (str), ``source`` (str),
        ``ai_live`` (bool) and optionally ``usage``.

        Flow: rules first (existing behaviour). When rules produce the generic
        fallback *and* a live model is configured, call inference with the
        governed prompt templates from the ai package. When unconfigured or on
        error, keep the rules-only answer with ``ai_live: false``.
        """
        rules_reply = self._mock_reply(ctx, intent, details)
        generic = ("Thank you for your message. How may I assist with "
                   "your travel arrangements?")

        # Rules hit — no need to burn tokens.
        if rules_reply != generic:
            return {"reply": rules_reply, "source": "rules", "ai_live": False}

        # Rules missed (generic). Try live model if configured.
        live_configured = (
            config.MODEL_PROVIDER == "openai-compatible" and config.MODEL_BASE_URL
        )
        if not live_configured:
            return {"reply": rules_reply, "source": "rules", "ai_live": False}

        router = self._router_instance()
        prompt = self._build_prompt(ctx, intent, details)
        try:
            result = await router.draft_reply(intent, prompt)
            if result.get("reply"):
                return {
                    "reply": result["reply"],
                    "source": result.get("engine", "live_llm/unknown"),
                    "ai_live": True,
                    "usage": result.get("usage"),
                }
        except Exception:
            # Surface is honest (typed AIProviderError from the router),
            # but the gateway never crashes the turn — fall back to rules.
            pass

        return {"reply": rules_reply, "source": "rules", "ai_live": False}

    @staticmethod
    def _mock_reply(ctx: TurnContext, intent: str, details: dict[str, Any]) -> str:
        if intent == "booking_intent" and details.get("quote"):
            q = details["quote"]
            total = f"{q['total_minor'] / 100:.2f} {q['currency']}"
            return (f"Thank you. I can confirm availability and your fare is {total}, "
                    f"inclusive of meet and greet. Shall I send a secure payment link?")
        if intent == "high_value_intent":
            return ("Thank you — a senior concierge is reviewing the best options "
                    "for you and will reply shortly.")
        if intent == "status_inquiry":
            return "Your chauffeur is on the way; I will share live updates here."
        if intent == "preference_signal":
            return "Noted — I have saved this to your preferences for every future journey."
        return "Thank you for your message. How may I assist with your travel arrangements?"

    @staticmethod
    def _build_prompt(ctx: TurnContext, intent: str, details: dict[str, Any]) -> str:
        """Construct a minimal, governed prompt from turn context.
        No free-form prompt engineering — just wiring existing fields."""
        parts = [f"Intent: {intent}", f"State: {ctx.state}"]
        if ctx.vip_flagged:
            parts.append("Client: VIP")
        if ctx.client_id:
            parts.append(f"Client ID: {ctx.client_id}")
        if details:
            if details.get("quote"):
                q = details["quote"]
                total = f"{q['total_minor'] / 100:.2f} {q['currency']}"
                parts.append(f"Quote: {total}")
            if details.get("tool"):
                parts.append(f"Tool: {details['tool']} ok={details.get('ok', False)}")
            if details.get("retry"):
                parts.append("Note: this is a retry after pipeline rejection.")
        return "\n".join(parts)


class Orchestrator:
    def __init__(self, tools: Optional[ToolExecutor] = None,
                 gateway: Optional[ModelGateway] = None) -> None:
        self.tools = tools or ToolExecutor()
        self.gateway = gateway or ModelGateway()

    @staticmethod
    def _classify(text: str) -> str:
        lowered = text.lower()
        for needles, intent in _INTENT_PATTERNS:
            if any(n in lowered for n in needles):
                return intent
        return "general"

    async def handle_turn(self, ctx: TurnContext, inbound_text: str) -> OrchestratorResult:
        ctx.turn += 1
        actions: list[dict[str, Any]] = []

        # PII redaction + untrusted-content delimiting BEFORE inference
        # (AI spec 7 guardrails): the model never sees raw PII; tool calls
        # still receive original values via ctx (phone anchors, etc.).
        safe_text, redaction_map = prepare_for_inference(inbound_text)
        if redaction_map:
            actions.append({"redaction": "pii",
                            "kinds": sorted({m["kind"] for m in redaction_map})})

        # Rate & budget caps: anomalies degrade to human-only (AI spec 4.1).
        if ctx.spend_cents > config.CONVERSATION_BUDGET_CENTS:
            return await self._escalate(ctx, TRIGGER_POLICY, "conversation budget exceeded", actions)

        lowered = inbound_text.lower()

        # Sentiment/sensitivity trigger — immediate + priority paging.
        if any(w in lowered for w in _NEGATIVE_SENTIMENT):
            return await self._escalate(ctx, TRIGGER_SENTIMENT,
                                        "negative sentiment detected", actions)

        intent = self._classify(safe_text)

        # High-value verticals route to a human owner — AI drafts, human owns.
        if intent == "high_value_intent" or ctx.vip_flagged and intent == "booking_intent":
            result = await self._escalate(ctx, TRIGGER_VALUE,
                                          "high-value vertical or VIP-flagged request", actions)
            draft = await self.gateway.draft_reply(ctx, intent, {})
            result.reply = draft["reply"]
            result.source = draft.get("source", "rules")
            result.ai_live = draft.get("ai_live", False)
            result.usage = draft.get("usage")
            return result

        if intent == "preference_signal" and ctx.client_id:
            res = await self.tools.call(ctx.tenant_id, ctx.conversation_id,
                                        "save_preference",
                                        {"client_id": ctx.client_id,
                                         "key": "stated", "value": inbound_text[:200],
                                         "source_quote": inbound_text[:200]},
                                        ctx.state, ctx.turn)
            actions.append({"tool": "save_preference", "ok": res.ok})

        if intent == "booking_intent" and ctx.state in {"CAPTURING", "QUOTING"}:
            # Resolve identity, create the request, price it — all tool calls.
            res = await self.tools.call(ctx.tenant_id, ctx.conversation_id,
                                        "resolve_client", {"phone": ctx.client_phone},
                                        ctx.state, ctx.turn)
            actions.append({"tool": "resolve_client", "ok": res.ok})
            if res.ok and res.data.get("confidence", 0) >= 0.5:
                ctx.client_id = res.data["client_id"]

        draft = await self.gateway.draft_reply(ctx, intent, actions[-1] if actions else {})
        reply = draft["reply"]
        source = draft.get("source", "rules")
        ai_live = draft.get("ai_live", False)
        usage = draft.get("usage")

        # Reply guardrail pipeline before anything leaves (AI spec 4.3).
        pipeline = run_pipeline(reply, conversation_id=ctx.conversation_id,
                                allowed_values=ctx.allowed_values)
        if pipeline.verdict == "ESCALATE":
            return await self._escalate(ctx, TRIGGER_POLICY,
                                        "; ".join(pipeline.reasons), actions)
        if pipeline.verdict == "REGENERATE":
            draft = await self.gateway.draft_reply(ctx, intent, {"retry": True})
            reply = draft["reply"]
            source = draft.get("source", "rules")
            ai_live = draft.get("ai_live", False)
            usage = draft.get("usage")
            pipeline = run_pipeline(reply, conversation_id=ctx.conversation_id,
                                    allowed_values=ctx.allowed_values)
            if pipeline.verdict != "PASS":
                return await self._escalate(ctx, TRIGGER_POLICY,
                                            "; ".join(pipeline.reasons), actions)

        sent = await self.tools.call(ctx.tenant_id, ctx.conversation_id, "send_message",
                                     {"body": pipeline.body}, ctx.state, ctx.turn)
        actions.append({"tool": "send_message", "ok": sent.ok})

        return OrchestratorResult(
            reply=pipeline.body, state=ctx.state, actions=actions,
            source=source, ai_live=ai_live, usage=usage)

    async def _escalate(self, ctx: TurnContext, trigger: str, reason: str,
                        actions: list[dict[str, Any]]) -> OrchestratorResult:
        res = await self.tools.call(ctx.tenant_id, ctx.conversation_id,
                                    "escalate_to_human",
                                    {"trigger": trigger, "reason": reason},
                                    ctx.state, ctx.turn)
        actions.append({"tool": "escalate_to_human", "ok": res.ok, "trigger": trigger})
        ctx.state = "ESCALATED"
        return OrchestratorResult(
            reply="", state=ctx.state, escalated=True,
            handoff_id=res.data.get("handoff_id") if res.ok else None,
            actions=actions, source="rules", ai_live=False)


# Utility used by the WhatsApp adapter for time extraction heuristics.
def extract_pickup_hint(text: str) -> Optional[str]:
    m = re.search(r"\b(\d{1,2}[:.]\d{2})\b", text)
    return m.group(1) if m else None
