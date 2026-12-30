// A small live map with no map library: OpenStreetMap tiles laid out for
// the points to show, the car's recent path as a line, a car marker and a
// pick-up pin. Zoom fits both the car and the pick-up; with only one of
// them it centres on it. Tiles come from tile.openstreetmap.org (fine for
// light use; a busy production site should point TILE_URL at its own tile
// server or a paid provider).
import { useEffect, useRef, useState } from "react";

export type LatLng = { lat: number; lng: number };

export const TILE = 256;
export const TILE_URL = (z: number, x: number, y: number) => `https://tile.openstreetmap.org/${z}/${x}/${y}.png`;

// Web-mercator world pixels at zoom z.
export function project(p: LatLng, z: number) {
  const s = TILE * 2 ** z;
  const sin = Math.sin((Math.max(-85, Math.min(85, p.lat)) * Math.PI) / 180);
  return { x: ((p.lng + 180) / 360) * s, y: (0.5 - Math.log((1 + sin) / (1 - sin)) / (4 * Math.PI)) * s };
}

export function fitZoom(points: LatLng[], w: number, h: number) {
  if (points.length < 2) return 15;
  for (let z = 17; z >= 3; z--) {
    const px = points.map((p) => project(p, z));
    const xs = px.map((p) => p.x), ys = px.map((p) => p.y);
    if (Math.max(...xs) - Math.min(...xs) < w * 0.7 && Math.max(...ys) - Math.min(...ys) < h * 0.7) return z;
  }
  return 3;
}

export default function LiveMap({ car, trail, pickup, height = 300 }: {
  car?: LatLng; trail: LatLng[]; pickup?: LatLng; height?: number;
}) {
  const box = useRef<HTMLDivElement>(null);
  const [width, setWidth] = useState(600);
  useEffect(() => {
    const el = box.current;
    if (!el) return;
    const ro = new ResizeObserver(() => setWidth(el.clientWidth || 600));
    ro.observe(el);
    return () => ro.disconnect();
  }, []);

  const focus = [car, pickup].filter(Boolean) as LatLng[];
  if (focus.length === 0) return null;
  const z = fitZoom(focus, width, height);
  const pts = focus.map((p) => project(p, z));
  const cx = (Math.min(...pts.map((p) => p.x)) + Math.max(...pts.map((p) => p.x))) / 2;
  const cy = (Math.min(...pts.map((p) => p.y)) + Math.max(...pts.map((p) => p.y))) / 2;
  const left = cx - width / 2, top = cy - height / 2;
  const at = (p: LatLng) => { const q = project(p, z); return { x: q.x - left, y: q.y - top }; };

  const n = 2 ** z;
  const tiles: { key: string; src: string; x: number; y: number }[] = [];
  for (let tx = Math.floor(left / TILE); tx <= Math.floor((left + width) / TILE); tx++) {
    for (let ty = Math.floor(top / TILE); ty <= Math.floor((top + height) / TILE); ty++) {
      if (ty < 0 || ty >= n) continue;
      const wx = ((tx % n) + n) % n;
      tiles.push({ key: `${z}/${tx}/${ty}`, src: TILE_URL(z, wx, ty), x: tx * TILE - left, y: ty * TILE - top });
    }
  }
  const line = trail.map(at).map((p) => `${p.x.toFixed(1)},${p.y.toFixed(1)}`).join(" ");
  const c = car && at(car), pu = pickup && at(pickup);

  return (
    <div ref={box} className="live-map" style={{ height }} role="img"
      aria-label={car ? "Map showing your car and the pick-up point" : "Map showing the pick-up point"}>
      {tiles.map((t) => (
        <img key={t.key} src={t.src} alt="" draggable={false} style={{ left: t.x, top: t.y, width: TILE, height: TILE }} />
      ))}
      <svg width={width} height={height}>
        {trail.length > 1 && <polyline points={line} fill="none" stroke="#a3824c" strokeWidth={4} strokeLinecap="round" strokeLinejoin="round" opacity={0.85} />}
        {pu && (
          <g transform={`translate(${pu.x},${pu.y})`}>
            <path d="M0,0 C-10,-14 -12,-20 -12,-25 A12,12 0 1 1 12,-25 C12,-20 10,-14 0,0 Z" fill="#1c1a17" />
            <circle cy={-25} r={4.5} fill="#f3ede2" />
          </g>
        )}
        {c && (
          <g transform={`translate(${c.x},${c.y})`}>
            <circle r={18} fill="#a3824c" opacity={0.22} className="live-map-pulse" />
            <circle r={10} fill="#a3824c" stroke="#fff" strokeWidth={3} />
          </g>
        )}
      </svg>
      <span className="live-map-credit">© OpenStreetMap contributors</span>
    </div>
  );
}
