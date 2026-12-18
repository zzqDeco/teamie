import { useEffect, useId, useRef, useState } from "react";
import type { FocusEvent } from "react";
import { useLocation } from "react-router-dom";

export function usePopover<T extends HTMLElement = HTMLElement>(active: boolean) {
  const [open, setOpen] = useState(false);
  const panel = useRef<HTMLDivElement>(null);
  const trigger = useRef<HTMLButtonElement>(null);
  const popover = useRef<T>(null);
  const pointerInside = useRef(false);
  const id = useId();
  const location = useLocation();
  const expanded = active && open;

  useEffect(() => setOpen(false), [location.pathname]);
  useEffect(() => {
    if (!active) setOpen(false);
  }, [active]);
  useEffect(() => {
    if (!expanded) return;
    popover.current
      ?.querySelector<HTMLElement>("a[href], button:not(:disabled)")
      ?.focus();
    let clearTimer: number | null = null;
    const cancelClear = () => {
      if (clearTimer !== null) {
        window.clearTimeout(clearTimer);
        clearTimer = null;
      }
    };
    function markPointerInside() {
      // WebKit does not focus <button> on pointer/touch activation; instead it
      // shifts focus to the nearest focusable ancestor (e.g. .app-navigation)
      // or null before click. Keep the popover open while a pointer interaction
      // starts inside it so the button click still fires.
      cancelClear();
      pointerInside.current = true;
    }
    function scheduleClearPointerInside() {
      cancelClear();
      clearTimer = window.setTimeout(() => {
        pointerInside.current = false;
        clearTimer = null;
      }, 0);
    }
    function handlePointerDown(event: PointerEvent) {
      if (event.target instanceof Node && panel.current?.contains(event.target)) {
        markPointerInside();
        return;
      }
      cancelClear();
      pointerInside.current = false;
      if (event.target instanceof Node) {
        setOpen(false);
        trigger.current?.focus({ preventScroll: true });
      }
    }
    function handleMouseDown(event: MouseEvent) {
      if (event.target instanceof Node && panel.current?.contains(event.target)) {
        markPointerInside();
      } else {
        cancelClear();
        pointerInside.current = false;
      }
    }
    function escape(event: KeyboardEvent) {
      cancelClear();
      pointerInside.current = false;
      if (event.key !== "Escape") return;
      event.preventDefault();
      event.stopPropagation();
      setOpen(false);
      trigger.current?.focus({ preventScroll: true });
    }
    document.addEventListener("pointerdown", handlePointerDown, true);
    document.addEventListener("mousedown", handleMouseDown, true);
    document.addEventListener("pointerup", scheduleClearPointerInside, true);
    document.addEventListener("pointercancel", scheduleClearPointerInside, true);
    document.addEventListener("mouseup", scheduleClearPointerInside, true);
    document.addEventListener("keydown", escape, true);
    return () => {
      cancelClear();
      pointerInside.current = false;
      document.removeEventListener("pointerdown", handlePointerDown, true);
      document.removeEventListener("mousedown", handleMouseDown, true);
      document.removeEventListener("pointerup", scheduleClearPointerInside, true);
      document.removeEventListener("pointercancel", scheduleClearPointerInside, true);
      document.removeEventListener("mouseup", scheduleClearPointerInside, true);
      document.removeEventListener("keydown", escape, true);
    };
  }, [expanded]);

  return {
    expanded,
    setOpen,
    panel,
    trigger,
    popover,
    id,
    onBlur(event: FocusEvent<HTMLElement>) {
      if (pointerInside.current) return;
      if (!event.currentTarget.contains(event.relatedTarget)) setOpen(false);
    },
  };
}
