import type { ReactNode } from "react";

/** Unified introductory header used across management and directory views. */
export function PageIntro({
  eyebrow,
  title,
  description,
  actions,
  className = "",
}: {
  eyebrow?: ReactNode;
  title?: ReactNode;
  description?: ReactNode;
  actions?: ReactNode;
  className?: string;
}) {
  return (
    <div className={`page-intro ${className}`.trim()}>
      <div className="page-intro-copy">
        {eyebrow && <div className="page-intro-eyebrow">{eyebrow}</div>}
        {title && <h2 className="page-intro-title">{title}</h2>}
        {description && <p className="page-intro-description">{description}</p>}
      </div>
      {actions && <div className="page-intro-actions">{actions}</div>}
    </div>
  );
}
