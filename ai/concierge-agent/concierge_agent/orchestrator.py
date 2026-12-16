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
from typing import Any, Callable, Optional

from . import config
from . import trip_intake
from .redact import prepare_for_inference, redact_pii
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
        # Model call used to read trips from chat; None = the gateway's Ollama.
        self.trip_chat: Optional[Callable[[str, str], str]] = None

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

        # Chat bookings (WhatsApp): read the trip, create the request, quote
        # from the catalog, and on "yes" send a payment link. Returns None
        # when this turn isn't part of a booking, so the normal flow runs.
        if config.TRIP_INTAKE:
            trip_result = await self._trip_turn(ctx, inbound_text, intent, actions)
            if trip_result is not None:
                return trip_result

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

    # ---- chat booking: trip -> request -> catalog quote -> payment link

    async def _send(self, ctx: TurnContext, body: str, actions: list[dict[str, Any]],
                    source: str = "trip_intake") -> OrchestratorResult:
        """Template replies still pass the guardrail pipeline before leaving."""
        pipeline = run_pipeline(body, conversation_id=ctx.conversation_id,
                                allowed_values=ctx.allowed_values)
        if pipeline.verdict in {"ESCALATE", "REGENERATE"}:
            return await self._escalate(ctx, TRIGGER_POLICY, "; ".join(pipeline.reasons), actions)
        sent = await self.tools.call(ctx.tenant_id, ctx.conversation_id, "send_message",
                                     {"body": pipeline.body}, ctx.state, ctx.turn)
        actions.append({"tool": "send_message", "ok": sent.ok})
        return OrchestratorResult(reply=pipeline.body, state=ctx.state, actions=actions,
                                  source=source, ai_live=False)

    async def _trip_turn(self, ctx: TurnContext, inbound_text: str, intent: str,
                         actions: list[dict[str, Any]]) -> Optional[OrchestratorResult]:
        if not hasattr(self.tools, "read"):
            return None  # a tool layer without reads (test doubles)
        timeline = await self.tools.read(ctx.tenant_id,
                                         f"/v1/conversations/{ctx.conversation_id}/timeline")
        if not isinstance(timeline, list):
            return None
        msgs = [m for m in timeline if isinstance(m, dict) and m.get("body")]
        last_ai = next((m["body"] for m in reversed(msgs) if m.get("author") == "AI"), "")
        awaiting_details = trip_intake.ASK_MARKER in last_ai
        offered_link = trip_intake.YES_MARKER in last_ai
        if not (intent == "booking_intent" or awaiting_details
                or trip_intake.looks_like_trip(inbound_text)
                or (offered_link and trip_intake.is_yes(inbound_text))):
            return None
        # Idempotency keys hang off the turn: number turns by the conversation's
        # length so each client message gets its own request / link.
        ctx.turn = max(ctx.turn, len(msgs))

        if not ctx.client_id:
            res = await self.tools.call(ctx.tenant_id, ctx.conversation_id, "resolve_client",
                                        {"phone": ctx.client_phone}, ctx.state, ctx.turn)
            actions.append({"tool": "resolve_client", "ok": res.ok})
            if not (res.ok and res.data.get("confidence", 0) >= 0.5):
                return None
            ctx.client_id = res.data["client_id"]
        profile = await self.tools.read(ctx.tenant_id, f"/v1/clients/{ctx.client_id}/360") or {}
        client = profile.get("client") or {}
        name = str(client.get("full_name") or client.get("name") or "")
        if name.startswith("+") or any(ch.isdigit() for ch in name):
            name = ""  # WhatsApp often gives the number as the name

        if offered_link and trip_intake.is_yes(inbound_text):
            return await self._payment_link_turn(ctx, profile, name, actions)

        catalog = await self.tools.read(ctx.tenant_id, "/v1/catalog") or []
        catalog = [c for c in catalog if isinstance(c, dict) and c.get("active", True)
                   and c.get("auto_quotable", True)]
        if not catalog:
            return None  # nothing to quote from: the normal flow / a human answers
        tenant = await self.tools.read(ctx.tenant_id, "/v1/tenant") or {}
        tz = trip_intake.pick_timezone(profile.get("client") or {}, catalog,
                                       str(tenant.get("time_zone") or "") if isinstance(tenant, dict) else "")
        client_texts = [m["body"] for m in msgs if m.get("author") == "CLIENT"]
        if not client_texts or client_texts[-1] != inbound_text:
            client_texts.append(inbound_text)
        # The model reads redacted text only; the trip fields it returns are
        # places, dates and counts, never the client's contact details.
        redacted = [redact_pii(t)[0] for t in client_texts[-6:]]
        chat = self.trip_chat
        if chat is None:
            router = self.gateway._router_instance()

            def chat(system: str, user: str) -> str:
                return router.ollama.chat(system, user, temperature=0.0, max_tokens=400)

        import asyncio
        trip = await asyncio.to_thread(trip_intake.extract_trip, chat, redacted, catalog, tz)
        actions.append({"trip_intake": "read", "missing": trip.missing})
        ctx.allowed_values.extend(trip_intake.ask_values(trip))

        if trip.missing:
            ctx.state = "CAPTURING"
            return await self._send(ctx, trip_intake.ask_for_missing(trip, name), actions)

        service = next(c for c in catalog if str(c["id"]) == trip.service_id)
        when = trip.pickup_at(tz)
        item = {"vertical": service.get("vertical") or "ground",
                "pickup_address": trip.pickup, "dropoff_address": trip.dropoff or "",
                "pickup_at": int(when.timestamp()), "passengers": trip.passengers,
                "notes": "; ".join(x for x in (
                    trip.notes, f"{trip.bags} bags" if trip.bags else "",
                    "Booked on WhatsApp") if x),
                "attributes": {"catalog_service_id": trip.service_id}}
        req = await self.tools.call(ctx.tenant_id, ctx.conversation_id, "create_service_request",
                                    {"client_id": ctx.client_id, "items": [item]},
                                    ctx.state, ctx.turn)
        actions.append({"tool": "create_service_request", "ok": req.ok,
                        **({"request_id": req.data.get("request_id")} if req.ok else {})})
        if not req.ok:
            return await self._escalate(ctx, TRIGGER_CONFIDENCE,
                                        f"could not create the request: {req.error}", actions)
        quote = await self.tools.call(ctx.tenant_id, ctx.conversation_id, "price_quote",
                                      {"request_id": req.data["request_id"],
                                       "currency": service.get("currency", "EUR")},
                                      "QUOTING", ctx.turn)
        actions.append({"tool": "price_quote", "ok": quote.ok,
                        **({"origin": quote.data.get("origin")} if quote.ok else {})})
        if not quote.ok or quote.data.get("origin") == "HUMAN" or "total_minor" not in quote.data:
            ctx.state = "QUOTING"
            return await self._send(ctx, trip_intake.human_quote_reply(name), actions)

        ctx.state = "QUOTING"
        body, allowed = trip_intake.quote_reply(
            trip, trip_intake.service_label(service["name"]), when,
            int(quote.data["total_minor"]), int(quote.data.get("deposit_minor") or 0),
            quote.data["currency"], name)
        ctx.allowed_values.extend(allowed)
        return await self._send(ctx, body, actions)

    async def _payment_link_turn(self, ctx: TurnContext, profile: dict[str, Any], name: str,
                                 actions: list[dict[str, Any]]) -> Optional[OrchestratorResult]:
        requests = [r for r in (profile.get("requests") or [])
                    if isinstance(r, dict) and r.get("conversation_id") == ctx.conversation_id]
        requests.sort(key=lambda r: str(r.get("created_at", "")), reverse=True)
        latest = None
        for r in requests[:3]:
            latest = await self.tools.read(ctx.tenant_id, f"/v1/requests/{r['id']}/quote/latest")
            if isinstance(latest, dict) and latest.get("id"):
                break
            latest = None
        if latest is None:
            return None
        total, deposit = int(latest.get("total_minor") or 0), int(latest.get("deposit_minor") or 0)
        mode = "DEPOSIT_BALANCE" if 0 < deposit < total else "FULL"
        ctx.state = "AWAITING_PAYMENT"
        link = await self.tools.call(ctx.tenant_id, ctx.conversation_id, "create_payment_link",
                                     {"quote_id": latest["id"], "mode": mode,
                                      "estimated_value_minor": total,
                                      "currency": latest.get("currency", "")},
                                     "QUOTING", ctx.turn)
        actions.append({"tool": "create_payment_link", "ok": link.ok})
        if not link.ok or not link.data.get("payment_url"):
            return await self._escalate(ctx, TRIGGER_CONFIDENCE,
                                        f"payment link failed: {link.error}", actions)
        amount = int(link.data.get("amount_minor") or (deposit if mode != "FULL" else total))
        body, allowed = trip_intake.payment_reply(
            link.data["payment_url"], amount, link.data.get("currency") or latest.get("currency", ""),
            name)
        ctx.allowed_values.extend(allowed)
        return await self._send(ctx, body, actions)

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
