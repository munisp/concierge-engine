import { useEffect } from "react";

// Read-only roles (viewer, chauffeur) may look at every page but change
// nothing; the server refuses their writes with 403 (audit BUG-11 showed
// the buttons anyway). This guard disables every button that changes data,
// recognised by its label, and leaves reading actions (Search, 360, tabs,
// Show more, filters) alone. It re-checks as pages render new buttons.
const CHANGE = /^(?:✓\s*)?(get price|get instant quote|payment link|client link|yes, close it|save|add|new|create|import|generate|remove|delete|assign|send|issue|settle|mark|approve|reject|upload|publish|confirm|cancel|record|merge|pay|run|start|stop|archive|restore|apply|update|set|vet|unvet|block|unblock|invite|reset|retry|resend|book|accept|decline|close|reopen|escalate|resolve|refund|link|unlink|hand|sync|enable|disable|connect|disconnect|rotate|revoke|draft|regenerate|reattribute|attach)\b/i;

const NOTE = "Your role can view but not change anything here.";

function lock(root: ParentNode) {
  root.querySelectorAll<HTMLButtonElement>("main.page button").forEach((b) => {
    if (b.dataset.readonlyLocked || !CHANGE.test((b.textContent ?? "").trim())) return;
    b.disabled = true;
    b.title = NOTE;
    b.dataset.readonlyLocked = "1";
  });
}

export default function ReadOnlyGuard() {
  useEffect(() => {
    lock(document);
    const obs = new MutationObserver(() => lock(document));
    obs.observe(document.body, { childList: true, subtree: true, characterData: true });
    return () => obs.disconnect();
  }, []);
  return <div className="card readonly-note" role="note"><p className="muted" style={{ margin: 0 }}>{NOTE}</p></div>;
}
