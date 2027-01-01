import { useEffect, useState } from 'react';
import { api, setStoredToken } from '../api';
import { AuthView } from './AuthView';
import { BillActions } from './MenuCheckout';
import { useI18n } from '../i18n';
import { LogOut, ReceiptText, RefreshCw } from 'lucide-react';

interface Row {
  Lines: { Qty: number; Name: string }[] | null;
  ID: string;
  Name: string;
  Code: string;
  Table: string;
  Created: string;
  Status: string;
  Payment: string;
  Currency: string;
  Total: number;
  Received: number;
  Refunded: number;
  Tip: number;
  Open: number;
  Invoice: boolean;
  Demo: boolean;
  Document: string;
}
export interface Board {
  rows: Row[];
  more: boolean;
  operate: boolean;
  refund: boolean;
}

export function PaymentBoard() {
  const [active, login] = useState(false);
  const [board, show] = useState<Board>();
  const [error, msg] = useState('');
  const [page, go] = useState(0);
  const [filter, choose] = useState(0);
  const [revision, refresh] = useState(0);
  const [time, stamp] = useState('');
  const { t, locale } = useI18n();
  const it = locale === 'it';
  const tr = (i: string, e: string) => (it ? i : e);
  const exit = () => {
    setStoredToken(null);
    show(undefined);
    login(false);
    go(0);
    msg('');
    choose(0);
  };
  useEffect(() => {
    if (!active) return;
    let alive = true,
      seq = 0,
      timer = 0,
      activity = Date.now();
    const touch = () => {
      activity = Date.now();
    };
    const hide = () => {
      seq++;
      window.clearTimeout(timer);
      show(undefined);
    };
    const update = async () => {
      window.clearTimeout(timer);
      if (document.hidden) return hide();
      if (Date.now() - activity >= 300000) {
        exit();
        return;
      }
      const n = ++seq;
      try {
        const data = await api.paymentBoard(page);
        if (!alive || seq !== n) return;
        show(data);
        msg('');
        stamp(new Date().toLocaleTimeString(locale));
      } catch {
        if (!alive || seq !== n) return;
        show(undefined);
        msg(
          tr(
            'Accesso non disponibile. Controlla ruolo e connessione.',
            'Unavailable. Check permissions and connection.',
          ),
        );
      }
      if (alive && n === seq) timer = window.setTimeout(update, 10000);
    };
    void update();
    document.addEventListener('visibilitychange', update);
    window.addEventListener('pagehide', hide);
    window.addEventListener('pointerdown', touch);
    window.addEventListener('keydown', touch);
    return () => {
      alive = false;
      window.clearTimeout(timer);
      document.removeEventListener('visibilitychange', update);
      window.removeEventListener('pagehide', hide);
      window.removeEventListener('pointerdown', touch);
      window.removeEventListener('keydown', touch);
    };
  }, [active, page, revision, locale]);
  if (!active) return <AuthView needsSetup={false} onAuthenticated={() => login(true)} />;
  const names = [
    tr('Tutti', 'All'),
    tr('Da incassare', 'To pay'),
    tr('Da emettere', 'To issue'),
    tr('Pagati', 'Paid'),
  ];
  const pending = (r: Row) => r.Document === 'pending' || (!r.Document && r.Payment === 'paid');
  const match = (r: Row, n: number) =>
    [true, r.Status !== 'cancelled' && !r.Demo && r.Received < r.Total, pending(r), r.Payment === 'paid'][n];
  const btn = 'min-h-11 px-3 rounded-xl bg-slate-800 text-sm font-medium';
  return (
    <main className="min-h-screen bg-slate-950 text-slate-100 px-4 py-6">
      <div className="mx-auto max-w-xl space-y-4">
        <header className="flex items-center justify-between gap-2">
          <div>
            <p className="text-xs text-slate-400">WhySignage · {time}</p>
            <h1 className="font-bold text-xl">{tr('Ordini e incassi', 'Orders & payments')}</h1>
          </div>
          <button
            aria-label={tr('Aggiorna', 'Refresh')}
            className={btn + ' ml-auto'}
            onClick={() => refresh((n) => n + 1)}
          >
            <RefreshCw size={18} />
          </button>
          <button className={btn} aria-label={tr('Esci', 'Sign out')} onClick={exit}>
            <LogOut size={18} />
          </button>
        </header>
        {error && <p role="alert">{error}</p>}
        {board && (
          <>
            <div className="grid grid-cols-2 gap-2">
              {names.map((name, i) => (
                <button
                  key={i}
                  aria-pressed={i === filter}
                  className={
                    btn +
                    ' flex justify-between items-center aria-pressed:bg-blue-600 aria-pressed:text-white'
                  }
                  onClick={() => choose(i)}
                >
                  {name}
                  <strong>{board.rows.filter((r) => match(r, i)).length}</strong>
                </button>
              ))}
            </div>
            {!board.rows.some((r) => match(r, filter)) && (
              <p>{tr('Nessun ordine in questa pagina', 'No orders on this page')}</p>
            )}
            {board.rows
              .filter((r) => match(r, filter))
              .map((r) => {
                const money = (v: number) =>
                  new Intl.NumberFormat(locale, { style: 'currency', currency: r.Currency }).format(v / 100);
                return (
                  <article
                    key={r.ID}
                    className="rounded-2xl bg-slate-900 p-4 border border-slate-800 space-y-3 break-words"
                  >
                    <div className="flex items-center justify-between text-xs text-slate-400">
                      <span>{r.Name}</span>
                      <time>{new Date(r.Created).toLocaleString(locale)}</time>
                    </div>
                    <div className="flex justify-between gap-2 font-bold text-xl">
                      <span>
                        {r.Code} {r.Table && ' · ' + r.Table}
                      </span>
                      <span>{money(r.Total)}</span>
                    </div>
                    <div className="flex flex-wrap gap-2 text-sm">
                      <span>{t('menu.status.' + r.Status)}</span>
                      {r.Demo && <strong>DEMO · {tr('Nessun incasso', 'No real payment')}</strong>}
                      {!r.Demo && r.Status !== 'cancelled' && (
                        <strong className={r.Payment === 'paid' ? 'text-emerald-300' : 'text-amber-300'}>
                          {r.Payment === 'paid'
                            ? names[3]
                            : r.Refunded
                              ? tr('Rimborso ', 'Refund ') + money(r.Refunded)
                              : tr('Residuo ', 'Balance ') + money(r.Total - r.Received)}
                        </strong>
                      )}
                    </div>
                    <ul className="space-y-1 text-sm">
                      {r.Lines?.map((line, i) => (
                        <li key={i}>
                          {line.Qty} × {line.Name}
                        </li>
                      ))}
                    </ul>
                    {!!r.Open && <p>{tr('In verifica ', 'Processing ') + money(r.Open)}</p>}
                    {!!r.Tip && <p>{tr('Mancia ', 'Tip ') + money(r.Tip)}</p>}
                    {r.Invoice && <p>{tr('Fattura richiesta', 'Invoice requested')}</p>}
                    {r.Document && (
                      <p
                        className={'flex gap-2 text-sm ' + (pending(r) ? 'text-amber-300' : 'text-slate-300')}
                      >
                        <ReceiptText size={18} />
                        {pending(r)
                          ? names[2]
                          : r.Demo
                            ? tr('Documento simulato', 'Simulated document')
                            : tr('Documento emesso', 'Issued')}
                      </p>
                    )}
                    {!r.Document && r.Payment === 'paid' && (
                      <p>{tr('Verifica documento in cassa', 'Check receipt at desk')}</p>
                    )}
                    {board.operate && (
                      <BillActions
                        id={r.ID}
                        currency={r.Currency}
                        total={r.Total}
                        refund={board.refund}
                        onChange={() => refresh((n) => n + 1)}
                      />
                    )}
                  </article>
                );
              })}
            <footer className="flex justify-between items-center">
              <button
                className={btn}
                disabled={!page}
                onClick={() => {
                  show(undefined);
                  go(page - 1);
                }}
              >
                ←
              </button>
              <small>
                {tr('Pagina', 'Page')} {page + 1} · {tr('Filtri sulla pagina', 'Filters on page')}
              </small>
              <button
                className={btn}
                disabled={!board.more}
                onClick={() => {
                  show(undefined);
                  go(page + 1);
                }}
              >
                →
              </button>
            </footer>
          </>
        )}
      </div>
    </main>
  );
}
