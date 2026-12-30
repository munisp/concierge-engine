import { useEffect, useState } from "react";
import { useSearchParams } from "react-router-dom";
import BusinessForm, { BUSINESS_FIELDS } from "../components/BusinessForm";
import { emptyForm, readAnswer, toBody, type RegForm } from "../registerShared";

// Register your business (public, no sign-in). Step 1 the form; step 2 the e-mail link (/register/confirm);
// then our team approves it and the owner gets a link to set their password.
export default function Register() {
  const [params] = useSearchParams();
  if (window.location.pathname.startsWith("/register/confirm")) return <Confirm token={params.get("token") ?? ""} />;
  return <RegisterForm />;
}

function Steps({ at }: { at: number }) {
  const steps = ["Your details", "Confirm your e-mail", "We approve", "Set your password"];
  return (
    <ol className="reg-steps" aria-label="Steps">
      {steps.map((s, i) => <li key={s} className={i < at ? "done" : i === at ? "on" : ""} aria-current={i === at ? "step" : undefined}>
        <span>{i + 1}</span>{s}</li>)}
    </ol>
  );
}

function RegisterForm() {
  const [f, setF] = useState<RegForm>(emptyForm());
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<{ message?: string; field?: string }>({});
  const [sent, setSent] = useState("");
  const set = (p: Partial<RegForm>) => setF((x) => ({ ...x, ...p }));
  async function submit(e: React.FormEvent) {
    e.preventDefault();
    setBusy(true); setErr({});
    const a = await readAnswer(await fetch("/v1/register", { method: "POST", headers: { "Content-Type": "application/json" },
      body: JSON.stringify(toBody(f)) }).catch(() => new Response(null, { status: 503 })));
    setBusy(false);
    if (a.ok) setSent(f.email.trim()); else setErr(a);
  }
  if (sent) return (
    <div className="reg">
      <Steps at={1} />
      <div className="card reg-card">
        <h1>Check your inbox</h1>
        <p>We sent a link to <strong>{sent}</strong>. Open it to confirm your e-mail; it works for 48 hours.</p>
        <p className="muted">Nothing there after a few minutes? Look in your spam folder, or <button className="link" onClick={() => setSent("")}>register again</button>.</p>
      </div>
    </div>
  );
  return (
    <div className="reg">
      <div className="reg-intro">
        <h1>Register your business</h1>
        <p>Take bookings, dispatch your chauffeurs and send your guests live tracking, in your own currency and language.
          It takes about two minutes; our team checks each business before it goes live.</p>
      </div>
      <Steps at={0} />
      <form className="card reg-card form" onSubmit={(e) => void submit(e)} noValidate={false}>
        <p className="muted"><span className="req" aria-hidden="true">*</span> Required</p>
        <BusinessForm f={f} set={set} field={err.field} message={err.message} />
        {err.message && !BUSINESS_FIELDS.includes(err.field ?? "") && <p className="error" role="alert">{err.message}</p>}
        <div className="form-actions reg-actions">
          <button type="submit" disabled={busy}>{busy ? "Sending…" : "Register"}</button>
          <span className="muted">Already registered? <a href="/">Sign in</a></span>
        </div>
      </form>
    </div>
  );
}

function Confirm({ token }: { token: string }) {
  const [state, setState] = useState<{ status?: string; business_name?: string; message?: string } | null>(null);
  useEffect(() => {
    if (!token) { setState({ message: "This link is not complete. Open it again from the e-mail." }); return; }
    void fetch("/v1/register/confirm", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ token }) })
      .then(readAnswer).then((a) => setState(a.ok ? a.data : { message: a.message }));
  }, [token]);
  if (!state) return <div className="reg"><p className="muted">Confirming…</p></div>;
  if (state.message) return (
    <div className="reg"><div className="card reg-card"><h1>We could not confirm this link</h1>
      <p>{state.message}</p><p><a className="btn" href="/register">Register again</a></p></div></div>
  );
  const approved = state.status === "approved";
  const rejected = state.status === "rejected";
  return (
    <div className="reg">
      <Steps at={approved ? 3 : 2} />
      <div className="card reg-card">
        <h1>{approved ? "Your business is ready" : rejected ? "Your request was looked at" : "Your e-mail is confirmed"}</h1>
        {approved ? <p>{state.business_name} is set up. Use the link in the e-mail we sent you to choose your password, then <a href="/">sign in</a>.</p>
          : rejected ? <p>We e-mailed you our answer about {state.business_name}.</p>
          : <p>Thank you. Our team will look at <strong>{state.business_name}</strong> and e-mail you, usually within one working day.
              When it is approved you get a link to choose your password.</p>}
      </div>
    </div>
  );
}
