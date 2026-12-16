# Blocked and untested

None of these are counted as passed.

| Area | Why | What would unblock it |
|---|---|---|
| Self-registration (businesses, staff) | Disabled by design: Keycloak "Registration not allowed", Frappe "Sign Up is disabled". Businesses are created by platform admin (/onboarding "New business") and keycloak/setup.sh | Product decision; then test the invite flow |
| Real payments | Dev uses the sandbox PSP; the brief forbids real money | Provider test mode on a staging host |
| WhatsApp / SMS / e-mail delivery | No real sends from an audit; WhatsApp numbers belong to other products | Test numbers + Mailpit or Resend test domain |
| Chauffeur login | Chauffeurs have no accounts; only signed links (tested) | n/a: design |
| LiveryOS writes (assign, complete, invoice) | Kept read-only to avoid touching Lisboa Prime's books; covered earlier by the v7 film and erp-loop-check | A rehearsal company in ERPNext |
| Load, stress, soak | Not in scope of a browser audit; core-api runs a single replica on dev | k6 against a staging copy |
| Firefox, Safari | Only Chromium was run (browsers are installed) | Add projects to playwright.config.js |
| Accessibility | Not run | axe-core pass + keyboard walk-through |
| Partial-failure / chaos (DB, Kafka, music server down) | Shared dev cluster; would affect other apps | Isolated environment |
| Backup restore | Not attempted | Restore drill on a copy |
| Forms inside crawled pages (Settings, Studio, Campaigns…) | Opened, not submitted, to avoid changing real demo businesses | Per-page tests in Film Rehearsal |
