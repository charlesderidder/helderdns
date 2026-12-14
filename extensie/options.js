'use strict';
const api = globalThis.browser || globalThis.chrome;
const $ = (s) => document.querySelector(s);
let existing = {};
function normalizeServer(value) {
  const u = new URL(value.trim());
  if (u.protocol !== 'https:' || u.username || u.password || u.search || u.hash || (u.pathname !== '/' && u.pathname !== '')) throw Error('Voer alleen de HTTPS-dashboardbasis in, bijvoorbeeld https://192.168.178.10:8443');
  return u.origin;
}
async function load() {
  existing = await api.storage.local.get(['server', 'token']);
  $('#server').value = existing.server || '';
  $('#token').value = existing.token || '';
  if (existing.server) $('#dashboard').href = existing.server;
}
$('#server').addEventListener('input', () => {
  try { $('#dashboard').href = normalizeServer($('#server').value); } catch { $('#dashboard').href = '#'; }
});
$('#settings').addEventListener('submit', async (event) => {
  event.preventDefault();
  const button = $('button[type=submit]');
  const status = $('#status');
  button.disabled = true;
  status.className = '';
  status.textContent = 'Verbinding controleren…';
  try {
    const server = normalizeServer($('#server').value);
    const token = $('#token').value.trim();
    if (!token.startsWith('hdns_') || token.length < 32) throw Error('Dit lijkt geen HelderDNS-extensietoken. Maak er een aan vanuit Instellingen.');
    const granted = await api.permissions.request({ origins: [server + '/*'] });
    if (!granted) throw Error('Browsertoegang tot de opgegeven HelderDNS-server is niet verleend.');
    let response;
    try {
      response = await fetch(server + '/api/extension/state', { method: 'GET', credentials: 'omit', cache: 'no-store', headers: { Authorization: 'Bearer ' + token } });
    } catch { throw Error('HTTPS-verbinding mislukt. Open eerst het dashboard, controleer de certificaatvingerafdruk en probeer opnieuw.'); }
    const state = await response.json().catch(() => null);
    if (!response.ok || !state) throw Error(state?.error || `HelderDNS antwoordde met HTTP ${response.status}.`);
    await api.storage.local.set({ server, token });
    $('#dashboard').href = server;
    status.textContent = `Verbonden met HelderDNS v${state.version}. Token is lokaal opgeslagen.`;
  } catch (err) {
    status.className = 'warn';
    status.textContent = err.message;
  } finally { button.disabled = false; }
});
load().catch((err) => { $('#status').textContent = err.message; });
