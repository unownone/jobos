import { useEffect, useRef } from "react";
import { mountLoopEditor } from "./engine";
import "./loops.css";

export function LoopEditor() {
  const root = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (!root.current) return;
    return mountLoopEditor(root.current);
  }, []);
  return <div ref={root} className="loop-host" data-testid="loop-editor" />;
}
