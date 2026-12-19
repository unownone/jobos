import { Button, Skeleton } from "@unownone/destiny";
import { useCallback, useRef, useState, type ComponentPropsWithoutRef, type ReactNode } from "react";

export function useKeyedPending() {
  const counts = useRef(new Map<string, number>());
  const [active, setActive] = useState<ReadonlySet<string>>(() => new Set());

  const publish = useCallback(() => {
    const next = new Set<string>();
    for (const [key, count] of counts.current) {
      if (count > 0) next.add(key);
    }
    setActive(next);
  }, []);

  const run = useCallback(<T,>(key: string, task: () => Promise<T>): Promise<T> => {
    counts.current.set(key, (counts.current.get(key) ?? 0) + 1);
    publish();
    return Promise.resolve()
      .then(task)
      .finally(() => {
        const left = (counts.current.get(key) ?? 1) - 1;
        if (left <= 0) counts.current.delete(key);
        else counts.current.set(key, left);
        publish();
      });
  }, [publish]);

  const pending = useCallback((key: string) => active.has(key), [active]);

  return { pending, any: active.size > 0, run };
}

type PendingButtonProps = Omit<ComponentPropsWithoutRef<typeof Button>, "asChild"> & {
  pending?: boolean;
  pendingLabel?: string;
};

export function PendingButton({
  pending = false,
  pendingLabel,
  disabled,
  children,
  className,
  type = "button",
  ...rest
}: PendingButtonProps) {
  const classes = [className, pending ? "is-pending" : ""].filter(Boolean).join(" ");
  return (
    <Button
      {...rest}
      type={type}
      className={classes || undefined}
      disabled={Boolean(disabled) || pending}
      aria-busy={pending ? true : undefined}
    >
      {pending && pendingLabel ? pendingLabel : children}
    </Button>
  );
}

export function Scaffold({ rows = 3, label = "Loading" }: { rows?: number; label?: string }) {
  const lines: ReactNode[] = [];
  for (let index = 0; index < rows; index += 1) {
    lines.push(<Skeleton key={index} className="scaffold-line" />);
  }
  return (
    <div className="scaffold" role="status" aria-busy="true">
      <span className="sr-only">{label}</span>
      {lines}
    </div>
  );
}
