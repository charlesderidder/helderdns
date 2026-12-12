'use strict';
const list = document.querySelector('#rows');
const save = document.querySelector('#save');
const clear = document.querySelector('#clear');
let url;
async function render() {
  const { rows = [] } = await chrome.storage.local.get('rows');
  list.replaceChildren();
  if (url) URL.revokeObjectURL(url);
  save.hidden = clear.hidden = !rows.length;
  if (!rows.length) {
    list.textContent = 'Nog geen meldingen.';
    return;
  }
  for (const row of rows) {
    const item = document.createElement('li');
    const title = document.createElement('b');
    const info = document.createElement('small');
    title.textContent = row.host;
    info.textContent =
      row.day + '  ·  ' + (row.issue === 'http-page' ? 'Pagina via HTTP' : 'Formulier naar HTTP');
    item.append(title, info);
    list.append(item);
  }
  url = URL.createObjectURL(
    new Blob([JSON.stringify({ format: 'helderdns-formulieren-1', rows })], { type: 'application/json' })
  );
  save.href = url;
}
clear.onclick = async () => {
  if (confirm('Alle lokale meldingen wissen?')) {
    await chrome.storage.local.remove('rows');
    render();
  }
};
render();
