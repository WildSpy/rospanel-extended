import { type ReactNode, useRef, useState } from "react";
import { flushSync } from "react-dom";
import { useTranslation } from "react-i18next";
import type { NodeView } from "./api";
import { serverName } from "./NodeStatus";
import { cn, IconGrip } from "./ui";

// ServerList stacks the server cards and lets the operator arrange them: a card is
// dragged by its handle, or moved with the arrow keys while the handle has focus. Only
// the handle drags — the card is full of text to select and buttons to press.
export function ServerList({
  nodes,
  canMove,
  onMove,
  children,
}: {
  nodes: NodeView[];
  canMove: boolean;
  onMove: (next: NodeView[]) => void;
  children: (node: NodeView, handle: ReactNode) => ReactNode;
}) {
  const { t } = useTranslation();
  const list = useRef<HTMLDivElement>(null);
  const [dragged, setDragged] = useState<number | null>(null);
  // The gap the card would drop into: 0 is above the first card, nodes.length below the last.
  const [gap, setGap] = useState<number | null>(null);

  const from = nodes.findIndex((n) => n.id === dragged);
  // The gaps on either side of the card leave it where it is.
  const target = from < 0 || gap === null || gap === from || gap === from + 1 ? null : gap;

  const gapAt = (y: number) => {
    const rows = [...(list.current?.children ?? [])];
    const below = rows.findIndex((row) => {
      const r = row.getBoundingClientRect();
      return y < r.top + r.height / 2;
    });
    return below < 0 ? rows.length : below;
  };

  const move = (at: number, to: number) => {
    if (to < 0 || to >= nodes.length || to === at) return;
    const next = [...nodes];
    next.splice(to, 0, ...next.splice(at, 1));
    onMove(next);
  };

  const stop = () => {
    setDragged(null);
    setGap(null);
  };

  const handle = (n: NodeView, i: number) => {
    const label = t("nodes.moveServer", { name: serverName(n) });
    return (
      // Not a <button>: Firefox does not start a drag from one.
      <span
        role="button"
        tabIndex={0}
        draggable
        title={label}
        aria-label={label}
        className="-ms-1.5 inline-flex h-8 w-6 shrink-0 cursor-grab touch-manipulation select-none items-center justify-center rounded-lg text-gray-400 transition hover:bg-gray-100 hover:text-gray-600 active:cursor-grabbing"
        onDragStart={(e) => {
          e.dataTransfer.effectAllowed = "move";
          e.dataTransfer.setData("text/plain", serverName(n));
          const row = list.current?.children[i];
          if (row) {
            const r = row.getBoundingClientRect();
            e.dataTransfer.setDragImage(row, e.clientX - r.left, e.clientY - r.top);
          }
          setDragged(n.id);
        }}
        onDragEnd={stop}
        onKeyDown={(e) => {
          const step = e.key === "ArrowUp" ? -1 : e.key === "ArrowDown" ? 1 : 0;
          if (!step) return;
          e.preventDefault();
          const el = e.currentTarget;
          // Moving the card in the document takes the focus off its handle.
          flushSync(() => move(i, i + step));
          el.focus();
        }}
      >
        <IconGrip size={16} />
      </span>
    );
  };

  return (
    <div
      ref={list}
      className="flex flex-col gap-3.5"
      onDragOver={(e) => {
        if (from < 0) return;
        e.preventDefault();
        e.dataTransfer.dropEffect = "move";
        setGap(gapAt(e.clientY));
      }}
      onDragLeave={(e) => {
        if (!e.currentTarget.contains(e.relatedTarget as Node | null)) setGap(null);
      }}
      onDrop={(e) => {
        if (from < 0) return;
        e.preventDefault();
        const to = gapAt(e.clientY);
        // Taking the card out shifts every gap below it up by one.
        move(from, to > from ? to - 1 : to);
        stop();
      }}
    >
      {nodes.map((n, i) => (
        <div key={n.id} className={cn("relative", n.id === dragged && "opacity-40")}>
          {target === i && <DropLine className="-top-2" />}
          {target === nodes.length && i === nodes.length - 1 && <DropLine className="-bottom-2" />}
          {children(n, canMove && nodes.length > 1 ? handle(n, i) : null)}
        </div>
      ))}
    </div>
  );
}

// DropLine marks where the dragged card would land, in the middle of the gap.
const DropLine = ({ className }: { className: string }) => (
  <div className={cn("pointer-events-none absolute inset-x-0 h-0.5 rounded-full bg-brand-600", className)} />
);
