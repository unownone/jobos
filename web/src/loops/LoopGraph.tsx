import { Button } from "@unownone/destiny";
import { useEffect, useRef, useState, type CSSProperties, type PointerEvent as ReactPointerEvent } from "react";
import { findEdge, kindLabel, numberedNodes, portsFor, type Recipe, type RecipeNode } from "./recipe";

const NODE_W = 214;
const NODE_H = 86;

type Cam = { scale: number; tx: number; ty: number };
type Size = { w: number; h: number };
type Frame = { nonce: number; nodeId: string };

type Pan = {
  pointer: number;
  x: number;
  y: number;
  tx: number;
  ty: number;
  scale: number;
  moved: boolean;
};

type Drag = {
  id: string;
  pointer: number;
  startX: number;
  startY: number;
  origX: number;
  origY: number;
};

type Point = { x: number; y: number };

type Pinch = {
  dist: number;
  midX: number;
  midY: number;
  cam: Cam;
};

function pinchCam(start: Pinch, a: Point, b: Point, rect: DOMRect): Cam {
  const dist = Math.max(1, Math.hypot(a.x - b.x, a.y - b.y));
  const midX = (a.x + b.x) / 2;
  const midY = (a.y + b.y) / 2;
  const scale = clamp(start.cam.scale * (dist / start.dist), 0.12, 2);
  const wx = (start.midX - rect.left - start.cam.tx) / start.cam.scale;
  const wy = (start.midY - rect.top - start.cam.ty) / start.cam.scale;
  return {
    scale,
    tx: midX - rect.left - wx * scale,
    ty: midY - rect.top - wy * scale,
  };
}

function clamp(n: number, min: number, max: number): number {
  return Math.min(max, Math.max(min, n));
}

function fitAll(view: Size, nodes: RecipeNode[]): Cam {
  if (!nodes.length || view.w < 8 || view.h < 8) return { scale: 1, tx: 48, ty: 48 };
  const minX = Math.min(...nodes.map((node) => node.x));
  const minY = Math.min(...nodes.map((node) => node.y));
  const maxX = Math.max(...nodes.map((node) => node.x + NODE_W));
  const maxY = Math.max(...nodes.map((node) => node.y + NODE_H));
  const pad = 28;
  const scale = Math.min((view.w - pad * 2) / Math.max(1, maxX - minX), (view.h - pad * 2) / Math.max(1, maxY - minY));
  const s = clamp(scale, 0.08, 1.35);
  return {
    scale: s,
    tx: (view.w - (maxX - minX) * s) / 2 - minX * s,
    ty: (view.h - (maxY - minY) * s) / 2 - minY * s,
  };
}

function frameStart(view: Size, nodes: RecipeNode[], scale: number): Cam {
  if (!nodes.length || view.w < 8) return { scale: 1, tx: 48, ty: 48 };
  const minX = Math.min(...nodes.map((node) => node.x));
  const minY = Math.min(...nodes.map((node) => node.y));
  return { scale, tx: 64 - minX * scale, ty: 56 - minY * scale };
}

function frameNode(view: Size, node: RecipeNode, scale: number): Cam {
  return {
    scale,
    tx: view.w / 2 - (node.x + NODE_W / 2) * scale,
    ty: view.h / 2 - (node.y + NODE_H / 2) * scale,
  };
}

function zoomAt(cam: Cam, rect: DOMRect, clientX: number, clientY: number, factor: number): Cam {
  const scale = clamp(cam.scale * factor, 0.12, 2);
  const px = clientX - rect.left;
  const py = clientY - rect.top;
  const wx = (px - cam.tx) / cam.scale;
  const wy = (py - cam.ty) / cam.scale;
  return { scale, tx: px - wx * scale, ty: py - wy * scale };
}

function worldBox(nodes: RecipeNode[]) {
  const minX = (nodes.length ? Math.min(...nodes.map((node) => node.x)) : 0) - 1600;
  const minY = (nodes.length ? Math.min(...nodes.map((node) => node.y)) : 0) - 1600;
  const maxX = (nodes.length ? Math.max(...nodes.map((node) => node.x + NODE_W)) : 640) + 1600;
  const maxY = (nodes.length ? Math.max(...nodes.map((node) => node.y + NODE_H)) : 320) + 1600;
  return { minX, minY, width: maxX - minX, height: maxY - minY };
}

function portPoint(node: RecipeNode, port: string): { x: number; y: number } {
  switch (port) {
    case "in":
      return { x: node.x, y: node.y + 43 };
    case "yes":
      return { x: node.x + NODE_W, y: node.y + 24 };
    case "no":
      return { x: node.x + NODE_W, y: node.y + 62 };
    default:
      return { x: node.x + NODE_W, y: node.y + 43 };
  }
}

function curve(from: { x: number; y: number }, to: { x: number; y: number }): string {
  const mid = (from.x + to.x) / 2;
  return `M ${from.x} ${from.y} C ${mid} ${from.y}, ${mid} ${to.y}, ${to.x} ${to.y}`;
}

export function LoopGraph({
  loop,
  selectedId,
  mode,
  frame,
  onSelect,
  onOpen,
  onMove,
}: {
  loop: Recipe;
  selectedId: string;
  mode: "snapshot" | "edit";
  frame?: Frame | null;
  onSelect: (id: string) => void;
  onOpen?: (id: string) => void;
  onMove?: (id: string, x: number, y: number) => void;
}) {
  const stageRef = useRef<HTMLDivElement>(null);
  const camRef = useRef<Cam>({ scale: 1, tx: 48, ty: 48 });
  const fittedRef = useRef(true);
  const nodesRef = useRef(loop.nodes);
  const modeRef = useRef(mode);
  const pan = useRef<Pan | null>(null);
  const drag = useRef<Drag | null>(null);
  const pointers = useRef(new Map<number, Point>());
  const pinch = useRef<Pinch | null>(null);
  const suppressUntil = useRef(0);
  const [cam, setCam] = useState<Cam>(camRef.current);
  const [panning, setPanning] = useState(false);
  nodesRef.current = loop.nodes;
  modeRef.current = mode;

  function commit(next: Cam) {
    camRef.current = next;
    setCam(next);
  }

  function viewOf(el: HTMLDivElement): Size {
    return { w: el.clientWidth, h: el.clientHeight };
  }

  useEffect(() => {
    const el = stageRef.current;
    if (!el || typeof ResizeObserver === "undefined") return;
    const apply = () => {
      const view = viewOf(el);
      if (modeRef.current !== "snapshot" || !fittedRef.current || view.w < 8 || view.h < 8) return;
      commit(fitAll(view, nodesRef.current));
    };
    apply();
    const observer = new ResizeObserver(apply);
    observer.observe(el);
    return () => observer.disconnect();
  }, []);

  const layoutKey = loop.nodes.map((node) => `${node.id}:${node.x}:${node.y}`).join("|");

  useEffect(() => {
    if (mode !== "snapshot") return;
    fittedRef.current = true;
  }, [mode, loop.id]);

  useEffect(() => {
    if (mode !== "snapshot" || !fittedRef.current) return;
    const el = stageRef.current;
    if (!el) return;
    const view = viewOf(el);
    if (view.w > 8 && view.h > 8) commit(fitAll(view, nodesRef.current));
  }, [mode, loop.id, layoutKey]);

  useEffect(() => {
    if (mode !== "edit") return;
    const el = stageRef.current;
    let frames = 0;
    let raf = 0;
    const place = () => {
      frames += 1;
      if (!el) return;
      const view = viewOf(el);
      if ((view.w < 8 || view.h < 8) && frames < 12) {
        raf = requestAnimationFrame(place);
        return;
      }
      if (view.w < 8 || view.h < 8) return;
      const node = frame?.nodeId ? nodesRef.current.find((item) => item.id === frame.nodeId) : undefined;
      commit(node ? frameNode(view, node, 1) : frameStart(view, nodesRef.current, 0.9));
    };
    raf = requestAnimationFrame(place);
    return () => cancelAnimationFrame(raf);
  }, [mode, loop.id, frame?.nonce]);

  useEffect(() => {
    const el = stageRef.current;
    if (!el) return;
    const onWheel = (event: WheelEvent) => {
      const rect = el.getBoundingClientRect();
      const zoomGesture = event.ctrlKey || event.metaKey;
      const fittedSnapshot = modeRef.current === "snapshot" && fittedRef.current;
      if (!zoomGesture && fittedSnapshot) return;
      event.preventDefault();
      if (zoomGesture) {
        fittedRef.current = false;
        commit(zoomAt(camRef.current, rect, event.clientX, event.clientY, event.deltaY > 0 ? 0.92 : 1.08));
        return;
      }
      fittedRef.current = false;
      const current = camRef.current;
      commit({ ...current, tx: current.tx - event.deltaX, ty: current.ty - event.deltaY });
    };
    el.addEventListener("wheel", onWheel, { passive: false });
    return () => el.removeEventListener("wheel", onWheel);
  }, []);

  function zoomBy(factor: number) {
    const el = stageRef.current;
    if (!el) return;
    const rect = el.getBoundingClientRect();
    fittedRef.current = false;
    commit(zoomAt(camRef.current, rect, rect.left + rect.width / 2, rect.top + rect.height / 2, factor));
  }

  function fit() {
    const el = stageRef.current;
    if (!el) return;
    fittedRef.current = mode === "snapshot";
    commit(fitAll(viewOf(el), nodesRef.current));
  }

  function capturePointer(event: ReactPointerEvent<Element>) {
    if (typeof event.currentTarget.setPointerCapture !== "function") return;
    try {
      event.currentTarget.setPointerCapture(event.pointerId);
    } catch {
      // jsdom has no pointer capture.
    }
  }

  function notePointer(event: { pointerId: number; clientX: number; clientY: number; button?: number }): boolean {
    if (event.button != null && event.button !== 0 && event.button !== 1) return false;
    pointers.current.set(event.pointerId, { x: event.clientX, y: event.clientY });
    if (pointers.current.size < 2) return false;
    const pts = [...pointers.current.values()];
    pinch.current = {
      dist: Math.max(1, Math.hypot(pts[0].x - pts[1].x, pts[0].y - pts[1].y)),
      midX: (pts[0].x + pts[1].x) / 2,
      midY: (pts[0].y + pts[1].y) / 2,
      cam: { ...camRef.current },
    };
    pan.current = null;
    drag.current = null;
    fittedRef.current = false;
    return true;
  }

  function movePointer(event: { pointerId: number; clientX: number; clientY: number }): boolean {
    if (!pointers.current.has(event.pointerId)) return false;
    pointers.current.set(event.pointerId, { x: event.clientX, y: event.clientY });
    const active = pinch.current;
    const el = stageRef.current;
    if (!active || !el || pointers.current.size < 2) return false;
    const pts = [...pointers.current.values()];
    fittedRef.current = false;
    suppressUntil.current = performance.now() + 80;
    setPanning(true);
    commit(pinchCam(active, pts[0], pts[1], el.getBoundingClientRect()));
    return true;
  }

  function forgetPointer(pointerId: number) {
    pointers.current.delete(pointerId);
    if (pointers.current.size < 2) pinch.current = null;
    if (pan.current?.pointer === pointerId) {
      if (pan.current.moved) suppressUntil.current = performance.now() + 80;
      pan.current = null;
    }
    if (!pan.current && !pinch.current) setPanning(false);
  }

  function onStagePointerDown(event: ReactPointerEvent<HTMLDivElement>) {
    if (event.button !== 0 && event.button !== 1) return;
    const target = event.target instanceof Element ? event.target : null;
    if (target?.closest(".loop-zoom") || target?.closest(".loop-graph-node")) return;
    capturePointer(event);
    if (notePointer(event)) return;
    pan.current = {
      pointer: event.pointerId,
      x: event.clientX,
      y: event.clientY,
      tx: camRef.current.tx,
      ty: camRef.current.ty,
      scale: camRef.current.scale,
      moved: false,
    };
  }

  function onStagePointerMove(event: ReactPointerEvent<HTMLDivElement>) {
    if (movePointer(event)) return;
    const current = pan.current;
    if (!current || current.pointer !== event.pointerId) return;
    const dx = event.clientX - current.x;
    const dy = event.clientY - current.y;
    if (!current.moved && Math.hypot(dx, dy) < 4) return;
    current.moved = true;
    fittedRef.current = false;
    setPanning(true);
    commit({ scale: current.scale, tx: current.tx + dx, ty: current.ty + dy });
  }

  function onStagePointerUp(event: ReactPointerEvent<HTMLDivElement>) {
    forgetPointer(event.pointerId);
  }

  function onNodePointerDown(event: ReactPointerEvent<HTMLButtonElement>, node: RecipeNode) {
    if (event.button !== 0) return;
    event.stopPropagation();
    capturePointer(event);
    if (notePointer(event)) return;
    if (mode !== "edit" || !onMove) return;
    capturePointer(event);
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

  function onNodePointerMove(event: ReactPointerEvent<HTMLButtonElement>) {
    if (movePointer(event) || !onMove) return;
    const current = drag.current;
    if (!current || current.pointer !== event.pointerId) return;
    const scale = camRef.current.scale || 1;
    if (Math.hypot(event.clientX - current.startX, event.clientY - current.startY) > 3) {
      suppressUntil.current = performance.now() + 80;
    }
    onMove(
      current.id,
      Math.round(current.origX + (event.clientX - current.startX) / scale),
      Math.round(current.origY + (event.clientY - current.startY) / scale),
    );
  }

  function onNodePointerUp(event: ReactPointerEvent<HTMLButtonElement>) {
    forgetPointer(event.pointerId);
    if (drag.current?.pointer === event.pointerId) drag.current = null;
  }

  function onNodeClick(node: RecipeNode) {
    if (performance.now() < suppressUntil.current) return;
    if (mode === "snapshot") onOpen?.(node.id);
    else onSelect(node.id);
  }

  const numbers = numberedNodes(loop);
  const box = worldBox(loop.nodes);
  const compact = cam.scale < 0.72;
  const grid = cam.scale < 0.6 ? 56 : 22;
  const stageStyle = {
    backgroundPosition: `${cam.tx}px ${cam.ty}px`,
    backgroundSize: `${grid * cam.scale}px ${grid * cam.scale}px`,
    "--node-scale": String(Math.max(cam.scale, 0.05)),
  } as CSSProperties;

  return (
    <div
      ref={stageRef}
      className={`loop-stage is-${mode}${panning ? " is-panning" : ""}${compact ? " is-compact" : ""}`}
      data-testid={mode === "snapshot" ? "loop-graph" : "loop-graph-edit"}
      style={stageStyle}
      onPointerDown={onStagePointerDown}
      onPointerMove={onStagePointerMove}
      onPointerUp={onStagePointerUp}
      onPointerCancel={onStagePointerUp}
    >
      <div className="loop-graph-world" style={{ transform: `translate(${cam.tx}px, ${cam.ty}px) scale(${cam.scale})` }}>
        <svg
          className="loop-graph-edges"
          width={box.width}
          height={box.height}
          viewBox={`${box.minX} ${box.minY} ${box.width} ${box.height}`}
          style={{ left: box.minX, top: box.minY }}
          aria-hidden="true"
        >
          {loop.edges.map((edge) => {
            const from = loop.nodes.find((node) => node.id === edge.from);
            const to = loop.nodes.find((node) => node.id === edge.to);
            if (!from || !to) return null;
            const back = (numbers.findIndex((node) => node.id === to.id) + 1) < (numbers.findIndex((node) => node.id === from.id) + 1);
            return (
              <path
                key={edge.id}
                className={`loop-wire${edge.from === selectedId || edge.to === selectedId ? " is-on" : ""}${back ? " is-back" : ""}`}
                d={curve(portPoint(from, edge.port), portPoint(to, "in"))}
              />
            );
          })}
        </svg>
        {loop.nodes.map((node) => {
          const n = node.kind === "start" ? 0 : numbers.findIndex((item) => item.id === node.id) + 1;
          const outs = portsFor(node.kind);
          const sub = node.skill?.slug || node.ui?.tool || node.condition || node.outcome || "";
          return (
            <Button
              key={node.id}
              type="button"
              className={`loop-graph-node${selectedId === node.id ? " is-selected" : ""}${node.disabled ? " is-off" : ""}${compact ? " is-compact" : ""}`}
              style={{ left: node.x, top: node.y }}
              onPointerDown={(event) => onNodePointerDown(event, node)}
              onPointerMove={onNodePointerMove}
              onPointerUp={onNodePointerUp}
              onPointerCancel={onNodePointerUp}
              onClick={() => onNodeClick(node)}
            >
              <span className="kicker">
                <span>{node.kind === "start" ? "Start" : `${n}. ${kindLabel(node.kind)}`}</span>
                {node.optional ? <span>opt</span> : null}
              </span>
              <strong>{node.title}</strong>
              {!compact && sub && sub.trim().toLowerCase() !== node.title.trim().toLowerCase() ? (
                <span className="loop-graph-sub muted">{sub}</span>
              ) : null}
              {!compact && outs.includes("yes") ? <span className="loop-port-label yes">YES {findEdge(loop, node.id, "yes") ? "" : "· unwired"}</span> : null}
              {!compact && outs.includes("no") ? <span className="loop-port-label no">NO {findEdge(loop, node.id, "no") ? "" : "· unwired"}</span> : null}
              <span className="loop-port in" />
              {outs.map((port) => (
                <span key={port} className={`loop-port ${port}`} />
              ))}
            </Button>
          );
        })}
      </div>
      <div className="loop-zoom">
        <Button type="button" aria-label="Zoom out" onClick={() => zoomBy(1 / 1.15)}>−</Button>
        <span>{Math.round(cam.scale * 100)}%</span>
        <Button type="button" aria-label="Zoom in" onClick={() => zoomBy(1.15)}>+</Button>
        <Button type="button" onClick={fit}>Fit</Button>
      </div>
      {mode === "edit" ? (
        <p className="loop-canvas-hint">Drag empty space to pan. Scroll to move. Pinch or ctrl-scroll to zoom. Drag a step to place it.</p>
      ) : null}
    </div>
  );
}
