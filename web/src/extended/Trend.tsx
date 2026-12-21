import { useExtended } from "./style";

// Preserve gaps in the history. Never plot a missing sample as zero.
export function Trend({ points }: { points: { value: number | null }[] }) {
  const extended = useExtended();
  if (!extended || points.length < 2) return null;
  const max = points.reduce((m, p) => Math.max(m, p.value ?? 0), 0);
  if (!Number.isFinite(max) || max <= 0) return null;
  const lines: string[] = [];
  let gap = true;
  let hasLine = false;
  for (const [i, { value }] of points.entries()) {
    if (value == null || value < 0) {
      gap = true;
      continue;
    }
    const x = (i * 64 / (points.length - 1)).toFixed(2);
    const y = (17 - 15 * value / max).toFixed(2);
    lines.push(`${gap ? "M" : "L"}${x},${y}`);
    if (!gap) hasLine = true;
    gap = false;
  }
  if (!hasLine) return null;
  return (
    <svg aria-hidden="true" viewBox="-1 0 66 20" className="w-12 max-w-[36%] shrink-0 text-accent">
      <path d={lines.join(" ")} fill="none" stroke="currentColor" strokeLinecap="round" strokeWidth="2" />
    </svg>
  );
}
