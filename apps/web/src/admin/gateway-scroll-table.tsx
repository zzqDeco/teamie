import type { ReactNode } from "react";
import { useHorizontalScrollFade } from "../use-scroll-fade";

/** Horizontally scrollable table shell exposing edge-fade and sticky-shadow data attributes. */
export function GatewayScrollTable({
  dep,
  children,
}: {
  dep: unknown;
  children: ReactNode;
}) {
  const { ref, canScrollLeft, canScrollRight } =
    useHorizontalScrollFade<HTMLDivElement>(dep);
  return (
    <div
      className="gateway-usage-table-shell"
      data-can-scroll-left={canScrollLeft ? "true" : "false"}
      data-can-scroll-right={canScrollRight ? "true" : "false"}
    >
      <div className="gateway-usage-table-wrap" ref={ref}>
        {children}
      </div>
    </div>
  );
}
