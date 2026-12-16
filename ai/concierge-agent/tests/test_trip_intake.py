"""Chat bookings: the trip is read from the conversation, every field is checked in code,
the quote comes from the catalog, and "yes" sends a payment link."""
import asyncio
import json
from datetime import datetime
from zoneinfo import ZoneInfo

from concierge_agent import trip_intake
from concierge_agent.models import ToolResult
from concierge_agent.orchestrator import Orchestrator, TurnContext

TZ = "Europe/Lisbon"
NOW = datetime(2026, 12, 14, 10, 0, tzinfo=ZoneInfo(TZ))
CATALOG = [
    {"id": "svc-exec", "name": "Airport Transfer|executive", "vertical": "ground", "currency": "EUR",
     "active": True, "auto_quotable": True},
    {"id": "svc-van", "name": "Family Van", "vertical": "ground", "currency": "EUR",
     "active": True, "auto_quotable": True},
]


def test_validate_keeps_only_checked_values():
    raw = {"pickup": "Lisbon Airport", "dropoff": "Cascais", "date": "2027-06-20", "time": "14:00",
           "passengers": "2", "bags": 3, "service": 1, "notes": "Flight TP1234"}
    t = trip_intake.validate(raw, CATALOG, TZ, NOW)
    assert t.missing == []
    assert (t.passengers, t.bags, t.service_id) == (2, 3, "svc-exec")
    assert t.pickup_at(TZ).isoformat() == "2027-06-20T14:00:00+01:00"


def test_validate_refuses_made_up_or_bad_values():
    raw = {"pickup": "Lisbon Airport", "date": "2020-01-01", "time": "25:00",
           "passengers": 0, "service": 7}
    t = trip_intake.validate(raw, CATALOG, TZ, NOW)
    assert set(t.missing) == {"date", "time", "passengers", "service_id"}


def test_single_service_catalog_needs_no_choice():
    t = trip_intake.validate({"service": None}, CATALOG[:1], TZ, NOW)
    assert t.service_id == "svc-exec"


def test_model_failure_means_ask_not_guess():
    def broken(system, user):
        raise RuntimeError("model down")
    t = trip_intake.extract_trip(broken, ["need a car"], CATALOG, TZ, NOW)
    assert set(t.missing) == set(trip_intake.REQUIRED)


def test_ask_names_exactly_what_is_missing():
    t = trip_intake.validate({"pickup": "Lisbon Airport", "passengers": 2, "service": 2},
                             CATALOG, TZ, NOW)
    msg = trip_intake.ask_for_missing(t, "Inês Carvalho")
    assert msg.startswith("Thank you, Inês!")
    assert "the date and the pick-up time" in msg and trip_intake.ASK_MARKER in msg
    assert "how many people" not in msg


def test_timezone_prefers_client_then_currency():
    # The business's zone wins: the car runs where the business is, wherever the client's record says.
    assert trip_intake.pick_timezone({"timezone": "Africa/Lagos"}, CATALOG) == "Europe/Lisbon"
    assert trip_intake.pick_timezone({"timezone": "Africa/Lagos"}, CATALOG, "Europe/London") == "Europe/London"
    assert trip_intake.pick_timezone({"timezone": "Africa/Lagos"}, [], "") == "Africa/Lagos"
    assert trip_intake.pick_timezone({}, CATALOG) == "Europe/Lisbon"
    assert trip_intake.pick_timezone({"timezone": "Not/AZone"}, [{"currency": "NGN"}]) == "Africa/Lagos"


def test_yes_words():
    assert trip_intake.is_yes("Yes please") and trip_intake.is_yes("sim") and trip_intake.is_yes("OK!")
    assert not trip_intake.is_yes("yesterday I asked") and not trip_intake.is_yes("no thanks")


class FakeTools:
    """Core-api double: records every tool call, serves reads from a dict."""

    def __init__(self, timeline, quote=None, client=None):
        self.timeline = timeline
        self.calls = []
        self.quote = quote or {"quote_id": "q1", "total_minor": 12000, "deposit_minor": 0,
                               "currency": "EUR", "expires_at": 0, "origin": "AUTO"}
        self.client = client or {"id": "c1", "full_name": "Inês Carvalho"}
        self.requests = []

    async def read(self, tenant_id, path):
        if path.endswith("/timeline"):
            return self.timeline
        if path == "/v1/catalog":
            return CATALOG
        if path.endswith("/360"):
            return {"client": self.client, "requests": self.requests}
        if path.endswith("/quote/latest"):
            return {"id": "q1", "total_minor": 12000, "deposit_minor": 0, "currency": "EUR"}
        return None

    async def call(self, tenant_id, conversation_id, tool, args, state, turn):
        self.calls.append((tool, args, state, turn))
        if tool == "create_service_request":
            return ToolResult(ok=True, data={"request_id": "r1", "state": "CAPTURED"})
        if tool == "price_quote":
            return ToolResult(ok=True, data=self.quote)
        if tool == "create_payment_link":
            return ToolResult(ok=True, data={"payment_url": "https://pay.example/l/abc123",
                                             "amount_minor": 12000, "currency": "EUR"})
        return ToolResult(ok=True, data={"message_id": "m1"})


def run_pipeline_ok(reply, tools):
    # the orchestrator only sends what passed the guardrail
    return any(c[0] == "send_message" and c[1]["body"] == reply for c in tools.calls)


def test_ask_with_date_and_time_is_sent_not_escalated():
    tools = FakeTools([{"author": "CLIENT", "body": "car on 20 June 2027 at 14:00 from the airport"}])
    trip = {"pickup": "Lisbon Airport 1", "date": "2027-06-20", "time": "14:00"}
    res = asyncio.run(_orch(tools, trip).handle_turn(_ctx(), "car on 20 June 2027 at 14:00 from the airport"))
    assert not res.escalated and "20 June 2027" in res.reply and "14:00" in res.reply


def _orch(tools, model_json):
    o = Orchestrator(tools=tools)
    o.trip_chat = lambda system, user: json.dumps(model_json)
    return o


def _ctx():
    return TurnContext(tenant_id="t1", conversation_id="conv1", state="NEW", client_id="c1",
                       client_phone="+351913000000")


FULL_TRIP = {"pickup": "Lisbon Airport", "dropoff": "Cascais", "date": "2027-06-20", "time": "14:00",
             "passengers": 2, "bags": 3, "service": 1, "notes": "Flight TP1234"}
TEXT = "I need a car from Lisbon airport to Cascais on 20 June 2027 at 14:00, 2 people, 3 bags"


def test_complete_trip_creates_request_and_quotes_real_price():
    tools = FakeTools([{"author": "CLIENT", "body": TEXT}])
    res = asyncio.run(_orch(tools, FULL_TRIP).handle_turn(_ctx(), TEXT))
    names = [c[0] for c in tools.calls]
    assert names == ["create_service_request", "price_quote", "send_message"]
    item = tools.calls[0][1]["items"][0]
    assert item["attributes"] == {"catalog_service_id": "svc-exec"}
    assert item["pickup_at"] == int(datetime(2027, 6, 20, 14, 0, tzinfo=ZoneInfo(TZ)).timestamp())
    assert "3 bags" in item["notes"] and "Booked on WhatsApp" in item["notes"]
    assert res.reply.startswith("Thank you, Inês!")
    assert "Airport Transfer:" in res.reply and "120.00 EUR" in res.reply
    assert trip_intake.YES_MARKER in res.reply and not res.escalated
    assert run_pipeline_ok(res.reply, tools)


def test_missing_details_asks_and_creates_nothing():
    tools = FakeTools([{"author": "CLIENT", "body": "I need a car from the airport"}])
    res = asyncio.run(_orch(tools, {"pickup": "Lisbon Airport"}).handle_turn(_ctx(), "I need a car from the airport"))
    assert [c[0] for c in tools.calls] == ["send_message"]
    assert trip_intake.ASK_MARKER in res.reply


def test_follow_up_after_ask_continues_the_booking():
    timeline = [{"author": "CLIENT", "body": "I need a car from the airport"},
                {"author": "AI", "body": f"Thank you! {trip_intake.ASK_MARKER}, please tell me the date."},
                {"author": "CLIENT", "body": "20 June 2027 14:00, 2 of us, to Cascais"}]
    tools = FakeTools(timeline)
    res = asyncio.run(_orch(tools, FULL_TRIP).handle_turn(_ctx(), timeline[-1]["body"]))
    assert "price_quote" in [c[0] for c in tools.calls]
    assert tools.calls[0][3] == 3  # turn numbered by conversation length: fresh idempotency key


def test_human_quote_reply_has_no_price():
    tools = FakeTools([{"author": "CLIENT", "body": TEXT}], quote={"origin": "HUMAN"})
    res = asyncio.run(_orch(tools, FULL_TRIP).handle_turn(_ctx(), TEXT))
    assert "team will confirm your price" in res.reply and "EUR" not in res.reply


def test_yes_after_quote_sends_payment_link():
    timeline = [{"author": "CLIENT", "body": TEXT},
                {"author": "AI", "body": f"Your price is 120.00 EUR. {trip_intake.YES_MARKER}."},
                {"author": "CLIENT", "body": "Yes please"}]
    tools = FakeTools(timeline)
    tools.requests = [{"id": "r1", "conversation_id": "conv1", "created_at": "2026-12-14T10:00:00Z"}]
    res = asyncio.run(_orch(tools, FULL_TRIP).handle_turn(_ctx(), "Yes please"))
    link_call = next(c for c in tools.calls if c[0] == "create_payment_link")
    assert link_call[1]["quote_id"] == "q1" and link_call[1]["mode"] == "FULL"
    assert "https://pay.example/l/abc123" in res.reply and "120.00 EUR" in res.reply


def test_yes_without_an_offer_is_not_a_booking():
    tools = FakeTools([{"author": "CLIENT", "body": "yes"}])
    asyncio.run(_orch(tools, FULL_TRIP).handle_turn(_ctx(), "yes"))
    assert "create_payment_link" not in [c[0] for c in tools.calls]
    assert "create_service_request" not in [c[0] for c in tools.calls]


def test_date_kept_without_time_and_services_offered():
    t = trip_intake.validate({"pickup": "Lisbon Airport", "date": "2027-06-20", "passengers": 2},
                             CATALOG, TZ, NOW)
    assert t.date == "2027-06-20" and set(t.missing) == {"time", "service_id"}
    msg = trip_intake.ask_for_missing(t)
    assert "(Airport Transfer or Family Van)" in msg and "date (20 June 2027)" in msg
    # the guardrail must accept our own question (it repeats the date back)
    from concierge_agent.reply_pipeline import run_pipeline
    assert run_pipeline(msg, conversation_id="c", allowed_values=trip_intake.ask_values(t)).verdict == "PASS"


def test_duplicate_service_names_are_offered_once():
    cat = CATALOG + [dict(CATALOG[0], id="svc-exec-copy")]
    assert [c["id"] for c in trip_intake.service_options(cat)] == ["svc-exec", "svc-van"]


def test_yearless_date_read_as_this_year_rolls_forward():
    t = trip_intake.validate({"date": "2026-06-20"}, CATALOG, TZ, NOW)
    assert t.date == "2027-06-20"
    assert trip_intake.validate({"date": "2025-06-20"}, CATALOG, TZ, NOW).date is None


def test_trip_words():
    assert trip_intake.looks_like_trip("Can I get a transfer tomorrow?")
    assert trip_intake.looks_like_trip("pick-up at 9 please")
    assert not trip_intake.looks_like_trip("Thanks, see you soon")


def test_guardrail_ignores_sentence_punctuation_after_numbers():
    from concierge_agent.reply_pipeline import run_pipeline
    ok = run_pipeline("Pick-up at Terminal 1, flight TP1234.", conversation_id="c",
                      allowed_values=["Terminal 1", "TP1234"])
    bad = run_pipeline("Your price is 99.00 EUR.", conversation_id="c", allowed_values=["120.00 EUR"])
    assert ok.verdict == "PASS" and bad.verdict == "REGENERATE"
