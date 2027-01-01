// Embedded on the token-scoped receipt. Prices and allocations always come from Core.
(() => {
  const box = document.getElementById('checkout');
  const url = endpoint + '/checkout';
  const words = {
    it: [
      'Paga',
      'Conto intero',
      'Parti uguali',
      'Scegli prodotti',
      'Mancia',
      'Richiedi fattura al personale',
      'Già pagato',
      'Verifica',
      'Pagamento in cassa disponibile',
      'Documento',
      'Prova · nessun addebito',
      'Operazione non riuscita. Verifica lo stato prima di riprovare.',
      'Continua',
      'Rimborsato',
      'In attesa',
      'Dopo il servizio',
      'Simula rifiuto',
      'Condividi conto',
    ],
    en: [
      'Pay',
      'Full bill',
      'Equal shares',
      'Choose items',
      'Tip',
      'Ask staff for an invoice',
      'Paid',
      'Check status',
      'Cash desk available',
      'Document',
      'Test · no charge',
      'Request failed. Check status before retrying.',
      'Continue',
      'Refunded',
      'Pending',
      'After service',
      'Simulate decline',
      'Share bill',
    ],
    es: [
      'Pagar',
      'Cuenta completa',
      'Partes iguales',
      'Elegir productos',
      'Propina',
      'Solicitar factura al personal',
      'Pagado',
      'Comprobar',
      'Pago en caja disponible',
      'Documento',
      'Prueba · sin cargo',
      'Error. Comprueba el estado antes de reintentar.',
      'Continuar',
      'Reembolsado',
      'Pendiente',
      'Después del servicio',
      'Simular rechazo',
      'Compartir cuenta',
    ],
    fr: [
      'Payer',
      'Total',
      'Parts égales',
      'Choisir les plats',
      'Pourboire',
      'Demander une facture au personnel',
      'Payé',
      'Vérifier',
      'Paiement en caisse disponible',
      'Document',
      'Test · aucun débit',
      'Vérifiez le statut avant de réessayer.',
      'Continuer',
      'Remboursé',
      'En attente',
      'Après le service',
      'Simuler un refus',
      'Partager',
    ],
    de: [
      'Zahlen',
      'Gesamtrechnung',
      'Gleiche Teile',
      'Artikel wählen',
      'Trinkgeld',
      'Rechnung beim Personal anfordern',
      'Bezahlt',
      'Prüfen',
      'Zahlung an der Kasse verfügbar',
      'Beleg',
      'Test · keine Abbuchung',
      'Status vor erneutem Versuch prüfen.',
      'Weiter',
      'Erstattet',
      'Ausstehend',
      'Nach dem Service',
      'Ablehnung testen',
      'Rechnung teilen',
    ],
  };
  let state,
    busy = false,
    requestNo = 0;
  const t = (i) => (words[activeLocale] || words.en)[i];
  const money = (n) =>
    new Intl.NumberFormat(activeLocale, { style: 'currency', currency: state.Config.Currency }).format(
      n / 100,
    );
  function add(tag, text, parent = box) {
    const el = document.createElement(tag);
    el.textContent = text;
    parent.append(el);
    return el;
  }
  function button(text, fn) {
    const el = add('button', text);
    el.type = 'button';
    el.className = 'btn';
    el.onclick = fn;
    return el;
  }
  function check(text, value) {
    const row = add('label', '');
    const el = add('input', '', row);
    el.type = 'checkbox';
    el.value = value;
    row.append(' ' + text);
    return el;
  }
  function draw() {
    box.replaceChildren();
    const { Config: c, Charges: charges = [], Amounts: amounts = [], Names: names } = state;
    box.hidden = c.Mode === 'off' || DATA.order.status === 'cancelled';
    if (box.hidden) return;
    const list = charges || [];
    const paid = list.filter((p) => p.Status === 'paid');
    const sum = (key) => paid.reduce((n, p) => n + p[key], 0);
    if (c.Mode === 'demo') add('strong', t(10));
    if (sum('Base')) {
      add('strong', t(6) + ' · ' + money(sum('Base')) + ' / ' + money(DATA.order.total_cents));
      if (sum('Tip')) add('small', t(4) + ' · ' + money(sum('Tip')));
      if (sum('Base') < DATA.order.total_cents)
        add(
          'span',
          { it: 'Saldo', fr: 'Solde', es: 'Saldo', de: 'Restbetrag' }[activeLocale] || 'Balance',
        ).append(' · ' + money(DATA.order.total_cents - sum('Base')));
    }
    if (sum('Refunded')) add('span', t(13) + ' · ' + money(sum('Refunded')));
    if (state.Document) {
      const link = add(
        state.DocumentURL ? 'a' : 'span',
        t(9) + ' · ' + (state.Document === 'pending' ? t(14) : state.Reference),
      );
      if (state.DocumentURL) {
        link.href = state.DocumentURL;
        link.rel = 'noreferrer';
      }
    }
    if (
      sum('Base') >= DATA.order.total_cents ||
      DATA.order.payment_status === 'paid' ||
      DATA.order.status === 'paid' ||
      sum('Refunded')
    )
      return;
    if (c.Cash) add('small', t(8));
    if (c.Timing === 'served' && DATA.order.status !== 'served') {
      add('small', t(15));
      return;
    }
    const occupied = new Set(list.flatMap((p) => p.Parts));
    for (const p of list.filter((x) => x.Status === 'pending')) {
      add('span', t(14) + ' · ' + money(p.Base + p.Tip));
      if (p.URL) {
        const a = add('a', t(12));
        a.href = p.URL;
        a.className = 'btn';
        a.rel = 'noreferrer';
      }
      button(t(7), () => load({ Action: 'sync', ID: p.ID }));
    }
    if (c.Split && (navigator.share || navigator.clipboard))
      button(t(17), async (e) => {
        try {
          if (navigator.share) await navigator.share({ url: location.href });
          else {
            await navigator.clipboard.writeText(location.href);
            e.target.textContent = '✓ ' + t(17);
          }
        } catch {}
      });
    if (c.Split && !list.length) {
      const mode = add('select', '');
      mode.id = 'splitKind';
      ['full', 'equal', 'items'].forEach((value, i) => {
        const opt = add('option', t(i + 1), mode);
        opt.value = value;
      });
      mode.value = state.Kind || 'full';
      const count = add('select', '');
      count.id = 'splitCount';
      for (let i = 2; i <= 32; i++) add('option', String(i), count);
      count.hidden = mode.value !== 'equal';
      count.value = String(mode.value === 'equal' ? amounts.length : 2);
      mode.onchange = count.onchange = () =>
        load({ Action: 'preview', Kind: mode.value, Count: Number(count.value) });
    }
    const parts = [];
    if (state.Kind && state.Kind !== 'full') {
      amounts.forEach((v, i) => {
        const el = check(names[i] + ' · ' + money(v), i);
        el.disabled = occupied.has(i);
        el.checked = el.disabled;
        parts.push(el);
      });
    }
    if (list.length && occupied.size === amounts.length) return;
    let tip, invoice;
    if (c.Tips) {
      tip = add('input', '');
      tip.type = 'number';
      tip.placeholder = t(4) + ' · ' + c.Currency;
      tip.min = '0';
      tip.step = c.Currency === 'JPY' ? '1' : '0.01';
    }
    if (c.Invoice) {
      invoice = check(t(5), 'invoice');
      invoice.checked = state.Invoice;
      invoice.disabled = state.Invoice;
    }
    const method = add('select', '');
    for (const m of c.Methods) add('option', m, method);
    method.hidden = c.Methods.length === 1;
    const selected = () =>
      parts.length ? parts.filter((el) => el.checked && !el.disabled).map((el) => Number(el.value)) : [0];
    const submit = button('', () =>
      load({
        Action: 'pay',
        Kind: state.Kind || 'full',
        Count: amounts?.length || 1,
        Parts: selected(),
        Currency: c.Currency,
        Amount: selected().reduce((s, i) => s + (amounts?.[i] ?? DATA.order.total_cents), 0),
        Tip: Math.round(Number(tip?.value || 0) * 100),
        Invoice: !!invoice?.checked,
        Method: method.value,
      }),
    );
    submit.id = 'payShare';
    function update() {
      const base = selected().reduce((s, i) => s + (amounts?.[i] ?? DATA.order.total_cents), 0);
      const extra = Math.round(Number(tip?.value || 0) * 100);
      submit.disabled = !base || extra > base || (!!tip && !tip.validity.valid);
      submit.textContent = (c.Label || t(0)) + ' · ' + money(base + extra);
    }
    box.oninput = update;
    update();
    if (c.Mode === 'demo') button(t(16), () => load({ Action: 'decline' }));
  }
  async function load(data) {
    if (busy) return;
    const n = ++requestNo;
    if (data) {
      busy = true;
      box.inert = true;
    }
    try {
      const r = await fetch(
        url,
        data
          ? { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(data) }
          : { cache: 'no-store' },
      );
      if (n !== requestNo) return;
      if (!r.ok) throw Error();
      const next = await r.json();
      if (n !== requestNo) return;
      state = next;
      draw();
      if (data?.Action === 'pay') {
        const last = state.Charges?.at(-1);
        if (last?.URL) location.assign(last.URL);
      }
    } catch {
      if (n === requestNo) {
        box.hidden = false;
        box.replaceChildren();
        add('span', t(11));
        button(t(7), () => load());
      }
    } finally {
      if (data) {
        busy = false;
        box.inert = false;
      }
    }
  }
  document.getElementById('locSel').addEventListener('change', () => state && draw());
  window.addEventListener('pageshow', (e) => {
    if (e.persisted) load();
  });
  window.addEventListener('orderchange', () => load());
  load();
})();
