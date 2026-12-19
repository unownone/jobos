import { useEffect, useState } from "react";
import { AppearancePanel, Button, Popover, PopoverContent, PopoverTrigger, type Appearance } from "@unownone/destiny";

const defaults: Appearance = { scheme: "grove", mode: "light", density: "comfortable" };
const key = "jobos.appearance";

function read(): Appearance {
  try {
    const value = JSON.parse(localStorage.getItem(key) || "null");
    if (value && ["grove", "orchid", "paper"].includes(value.scheme)
      && ["light", "dark", "system"].includes(value.mode)
      && ["comfortable", "compact"].includes(value.density)) return value;
  } catch { /* Storage may be disabled. */ }
  return defaults;
}

let current = read();
const media = window.matchMedia?.("(prefers-color-scheme: dark)");
function apply(value: Appearance) {
  const dark = value.mode === "system" ? !!media?.matches : value.mode === "dark";
  document.body.dataset.scheme = value.scheme;
  document.body.dataset.density = value.density;
  document.body.classList.toggle("dark", dark);
  return dark;
}
apply(current);

export function AppearanceMenu() {
  const [value, setValue] = useState(current);
  const [dark, setDark] = useState(document.body.classList.contains("dark"));
  useEffect(() => {
    const update = () => setDark(apply(value));
    update();
    media?.addEventListener("change", update);
    return () => media?.removeEventListener("change", update);
  }, [value]);

  return <Popover>
    <PopoverTrigger asChild>
      <Button type="button" variant="outline" size="icon" aria-label="Appearance" title="Appearance">
        <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" aria-hidden="true">
          <circle cx="12" cy="12" r="9" />
          <path d="M12 3a9 9 0 0 0 0 18Z" fill="currentColor" />
        </svg>
      </Button>
    </PopoverTrigger>
    <PopoverContent align="end" collisionPadding={12} aria-label="Appearance" className="appearance-menu">
      <AppearancePanel value={value} defaults={defaults} dark={dark} onChange={next => {
        current = next;
        setValue(next);
        try { localStorage.setItem(key, JSON.stringify(next)); } catch { /* Keep the session choice. */ }
      }} />
    </PopoverContent>
  </Popover>;
}
