// WCAG contrast checks for the colour tokens in styles.css (see contrast.test.js).

function luminance(hex) {
  const [r, g, b] = [1, 3, 5].map((i) => {
    const c = parseInt(hex.slice(i, i + 2), 16) / 255;
    return c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4;
  });
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}

// ratio is the WCAG contrast ratio of two #rrggbb colours.
export function ratio(a, b) {
  const [hi, lo] = [luminance(a), luminance(b)].sort((x, y) => y - x);
  return (hi + 0.05) / (lo + 0.05);
}

// tokens reads each #rrggbb custom property of the first :root block into { name: hex }.
export function tokens(css) {
  const body = css.match(/:root\s*\{([^}]*)\}/)?.[1] ?? "";
  const out = {};
  for (const [, name, hex] of body.matchAll(/--([\w-]+)\s*:\s*(#[0-9a-fA-F]{6})\s*;/g)) out[name] = hex;
  return out;
}

// failures lists each [fg, bg, min] pair below min; a token that isn't defined fails too.
export function failures(tok, pairs) {
  const out = [];
  for (const [fg, bg, min] of pairs) {
    if (!tok[fg] || !tok[bg]) out.push(`${fg} on ${bg}: token missing`);
    else if (ratio(tok[fg], tok[bg]) < min) out.push(`${fg} on ${bg}: ${ratio(tok[fg], tok[bg]).toFixed(2)} < ${min}`);
  }
  return out;
}
