import { useRef, type PointerEvent } from "react";
import { findEdge, kindLabel, numberedNodes, portsFor, type Recipe, type RecipeNode } from "./recipe";

const NODE_W = 214;
const NODE_H = 86;

type Drag = {
  id: string;
  pointer: number;
  startX: number;
  startY: number;
  origX: number;
  origY: number;
};

function portPoint(node: RecipeNode, port: string): { x: number; y: number } {
  const left = node.x;
  const top = node.y;
  switch (port) {
    case "in":
      return { x: left, y: top + 43 };
    case "yes":
      return { x: left + NODE_W, y: top + 24 };
    case "no":
      return { x: left + NODE_W, y: top + 62 };
    case "out":
      return { x: left + NODE_W, y: top + 43 };
    default:
      return { x: left + NODE_W, y: top + 43 };
  }
}

function curve(from: { x: number; y: number }, to: { x: number; y: number }): string {
  const mid = (from.x + to.x) / 2;
  return `M ${from.x} ${from.y} C ${mid} ${from.y}, ${mid} ${to.y}, ${to.x} ${to.y}`;
}

export function LoopGraph({
  loop,
  selectedId,
  onSelect,
  onMove,
}: {
  loop: Recipe;
  selectedId: string;
  onSelect: (id: string) => void;
  onMove: (id: string, x: number, y: number) => void;
}) {
  const drag = useRef<Drag | null>(null);
  const numbers = numberedNodes(loop);
  const width = Math.max(640, ...loop.nodes.map((node) => node.x + NODE_W + 48));
  const height = Math.max(280, ...loop.nodes.map((node) => node.y + NODE_H + 48));

  function onPointerDown(event: PointerEvent<HTMLButtonElement>, node: RecipeNode) {
    if (event.button !== 0) return;
    event.currentTarget.setPointerCapture(event.pointerId);
    drag.current = {
      id: node.id,
      pointer: event.pointerId,
      startX: event.clientX,
      startY: event.clientY,
      origX: node.x,
      origY: node.y,
    };
    onSelect(node.id);
  }

  function onPointerMove(event: PointerEvent<HTMLButtonElement>) {
    const current = drag.current;
    if (!current || current.pointer !== event.pointerId) return;
    const x = Math.max(8, current.origX + (event.clientX - current.startX));
    const y = Math.max(8, current.origY + (event.clientY - current.startY));
    onMove(current.id, x, y);
  }

  function onPointerUp(event: PointerEvent<HTMLButtonElement>) {
    if (drag.current?.pointer === event.pointerId) drag.current = null;
  }

  return (
    <div className="loop-graph" data-testid="loop-graph">
      <div className="loop-graph-world" style={{ width, height }}>
        <svg className="loop-graph-edges" width={width} height={height} aria-hidden="true">
          {loop.edges.map((edge) => {
            const from = loop.nodes.find((node) => node.id === edge.from);
            const to = loop.nodes.find((node) => node.id === edge.to);
            if (!from || !to) return null;
            const a = portPoint(from, edge.port);
            const b = portPoint(to, "in");
            const back = (numbers.findIndex((node) => node.id === to.id) + 1) < (numbers.findIndex((node) => node.id === from.id) + 1);
            return (
              <path
                key={edge.id}
                className={`loop-wire${edge.from === selectedId || edge.to === selectedId ? " is-on" : ""}${back ? " is-back" : ""}`}
                d={curve(a, b)}
              />
            );
          })}
        </svg>
        {loop.nodes.map((node) => {
          const n = node.kind === "start" ? 0 : numbers.findIndex((item) => item.id === node.id) + 1;
          const outs = portsFor(node.kind);
          return (
            <button
              key={node.id}
              type="button"
              className={`loop-graph-node${selectedId === node.id ? " is-selected" : ""}${node.disabled ? " is-off" : ""}`}
              style={{ left: node.x, top: node.y }}
              onPointerDown={(event) => onPointerDown(event, node)}
              onPointerMove={onPointerMove}
              onPointerUp={onPointerUp}
              onPointerCancel={onPointerUp}
            >
              <span className="kicker">
                <span>{node.kind === "start" ? "Start" : `${n}. ${kindLabel(node.kind)}`}</span>
                {node.optional ? <span>opt</span> : null}
              </span>
              <strong>{node.title}</strong>
              {(() => {
                const sub = node.skill?.slug || node.ui?.tool || node.condition || node.outcome || "";
                if (!sub || sub.trim().toLowerCase() === node.title.trim().toLowerCase()) return null;
                return <span className="loop-graph-sub muted">{sub}</span>;
              })()}
              {outs.includes("yes") ? <span className="loop-port-label yes">YES {findEdge(loop, node.id, "yes") ? "" : "· unwired"}</span> : null}
              {outs.includes("no") ? <span className="loop-port-label no">NO {findEdge(loop, node.id, "no") ? "" : "· unwired"}</span> : null}
              <span className="loop-port in" />
              {outs.map((port) => (
                <span key={port} className={`loop-port ${port}`} />
              ))}
            </button>
          );
        })}
      </div>
    </div>
  );
}
