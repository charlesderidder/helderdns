'use strict';
const api = globalThis.browser || globalThis.chrome;
const $ = (s) => document.querySelector(s);
const message = (text, bad = false) => { $('#message').textContent = text; $('#message').style.color = bad ? '#a1291c' : '#536476'; };
const keyForHost = (host) => 'ad-' + host.replace(/[^a-z0-9]+/g, '-').replace(/^-|-$/g, '');
let config = {}, activeTab = null, activeHost = '', reportURL = '';
function baseURL(value) {
  const u = new URL(value);
  if (u.protocol !== 'https:' || u.username || u.password || u.search || u.hash || (u.pathname !== '/' && u.pathname !== '')) throw Error('Gebruik de HTTPS-dashboardbasis, bijvoorbeeld https://192.168.178.10:8443');
  return u.origin;
}
async function apiCall(path, body) {
  if (!config.server || !config.token) throw Error('Stel eerst server en extensietoken in.');
  const root = baseURL(config.server);
  const allowed = await api.permissions.contains({ origins: [root + '/*'] });
  if (!allowed) throw Error('De extensie mist toestemming voor deze HelderDNS-server. Open Instellen en sla de verbinding opnieuw op.');
  const options = { method: body === undefined ? 'GET' : 'POST', credentials: 'omit', cache: 'no-store', headers: { Authorization: 'Bearer ' + config.token } };
  if (body !== undefined) {
    options.headers['Content-Type'] = 'application/json';
    options.headers['X-HelderDNS'] = '1';
    options.body = JSON.stringify(body);
  }
  let response;
  try { response = await fetch(root + '/api/' + path, options); }
  catch { throw Error('Geen verbinding. Open eerst het HTTPS-dashboard en accepteer/controleer het certificaat.'); }
  const data = await response.json().catch(() => null);
  if (!response.ok || data === null) throw Error(data?.error || `HelderDNS antwoordde met HTTP ${response.status}.`);
  return data;
}
function pagePatterns(host) { return [`*://${host}/*`]; }
async function setAdFilter(host, enabled) {
  if (!host || !activeTab?.id) throw Error('Advertentiefilter is alleen beschikbaar op een gewone website.');
  const patterns = pagePatterns(host);
  if (enabled) {
    const granted = await api.permissions.request({ origins: patterns });
    if (!granted) throw Error('Browsermachtiging voor deze site is geweigerd.');
    const scriptId = keyForHost(host);
    try {
      const existing = await api.scripting.getRegisteredContentScripts({ ids: [scriptId] });
      if (!existing.length) await api.scripting.registerContentScripts([{ id: scriptId, matches: patterns, js: ['adblock.js'], runAt: 'document_idle', persistAcrossSessions: true }]);
    } catch (err) {
      try { await api.scripting.executeScript({ target: { tabId: activeTab.id }, files: ['adblock.js'] }); }
      catch { throw Error('Deze browser ondersteunt het sitefilter niet op dit tabblad.'); }
    }
    const { adSites = [] } = await api.storage.local.get('adSites');
    if (!adSites.includes(host)) await api.storage.local.set({ adSites: [...adSites, host] });
    await api.scripting.executeScript({ target: { tabId: activeTab.id }, files: ['adblock.js'] });
  } else {
    const scriptId = keyForHost(host);
    try { await api.scripting.unregisterContentScripts({ ids: [scriptId] }); } catch {}
    const { adSites = [] } = await api.storage.local.get('adSites');
    await api.storage.local.set({ adSites: adSites.filter((x) => x !== host) });
    const tabs = await api.tabs.query({});
    for (const tab of tabs) {
      if (!tab.id) continue;
      try { await api.tabs.sendMessage(tab.id, { type: 'helderdns-disable-ad-filter', host }); } catch {}
    }
  }
}
async function render() {
  const stored = await api.storage.local.get(['server', 'token', 'adSites', 'rows']);
  config = { server: stored.server || '', token: stored.token || '' };
  const tabs = await api.tabs.query({ active: true, currentWindow: true });
  activeTab = tabs[0] || null;
  try {
    const page = new URL(activeTab?.url || '');
    if (page.protocol === 'http:' || page.protocol === 'https:') activeHost = page.hostname.toLowerCase();
  } catch { activeHost = ''; }
  $('#domain').value = activeHost;
  $('#domain').disabled = !activeHost;
  $('#blockSite').disabled = $('#allowSite').disabled = !activeHost;
  $('#adToggle').disabled = !activeHost;
  $('#dashboard').href = config.server ? baseURL(config.server) : '#';
  $('#openOptions').onclick = (e) => { e.preventDefault(); api.runtime.openOptionsPage(); };
  const ads = stored.adSites || [];
  $('#adToggle').checked = activeHost ? ads.includes(activeHost) : false;
  const rows = stored.rows || [];
  const list = $('#reportRows');
  list.replaceChildren();
  if (!rows.length) list.innerHTML = '<li>Nog geen meldingen.</li>';
  for (const row of rows.slice(-30).reverse()) {
    const li = document.createElement('li');
    li.textContent = `${row.host} · ${row.day} · ${row.issue === 'http-page' ? 'HTTP-pagina' : 'formulier naar HTTP'}`;
    list.append(li);
  }
  $('#saveReport').hidden = $('#clearReport').hidden = !rows.length;
  if (reportURL) URL.revokeObjectURL(reportURL);
  if (rows.length) {
    reportURL = URL.createObjectURL(new Blob([JSON.stringify({ format: 'helderdns-formulieren-1', rows })], { type: 'application/json' }));
    $('#saveReport').href = reportURL;
  }
  if (!config.server || !config.token) {
    $('#connection').className = 'state warn';
    $('#connection').textContent = 'Nog niet verbonden. Stel het HTTPS-dashboard en een extensietoken in.';
    return;
  }
  try {
    const state = await apiCall('extension/state');
    $('#dashboard').href = baseURL(config.server);
    const paused = state.pausedUntil > state.now;
    $('#connection').className = 'state good';
    $('#connection').textContent = `Verbonden met HelderDNS v${state.version} · ${paused ? 'bescherming gepauzeerd' : 'bescherming actief'}`;
    $('#pause').textContent = paused ? 'Bescherming hervatten' : 'Bescherming 30 min pauzeren';
    if (activeHost) {
      try {
        const check = await apiCall('extension/check?' + new URLSearchParams({ domain: activeHost }));
        $('#connection').textContent += check.action === 'block' ? ` · ${check.reason}` : '';
      } catch {}
    }
  } catch (err) {
    $('#connection').className = 'state warn';
    $('#connection').textContent = err.message;
  }
}
$('#blockSite').onclick = async () => {
  try {
    await apiCall('rule', { domain: $('#domain').value.trim(), action: 'block', sub: true, client: '' });
    message('Domeinregel opgeslagen: A, AAAA en HTTPS/SVCB vallen er allemaal onder. Wis client-IP voor netwerkbreed effect.');
  } catch (err) { message(err.message, true); }
};
$('#allowSite').onclick = async () => {
  try {
    await apiCall('rule', { domain: $('#domain').value.trim(), action: 'allow', sub: true, client: '' });
    message('Toestaan-regel opgeslagen. Een expliciete handmatige blokkeerregel blijft leidend.');
  } catch (err) { message(err.message, true); }
};
$('#adToggle').onchange = async (event) => {
  try { await setAdFilter(activeHost, event.target.checked); message(event.target.checked ? 'Advertentie-elementfilter voor deze host staat aan.' : 'Advertentie-elementfilter uitgezet.'); }
  catch (err) { event.target.checked = !event.target.checked; message(err.message, true); }
};
$('#pause').onclick = async () => {
  try {
    const state = await apiCall('extension/state');
    const paused = state.pausedUntil > state.now;
    await apiCall('pause', { minutes: paused ? 0 : 30 });
    message(paused ? 'HelderDNS-bescherming hervat.' : 'HelderDNS-filter 30 minuten gepauzeerd.');
    await render();
  } catch (err) { message(err.message, true); }
};
$('#refresh').onclick = async () => {
  try { await apiCall('refresh', {}); message('Blokkeerlijsten worden bijgewerkt.'); }
  catch (err) { message(err.message, true); }
};
$('#clearReport').onclick = async () => {
  if (!confirm('Alle lokale Formulierwacht-meldingen wissen?')) return;
  await api.storage.local.remove('rows');
  await render();
};
$('#domain').addEventListener('keydown', (e) => { if (e.key === 'Enter') $('#blockSite').click(); });
render().catch((err) => message(err.message, true));
