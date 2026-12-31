// One labelled form field in the shared form layout (styles.css "Shared form layout"):
// <Field id="car-name" label="Name" required hint="…" error={errors.name}><input … /></Field>
// The control gets the id, aria-invalid and aria-describedby, so the hint and the error are read out with it.
import { cloneElement, isValidElement } from "react";
import type { ReactElement, ReactNode } from "react";

type Ctl = { id?: string; "aria-invalid"?: boolean; "aria-describedby"?: string; "aria-required"?: boolean };

export default function Field({ id, label, required, hint, error, span2, children }: {
  id: string; label: ReactNode; required?: boolean; hint?: ReactNode; error?: string; span2?: boolean; children: ReactNode;
}) {
  const described = [hint ? `${id}-hint` : "", error ? `${id}-error` : ""].filter(Boolean).join(" ") || undefined;
  const control = isValidElement(children)
    ? cloneElement(children as ReactElement<Ctl>, {
      id, "aria-invalid": error ? true : undefined, "aria-describedby": described, "aria-required": required || undefined,
    })
    : children;
  return (
    <div className={span2 ? "field span-2" : "field"}>
      <label htmlFor={id}>{label}{required && <span className="req" aria-hidden="true">*</span>}</label>
      {control}
      {hint && <small className="hint" id={`${id}-hint`}>{hint}</small>}
      {error && <small className="field-error" id={`${id}-error`}>{error}</small>}
    </div>
  );
}

/** "a, b ,, c" → ["a", "b", "c"] */
export const splitList = (v: string) => v.split(",").map((x) => x.trim()).filter(Boolean);

/** The readable part of an API error ({"message":"validation: …"}), else the error itself. */
export function apiMessage(e: unknown): string {
  const s = e instanceof Error ? e.message : String(e);
  const m = s.match(/"message":"([^"]+)"/);
  return m ? m[1].replace(/^(validation|conflict): /, "") : s;
}
