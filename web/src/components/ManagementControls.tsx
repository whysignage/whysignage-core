import React, { useRef, useState } from 'react';
import { AlertTriangle, RotateCcw, Search } from 'lucide-react';
import { useI18n } from '../i18n';
import { ModalDialog } from './ModalDialog';

export function SearchField({ label, value, onChange, placeholder = label }: {
  label: string;
  placeholder?: string;
  value: string;
  onChange: (value: string) => void;
}) {
  return (
    <label className="relative block min-w-0 flex-1">
      <Search aria-hidden className="pointer-events-none absolute start-3 top-1/2 size-4 -translate-y-1/2 text-slate-400" />
      <input type="search" aria-label={label} placeholder={placeholder} value={value}
        onChange={event => onChange(event.target.value)}
        className="w-full min-w-0 rounded-lg border border-slate-700 bg-[var(--ws-recessed)] py-2 ps-9 pe-3 text-sm text-slate-100 placeholder:text-slate-400" />
    </label>
  );
}

export function FilterSummary({ count, total, onReset }: {
  count: number;
  total: number;
  onReset?: () => void;
}) {
  const { t } = useI18n();
  return (
    <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs">
      <span aria-live="polite" aria-atomic="true" className="text-slate-400 tabular-nums">
        {count === 0 ? t('console.noResults') : t('console.results')} <bdi>{count} / {total}</bdi>
      </span>
      {onReset && (
        <button type="button" onClick={onReset}
          className="inline-flex items-center gap-1 rounded py-1 font-semibold text-blue-300 hover:underline">
          <RotateCcw className="size-3.5" />{t('console.reset')}
        </button>
      )}
    </div>
  );
}

type ConfirmProps = Omit<React.ButtonHTMLAttributes<HTMLButtonElement>, 'onClick' | 'type'> & {
  action: string;
  targetName: string;
  onConfirm: () => Promise<void>;
};

export function ConfirmAction({ action, targetName, onConfirm, ...button }: ConfirmProps) {
  const { t } = useI18n();
  const [open, setOpen] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const trigger = useRef<HTMLButtonElement>(null);

  function close() {
    setOpen(false);
    setError('');
    trigger.current?.focus();
  }

  async function submit() {
    if (busy) return;
    setBusy(true);
    setError('');
    try {
      await onConfirm();
      close();
    } catch (reason) {
      setError(reason instanceof Error && reason.message ? reason.message : t('console.failed'));
    } finally {
      setBusy(false);
    }
  }

  return (
    <>
      <button {...button} type="button" ref={trigger} onClick={() => setOpen(true)} />
      {open && (
        <ModalDialog ariaLabel={action} onClose={busy ? undefined : close}>
          <div className="ws-panel w-full max-w-sm space-y-4 rounded-2xl border p-5 text-start shadow-xl">
            <h2 className="flex items-center gap-2 text-base font-semibold text-slate-100">
              <AlertTriangle className="size-5 text-rose-400" />{action}
            </h2>
            <p className="text-sm text-slate-300">{t('console.confirm')}</p>
            <p className="max-h-[30dvh] overflow-y-auto rounded-lg bg-slate-950 p-3 text-sm font-semibold text-slate-100 [overflow-wrap:anywhere]">
              <bdi>{targetName}</bdi>
            </p>
            {error && <p role="alert" className="text-sm text-rose-300">{error}</p>}
            <div className="flex flex-wrap justify-end gap-2 text-sm font-semibold">
              <button type="button" disabled={busy} onClick={close}
                className="rounded-lg border border-slate-700 px-3 py-2 text-slate-200">{t('profile.cancel')}</button>
              <button type="button" disabled={busy} onClick={submit}
                className="rounded-lg bg-rose-600 px-3 py-2 text-white disabled:opacity-50">{action}</button>
            </div>
          </div>
        </ModalDialog>
      )}
    </>
  );
}
