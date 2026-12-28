import { Component, Suspense } from "react";
import type { ReactNode, RefObject } from "react";
import { useLocation } from "react-router-dom";
import { LoaderCircle, TriangleAlert } from "lucide-react";
import { Button, Logo } from "./ui";
import { ICON } from "./icons";

export type BoundaryPaneOptions = {
  label: string;
  paneRef?: RefObject<HTMLElement | null>;
  onClose: () => void;
};

type BoundaryProps = {
  children: ReactNode;
  fullPage?: boolean;
  resetKey: string;
  hidden?: boolean;
  pane?: BoundaryPaneOptions;
  onError?: () => void;
};

class RouteErrorBoundary extends Component<BoundaryProps, { failed: boolean }> {
  state = { failed: false };

  static getDerivedStateFromError() {
    return { failed: true };
  }

  componentDidCatch() {
    // Do not log raw error objects or untrusted message/file details to console.
    this.props.onError?.();
  }

  componentDidUpdate(previous: BoundaryProps) {
    if (this.state.failed && previous.resetKey !== this.props.resetKey) {
      this.setState({ failed: false });
    }
  }

  render() {
    if (!this.state.failed) return this.props.children;
    if (this.props.hidden) return null;
    if (this.props.pane) {
      const { label, paneRef, onClose } = this.props.pane;
      return (
        <aside className="side-pane" ref={paneRef} aria-label={label}>
          <div className="route-state" role="alert">
            <TriangleAlert size={ICON.lg} aria-hidden="true" />
            <h2>面板暂时未能加载</h2>
            <p>你可以重试或关闭此面板，当前对话不受影响。</p>
            <Button variant="ghost" onClick={() => this.setState({ failed: false })}>重试</Button>
            <Button variant="ghost" onClick={onClose}>关闭</Button>
          </div>
        </aside>
      );
    }
    return (
      <div className={`route-state ${this.props.fullPage ? "route-state-page" : ""}`} role="alert">
        <TriangleAlert size={ICON.xl} aria-hidden="true" />
        <h2>页面暂时未能加载</h2>
        <p>请检查网络连接并重新加载，当前网址会保留。</p>
        <Button onClick={() => window.location.reload()}>重新加载</Button>
      </div>
    );
  }
}

export function RouteBoundary({
  children,
  fullPage = false,
  resetKey = "",
  hidden = false,
  pane,
  onError,
}: {
  children: ReactNode;
  fullPage?: boolean;
  resetKey?: string;
  hidden?: boolean;
  pane?: BoundaryPaneOptions;
  onError?: () => void;
}) {
  const location = useLocation();
  const compositeKey = resetKey ? `${location.pathname}\u0000${resetKey}` : location.pathname;
  return (
    <RouteErrorBoundary
      resetKey={compositeKey}
      fullPage={fullPage}
      hidden={hidden}
      pane={pane}
      onError={onError}
    >
      <Suspense fallback={
        hidden ? null : (
          <div className={`route-state ${fullPage ? "route-state-page" : ""}`} role="status" aria-live="polite">
            {fullPage && <Logo />}
            <LoaderCircle className="spin" size={ICON.lg} aria-hidden="true" />
            <p>正在加载页面…</p>
            {!fullPage && <div className="route-loading-lines" aria-hidden="true"><span /><span /><span /></div>}
          </div>
        )
      }>
        {children}
      </Suspense>
    </RouteErrorBoundary>
  );
}
