import { QRCodeSVG } from 'qrcode.react';
import { useEffect, useState } from 'react';
import { api } from '../api';

export interface Config {
  Mode: string;
  Country: string;
  Fiscal: string;
  Timing: string;
  Label: string;
  Split: boolean;
  Tips: boolean;
  Invoice: boolean;
  Cash: boolean;
  Methods: string[] | null;
}
export interface Settings {
  config: Config;
  countries: Record<string, string>;
  methods: string[];
  ready: Record<string, boolean>;
}
export interface Bill {
  Config: Config;
  Document: string;
  Reference: string;
  Invoice: boolean;
  Kind: string;
  Amounts: number[] | null;
  Names: string[] | null;
  Charges:
    | {
        ID: string;
        Method: string;
        Status: string;
        Base: number;
        Tip: number;
        Refunded: number;
        RefundPending: number;
        Parts: number[];
      }[]
    | null;
}

const panel = 'rounded-xl border border-slate-700 p-4 text-sm space-y-3';
const field = 'rounded-lg border border-slate-600 bg-slate-900 p-2 text-white max-w-full';
const button = 'rounded-lg bg-blue-600 px-3 py-2 text-white disabled:opacity-50';
const it = typeof navigator !== 'undefined' && navigator.language.startsWith('it');
const tr = (a: string, b: string) => (it ? a : b);

export function CheckoutSettings({ id }: { id: string }) {
  const [data, set] = useState<Settings>();
  const [message, msg] = useState('');
  const [busy, lock] = useState(false);
  useEffect(() => {
    let alive = true;
    api
      .menuCheckoutConfig(id)
      .then((v) => {
        if (alive) set(v);
      })
      .catch(() => {
        if (alive) msg(tr('Configurazione non disponibile', 'Settings unavailable'));
      });
    return () => {
      alive = false;
    };
  }, [id]);
  if (!data) return <small>{message}</small>;
  const c = data.config;
  const missing = [c.Mode, c.Fiscal].filter(
    (v, i, a) => c.Mode !== 'demo' && c.Mode !== 'off' && a.indexOf(v) === i && data.ready?.[v] === false,
  );
  const change = (v: Partial<Config>) => {
    msg('');
    set({ ...data, config: { ...c, ...v } });
  };
  const select = (
    key: 'Mode' | 'Country' | 'Fiscal' | 'Timing',
    label: string,
    values: Record<string, string>,
  ) => (
    <label className="grid gap-1">
      {label}
      <select
        className={field}
        value={c[key]}
        onChange={(e) =>
          change(key === 'Mode' ? { Mode: e.target.value, Methods: [] } : { [key]: e.target.value })
        }
      >
        {Object.entries(values).map(([v, name]) => (
          <option key={v} value={v}>
            {name}
          </option>
        ))}
      </select>
    </label>
  );
  return (
    <section className={panel + ' lg:col-span-12'}>
      <h3 className="font-semibold">{tr('Pagamenti dal telefono', 'Mobile checkout')}</h3>
      <div className="grid gap-3 md:grid-cols-2">
        {select('Mode', tr('Incasso', 'Payment'), {
          off: tr('Solo cassa', 'Cash desk only'),
          demo: tr('Simulazione · nessun addebito', 'Test · no charge'),
          stripe: 'Stripe Connect',
          pos: tr('Gestionale collegato', 'Connected POS'),
        })}
        {c.Mode !== 'off' && (
          <>
            {select(
              'Country',
              tr('Profilo del locale', 'Venue profile'),
              Object.fromEntries(
                Object.entries(data.countries)
                  .sort()
                  .map(([k, v]) => [k, k + ' · ' + v]),
              ),
            )}
            {select('Fiscal', tr('Documenti fiscali', 'Fiscal documents'), {
              odoo: 'Odoo 19 · Accounting',
              manual: tr('Gestione in cassa', 'Handled by staff'),
              pos: tr('Invia alla cassa collegata', 'Send to connected POS'),
            })}
            {select('Timing', tr('Quando pagare', 'When to pay'), {
              anytime: tr('Anche prima del servizio', 'Any time'),
              served: tr('Dopo il servizio', 'After service'),
            })}
            <input
              aria-label="Checkout label"
              className={field}
              placeholder={tr('Testo pulsante · automatico', 'Button label · automatic')}
              maxLength={70}
              value={c.Label}
              onChange={(e) => change({ Label: e.target.value })}
            />
            <div className="flex flex-wrap gap-3">
              {(['Split', 'Tips', 'Invoice', 'Cash'] as const).map((k, i) => (
                <label key={k}>
                  <input type="checkbox" checked={c[k]} onChange={(e) => change({ [k]: e.target.checked })} />{' '}
                  {tr(
                    ['Dividi conto', 'Mancia', 'Richiesta fattura', 'Anche alla cassa'][i],
                    ['Split bill', 'Tip', 'Invoice request', 'Also at desk'][i],
                  )}
                </label>
              ))}
            </div>
            {c.Mode === 'pos' && (
              <div className="flex flex-wrap gap-3">
                {data.methods.map((m) => (
                  <label key={m}>
                    <input
                      type="checkbox"
                      checked={c.Methods?.includes(m) || false}
                      onChange={(e) =>
                        change({
                          Methods: e.target.checked
                            ? [...(c.Methods || []), m]
                            : c.Methods?.filter((x) => x !== m),
                        })
                      }
                    />{' '}
                    {m}
                  </label>
                ))}
              </div>
            )}
          </>
        )}
      </div>
      {missing.length > 0 && (
        <p role="status" className="text-amber-400">
          {tr('Collegamento server da configurare per ', 'Server connection required for ')}
          {missing.join(', ')} · {tr('ID locale', 'Venue ID')} {id}
        </p>
      )}
      {c.Mode === 'stripe' && (
        <p>
          {tr(
            'I metodi compatibili sono selezionati da Stripe. Collega il conto del locale sul server.',
            'Stripe selects eligible methods. Bind the venue account on the server.',
          )}
        </p>
      )}
      {c.Mode !== 'off' && (
        <small className="block">
          {tr(
            'Il documento fiscale viene emesso dalla cassa. La simulazione non registra incassi.',
            'The POS issues fiscal documents. Simulation records no real payments.',
          )}
        </small>
      )}
      <button
        type="button"
        className={button}
        disabled={busy || missing.length > 0}
        onClick={async () => {
          lock(true);
          try {
            set(await api.menuCheckoutConfig(id, c));
            msg(tr('Impostazioni salvate', 'Settings saved'));
          } catch (e) {
            msg(String(e));
          } finally {
            lock(false);
          }
        }}
      >
        {tr('Salva pagamenti', 'Save payments')}
      </button>
      <a target="_blank" rel="noreferrer" className="block text-blue-300 underline" href="?staff=payments">
        {tr('Apri vista personale su telefono', 'Open staff view')}
      </a>
      <details>
        <summary className="cursor-pointer">
          {tr('QR per il personale · accesso richiesto', 'Staff QR · sign-in required')}
        </summary>
        <QRCodeSVG
          className="bg-white mt-3 p-3"
          size={182}
          value={location.origin + location.pathname + '?staff=payments'}
        />
      </details>
      <span role="status" className="ml-3">
        {message}
      </span>
    </section>
  );
}

export function BillActions({
  id,
  currency,
  total,
  refund = true,
  onChange,
}: {
  id: string;
  currency: string;
  total: number;
  refund?: boolean;
  onChange?: () => void;
}) {
  const [bill, set] = useState<Bill>();
  const [busy, lock] = useState(false);
  const [error, msg] = useState('');
  const [amounts, edit] = useState<Record<string, string>>({});
  const [ref, reference] = useState('');
  async function run(body?: Record<string, unknown>) {
    if (busy) return;
    lock(true);
    msg('');
    try {
      if (body?.Action === 'refund' && bill?.Config.Mode !== 'demo') {
        await api.menuBill(id, { ...body, Action: 'authorize-refund' });
        const code = prompt(
          tr(
            'Inserisci il codice ricevuto per email per confermare il rimborso',
            'Enter the email code to confirm this refund',
          ),
        );
        if (!code) return;
        body.Code = code;
      }
      set(await api.menuBill(id, body));
      if (body) onChange?.();
    } catch (e) {
      msg(String(e));
    } finally {
      lock(false);
    }
  }
  const money = (n: number) => (n / 100).toFixed(2) + ' ' + currency;
  const rows = bill?.Charges || [];
  const taken = rows.flatMap((p) => p.Parts);
  const free = (bill?.Amounts || [total]).map((_, i) => i).filter((i) => !taken.includes(i));
  return (
    <details
      onToggle={(e) => {
        if (e.currentTarget.open) void run();
      }}
      className="text-xs"
    >
      <summary className="cursor-pointer">{tr('Incassi e documenti', 'Payments and documents')}</summary>
      {error && <p role="alert">{error}</p>}
      {bill && (
        <fieldset disabled={busy} className={panel}>
          <legend>
            {bill.Config.Mode} {bill.Invoice && tr(' · Fattura richiesta', ' · Invoice requested')}
          </legend>
          {rows.map((p) => {
            const value = p.RefundPending || Math.round(Number(amounts[p.ID] || 0) * 100);
            const max = p.Base + p.Tip - p.Refunded;
            return (
              <div key={p.ID} className="flex flex-wrap gap-2 items-center">
                <span>
                  {p.Method} · {p.Status === 'paid' ? tr('Pagato', 'Paid') : tr('In verifica', 'Processing')}{' '}
                  · {money(max)} {p.Refunded > 0 && tr('rimborsato ', 'refunded ') + money(p.Refunded)}
                </span>
                {p.Status === 'pending' ? (
                  <>
                    <button className={button} onClick={() => run({ Action: 'sync', ID: p.ID })}>
                      {tr('Verifica', 'Check')}
                    </button>
                    <button className={field} onClick={() => run({ Action: 'cancel', ID: p.ID })}>
                      {tr('Annulla sessione', 'Cancel session')}
                    </button>
                  </>
                ) : (
                  refund &&
                  max > 0 && (
                    <>
                      <input
                        aria-label="Refund"
                        placeholder={tr('Importo', 'Amount')}
                        className={field + ' w-28'}
                        type="number"
                        step=".01"
                        min="0"
                        max={max / 100}
                        disabled={!!p.RefundPending}
                        value={p.RefundPending ? p.RefundPending / 100 : amounts[p.ID] || ''}
                        onChange={(e) => edit({ ...amounts, [p.ID]: e.target.value })}
                      />
                      <button
                        className={field}
                        disabled={value <= 0 || value > max}
                        onClick={() => {
                          if (confirm(tr('Confermi rimborso ', 'Confirm refund ') + money(value) + '?'))
                            void run({
                              Action: 'refund',
                              ID: p.ID,
                              Amount: value,
                              AlreadyRefunded: p.Refunded,
                            });
                        }}
                      >
                        {tr('Rimborso', 'Refund')}
                      </button>
                    </>
                  )
                )}
              </div>
            );
          })}
          {bill.Config.Mode !== 'off' && free.length > 0 && bill.Config.Cash && (
            <button
              className={button}
              onClick={() => {
                if (confirm(tr('Saldo già incassato alla cassa?', 'Balance collected at desk?')))
                  void run({
                    Action: 'pay',
                    Method: 'Cash',
                    Kind: bill.Kind || 'full',
                    Count: bill.Amounts?.length,
                    Currency: currency,
                    Amount: free.reduce((n, i) => n + (bill.Amounts?.[i] ?? total), 0),
                    Parts: free,
                  });
              }}
            >
              {tr('Registra saldo in cassa', 'Record balance at desk')}
            </button>
          )}
          {bill.Document && (
            <p>
              {bill.Document === 'simulated' ? tr('Simulato', 'Simulated') : bill.Document} · {bill.Reference}
            </p>
          )}
          {bill.Document === 'pending' && (
            <>
              {(bill.Config.Fiscal === 'manual' ||
                (bill.Config.Fiscal === 'odoo' && rows.some((r) => r.Refunded > 0))) && (
                <input
                  className={field}
                  placeholder={tr('Numero documento emesso', 'Issued document ID')}
                  value={ref}
                  onChange={(e) => reference(e.target.value)}
                />
              )}
              <button className={button} onClick={() => run({ Action: 'document', Reference: ref })}>
                {tr('Conferma o riprova emissione', 'Confirm or retry issue')}
              </button>
            </>
          )}
          {bill.Config.Mode === 'demo' && (
            <button className={field} onClick={() => run({ Action: 'reset' })}>
              {tr('Azzera simulazione', 'Reset simulation')}
            </button>
          )}
          <button className={field} onClick={() => run()}>
            {tr('Aggiorna', 'Refresh')}
          </button>
        </fieldset>
      )}
    </details>
  );
}
