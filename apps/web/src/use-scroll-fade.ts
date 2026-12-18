import { useCallback, useEffect, useRef, useState } from "react";

export type HorizontalScrollState = {
  canScrollLeft: boolean;
  canScrollRight: boolean;
};

/**
 * Tracks whether a horizontally scrollable container has hidden overflow to its
 * left or right so shells can render edge-fade scroll hints.
 */
export function useHorizontalScrollFade<T extends HTMLElement>(dep?: unknown) {
  const ref = useRef<T | null>(null);
  const [state, setState] = useState<HorizontalScrollState>({
    canScrollLeft: false,
    canScrollRight: false,
  });

  const update = useCallback(() => {
    const el = ref.current;
    if (!el) return;
    const maxScroll = el.scrollWidth - el.clientWidth;
    const canScrollLeft = maxScroll > 1 && el.scrollLeft > 1;
    const canScrollRight = maxScroll > 1 && el.scrollLeft < maxScroll - 1;
    setState((prev) =>
      prev.canScrollLeft === canScrollLeft && prev.canScrollRight === canScrollRight
        ? prev
        : { canScrollLeft, canScrollRight },
    );
  }, []);

  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    const raf = window.requestAnimationFrame(update);
    el.addEventListener("scroll", update, { passive: true });
    window.addEventListener("resize", update, { passive: true });
    let observer: ResizeObserver | null = null;
    if (typeof ResizeObserver !== "undefined") {
      observer = new ResizeObserver(update);
      observer.observe(el);
      if (el.firstElementChild) observer.observe(el.firstElementChild);
    }
    return () => {
      window.cancelAnimationFrame(raf);
      el.removeEventListener("scroll", update);
      window.removeEventListener("resize", update);
      observer?.disconnect();
    };
  }, [update, dep]);

  return { ref, ...state, update };
}
