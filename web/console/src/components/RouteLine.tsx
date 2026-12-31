// Pick-up -> drop-off as a short vertical route, used on the guest's and the chauffeur's link pages.
export default function RouteLine({ pickup, dropoff, when }: { pickup: string; dropoff?: string; when?: string }) {
  return (
    <ol className="route-line" aria-label="Route">
      <li><span className="route-dot" aria-hidden="true" /><div><small>Pick-up{when ? ` · ${when}` : ""}</small>{pickup || "—"}</div></li>
      {dropoff && <li><span className="route-dot end" aria-hidden="true" /><div><small>Drop-off</small>{dropoff}</div></li>}
    </ol>
  );
}

/** A maps link that opens the phone's own maps app with directions to the address. */
export function mapsLink(address: string): string {
  return "https://www.google.com/maps/dir/?api=1&destination=" + encodeURIComponent(address);
}
