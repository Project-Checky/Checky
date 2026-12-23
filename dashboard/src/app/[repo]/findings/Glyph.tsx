/** Fill and shape per category, so a category never differs by hue alone. Used by the server chart and the island. */
export function Glyph({ glyph, cx, cy, r }: { glyph: number; cx: number; cy: number; r: number }) {
  // Hollow marks are drawn in ink because a thin grey ring looks like a faded dot.
  const hollow = "fill-card stroke-chart-3";
  const stroke = Math.max(1, r * 0.45);
  switch (glyph) {
    case 0:
      return <circle className="fill-chart-1" cx={cx} cy={cy} r={r} />;
    case 1:
      return <rect className="fill-chart-2" x={cx - r * 0.9} y={cy - r * 0.9} width={r * 1.8} height={r * 1.8} />;
    case 2:
      return <circle className={hollow} cx={cx} cy={cy} r={r - stroke / 2} strokeWidth={stroke} />;
    case 3:
      return <path className="fill-chart-1" d={`M${cx} ${cy - r * 1.15}L${cx + r * 1.15} ${cy}L${cx} ${cy + r * 1.15}L${cx - r * 1.15} ${cy}Z`} />;
    case 4:
      return <rect className={hollow} x={cx - r * 0.8} y={cy - r * 0.8} width={r * 1.6} height={r * 1.6} strokeWidth={stroke} />;
    default:
      return <path className="fill-chart-2" d={`M${cx} ${cy - r * 1.1}L${cx + r * 1.1} ${cy + r * 0.85}L${cx - r * 1.1} ${cy + r * 0.85}Z`} />;
  }
}
