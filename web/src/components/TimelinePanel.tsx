import { useState, type ReactNode } from 'react';

// Only the disclosure preference is local. Content always lives in the editor.
export function TimelinePanel({view, className, children}: {
  view: 'playlist'|'zones'|'day';
  className: string;
  children: ReactNode;
}) {
  const key = 'whysignage.timeline.' + view;
  const [open, setOpen] = useState(() => {
    try { return localStorage.getItem(key) === '1'; }
    catch { return false; }
  });
  return (
    <details className={className} open={open} data-timeline={view}
      onToggle={event => {
        if (event.target !== event.currentTarget) return;
        const next = event.currentTarget.open;
        setOpen(next);
        try { localStorage.setItem(key, next ? '1' : '0'); }
        catch { /* The control also works without browser storage. */ }
      }}>
      {children}
    </details>
  );
}
