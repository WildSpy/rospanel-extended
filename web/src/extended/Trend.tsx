import { useExtended } from "./style";

// Decorative counterpart to the accessible daily chart. No invented zero samples.
export function Trend({ points }: { points: { value: number }[] }) {
  const extended = useExtended();
  if (!extended || points.length < 2) return null;
  const max = Math.max(...points.map(p => p.value));
  if (!Number.isFinite(max) || max <= 0) return null;
  const line = points.map(({ value }, i) =>
    `${i * 64 / (points.length - 1)},${17 - 15 * value / max}`
  ).join(" ");
  return (
    <svg aria-hidden="true" viewBox="-1 0 66 20" className="w-12 max-w-[36%] shrink-0 text-accent">
      <polygon points={`0,19 ${line} 64,19`} fill="currentColor" opacity=".12" />
      <polyline points={line} fill="none" stroke="currentColor" strokeLinejoin="round" strokeWidth="2" />
    </svg>
  );
}
