"use client";
import { useCallback, useRef, useState } from "react";
import { u } from "@/i18n";

const key = "relaypine.layout.request";
const minimum = 328;
export function useRequestLayout() {
  const [space, setSpace] = useState(0);
  const [tall, setTall] = useState(false);
  const [saved, resize] = useState<number | null>(() => {
    try {
      const value = Number(localStorage.getItem(key));
      return value >= minimum && Number.isFinite(value) ? value : null;
    } catch {
      return null;
    }
  });
  const container = useCallback((el: HTMLDivElement | null) => {
    if (!el) return;
    const update = () => {
      setSpace(el.clientWidth);
      setTall(getComputedStyle(el).flexGrow === "1");
    };
    update();
    const observer = new ResizeObserver(update);
    observer.observe(el);
    return () => observer.disconnect();
  }, []);
  const max = Math.max(minimum, Math.min(space - 610, 720));
  const clamp = (n: number) => Math.min(max, Math.max(minimum, Math.round(n)));
  const standard = clamp(space * 0.31);
  const width = clamp(saved ?? standard);
  function save(value: number) {
    const next = Math.abs(value - standard) < 5 ? null : clamp(value);
    resize(next);
    try {
      if (next) localStorage.setItem(key, String(next));
      else localStorage.removeItem(key);
    } catch {
      /* The split still works in-memory. */
    }
  }
  return {
    container,
    tall,
    ready: space > 0,
    wide: space >= 960,
    width,
    max,
    standard,
    resize,
    clamp,
    save,
    saved,
  };
}

export function RequestDivider({
  layout,
}: {
  layout: Omit<ReturnType<typeof useRequestLayout>, "container">;
}) {
  const { width, max, standard, clamp, save, resize, saved } = layout;
  const drag = useRef<{
    start: number;
    width: number;
    saved: number | null;
    moved: boolean;
  } | null>(null);
  function cancel() {
    if (drag.current) resize(drag.current.saved);
    drag.current = null;
  }
  return (
    <div
      role="separator"
      className="rp-request-divider"
      tabIndex={0}
      aria-orientation="vertical"
      aria-label={u.resize}
      aria-valuemin={minimum}
      aria-valuemax={max}
      aria-valuenow={width}
      style={{
        cursor:
          width === minimum
            ? "w-resize"
            : width === max
              ? "e-resize"
              : "col-resize",
      }}
      onPointerDown={(event) => {
        if (event.button || !event.isPrimary) return;
        event.preventDefault();
        event.currentTarget.focus({ preventScroll: true });
        event.currentTarget.setPointerCapture(event.pointerId);
        drag.current = { start: event.clientX, width, saved, moved: false };
      }}
      onPointerMove={(event) => {
        const start = drag.current;
        if (!start) return;
        const dx = start.start - event.clientX;
        if (
          !start.moved &&
          Math.abs(dx) < (event.pointerType === "touch" ? 8 : 3)
        )
          return;
        start.moved = true;
        resize(clamp(start.width + dx));
      }}
      onPointerUp={(event) => {
        const start = drag.current;
        if (start?.moved)
          save(clamp(start.width + start.start - event.clientX));
        drag.current = null;
      }}
      onLostPointerCapture={cancel}
      onDoubleClick={() => save(standard)}
      onKeyDown={(event) => {
        if (event.key === "Escape") return cancel();
        const next: Record<string, number> = {
          ArrowLeft: width + 16,
          ArrowRight: width - 16,
          Home: minimum,
          End: max,
          Enter: standard,
        };
        if (event.key in next) {
          event.preventDefault();
          save(next[event.key]);
        }
      }}
    />
  );
}
