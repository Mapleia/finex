// WCAG contrast checks for the colour tokens in styles.css (see contrast.test.ts).

function luminance(hex: string): number {
  const [r, g, b] = [1, 3, 5].map((i) => {
    const c = parseInt(hex.slice(i, i + 2), 16) / 255;
    return c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4;
  });
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}

// ratio is the WCAG contrast ratio of two #rrggbb colours.
export function ratio(a: string, b: string): number {
  const [hi, lo] = [luminance(a), luminance(b)].sort((x, y) => y - x);
  return (hi + 0.05) / (lo + 0.05);
}

// tokens reads theme's side of each light-dark(#rrggbb, #rrggbb) custom property of the first :root block into { name: hex }.
export function tokens(css: string, theme: "light" | "dark"): Record<string, string> {
  const body = css.match(/:root\s*\{([^}]*)\}/)?.[1] ?? "";
  const out: Record<string, string> = {};
  for (const [, name, light, dark] of body.matchAll(/--([\w-]+)\s*:\s*light-dark\((#[0-9a-fA-F]{6}), (#[0-9a-fA-F]{6})\);/g)) out[name] = theme === "light" ? light : dark;
  return out;
}

// failures lists each [fg, bg, min] pair below min; a token that isn't defined fails too.
export function failures(tok: Record<string, string>, pairs: [fg: string, bg: string, min: number][]): string[] {
  const out: string[] = [];
  for (const [fg, bg, min] of pairs) {
    if (!tok[fg] || !tok[bg]) out.push(`${fg} on ${bg}: token missing`);
    else if (ratio(tok[fg], tok[bg]) < min) out.push(`${fg} on ${bg}: ${ratio(tok[fg], tok[bg]).toFixed(2)} < ${min}`);
  }
  return out;
}
