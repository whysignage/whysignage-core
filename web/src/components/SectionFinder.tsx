import { useEffect, useRef, useState, type ReactNode } from 'react';
import { Menu, Search, X } from 'lucide-react';
import { useI18n } from '../i18n';
import { ModalDialog } from './ModalDialog';
import { SearchField } from './ManagementControls';

type Section<T> = { id: T; label: string; icon: ReactNode };

export function SectionFinder<T extends string>({ groups, current, onChoose }: {
  groups: { group: string; items: Section<T>[] }[];
  current: T;
  onChoose: (id: T) => void;
}) {
  const { t } = useI18n();
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState('');
  const list = useRef<HTMLDivElement>(null);
  const trigger = useRef<HTMLButtonElement>(null);
  const label = t('console.sections');

  useEffect(() => {
    function shortcut(event: KeyboardEvent) {
      if (!(event.metaKey || event.ctrlKey) || event.key.toLowerCase() !== 'k' ||
          event.altKey || event.isComposing || event.defaultPrevented || document.querySelector('dialog[open]')) return;
      event.preventDefault();
      setOpen(true);
    }
    window.addEventListener('keydown', shortcut);
    return () => window.removeEventListener('keydown', shortcut);
  }, []);

  function close() {
    setQuery('');
    setOpen(false);
    trigger.current?.focus();
  }

  const matches = groups.map(({ group, items }) => ({
    group,
    items: items.filter(item => `${group} ${item.label}`.toLowerCase().includes(query.trim().toLowerCase())),
  })).filter(group => group.items.length);

  function choose(id: T) {
    close();
    onChoose(id);
  }

  return (
    <>
      <button ref={trigger} type="button" aria-label={label} title={label}
        aria-keyshortcuts="Control+k Meta+k" aria-haspopup="dialog" onClick={() => setOpen(true)}
        className="inline-flex shrink-0 items-center gap-2 rounded-lg border border-slate-700 bg-[var(--ws-recessed)] p-2 text-xs text-slate-300 hover:border-blue-500">
        <Menu className="size-4 lg:hidden" />
        <Search className="hidden size-4 lg:block" />
        <span className="hidden xl:inline">{label}</span>
        <kbd dir="ltr" className="hidden text-[11px] text-slate-400 xl:inline">⌘ / Ctrl K</kbd>
      </button>
      {open && (
        <ModalDialog ariaLabel={label} onClose={close}>
          <div onKeyDown={event => {
            if (event.key !== 'ArrowDown' && event.key !== 'ArrowUp') return;
            const options = Array.from(list.current?.querySelectorAll('button') || []);
            if (!options.length) return;
            event.preventDefault();
            const index = options.indexOf(document.activeElement as HTMLButtonElement);
            const next = event.key === 'ArrowDown' ? index + 1 : (index <= 0 ? options.length - 1 : index - 1);
            options[next % options.length].focus();
          }} className="ws-panel flex max-h-[80dvh] w-full max-w-lg flex-col rounded-2xl border shadow-2xl">
            <form className="flex items-center gap-2 border-b border-slate-800 p-3"
              onSubmit={event => {
                event.preventDefault();
                if (matches.length) choose(matches[0].items[0].id);
              }}>
              <SearchField label={label} value={query} onChange={setQuery} />
              <button type="button" aria-label={t('ops.close')} onClick={close} className="rounded-lg p-2 hover:bg-slate-800">
                <X className="size-5" />
              </button>
            </form>
            <div ref={list} className="space-y-3 overflow-y-auto overscroll-contain p-3">
              {!matches.length && <p role="status" className="p-3 text-sm text-slate-400">{t('console.noResults')}</p>}
              {matches.map(({ group, items }) => (
                <section key={group}>
                  <h2 className="px-3 py-1 text-xs font-semibold text-slate-400">{group}</h2>
                  {items.map(item => (
                    <button key={item.id} type="button" aria-current={item.id === current ? 'page' : undefined}
                      className="flex w-full items-center gap-3 rounded-lg px-3 py-2.5 text-start text-sm text-slate-100 hover:bg-slate-800 aria-[current=page]:bg-blue-600/15 aria-[current=page]:text-blue-300"
                      onClick={() => choose(item.id)}>
                      {item.icon}{item.label}
                    </button>
                  ))}
                </section>
              ))}
            </div>
          </div>
        </ModalDialog>
      )}
    </>
  );
}
