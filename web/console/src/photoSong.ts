// 2026-12-16: photo songs. The phone's photo is shrunk in the browser (longest side 1024 px, JPEG) before upload,
// so a 12 MP camera shot travels as ~150-300 KB and EXIF (location, device) never leaves the phone.

export const PHOTO_TONES: { tone: "hype" | "roast"; label: string; hint: string }[] = [
  { tone: "hype", label: "Hype me up", hint: "flattering" },
  { tone: "roast", label: "Roast me", hint: "playful teasing, all in good fun" },
];

export async function shrinkPhoto(file: File, maxSide = 1024): Promise<string> {
  if (!file.type.startsWith("image/")) throw new Error("please choose a photo");
  const bmp = await createImageBitmap(file);
  const scale = Math.min(1, maxSide / Math.max(bmp.width, bmp.height));
  const w = Math.max(1, Math.round(bmp.width * scale));
  const h = Math.max(1, Math.round(bmp.height * scale));
  const canvas = document.createElement("canvas");
  canvas.width = w;
  canvas.height = h;
  const ctx = canvas.getContext("2d");
  if (!ctx) throw new Error("this browser cannot prepare the photo");
  ctx.drawImage(bmp, 0, 0, w, h);
  bmp.close();
  const dataURL = canvas.toDataURL("image/jpeg", 0.85);
  return dataURL.slice(dataURL.indexOf(",") + 1); // base64 only
}
