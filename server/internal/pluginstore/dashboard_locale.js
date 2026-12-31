function localizeDashboard(copy) {
  'use strict';
  const root = document.documentElement;
  root.lang = copy.locale;
  root.dir = ['ar', 'he'].includes(copy.locale) ? 'rtl' : 'ltr';
  const lookup = text => {
    const key = text.trim().replace(/\s+/g, ' ');
    return Object.prototype.hasOwnProperty.call(copy.labels, key) ? copy.labels[key] : null;
  };

  function translateControl(el) {
    for (const attr of ['aria-label', 'placeholder', 'title']) {
      const current = el.getAttribute(attr);
      const label = current && lookup(current);
      if (label && label !== current) el.setAttribute(attr, label);
    }
    // A translated option without an explicit value would change form data.
    if (el.matches('option:not([value])')) return;
    if (!el.matches('option, label, button, h2, small, summary, p')) return;
    for (const node of el.childNodes) {
      if (node.nodeType !== Node.TEXT_NODE) continue;
      const label = lookup(node.data);
      if (label) node.data = node.data.replace(/\S[\s\S]*\S|\S/, () => label);
    }
  }

  function apply(container) {
    if (container.nodeType !== Node.ELEMENT_NODE) return;
    translateControl(container);
    container.querySelectorAll('option,label,button,h2,small,summary,p,[aria-label],[placeholder],[title]').forEach(translateControl);
  }

  document.addEventListener('DOMContentLoaded', () => {
    document.title = copy.title;
    const heading = document.querySelector('.card > strong:first-child,h1,h3,h4');
    if (heading) heading.textContent = copy.title;
    const detail = document.querySelector('.card > p:first-of-type,p.sub,body > p:first-of-type');
    if (detail) detail.textContent = copy.detail;
    const terms = document.querySelector('.disclaimer');
    if (terms) {
      const link = terms.querySelector('a');
      terms.textContent = copy.legal;
      if (link) terms.append(' ', link);
    }
    apply(document.body);

    // SDK forms rebuild their labels when switching between basic and advanced.
    const observer = new MutationObserver(changes => {
      for (const change of changes) {
        for (const child of change.addedNodes) apply(child);
        const el = change.target;
        if (!el.matches('#msg,#status,.msg,[role=status]')) continue;
        const text = el.textContent.trim();
        const error = 'Configurazione non valida: ';
        if (text.startsWith(error)) {
          const message = copy.invalid + ': ' + text.slice(error.length);
          if (message !== text) el.textContent = message;
        } else if (text !== copy.saved && /^(Saved|.* salvat[aoie]\.?)$/.test(text)) {
          el.textContent = copy.saved;
        }
      }
    });
    observer.observe(document.body, { childList: true, subtree: true });
  }, { once: true });
}
