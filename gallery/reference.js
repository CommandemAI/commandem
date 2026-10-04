/* Offline-only reference search. No fetch, storage, URL mutation or HTML writes. */
(() => {
  'use strict';
  const normalize = value => String(value).normalize('NFKC').toLocaleLowerCase('en').replace(/\s+/g, ' ').trim();
  const terms = value => normalize(String(value).slice(0, 160)).split(' ').filter(Boolean);
  const matches = (text, kind, query, filter) => (!filter || kind === filter) && terms(query).every(term => normalize(text).includes(term));
  if (typeof module !== 'undefined' && module.exports) module.exports = {normalize, terms, matches};
  if (typeof document === 'undefined') return;
  const form = document.getElementById('reference-search');
  if (!form) return;
  const query = document.getElementById('reference-query');
  const kind = document.getElementById('reference-kind');
  const clear = document.getElementById('reference-clear');
  const status = document.getElementById('reference-status');
  const empty = document.getElementById('reference-empty');
  const rows = Array.from(document.querySelectorAll('[data-reference-row]')).map(node => ({node, text: normalize(node.textContent), kind: node.dataset.kind}));
  const groups = Array.from(document.querySelectorAll('[data-reference-group]'));
  const update = () => {
    let count = 0;
    for (const row of rows) { row.node.hidden = !matches(row.text, row.kind, query.value, kind.value); if (!row.node.hidden) count++; }
    const active = terms(query.value).length > 0 || kind.value !== '';
    for (const group of groups) {
      group.hidden = !Array.from(group.querySelectorAll('[data-reference-row]')).some(row => !row.hidden);
      group.open = active && !group.hidden;
    }
    empty.hidden = count !== 0;
    status.textContent = count + ' of ' + rows.length + ' reference entries' + (active ? ' match. Open a result for details.' : '. Expand a group to browse.');
  };
  query.disabled = kind.disabled = clear.disabled = false;
  form.addEventListener('submit', event => { event.preventDefault(); update(); });
  query.addEventListener('input', update);
  kind.addEventListener('change', update);
  clear.addEventListener('click', () => { query.value = kind.value = ''; update(); query.focus(); });
  update();
})();
