import React from "react";
import ReactDOM from "react-dom/client";
import { BrowserRouter } from "react-router-dom";
import App from "./App";
import { initAuth } from "./auth";
import { setTenantId } from "./api";
import "./styles.css";
import { startI18n } from "./i18n";

const root = ReactDOM.createRoot(document.getElementById("root")!);

// Sign in first (Keycloak redirect if needed), then render. A business user
// always works in their own business: the one in their token.
initAuth()
  .then((session) => {
    if (session && !session.isPlatformAdmin && session.orgId) setTenantId(session.orgId, true);
    root.render(
      <React.StrictMode>
        <BrowserRouter>
          <App />
        </BrowserRouter>
      </React.StrictMode>,
    );
    startI18n(); // DDPortugal NFR-12
  })
  .catch((e) => {
    root.render(<p style={{ padding: "2rem" }}>Sign-in failed: {String(e)}. Reload the page to try again.</p>);
  });
