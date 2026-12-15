"""Site Studio copy: the agent writes website copy, not a client letter."""
from concierge_agent import inference
from concierge_agent.inference import clean_site_copy, site_copy_spec


def test_spec_per_kind_and_language():
    system, tokens, chars = site_copy_spec("site-content tagline pt")
    assert "European Portuguese" in system and "10 words" in system and tokens == 40 and chars == -90
    assert site_copy_spec("case-reply") is None
    assert site_copy_spec("site-content unknown en") is None


def test_letters_are_refused_so_core_uses_its_template():
    letter = "Subject: Refined Tagline Options\n\nDear Client,\n\nIt is a pleasure...\n\nWarm regards,\nYour VIP Concierge"
    assert clean_site_copy(letter, 90) == ""
    assert clean_site_copy('"**Lisbon, arranged before you land**"', 90, one_line=True) == "Lisbon, arranged before you land"
    two = "Premium chauffeur and airport transfers in Greater Lisbon.\n\nTejo Luxe provides professional transfers."
    assert clean_site_copy(two, 90, one_line=True) == "Premium chauffeur and airport transfers in Greater Lisbon."
    headed = "Tejo Luxe Chauffeurs\nExperience premium airport transfers. We meet every flight."
    assert clean_site_copy(headed, 480) == "Experience premium airport transfers. We meet every flight."
    long = "First sentence here. " * 30
    assert clean_site_copy(long, 100).endswith("here.")


def test_router_uses_site_prompt_not_reply_prompt():
    seen = {}

    class FakeOllama:
        model = "gemma"
        def healthy(self): return True
        def chat(self, system, user, temperature=0.2, max_tokens=512):
            seen["system"], seen["max_tokens"] = system, max_tokens
            return "Lisbon's quiet way from the airport to your hotel"

    r = inference.ModelRouter(ollama=FakeOllama(), hosted=None)
    r.hosted = None
    out = r.draft("site-content tagline en", "Business case: airport transfers in Lisbon")
    assert out["draft"] == "Lisbon's quiet way from the airport to your hotel"
    assert "website copy" in seen["system"] and "VIP concierge assistant" not in seen["system"]
    assert seen["max_tokens"] == 40


def test_story_keeps_first_real_paragraph():
    raw = ("Our Story\n\nWe drive Lisbon's hotel guests from the airport. Every car is a Mercedes.\n\n"
           "Our Story\nBased in Lisbon, we repeat ourselves here.")
    assert clean_site_copy(raw, 900) == "We drive Lisbon's hotel guests from the airport. Every car is a Mercedes."
