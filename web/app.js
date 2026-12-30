'use strict';
// No external requests: assets, branding, charts and help all work on the LAN.
const $ = (sel, el = document) => el.querySelector(sel);
const $$ = (sel, el = document) => Array.from(el.querySelectorAll(sel));
const ic = (name, size = 18) =>
  `<svg class="ic" style="--sz:${size}px" viewBox="0 0 24 24" aria-hidden="true">${icons[name] || icons.info}</svg>`;
const esc = (s) =>
  String(s ?? '').replace(
    /[&<>"']/g,
    (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' })[c]
  );
const num = (n) => Number(n || 0).toLocaleString('nl-NL');
const dec = (n, d = 1) =>
  Number(n || 0).toLocaleString('nl-NL', { minimumFractionDigits: d, maximumFractionDigits: d });
const pct = (n, t) => (t ? (n * 100) / t : 0);
const when = (t, format) => new Date(t * 1000).toLocaleString('nl-NL', format);
const time = (t) => when(t, { hour: '2-digit', minute: '2-digit' });
const date = (t) => when(t, { day: 'numeric', month: 'short' });
const stamp = (t) => (t ? date(t) + ' · ' + time(t) : 'Nog niet bijgewerkt');
const shortTime = (t) => when(t, { hour: '2-digit', minute: '2-digit', second: '2-digit' });
const ago = (t) => {
  const seconds = Math.max(0, S.now - t);
  return seconds < 60
    ? 'Zojuist'
    : seconds < 3600
      ? Math.floor(seconds / 60) + ' min geleden'
      : seconds < 86400
        ? Math.floor(seconds / 3600) + ' uur geleden'
        : stamp(t);
};
const pages = {
  overzicht: ['Overzicht', 'layout-dashboard'],
  logboek: ['DNS-logboek', 'list'],
  apparaten: ['Apparaten', 'monitor-smartphone'],
  domeinen: ['Domeinen', 'globe'],
  veiligheid: ['Veiligheid', 'shield-alert'],
  regels: ['Filterregels', 'list-filter'],
  beleid: ['Profielen & schema’s', 'calendar-days'],
  lijsten: ['Blokkeerlijsten', 'list-checks'],
  lokaal: ['Lokale DNS', 'network'],
  updates: ['Updates', 'download'],
  instellingen: ['Instellingen', 'settings'],
};
const ranges = {
  '1h': 'Laatste uur',
  '24h': 'Laatste 24 uur',
  '7d': 'Laatste 7 dagen',
  '30d': 'Laatste 30 dagen',
};
const statusText = {
  forwarded: 'Doorgestuurd',
  cached: 'Uit cache',
  blocked: 'Geblokkeerd',
  local: 'Lokaal',
  error: 'Fout',
};
const statusTones = {
  forwarded: 'green',
  cached: 'blue',
  blocked: 'red',
  local: 'violet',
  error: 'yellow',
};
const kinds = {
  monitor: 'Computer',
  laptop: 'Laptop',
  smartphone: 'Telefoon',
  tablet: 'Tablet',
  tv: 'Tv of mediaspeler',
  router: 'Router',
  server: 'Server',
  speaker: 'Luidspreker',
  watch: 'Horloge',
  'gamepad-2': 'Spelcomputer',
};
const providers = {
  quad9: 'Quad9 · 9.9.9.9',
  'quad9-tls': 'Quad9 · DNS-over-TLS',
  cloudflare: 'Cloudflare · 1.1.1.1',
  'cloudflare-tls': 'Cloudflare · DNS-over-TLS',
  custom: 'Eigen DNS-server · poort 53',
};
const pageFromURL = () =>
  Object.hasOwn(pages, location.hash.slice(1)) ? location.hash.slice(1) : 'overzicht';
const newFilter = () => ({ q: '', client: '', domain: '', type: '', status: '', page: 1 });
let localRecordSort = 'ip';
let page = pageFromURL(),
  f = newFilter(),
  period = '24h',
  tab = '',
  auto = true;
let S,
  loaded = false,
  cycle = 0,
  pending = false,
  report = null,
  lastEvents = [],
  clientChoices = [],
  refreshTimer,
  toastTimer,
  searchTimer,
  insidePlot = false;
let showAllowed = true,
  showBlocked = true;
const dialog = $('#modal');
document.addEventListener('load', (event) => {
  if (event.target instanceof HTMLImageElement && event.target.classList.contains('faviconImage')) event.target.classList.add('loaded');
}, true);
document.addEventListener('error', (event) => {
  if (event.target instanceof HTMLImageElement && event.target.classList.contains('faviconImage')) event.target.remove();
}, true);
dialog.addEventListener('close', () => {
  const secret = $('#extensionTokenSecret', dialog);
  if (secret) secret.value = '';
});
const profile = (ip) => S.config.clients[ip] || {};
const displayName = (ip) => profile(ip).name || ip;
const paused = () => S.config.pausedUntil > S.now;
const overview = () => page === 'overzicht';
const reportsTab = () => page === 'veiligheid' && tab === 'forms';
const detail = () => (page === 'apparaten' && f.client) || (page === 'domeinen' && f.domain);
const checked = (x) => (x ? ' checked' : '');
const selected = (x) => (x ? ' selected' : '');
const disabled = (x) => (x ? ' disabled' : '');
const opts = (o, active) =>
  Object.entries(o)
    .map(
      ([value, label]) =>
        `<option value="${esc(value)}"${selected(active === value)}>${esc(label)}</option>`
    )
    .join('');
const iconBtn = (action, icon, title, extra = '', cls = 'bare', size = 17) =>
  `<button type="button" class="${cls}" title="${esc(title)}" aria-label="${esc(title)}" data-action="${action}" ${extra}>${ic(icon, size)}</button>`;
const btn = (action, icon, text, cls = '', extra = '') =>
  `<button type="button" class="btn ${cls}" data-action="${action}" ${extra}>${icon ? ic(icon, 17) : ''}${esc(text)}</button>`;
const textLink = (action, text, extra = '', icon = 'arrow-right') =>
  `<button class="textLink" type="button" data-action="${action}" ${extra}>${esc(text)}${icon ? ic(icon, 15) : ''}</button>`;
const navLink = (to, text, extra = '') => textLink('nav', text, `data-to="${to}" ${extra}`);
const status = (s) =>
  `<span class="status ${statusTones[s] || 'gray'}"><i class="dot"></i>${esc(statusText[s] || s)}</span>`;
const chip = (s, tone = 'gray') => `<span class="pill ${tone}">${esc(s)}</span>`;
const notice = (text, tone = '') =>
  `<div class="notice ${tone}">${ic(tone === 'warn' ? 'triangle-alert' : tone === 'good' ? 'circle-check' : 'info', 18)}<div class="grow">${text}</div></div>`;
const pair = (label, value) => `<div class="infoRow"><span>${esc(label)}</span><b>${value}</b></div>`;
const empty = (title, body = '', icon = 'inbox', action = '') =>
  `<section class="empty"><span class="circle">${ic(icon === 'inbox' ? 'file-search' : icon, 23)}</span><h3>${esc(title)}</h3>${body ? `<p>${esc(body)}</p>` : ''}${action}</section>`;
const titleRow = (title, action = '', icon = '') =>
  `<div class="panelHead"><h2>${icon ? ic(icon, 19) : ''}${esc(title)}</h2>${action}</div>`;
const deviceIcon = (ip) => `<span class="deviceIcon">${ic(profile(ip).kind || 'monitor', 18)}</span>`;
function faviconFallback(domain) {
  const parts = domain.toLowerCase().split('.');
  let brand = parts.at(-2) || '';
  const alias = { icloud: 'apple', ytimg: 'youtube', gstatic: 'google', googleapis: 'google', whatsapp: 'whatsapp', mozilla: 'firefox' };
  if (Object.hasOwn(alias, brand)) brand = alias[brand];
  if (brand === 'microsoft' || brand === 'windowsupdate') return '<svg viewBox="0 0 18 18" aria-hidden="true"><path fill="#F25022" d="M0 0h8.5v8.5H0z"/><path fill="#7FBA00" d="M9.5 0H18v8.5H9.5z"/><path fill="#00A4EF" d="M0 9.5h8.5V18H0z"/><path fill="#FFB900" d="M9.5 9.5H18V18H9.5z"/></svg>';
  if (Object.hasOwn(brands, brand)) {
    const [color, path] = brands[brand];
    return `<svg viewBox="0 0 24 24" aria-hidden="true"><path fill="#${brand === 'apple' ? '273141' : color}" d="${path}"/></svg>`;
  }
  return ic('globe', 16);
}
function favicon(domain) {
  const host = String(domain).toLowerCase();
  const fallback = faviconFallback(host);
  if (!/^[a-z0-9.-]{1,253}$/.test(host) || host.startsWith('.') || host.endsWith('.') || host.includes('..'))
    return `<span class="favicon">${fallback}</span>`;
  const src = `https://${host}/favicon.ico`;
  return `<span class="favicon faviconRemote" title="Poging: https://${esc(host)}/favicon.ico"><span class="faviconFallback">${fallback}</span><img class="faviconImage" src="${esc(src)}" alt="" loading="lazy" decoding="async" referrerpolicy="no-referrer"></span>`;
}
function deviceLink(ip, showIP = true) {
  return `<button type="button" class="cellBtn" data-action="device" data-key="${esc(ip)}" title="${esc(ip)}">${deviceIcon(ip)}<span class="truncate">${esc(displayName(ip))}${showIP && profile(ip).name ? `<small>${esc(ip)}</small>` : ''}</span></button>`;
}
function domainLink(domain) {
  return `<button type="button" class="cellBtn" data-action="domain" data-key="${esc(domain)}" title="${esc(domain)}">${favicon(domain)}<span class="truncate">${esc(domain)}</span></button>`;
}
function toast(text, error = false) {
  const t = $('#toast');
  clearTimeout(toastTimer);
  t.className = error ? 'error' : '';
  t.innerHTML = ic(error ? 'circle-alert' : 'circle-check', 19) + esc(text);
  t.hidden = false;
  toastTimer = setTimeout(() => (t.hidden = true), 3700);
}
function showLogin() {
  ++cycle;
  loaded = false;
  S = null;
  report = null;
  lastEvents = [];
  clientChoices = [];
  f = newFilter();
  if (dialog.open) dialog.close();
  document.body.classList.remove('menuOpen');
  $('#app').hidden = true;
  $('#loading').hidden = true;
  $('#content').replaceChildren();
  $('#login').hidden = false;
  $('#loginForm').reset();
  $('#loginUsername').value = 'beheerder';
  $('#loginPassword').type = 'password';
  $('[data-action="eye"]').innerHTML = ic('eye', 18);
  $('#loginPassword').focus();
}
async function request(path, body) {
  const options =
    body === undefined
      ? {}
      : {
          method: 'POST',
          headers: { 'Content-Type': 'application/json', 'X-HelderDNS': '1' },
          body: JSON.stringify(body),
        };
  let res;
  try {
    res = await fetch('/api/' + path, options);
  } catch {
    throw new Error('Geen verbinding met HelderDNS.', { cause: 'offline' });
  }
  if (res.status === 401 && path !== 'login') {
    showLogin();
    throw Error('Log opnieuw in.');
  }
  const data = await res.json().catch(() => null);
  if (!res.ok || data === null) throw Error(data?.error || 'Onverwacht antwoord van de server.');
  return data;
}
function params(fields = {}) {
  const p = new URLSearchParams({ window: period });
  for (const [k, v] of Object.entries(fields)) {
    if (v !== '' && v != null) p.set(k, v);
  }
  return p.toString();
}
const get = (path, fields) => request(path + '?' + params(fields));
async function commit(path, body, text) {
  await request(path, body);
  if (dialog.open) dialog.close();
  toast(text);
  await load();
}
$('#loginForm').addEventListener('submit', async (e) => {
  e.preventDefault();
  const b = $('button[type="submit"]', e.target);
  b.disabled = true;
  $('#loginError').textContent = '';
  try {
    await request('login', {
      username: $('#loginUsername').value,
      password: $('#loginPassword').value,
      code: $('#loginCode').value,
    });
    e.target.reset();
    await load();
  } catch (err) {
    $('#loginError').textContent = err.message;
  } finally {
    b.disabled = false;
  }
});
function nav(to, filters = {}, push = true, mode = '') {
  if (!Object.hasOwn(pages, to)) return;
  if (dialog.open) dialog.close();
  document.body.classList.remove('menuOpen');
  page = to;
  tab = mode;
  f = { ...newFilter(), ...filters };
  if (push) history.pushState({ page, filters, tab }, '', '#' + page);
  window.scrollTo(0, 0);
  load();
}
window.addEventListener('popstate', (e) =>
  nav(pageFromURL(), e.state?.filters || {}, false, e.state?.tab || '')
);
function sidebar() {
  $('#nav').innerHTML = Object.entries(pages)
    .map(([k, [text, icon]]) => {
      const update = k === 'updates' && availableUpdate();
      const hint = update ? `HelderDNS ${esc(update)} kan worden gedownload.` : '';
      const section = k === 'overzicht' ? 'Inzicht' : k === 'regels' ? 'Beheer' : '';
      return (
        (section ? `<div class="navTitle">${section.toUpperCase()}</div>` : '') +
        `<a href="#${k}" class="navlink${k === page ? ' active' : ''}" data-action="nav" data-to="${k}" ${hint ? `title="${hint}" aria-label="Updates. ${hint}"` : ''} ${k === page ? 'aria-current="page"' : ''}>${ic(icon, 19)}${text}${update ? '<span class="updateDot" aria-hidden="true"></span>' : ''}</a>`
      );
    })
    .join('');
  const off = paused();
  $('#sideBottom').innerHTML =
    `<div class="protect ${off ? 'paused' : ''}"><div class="flex">${ic(off ? 'shield-off' : 'shield-check', 20)}${off ? 'Pauze tot ' + time(S.config.pausedUntil) : 'Bescherming actief'}</div>
    ${S.user?.role === 'viewer' && !S.demo ? '' : btn(off ? 'resume' : 'pause', off ? 'play' : 'pause', off ? 'Hervatten' : 'Pauzeren', 'compact')}</div>
    <div class="account flex"><span class="circle">${ic(S.demo ? 'database' : 'user-round', 17)}</span><div class="grow"><b>${S.demo ? 'Demomodus' : esc(S.user.username)}</b><small>${S.demo ? 'HelderDNS' : S.user.role === 'admin' ? 'Beheerder' : 'Alleen-lezen'} · v${esc(S.version)}</small></div>
      ${S.demo ? iconBtn('about', 'info', 'Over deze demo') : iconBtn('logout', 'log-out', 'Uitloggen')}</div>`;
  $('#compactStatus').innerHTML =
    S.user?.role === 'viewer' && !S.demo
      ? ''
      : iconBtn(
          off ? 'resume' : 'pause',
          off ? 'shield-off' : 'shield-check',
          off ? 'Filter hervatten' : 'Bescherming actief · pauzeren',
          '',
          off ? 'bare dangerText' : 'bare greenText',
          21
        );
  $('[data-action="menu"]').innerHTML = ic('menu', 20);
  $('.sidebar [data-action="close-menu"]').innerHTML = ic('x');
}
function header() {
  const showRange =
    ['overzicht', 'apparaten', 'domeinen', 'logboek', 'veiligheid'].includes(page) && !reportsTab();
  const heading = detail() ? (page === 'apparaten' ? displayName(f.client) : f.domain) : pages[page][0];
  const label =
    overview() || (page === 'logboek' && f.page === 1)
      ? `<button title="${auto ? 'Automatisch vernieuwen pauzeren' : 'Automatisch vernieuwen aanzetten'}" class="live ${auto ? '' : 'off'}" data-action="live">${auto ? (S.demo ? 'Live demo' : 'Live') : 'Stilgezet'}</button>`
      : '';
  let actions = '';
  if (showRange)
    actions =
      iconBtn('refresh', 'refresh-cw', 'Nu vernieuwen', '', 'iconBtn', 16) +
      `<label class="period">${ic('calendar-days', 16)}<select id="range" aria-label="Periode">${opts(ranges, period)}</select>${ic('chevron-down', 15)}</label>`;
  if (overview() || page === 'domeinen')
    actions += btn('block', 'plus', 'Domeinen blokkeren', 'primary', `data-key="${esc(f.domain)}"`);
  if (page === 'logboek')
    actions += `<a class="btn" href="/api/log.csv?${esc(params(f))}" title="Tot 20.000 laatste resultaten" download>${ic('download', 16)}CSV</a>`;
  if (page === 'apparaten')
    actions += detail()
      ? btn('edit-client', 'pencil', 'Bewerken', '', `data-key="${esc(f.client)}"`)
      : ((S.user?.role === 'admin' && !S.demo) ? btn('scan-network', 'radar', 'Netwerk scannen', 'primary') : '') + btn('edit-client', 'plus', 'Apparaat benoemen');
  if (page === 'regels')
    actions =
      btn('check', 'scan-search', 'Domein testen') + btn('rule', 'plus', 'Regel toevoegen', 'primary');
  if (page === 'lijsten')
    actions =
      btn(
        'update-lists',
        'refresh-cw',
        S.updating ? 'Bijwerken…' : 'Bijwerken',
        S.updating ? 'spinning' : '',
        disabled(S.updating)
      ) + btn('add-list', 'plus', 'Lijst toevoegen', 'primary');
  if (page === 'lokaal') actions = btn('record', 'plus', 'Record toevoegen', 'primary');
  if (page === 'instellingen' && !S.demo) actions = btn('logout', 'log-out', 'Uitloggen');
  if (!S.demo && S.user?.role === 'viewer') {
    actions = showRange
      ? iconBtn('refresh', 'refresh-cw', 'Nu vernieuwen', '', 'iconBtn', 16) +
        `<label class="period">${ic('calendar-days', 16)}<select id="range" aria-label="Periode">${opts(ranges, period)}</select>${ic('chevron-down', 15)}</label>`
      : '';
    if (page === 'logboek')
      actions += `<a class="btn" href="/api/log.csv?${esc(params(f))}" title="Tot 20.000 laatste resultaten" download>${ic('download', 16)}CSV</a>`;
    if (page === 'instellingen') actions = btn('logout', 'log-out', 'Uitloggen');
  }
  document.title = pages[page][0] + ' · HelderDNS';
  $('#top').innerHTML =
    `<div class="headTitle ${detail() ? 'detail' : ''}">${detail() ? iconBtn('back', 'arrow-left', 'Terug naar ' + pages[page][0].toLowerCase()) : ''}<h1>${esc(heading)}</h1>${label}</div><div class="actions">${actions}</div>`;
}
function notices() {
  const cfg = S.config;
  const items = [];
  if (paused())
    items.push(
      notice(
        'Filter gepauzeerd tot ' +
          time(cfg.pausedUntil) +
          '. DNS blijft beschikbaar. ' +
          textLink('resume', 'Nu hervatten', '', ''),
        'warn'
      )
    );
  if (
    !cfg.settings.days &&
    ['overzicht', 'logboek', 'apparaten', 'domeinen', 'veiligheid'].includes(page) &&
    !reportsTab()
  )
    items.push(
      notice(
        'Het DNS-logboek staat uit. Er worden geen statistieken bewaard. ' +
          navLink('instellingen', 'Instellingen')
      )
    );
  if (S.dropped)
    items.push(
      notice(
        `${num(S.dropped)} verzoeken zijn niet opgeslagen. Controleer de vrije schijfruimte en het servicelogboek.`,
        'warn'
      )
    );
  if (overview()) {
    if (cfg.lists.some((l) => l.enabled && l.error))
      items.push(
        notice(
          'Niet alle blokkeerlijsten zijn bijgewerkt. ' + navLink('lijsten', 'Controleer de lijsten'),
          'warn'
        )
      );
    else if (!cfg.lists.some((l) => l.enabled && l.count))
      items.push(
        notice(
          S.updating
            ? 'De eerste blokkeerlijsten worden opgehaald.'
            : 'Er is geen actieve blokkeerlijst. Handmatige regels werken wel. ' +
                navLink('lijsten', 'Lijsten beheren')
        )
      );
  }
  $('#notices').innerHTML = items.join('');
}
// Smooth lines interpolate measured samples. No telemetry or chart CDN.
function curve(data, w, h, max, min = 0) {
  const step = w / Math.max(1, data.length - 1);
  const points = data.map((v, i) => [i * step, h - ((v - min) * h) / Math.max(0.001, max - min)]);
  let out = 'M0 ' + points[0][1].toFixed(2);
  for (let i = 1; i < points.length; i++) {
    const [a, b] = points[i - 1],
      [x, y] = points[i];
    const slope = (j) => {
      if (!points[j - 1] || !points[j + 1]) return 0;
      const left = points[j][1] - points[j - 1][1],
        right = points[j + 1][1] - points[j][1];
      return left * right <= 0 ? 0 : (2 * left * right) / (left + right);
    };
    out += ` C${(a + step / 3).toFixed(2)} ${(b + slope(i - 1) / 3).toFixed(2)},${(x - step / 3).toFixed(2)} ${(y - slope(i) / 3).toFixed(2)},${x.toFixed(2)} ${y.toFixed(2)}`;
  }
  return out;
}
function lineArt(data, w, h, hi, lo, key, color, weight = 2.5, alpha = 0.22) {
  const path = curve(data, w, h, hi, lo);
  return `<defs><linearGradient id="${key}" x1="0" y1="0" x2="0" y2="1"><stop offset="0%" stop-color="${color}" stop-opacity="${alpha}"/><stop offset="100%" stop-color="${color}" stop-opacity=".015"/></linearGradient></defs><path d="${path} L${w} ${h} L0 ${h}Z" stroke="none" fill="url(#${key})"/><path d="${path}" stroke="${color}" fill="none" stroke-width="${weight}"/>`;
}
function metric(title, icon, tone, value, values) {
  const points = values.slice(-24),
    max = Math.max(...points),
    min = Math.min(...points),
    span = Math.max(1, max - min);
  return `<section class="panel metric ${tone}"><div class="metricLabel"><span class="circle">${ic(icon, 19)}</span>${title}</div><div class="metricLine"><span class="metricNum">${value}</span>
    <svg class="spark" aria-hidden="true" viewBox="0 0 110 40" preserveAspectRatio="none">${lineArt(points, 110, 40, max + 0.12 * span, min - 0.18 * span, 'spark-' + tone, 'var(--color)', 1.85, 0.23)}</svg></div></section>`;
}
function metrics(a) {
  const s = a.summary;
  return `<div class="metrics">${metric(
    'DNS-verzoeken',
    'activity',
    'green',
    num(s.n),
    a.bins.map((b) => b.n)
  )}${metric(
    'Geblokkeerd',
    'shield-ban',
    'red',
    num(s.blocked),
    a.bins.map((b) => b.blocked)
  )}${metric(
    'Blokkeerpercentage',
    'percent',
    'violet',
    dec(pct(s.blocked, s.n)) + '%',
    a.bins.map((b) => pct(b.blocked, b.n))
  )}${metric(
    'Actieve apparaten',
    'monitor-smartphone',
    'blue',
    num(s.clients),
    a.bins.map((b) => b.clients)
  )}</div>`;
}
function mini(icon, tone, title, number) {
  return `<section class="panel miniMetric ${tone}"><span class="circle">${ic(icon, 21)}</span><div class="grow"><small>${esc(title)}</small><b>${esc(number)}</b></div></section>`;
}
let plotData;
function chart(a) {
  const allowed = a.bins.map((b) => b.n - b.blocked - b.errors),
    blocks = a.bins.map((b) => b.blocked);
  const peak = Math.max(...(showAllowed ? allowed : [0]), ...(showBlocked ? blocks : [0]), 4);
  const power = 10 ** Math.floor(Math.log10(peak / 4)),
    unit = [1, 1.25, 1.5, 2, 2.5, 3, 4, 5, 6, 7.5, 8, 10].find((x) => x * power * 4 >= peak);
  const max = Math.ceil(unit * power) * 4;
  const axis = Array.from(
    { length: 5 },
    (_, i) => `<div class="yTick" style="bottom:${25 * i}%"><span>${num((max * i) / 4)}</span></div>`
  ).join('');
  const span = a.end - a.start;
  const format = (t) => (['7d', '30d'].includes(period) ? date(t) : time(t));
  const ticks = innerWidth < 550 ? 4 : 6;
  const labels = Array.from(
    { length: ticks + 1 },
    (_, i) => `<span>${format(a.start + (span * i) / ticks)}</span>`
  ).join('');
  const legend = (tone, text, on, key) =>
    `<button class="${tone}${on ? '' : ' dim'}" aria-pressed="${on}" title="Reeks tonen of verbergen" data-action="series" data-key="${key}"><span class="dot"></span>${text}</button>`;
  const head = titleRow(
    'DNS-activiteit',
    `<div class="legend">${legend('green', 'Toegestaan', showAllowed, 'allowed')}${legend('red', 'Geblokkeerd', showBlocked, 'blocked')}</div>`
  );
  plotData = { a, max, allowed, blocks };
  return `<section class="panel chartPanel">${head}<div class="chartWrap"><div class="yAxis">${axis}</div><div class="xAxis">${labels}</div>
    <div class="chartSurface" tabindex="0" role="img" aria-label="DNS-activiteit: ${num(a.summary.n - a.summary.blocked - a.summary.errors)} toegestaan en ${num(a.summary.blocked)} geblokkeerd. Gebruik de pijltjestoetsen voor tijdvakken.">
      <svg aria-hidden="true" viewBox="0 0 740 230" preserveAspectRatio="none">${showAllowed ? lineArt(allowed, 740, 230, max, 0, 'allowed', '#0bb589', 2.5, 0.24) : ''}${showBlocked ? lineArt(blocks, 740, 230, max, 0, 'blocked', '#ff7574', 2.25, 0.24) : ''}</svg>
      <div class="cross" hidden></div><div class="plotTip" aria-live="polite" hidden></div>
    </div></div></section>`;
}
function bindPlot() {
  const surface = $('.chartSurface');
  if (!surface) return;
  const { a, max, allowed, blocks } = plotData,
    tip = $('.plotTip', surface),
    cross = $('.cross', surface);
  let point = 0;
  function show(i) {
    insidePlot = true;
    point = Math.min(a.bins.length - 1, Math.max(0, i));
    const left = point / (a.bins.length - 1),
      span = (a.end - a.start) / a.bins.length,
      start = a.start + span * point;
    cross.hidden = tip.hidden = false;
    cross.style.left = left * 100 + '%';
    const mark = (n, tone) => `<i class="${tone}" style="bottom:calc(${(n / max) * 100}% - 10px)"></i>`;
    cross.innerHTML =
      (showAllowed ? mark(allowed[point], 'green') : '') + (showBlocked ? mark(blocks[point], 'red') : '');
    const row = (label, value, tone) =>
      `<div class="line"><span class="flex ${tone}"><i class="dot"></i>${label}</span><b>${num(value)}</b></div>`;
    tip.innerHTML =
      `<small>${date(start)} · ${time(start)} – ${time(start + span)}</small>` +
      row('Toegestaan', allowed[point], 'green') +
      row('Geblokkeerd', blocks[point], 'red') +
      (a.bins[point].errors ? row('Fouten', a.bins[point].errors, 'yellow') : '');
    tip.style.left =
      Math.max(
        -10,
        Math.min(
          surface.clientWidth - tip.offsetWidth + 5,
          left * surface.clientWidth + (left > 0.52 ? -tip.offsetWidth - 12 : 12)
        )
      ) + 'px';
  }
  function hide() {
    insidePlot = false;
    tip.hidden = cross.hidden = true;
  }
  surface.onpointermove = (e) =>
    show(
      Math.round(
        ((e.clientX - surface.getBoundingClientRect().left) / surface.clientWidth) * (a.bins.length - 1)
      )
    );
  surface.onpointerleave = hide;
  surface.onblur = hide;
  surface.onkeydown = (e) => {
    if (['ArrowLeft', 'ArrowRight'].includes(e.key)) {
      e.preventDefault();
      show(point + (e.key === 'ArrowLeft' ? -1 : 1));
    } else if (e.key === 'Escape') hide();
  };
}
function donut(s) {
  const amounts = {
    forwarded: s.n - s.blocked - s.cached - s.local - s.errors,
    cached: s.cached,
    blocked: s.blocked,
    local: s.local,
    error: s.errors,
  };
  let offset = 0;
  const arcs = Object.entries(amounts)
    .map(([key, n]) => {
      if (!n) return '';
      const width = pct(n, s.n),
        gap = width === 100 ? 0 : Math.min(0.52, width / 2),
        angle = offset;
      offset += width;
      return `<circle class="${statusTones[key]}" stroke="var(--color)" cx="60" cy="60" r="51" pathLength="100" stroke-dasharray="${width - gap} ${100 - width + gap}" stroke-dashoffset="${-angle - gap / 2}"/>`;
    })
    .join('');
  const rows = Object.entries(amounts)
    .map(
      ([k, n]) =>
        `<button class="legendRow ${statusTones[k]}" data-action="status" data-key="${k}"><i class="dot"></i><span class="grow">${statusText[k]}</span><b class="num">${num(n)}</b><span class="percent num">${n && pct(n, s.n) < 0.05 ? '&lt;0,1' : dec(pct(n, s.n))}%</span></button>`
    )
    .join('');
  return `<section class="panel donutPanel">${titleRow('DNS-antwoorden')}<div class="donutBody"><div class="donut"><svg viewBox="0 0 120 120" stroke-width="16" fill="none" aria-hidden="true"><circle cx="60" cy="60" r="51" stroke="#f0f3f6"/>${arcs}</svg><div class="donutLabel"><b>${num(s.n)}</b><small>Verzoeken</small></div></div><div class="legendList">${rows}</div></div></section>`;
}
function ranking(rows, devices, blocked = false) {
  const name = blocked ? 'Meest geblokkeerd' : devices ? 'Actiefste apparaten' : 'Topdomeinen',
    to = devices ? 'apparaten' : 'domeinen';
  const body = rows.length
    ? rows
        .map(
          (g) =>
            `<button class="rank ${blocked ? 'red' : devices ? 'blue' : 'green'}" data-action="${devices ? 'device' : 'domain'}" data-key="${esc(g.key)}" title="${esc(g.key)} · ${num(g.n)} verzoeken, ${num(g.blocked)} geblokkeerd">${devices ? deviceIcon(g.key) : favicon(g.key)}<span class="grow"><span class="truncate">${esc(devices ? displayName(g.key) : g.key)}</span>${devices && profile(g.key).name ? `<small class="truncate">${esc(g.key)}</small>` : ''}</span><span class="bar"><span style="width:${Math.max(1, pct(g.n, rows[0].n))}%"></span></span><span class="num">${num(g.n)}</span><span class="chev">${ic('chevron-right', 15)}</span></button>`
        )
        .join('')
    : empty('Nog geen verzoeken', 'Kies een andere periode of controleer de DNS-instellingen.', 'activity');
  return `<section class="panel rankPanel">${titleRow(name, blocked ? textLink('blocked-domains', 'Alle blokkades') : navLink(to, 'Alle ' + to))}${body}</section>`;
}
function moreStats(a) {
  const labels = {
    A: 'IPv4-adres',
    AAAA: 'IPv6-adres',
    HTTPS: 'HTTPS-dienst',
    SRV: 'Dienst',
    MX: 'Mailserver',
    TXT: 'Tekstrecord',
    NS: 'Nameserver',
    CNAME: 'Alias',
    PTR: 'Omgekeerde lookup',
    DNSKEY: 'DNSSEC-sleutel',
  };
  const s = a.summary;
  if (!s.n) return '';
  const types = a.types
    .map(
      (r) =>
        `<button class="rank violet" data-action="querytype" data-key="${esc(r.key)}">${chip(r.key, 'violet')}<span class="grow truncate">${esc(labels[r.key] || 'DNS-record')}</span><span class="bar"><span style="width:${pct(r.n, s.n)}%"></span></span><span class="num">${num(r.n)}</span><span class="chev">${ic('chevron-right', 15)}</span></button>`
    )
    .join('');
  return `<div class="three">${mini('globe', 'blue', 'Unieke domeinen', num(s.domains))}${mini('clock', 'green', 'Gem. verwerkingstijd', dec(s.ms) + ' ms')}${mini('shield-alert', 'violet', 'Veiligheidsmeldingen', num(s.risk))}</div><div class="half">${ranking(a.blocked, false, true)}<section class="panel rankPanel">${titleRow('Verzoektypen', navLink('logboek', 'DNS-logboek'))}${types}</section></div>`;
}
// Tables and page content.
function table(headers, rows) {
  return `<div class="tableScroll"><table><thead><tr>${headers.map((h) => `<th ${h.startsWith('>') ? 'class="right"' : ''}>${esc(h.replace(/^>/, ''))}</th>`).join('')}</tr></thead><tbody>${rows}</tbody></table></div>`;
}
function pager(g) {
  const start = (g.page - 1) * g.size + 1;
  return `<div class="pager"><span>${g.rows.length ? `${num(start)}–${num(start + g.rows.length - 1)} van ` : ''}${num(g.total)} resultaten</span><div class="flex">${iconBtn('prev', 'chevron-left', 'Vorige pagina', disabled(g.page <= 1), 'iconBtn', 15)}<span class="num">${num(g.page)} / ${num(Math.max(1, Math.ceil(g.total / g.size)))}</span>${iconBtn('next', 'chevron-right', 'Volgende pagina', disabled(g.page * g.size >= g.total), 'iconBtn', 15)}</div></div>`;
}
function tabs(shown, items) {
  return `<div class="tabs">${Object.entries(items)
    .map(
      ([key, name]) =>
        `<button class="${key === shown ? 'active' : ''}" data-action="tab" data-key="${key}" aria-pressed="${key === shown}">${name}</button>`
    )
    .join('')}</div>`;
}
function filters(type) {
  const search = `<label class="inputIcon">${ic('search', 16)}<input type="search" maxlength="200" id="search" value="${esc(f.q)}" placeholder="${type === 'client' ? 'Zoek IP-adres…' : type === 'domain' ? 'Zoek domein…' : 'Zoek domein of IP-adres…'}" aria-label="Zoeken"></label>`;
  const select = (name, title, list) =>
    `<select aria-label="${title}" data-filter="${name}">${opts({ '': title, ...list }, f[name])}</select>`;
  const clients = Array.from(
    new Set([...clientChoices, ...Object.keys(S.config.clients), f.client].filter(Boolean))
  ).sort((x, y) => displayName(x).localeCompare(displayName(y), 'nl'));
  const names = Object.fromEntries(
    clients.map((ip) => [ip, profile(ip).name ? `${displayName(ip)} · ${ip}` : ip])
  );
  const client = select('client', 'Alle apparaten', names);
  const statusFilter = select('status', 'Alle statussen', {
    passed: 'Toegestaan',
    ...statusText,
    risk: 'Veiligheidslijst',
  });
  const qtype = select('type', 'Alle typen', {
    ...(f.type ? { [f.type]: f.type } : {}),
    A: 'A · IPv4',
    AAAA: 'AAAA · IPv6',
    HTTPS: 'HTTPS',
    TXT: 'TXT',
    MX: 'MX',
    PTR: 'PTR',
    SRV: 'SRV',
    NS: 'NS',
    CNAME: 'CNAME',
    DNSKEY: 'DNSKEY',
    SOA: 'SOA',
  });
  let more = '';
  if (type === 'log') more = client + statusFilter + qtype;
  else if (type === 'risk') more = client;
  else if (type === 'domain') more = (detail() ? '' : client) + statusFilter;
  else more = statusFilter;
  const scoped =
    f.domain && type === 'log'
      ? `<button class="btn compact" type="button" data-action="clear-domain">${esc(f.domain)} ${ic('x', 15)}</button>`
      : '';
  return `<div class="toolbar">${search}${more}${scoped}${f.q || f.status || f.type || ((f.client || f.domain) && !detail()) ? textLink('reset-filters', 'Wissen', '', 'x') : ''}</div>`;
}
function missing(type) {
  return empty(
    'Geen resultaten',
    'Er staan geen passende DNS-verzoeken in deze periode.',
    'file-search',
    type ? btn('reset-filters', 'rotate-ccw', 'Filters wissen', 'compact') : ''
  );
}
function eventTable(g, short = false, risk = false) {
  lastEvents = short ? g.rows.slice(0, 6) : g.rows;
  const rows = lastEvents
    .map(
      (e, i) =>
        `<tr><td class="nowrap"><button class="valueLink" data-action="event" data-index="${i}">${shortTime(e.at)}<small>${date(e.at)}</small></button></td><td>${domainLink(e.domain)}</td><td>${deviceLink(e.ip, false)}</td><td>${chip(e.type)}</td><td>${status(e.status)}</td>${short ? '' : `<td><span title="${esc(e.reason)}" class="host truncate muted smaller">${esc(e.reason)}</span><small>${esc(e.rcode)}</small></td>`}<td class="numeric right">${dec(e.us / 1000)} ms</td><td class="right nowrap">${iconBtn(e.status === 'blocked' ? 'allow' : 'block', e.status === 'blocked' ? 'shield-check' : 'ban', e.status === 'blocked' ? 'Domein toestaan' : 'Website blokkeren: A, AAAA en HTTPS', `data-key="${esc(e.domain)}"${e.status === 'blocked' ? ` data-ip="${esc(e.ip)}"` : ''}`, 'bare', 16)}${iconBtn('event', 'chevron-right', 'Verzoek bekijken', `data-index="${i}"`, 'bare tiny', 16)}</td></tr>`
    )
    .join('');
  const heading = short
    ? titleRow('Recente verzoeken', textLink('full-log', 'Volledig logboek'))
    : risk
      ? titleRow(
          'Door veiligheidslijsten geblokkeerd',
          chip(num(g.total) + ' verzoeken', g.total ? 'red' : 'gray')
        )
      : '';
  return `<section class="panel tablePanel events">${heading}${short ? '' : filters(risk ? 'risk' : 'log')}${rows ? table(['Tijd', 'Domein', 'Apparaat', 'Type', 'Status', ...(short ? [] : ['Bron / antwoord']), '>Duur', ''], rows) : risk ? empty('Geen meldingen in deze selectie', 'Dit zegt alleen iets over de ingeschakelde veiligheidslijsten.', 'shield-check') : missing(!short)}${short ? '' : `<small class="faviconPrivacyNote">Favicons worden rechtstreeks vanaf <code>https://domein/favicon.ico</code> opgehaald in deze browser. De website ziet daardoor het IP-adres van de browser; er wordt geen referrer meegestuurd. Door DNS geblokkeerde hosts of sites zonder dit bestand tonen het lokale fallback-icoon.</small>${pager(g)}`}</section>`;
}
function groupTable(g, by) {
  const devices = by === 'client';
  const rows = g.rows
    .map(
      (x) => `<tr>
    <td>${devices ? deviceLink(x.key) : domainLink(x.key)}</td>
    <td class="numeric right"><b>${num(x.n)}</b></td><td class="numeric right">${num(x.blocked)} <small>${dec(pct(x.blocked, x.n))}%</small></td>
    <td class="numeric right">${num(x.unique)}</td>
    <td>${devices ? (profile(x.key).bypass ? chip('Uitgezonderd', 'yellow') : chip('Standaard', 'gray')) : x.risk ? chip('Veiligheidslijst', 'red') : '–'}</td>
    <td class="muted" title="${esc(stamp(x.last))}">${ago(x.last)}</td>
    <td class="right">${iconBtn(devices ? 'edit-client' : 'block', devices ? 'pencil' : 'ban', devices ? 'Apparaat bewerken' : 'Domein blokkeren (alle DNS-typen)', `data-key="${esc(x.key)}" data-ip="${esc(f.client)}"`)}${iconBtn(devices ? 'device' : 'domain', 'chevron-right', 'Details', `data-key="${esc(x.key)}"`, 'bare tiny')}</td></tr>`
    )
    .join('');
  const head = titleRow(
    devices ? 'Apparaten' : 'Opgevraagde domeinen',
    chip(num(g.total) + ' ' + (devices ? 'IP-adressen' : 'domeinnamen'))
  );
  return `<section class="panel tablePanel groups ${devices ? 'byClient' : 'byDomain'}">${head}${filters(by)}${rows ? table([devices ? 'Apparaat / IP-adres' : 'Domein', '>Verzoeken', '>Geblokkeerd', devices ? '>Domeinen' : '>Apparaten', devices ? 'Filter' : 'Veiligheid', 'Laatst gezien', ''], rows) : missing(true)}${pager(g)}</section>`;
}
function profileSummary(a) {
  const s = a.summary,
    device = page === 'apparaten';
  return `<div class="panel pad line wrapItems"><div class="flex gap12">${device ? deviceIcon(f.client) : favicon(f.domain)}<div class="grow break"><h3>${esc(device ? f.client : f.domain)}</h3><small>${device ? esc(kinds[profile(f.client).kind] || 'Apparaat') + (profile(f.client).bypass ? ' · Uitgezonderd van filtering' : ' · Standaardfilter') : 'DNS-verzoeken voor deze exacte naam'}</small></div></div><div class="actions">${device ? btn('rule', 'list-plus', 'Regel voor apparaat', 'compact', `data-ip="${esc(f.client)}"`) : btn('allow', 'shield-check', 'Toestaan', 'compact', `data-key="${esc(f.domain)}"`)}${btn('full-log', 'list', 'Logboek', 'compact')}</div></div>
  <div class="three">${mini('activity', 'green', 'Verzoeken', num(s.n))}${mini('shield-ban', 'red', 'Geblokkeerd', num(s.blocked))}${mini(device ? 'globe' : 'monitor-smartphone', 'blue', device ? 'Domeinen' : 'Apparaten', num(device ? s.domains : s.clients))}</div>`;
}
function discoveryPanel(data) {
  const devices = data.devices || [];
  const rows = devices.map((x) => {
    const signals = [x.dnsSeen ? chip('DNS via HelderDNS', 'green') : '', x.pingSeen ? chip('Ping', 'blue') : '', x.dnsPort ? chip('TCP 53 open', 'yellow') : ''].filter(Boolean).join(' ');
    return `<tr><td>${deviceLink(x.ip)}</td><td>${signals || '–'}</td><td class="muted">${ago(x.lastSeen)}</td></tr>`;
  }).join('');
  return `<section class="panel tablePanel">${titleRow('Automatisch gedetecteerde IP-adressen', chip(num(devices.length) + ' adressen'))}${notice('Passief verschijnen clients zodra hun DNS-aanvraag HelderDNS bereikt. De scan op verzoek controleert ICMP-ping en TCP-poort 53 binnen HD_LAN. Apparaten die ping blokkeren kunnen ontbreken. Een open TCP-poort 53 is een aanwijzing, geen bewijs dat een apparaat DNS omzeilt.')}${rows ? table(['IP-adres', 'Waargenomen signalen', 'Laatst gezien'], rows) : empty('Nog geen ontdekte apparaten', 'Laat clients DNS via HelderDNS gebruiken of voer een actieve scan uit.', 'radar')}</section>`;
}

async function browse() {
  const devices = page === 'apparaten';
  const by = !!detail() ? (devices ? 'domain' : 'client') : devices ? 'client' : 'domain';
  const scope = devices ? { client: f.client } : { domain: f.domain };
  const [g, a, log, discovered] = await Promise.all([
    get('groups', { ...f, by }),
    detail() ? get('stats', scope) : null,
    detail() ? get('log', scope) : null,
    devices && !detail() ? get('discovery') : null,
  ]);
  return (
    (discovered ? discoveryPanel(discovered) : '') +
    (a ? profileSummary(a) : '') +
    groupTable(g, by) +
    (log ? eventTable(log, true) : '') +
    (devices && !a
      ? notice(
          'Alleen actieve IP-adressen in de gekozen periode zijn zichtbaar. Zie je alleen de router? Laat je DHCP-server rechtstreeks het IP-adres van HelderDNS uitdelen als DNS-server.'
        )
      : '')
  );
}
function configTable(title, headers, rows, placeholder, action) {
  return `<section class="panel tablePanel configTable">${titleRow(title, chip(num(rows.length)))}${rows.length ? table(headers, rows.join('')) : empty(placeholder, '', 'list-checks', action)}</section>`;
}
function rules() {
  const list = S.config.rules.filter((r) => !tab || tab === 'all' || tab === r.action).reverse();
  const rows = list.map(
    (r) =>
      `<tr><td>${domainLink(r.domain)}</td><td>${r.action === 'block' ? chip('Blokkeren', 'red') : chip('Toestaan', 'green')}</td><td>${r.client ? deviceLink(r.client) : 'Alle apparaten'}</td><td>${r.sub ? 'Inclusief subdomeinen' : 'Alleen exact'}</td><td class="right">${iconBtn('edit-rule', 'pencil', 'Regel bewerken', `data-key="${r.id}"`)}${remove('rule', r.id, r.domain)}</td></tr>`
  );
  return (
    tabs(tab || 'all', { all: 'Alle regels', block: 'Blokkeren', allow: 'Toestaan' }) +
    configTable(
      'Handmatige regels',
      ['Domein', 'Actie', 'Apparaat', 'Bereik', ''],
      rows,
      'Geen regels in deze selectie',
      btn('rule', 'plus', 'Regel toevoegen', 'compact')
    ) +
    notice(
      'Een domeinregel geldt voor alle DNS-recordtypen, zoals A, AAAA en HTTPS/SVCB; maak daarvoor geen aparte regels. Apparaatregels gaan voor algemene regels. Binnen een groep wint de meest specifieke naam. Handmatige regels gaan vóór blokkeerlijsten. Een nieuwe regel voor hetzelfde domein en apparaat vervangt de oude.'
    )
  );
}
function remove(kind, id, name) {
  return iconBtn(
    'delete',
    'trash-2',
    'Verwijderen',
    `data-kind="${kind}" data-key="${esc(id)}" data-name="${esc(name)}"`,
    'bare remove'
  );
}
const pendingToggles = new Map();
const pendingResponses = new Map();
function feedResponse(l) {
  if (S.config.settings.response !== 'smart') return '';
  const automatic = l.category === 'general' && l.kind !== 'security' ? 'stil' : 'blokkeerpagina';
  const value = pendingResponses.get(l.id) ?? l.smartResponse ?? '';
  const choices = { '': 'Automatisch · ' + automatic, nxdomain: 'Stil blokkeren', portal: 'Blokkeerpagina' };
  if (!S.demo && S.user.role !== 'admin') return chip(choices[value]);
  return `<label class="feedResponse">Slim blokkeren
    <select aria-label="Blokkeerantwoord voor ${esc(l.name)}" data-feed-response="${esc(l.id)}"${disabled(pendingResponses.has(l.id))}>${opts(choices, value)}</select>
  </label>`;
}
function feedProgress(id) {
  if (pendingToggles.has(id)) return 'Wijziging opslaan…';
  if (S.feedStatus?.[id] === 'queued') return 'Wacht op domeinscan…';
  if (S.feedStatus?.[id] === 'scanning') return 'Lijst downloaden en domeinen scannen…';
  return '';
}
function lists() {
  const lists = S.config.lists.map((l) => ({ ...l, enabled: pendingToggles.get(l.id) ?? l.enabled })),
    enabled = lists.filter((l) => l.enabled),
    usedCategories = new Set();
  for (const schedule of S.config.schedules || []) {
    if (!schedule.enabled) continue;
    const profileIds = [schedule.defaultProfile, ...(schedule.windows || []).map((w) => w.profile)];
    for (const item of S.config.policyProfiles || [])
      if (profileIds.includes(item.id)) (item.categories || []).forEach((cat) => usedCategories.add(cat));
  }
  const active = lists.filter((l) => l.enabled || usedCategories.has(l.category));
  const bad = active.filter((l) => l.error);
  return `<div class="three">${mini('globe', 'green', 'Unieke domeinen', num(S.names))}${mini('list-checks', 'blue', 'Altijd actief', enabled.length + ' / ' + lists.length)}${mini('refresh-cw', bad.length ? 'red' : 'violet', 'Met fouten', num(bad.length))}</div>
  <section class="panel tablePanel">${titleRow('Bronnen', chip(S.updating ? 'Bezig met bijwerken' : 'Dagelijks bijgewerkt', S.updating ? 'blue' : 'green'))}
  ${
    lists
      .map(
        (
          l
        ) => `<div class="feedRow"><span class="circle ${l.kind === 'security' ? 'violet' : 'green'}">${ic(l.kind === 'security' ? 'shield-check' : 'list-checks', 19)}</span>
    <div class="grow"><div class="feedName"><span class="break">${esc(l.name)}</span>${chip(l.kind === 'security' ? 'Veiligheidssignaal' : 'Algemeen', l.kind === 'security' ? 'violet' : 'gray')}${chip(policyCategories[l.category] || (l.category === 'security' ? 'Veiligheid · algemeen' : 'Algemene lijst'))}</div>
      <span class="url">${esc(l.url)}</span>${feedResponse(l)}<span class="feedProgress" role="status">${feedProgress(l.id)}</span>${l.error ? `<span class="dangerText">${esc(l.error)}${l.count ? ' · Laatste goede versie behouden.' : ''}</span>` : ''}
      ${l.error && !S.demo && S.user.role === 'admin' && active.includes(l) && !feedProgress(l.id) ? textLink('retry-list', 'Alleen deze lijst opnieuw laden', `data-id="${esc(l.id)}"`, 'refresh-cw') : ''}</div>
    <div class="feedTime"><b>${num(l.count)}</b> domeinen <small>${l.updated && !S.demo ? 'Gescand op ' : ''}${stamp(l.updated)}</small></div>
    <input aria-label="Altijd actief: ${esc(l.name)}" title="Altijd actief, los van tijdschema’s" class="switch" type="checkbox" data-toggle="${esc(l.id)}" ${checked(l.enabled)}${disabled(pendingToggles.has(l.id))}>
    ${remove('list', l.id, l.name)}</div>`
      )
      .join('') ||
    empty(
      'Nog geen blokkeerlijsten',
      '',
      'list-checks',
      btn('add-list', 'plus', 'Lijst toevoegen', 'compact')
    )
  }</section>
    ${notice('Het vinkje betekent altijd actief. Een bron met vinkje uit kan alsnog worden gebruikt wanneer een actief beleidsprofiel de categorie kiest. Gebruik een vertrouwde openbare HTTPS-bron met hostsregels of losse domeinnamen; HelderDNS blokkeert ook subdomeinen. Bij een downloadfout blijft de laatste geldige versie actief.' + (S.demo ? ' De demo gebruikt lokale voorbeeldlijsten en downloadt niets.' : ''))}`;
}
const policyCategories = {
  threat: 'Dreigingsinformatie',
  adult: 'Volwassen inhoud',
  gambling: 'Gokken',
  social: 'Sociale netwerken',
  piracy: 'Piraterij en illegale streaming',
};
const weekDays = ['Zondag', 'Maandag', 'Dinsdag', 'Woensdag', 'Donderdag', 'Vrijdag', 'Zaterdag'];
const policyProfileName = (id) => S.config.policyProfiles.find((x) => x.id === id)?.name || 'Onbekend profiel';
function policyPage() {
  const editable = S.demo || S.user?.role === 'admin';
  const profiles = S.config.policyProfiles || [];
  const schedules = S.config.schedules || [];
  const activeProfileIDs = new Set(schedules.filter((s) => s.enabled).flatMap((s) => [s.defaultProfile, ...(s.windows || []).map((w) => w.profile)]));
  const selectedCategories = new Set(profiles.filter((p) => activeProfileIDs.has(p.id)).flatMap((p) => p.categories || []));
  const missingFeeds = (S.config.lists || []).filter((l) => selectedCategories.has(l.category) && (!l.count || l.error));
  const assigned = new Set(Object.keys(S.config.clients || {}));
  clientChoices.forEach((ip) => assigned.add(ip));
  const clientRows = [...assigned].sort().map((ip) => {
    const cl = profile(ip);
    return `<tr><td>${deviceLink(ip)}</td><td>${esc(schedules.find((x) => x.id === cl.scheduleId)?.name || 'Standaardschema')}</td><td class="right">${editable ? iconBtn('edit-client', 'pencil', 'Schema aan apparaat koppelen', `data-key="${esc(ip)}"`) : ''}</td></tr>`;
  }).join('');
  const profileRows = profiles.map((p) => {
    const cats = (p.categories || []).map((cat) => chip(policyCategories[cat] || cat, cat === 'threat' ? 'violet' : 'gray')).join(' ') || '<span class="muted">Alleen standaardlijsten</span>';
    return `<div class="feedRow"><span class="circle violet">${ic('shield-check', 19)}</span><div class="grow"><div class="feedName"><b>${esc(p.name)}</b>${p.allowWins ? chip('Toestaanregels gelden', 'green') : chip('Profielblokkades gaan voor', 'yellow')}</div><div class="wrapItems">${cats}</div></div>${editable ? iconBtn('edit-policy-profile', 'pencil', 'Profiel bewerken', `data-key="${esc(p.id)}"`) : ''}${editable && p.id !== 'standard' ? remove('policyProfile', p.id, p.name) : ''}</div>`;
  }).join('');
  const scheduleRows = schedules.map((s) => {
    const windows = [...(s.windows || [])].sort((a, b) => a.day - b.day).map((w) => `${weekDays[w.day]} ${w.start}–${w.end} · ${esc(policyProfileName(w.profile))}`).join('<br>') || 'Geen tijdvakken';
    return `<div class="panel pad stack"><div class="flex gap12"><div class="grow"><div class="feedName"><h3>${esc(s.name)}</h3>${chip(s.enabled ? 'Actief' : 'Uit', s.enabled ? 'green' : 'gray')}</div><small>Buiten tijdvakken: ${esc(policyProfileName(s.defaultProfile))}</small></div>${editable ? iconBtn('edit-policy-schedule', 'pencil', 'Schema bewerken', `data-key="${esc(s.id)}"`) : ''}${editable && s.id !== S.config.defaultSchedule ? remove('schedule', s.id, s.name) : ''}</div><div class="smaller">${windows}</div>${s.id === S.config.defaultSchedule ? chip('Standaardschema voor overige apparaten', 'blue') : ''}</div>`;
  }).join('');
  return `<div class="stack">
    ${missingFeeds.length ? notice(`Actieve categoriebron(nen) ontbreken of hebben een downloadfout: ${missingFeeds.map((l) => esc(l.name)).join(', ')}. Controleer <b>Blokkeerlijsten</b>; zonder geldige bron kan die categorie niet blokkeren.`, 'warn') : ''}
    ${notice(`Schema's gebruiken lokale tijdzone <b>Europe/Amsterdam</b> met automatische zomer-/wintertijd. Een dag in een nachtvenster is de dag waarop het venster begint. Profielen en schema's zijn alleen per bron-IP betrouwbaar: geef apparaten bij voorkeur een vaste DHCP-reservering en laat ze rechtstreeks HelderDNS als DNS gebruiken. ${S.user?.role === 'viewer' && !S.demo ? 'Dit account kan de instellingen alleen bekijken.' : ''}`)}
    <section class="panel pad stack">${titleRow('Standaardschema', '', 'clock')}<label class="field">Voor het netwerk<select id="defaultPolicySchedule" ${editable ? '' : 'disabled'}>${schedules.map((s) => `<option value="${esc(s.id)}"${selected(s.id === S.config.defaultSchedule)}>${esc(s.name)}</option>`).join('')}</select><small>Apparaten zonder eigen schema gebruiken dit schema.</small></label>${editable ? btn('save-default-schedule', 'save', 'Standaardschema opslaan', 'primary') : ''}</section>
    <section class="panel tablePanel">${titleRow('Beleidsprofielen', editable ? btn('add-policy-profile', 'plus', 'Profiel toevoegen', 'compact') : '')}${profileRows || empty('Nog geen profielen')}</section>
    <section class="stack">${titleRow('Tijdschema’s', editable ? btn('add-policy-schedule', 'plus', 'Schema toevoegen', 'compact') : '')}${scheduleRows}</section>
    <section class="panel tablePanel">${titleRow('Apparaatkoppelingen', chip(num(assigned.size) + ' IP-adressen'))}${clientRows ? table(['Apparaat', 'Schema', ''], clientRows) : empty('Nog geen bekende apparaten', 'Zodra clients DNS via HelderDNS gebruiken, kun je op de pagina Apparaten een schema koppelen.')}</section>
    ${notice('De meegeleverde extra bronnen voor dreigingen, volwassen inhoud, gokken, sociale netwerken en piraterij staan standaard uit. Het profiel “Strenger · nacht” selecteert die categorieën, maar wordt pas toegepast wanneer je een tijdschema activeert. Controleer de bronfouten en uitzonderingen na inschakelen.', 'warn')}
  </div>`;
}
function policyProfileDialog(item = null) {
  const p = item || { id: '', name: '', categories: [], allowWins: true };
  const categories = Object.entries(policyCategories).map(([id, label]) => `<label class="checkboxLine"><input type="checkbox" name="category-${id}"${checked((p.categories || []).includes(id))}>${esc(label)}</label>`).join('');
  modal(item ? 'Beleidsprofiel bewerken' : 'Beleidsprofiel toevoegen',
    `<input type="hidden" name="id" value="${esc(p.id)}"><label class="field">Naam<input name="name" required maxlength="48" value="${esc(p.name)}" placeholder="Bijv. Extra bescherming"></label><div class="stack"><b>Extra categorieën</b>${categories}<small>De bestaande algemeen- en veiligheidslijsten blijven volgens hun eigen schakelaar actief. Deze categorieën voegen geselecteerde bronnen toe.</small></div><label class="checkboxLine"><input type="checkbox" name="allowWins"${checked(p.allowWins)}> Expliciete toestaanregels blijven winnen over extra profielcategorieën</label><small>Als dit uit staat, blokkeren de extra categorieën van dit profiel een overeenkomstige toestaanregel. Handmatige blokkeerregels blijven altijd gelden; een apparaat dat van filtering is uitgezonderd blijft uitgezonderd.</small>`,
    'Profiel opslaan', async (x) => {
      const categories = Object.keys(policyCategories).filter((id) => x[`category-${id}`] === 'on');
      await request('policy-profile', { id: x.id, name: x.name, categories, allowWins: x.allowWins === 'on' });
      dialog.close(); toast('Beleidsprofiel opgeslagen.'); await load();
    });
}
function policyScheduleDialog(item = null) {
  const s = item || { id: '', name: '', enabled: false, defaultProfile: 'standard', windows: [] };
  const profiles = S.config.policyProfiles || [];
  const choices = Object.fromEntries(profiles.map((p) => [p.id, p.name]));
  const rows = weekDays.map((day, i) => {
    const w = (s.windows || []).find((x) => x.day === i);
    return `<div class="scheduleDay"><label class="checkboxLine"><input type="checkbox" name="active-${i}"${checked(!!w)}>${day}</label><label class="field">Van<input type="time" name="start-${i}" value="${esc(w?.start || '22:00')}"></label><label class="field">Tot<input type="time" name="end-${i}" value="${esc(w?.end || '06:00')}"></label><label class="field">Actief profiel<select name="profile-${i}">${opts(choices, w?.profile || 'nacht-veilig')}</select></label></div>`;
  }).join('');
  modal(item ? 'Tijdschema bewerken' : 'Tijdschema toevoegen',
    `<input type="hidden" name="id" value="${esc(s.id)}"><label class="field">Naam<input name="name" required maxlength="48" value="${esc(s.name)}" placeholder="Bijv. Thuis"></label><label class="field">Buiten de ingestelde tijdvakken<select name="defaultProfile">${opts(choices, s.defaultProfile || 'standard')}</select></label><label class="toggleLine"><span>Tijdschema actief<small>Zet het schema pas aan wanneer je de tijden en bronnen hebt gecontroleerd.</small></span><input type="checkbox" name="enabled"${checked(s.enabled)}></label>${notice('Een actief schema schakelt de gekozen profielcategorieën in voor toegewezen apparaten en/of het netwerk. Nachtprofielbronnen kunnen adult-, gok-, sociale-netwerk- en piraterijdomeinen blokkeren. De meegeleverde bronnen zijn vooraf toegevoegd, maar staan niet standaard permanent aan. Controleer de categorieën en mogelijke fout-positieven voordat je dit inschakelt.', 'warn')}<div class="stack"><b>Per dag één tijdvak</b>${rows}<small>Een eindtijd vóór de starttijd loopt door tot de volgende dag. Begin- en eindtijd zijn lokale tijd in Europe/Amsterdam. Lege dagen gebruiken het standaardprofiel.</small></div>`,
    'Schema opslaan', async (x) => {
      const windows = weekDays.flatMap((_, day) => x[`active-${day}`] === 'on' ? [{ day, start: x[`start-${day}`], end: x[`end-${day}`], profile: x[`profile-${day}`] }] : []);
      await request('policy-schedule', { id: x.id, name: x.name, enabled: x.enabled === 'on', defaultProfile: x.defaultProfile, windows });
      dialog.close(); toast('Tijdschema opgeslagen.'); await load();
    });
}
function ipSortValue(raw) {
  const ip = String(raw || '').toLowerCase();
  const v4 = (value) => {
    const octets = value.split('.');
    if (octets.length !== 4 || octets.some((x) => !/^\d{1,3}$/.test(x) || Number(x) > 255)) return null;
    return octets.reduce((n, x) => n * 256n + BigInt(Number(x)), 0n);
  };
  if (!ip.includes(':')) {
    const value = v4(ip);
    return value === null ? null : { family: 4, value };
  }
  let value = ip;
  const dot = value.lastIndexOf('.');
  if (dot >= 0) {
    const colon = value.lastIndexOf(':');
    const embedded = v4(value.slice(colon + 1));
    if (embedded === null) return null;
    const high = Number((embedded >> 16n) & 0xffffn).toString(16);
    const low = Number(embedded & 0xffffn).toString(16);
    value = value.slice(0, colon + 1) + high + ':' + low;
  }
  const halves = value.split('::');
  if (halves.length > 2) return null;
  const left = halves[0] ? halves[0].split(':') : [];
  const right = halves.length === 2 && halves[1] ? halves[1].split(':') : [];
  const zeros = halves.length === 2 ? 8 - left.length - right.length : 0;
  const groups = halves.length === 2 ? [...left, ...Array(zeros).fill('0'), ...right] : left;
  if (groups.length !== 8 || groups.some((x) => !/^[0-9a-f]{1,4}$/.test(x))) return null;
  return { family: 6, value: BigInt('0x' + groups.join('').padStart(32, '0')) };
}
function compareIP(a, b) {
  const x = ipSortValue(a), y = ipSortValue(b);
  if (!x || !y) return String(a).localeCompare(String(b), 'nl', { numeric: true });
  if (x.family !== y.family) return x.family - y.family;
  return x.value < y.value ? -1 : x.value > y.value ? 1 : 0;
}
function records() {
  const sortKey = ['host', 'type', 'ip'].includes(localRecordSort) ? localRecordSort : 'ip';
  const compare = (a, b) => {
    const aType = a.ip.includes(':') ? 'AAAA' : 'A';
    const bType = b.ip.includes(':') ? 'AAAA' : 'A';
    const host = a.domain.localeCompare(b.domain, 'nl', { sensitivity: 'base', numeric: true });
    const type = aType.localeCompare(bType, 'nl');
    const ip = compareIP(a.ip, b.ip);
    if (sortKey === 'host') return host || type || ip;
    if (sortKey === 'type') return type || ip || host;
    return ip || type || host;
  };
  const rows = S.config.records.slice().sort(compare).map(
    (r) =>
      `<tr><td>${domainLink(r.domain)}</td><td>${chip(r.ip.includes(':') ? 'AAAA' : 'A')}</td><td class="numeric">${esc(r.ip)}</td><td class="right">${iconBtn('edit-record', 'pencil', 'IP-adres aanpassen', `data-key="${r.id}"`)}${remove('record', r.id, r.domain)}</td></tr>`
  );
  const sortControl = `<section class="panel pad"><label class="field">Sorteren op<select id="localRecordSort">${opts({ ip: 'IP-adres (oplopend)', host: 'Hostnaam (A–Z)', type: 'Type' }, sortKey)}</select></label><small>IP-adressen worden numeriek gesorteerd; IPv4 staat vóór IPv6.</small></section>`;
  return (
    sortControl +
    configTable(
      'Lokale records',
      ['Hostnaam', 'Type', 'IP-adres', ''],
      rows,
      'Nog geen lokale records',
      btn('record', 'plus', 'Record toevoegen', 'compact')
    ) +
    notice(
      'Geef een apparaat op je eigen netwerk een naam, bijvoorbeeld <b>nas.home.arpa</b>. Per naam kun je één IPv4- of IPv6-adres opslaan. Filterregels blijven van toepassing. Het voorbeeldrecord controle.helderdns.test is er om de installatie te testen.'
    )
  );
}
function formsPanel() {
  const steps = `<section class="panel pad stack">${titleRow('HelderDNS-browserextensie', '', 'shield-alert')}<p class="smaller">De extensie laat je de huidige site via HelderDNS blokkeren of toestaan, advertentie-elementen alleen in deze browser verbergen, de filter pauzeren en blokkeerlijsten verversen. De knop ‘Volledig dashboard openen’ geeft toegang tot alle overige HelderDNS-instellingen. Formulierwacht blijft lokaal waarschuwingen tonen; ingevulde waarden worden niet gelezen.</p>
  <div class="actions"><a class="btn" href="/api/extensie.zip" download>${ic('download', 16)}Extensie downloaden</a>${btn('pick-report', 'file-up', 'Rapport openen', 'primary')}<input id="report" type="file" accept=".json,application/json" hidden></div>
  <small>De token heeft volledige beheerdersrechten en wordt alleen lokaal in je browserprofiel bewaard. Je kunt hem later intrekken via Instellingen → Browserextensie-token. Advertentieverberging vraagt aparte browsermachtiging per host en verbergt herkenbare elementen; dit is geen volledige netwerkfilter.</small></section>`;
  const help = notice(
    `<b>Installeren in Chrome of Edge</b><ol><li>Pak de zip uit. Open <code>chrome://extensions</code> of <code>edge://extensions</code> en zet Ontwikkelaarsmodus aan.</li><li>Kies ‘Uitgepakte extensie laden’ en selecteer de map met het Chrome-bestand <code>manifest.json</code>.</li><li>Open de extensie → Instellen. Maak eerst via Instellingen → Browserextensie-token een token; voer daarna het HTTPS-dashboardadres en de token in. Controleer het certificaat voordat je verbindt.</li></ol><b>Firefox</b><ol><li>Pak de zip uit. Maak een kopie van de map en vervang daarin <code>manifest.json</code> door <code>manifest.firefox.json</code>, hernoemd naar <code>manifest.json</code>.</li><li>Laad die map tijdelijk via <code>about:debugging#/runtime/this-firefox</code> → ‘Tijdelijke add-on laden’. Voor blijvend gebruik moet de Firefox-add-on worden ondertekend.</li><li>Stel dashboardadres en extensietoken in via Instellen. De site-advertentiefilter vraagt per host toestemming.</li></ol><p>Het JSON-rapport wordt alleen lokaal bewaard en hier in dit tabblad geopend; het wordt niet geüpload.</p>`
  );
  if (!report) return steps + help;
  const rows = report.map(
    (r) =>
      `<tr><td>${esc(r.day)}</td><td class="break">${esc(r.host)}</td><td>${chip(r.issue === 'http-page' ? 'Pagina via HTTP' : 'Formulier naar HTTP', 'yellow')}</td></tr>`
  );
  return (
    steps +
    `<section class="panel tablePanel">${titleRow('Laatste melding per domein en reden', textLink('wipe-report', 'Rapport sluiten', '', 'x'))}${rows.length ? table(['Dag (UTC)', 'Domein', 'Reden'], rows.join('')) : empty('Geen meldingen in dit rapport')}</section>` +
    help
  );
}
async function safety() {
  const section = tabs(tab || 'dns', { dns: 'DNS-meldingen', forms: 'Onveilige formulieren' });
  if (reportsTab()) return section + formsPanel();
  const g = await get('log', { ...f, status: 'risk' });
  return (
    section +
    notice(
      'Alleen blokkades door een lijst met de categorie <b>Veiligheid</b> verschijnen hier. Dit zijn DNS-aanvragen, geen bewijs van een bezoek of inlogpoging. ' +
        navLink('lijsten', 'Lijsten beheren')
    ) +
    eventTable(g, false, true)
  );
}
async function accountPanel() {
  if (S.demo) return '';
  const me = S.user;
  const twoFactor = `<section class="panel pad stack">${titleRow('Aanmeldbeveiliging', '', 'shield-check')}
    <p>Ingelogd als <b>${esc(me.username)}</b> · ${me.role === 'admin' ? 'beheerder' : 'alleen-lezen'}.</p>
    <div class="actions">${me.totpEnabled ? btn('totp-disable', 'shield-off', '2FA uitschakelen', 'danger') : btn('totp-enable', 'shield-check', 'Authenticator instellen', 'primary')}</div>
    <small>${me.totpEnabled ? 'TOTP staat aan. Je hebt een authenticatorcode nodig bij iedere nieuwe login.' : 'Optioneel: gebruik een TOTP-app zoals Aegis, Google Authenticator of Microsoft Authenticator.'}</small>
    ${btn('password', 'key-round', 'Wachtwoord wijzigen')}
  </section>`;
  if (me.role !== 'admin') return twoFactor;
  const users = await get('users');
  const rows = users
    .map(
      (
        u
      ) => `<tr><td><b>${esc(u.username)}</b>${u.username === me.username ? '<small> · jij</small>' : ''}</td>
    <td><select aria-label="Rol voor ${esc(u.username)}" data-account-role="true" data-username="${esc(u.username)}" data-current="${esc(u.role)}" ${u.username === me.username ? 'disabled' : ''}>${opts({ admin: 'Beheerder', viewer: 'Alleen-lezen' }, u.role)}</select></td>
    <td>${u.totpEnabled ? chip('Aan', 'green') : chip('Uit', 'gray')}</td>
    <td>${u.username === me.username ? '' : iconBtn('delete-user', 'trash-2', 'Account verwijderen', `data-name="${esc(u.username)}"`)}</td></tr>`
    )
    .join('');
  const manager = `<section class="panel pad stack">${titleRow('Gebruikersaccounts', '', 'users-round')}
    <p class="smaller">Beheerders kunnen alle instellingen wijzigen. Alleen-lezen accounts kunnen dashboard en DNS-logboek bekijken en hun eigen wachtwoord/2FA beheren.</p>
    <div class="tableWrap"><table><thead><tr><th>Gebruiker</th><th>Rechten</th><th>2FA</th><th></th></tr></thead><tbody>${rows}</tbody></table></div>
    ${btn('add-user', 'user-round-plus', 'Gebruiker toevoegen', 'primary')}
  </section>`;
  return twoFactor + manager;
}
function extensionTokenPanel(tokens) {
  const rows = tokens.map((t) => `<tr><td>${esc(t.name)}<small>${esc(t.owner)} · ${stamp(t.created)}</small></td><td class="right">${iconBtn('revoke-api-token', 'trash-2', 'Extensietoken intrekken', `data-key="${esc(t.id)}" data-name="${esc(t.name)}"`)}</td></tr>`).join('');
  return `<section class="panel pad stack">${titleRow('Browserextensie-token', '', 'puzzle')}
    <p class="smaller">Maak een aparte API-sleutel voor de HelderDNS-extensie. De sleutel is beperkt tot status/controle, domeinregels, filter pauzeren en blokkeerlijsten verversen. Hij kan geen accounts, instellingen, lokale records of beleidsprofielen beheren. De sleutel wordt alleen bij aanmaken getoond. Bewaar hem alleen in je eigen browser; trek hem hier in als je de extensie verwijdert of de browser kwijtraakt.</p>
    ${rows ? `<div class="tableWrap"><table><thead><tr><th>Token</th><th></th></tr></thead><tbody>${rows}</tbody></table></div>` : empty('Nog geen extensietokens')}
    ${btn('create-api-token', 'key-round', 'Extensietoken maken', 'primary')}
  </section>`;
}
function createExtensionTokenDialog() {
  modal(
    'Extensietoken maken',
    '<p>De sleutel is beperkt tot de extensiefuncties; hij geeft geen toegang tot accounts, instellingen, lokale records of beleidsprofielen. De geheime sleutel wordt na aanmaken één keer getoond. Bewaar hem alleen in je eigen browserprofiel.</p><label class="field">Naam<input name="name" required maxlength="48" placeholder="Bijv. Firefox laptop"></label>',
    'Token aanmaken',
    async (x) => {
      const result = await request('tokens', { name: x.name });
      dialog.close();
      await load();
      modal(
        'Kopieer het token nu',
        `<p>Dit is de enige keer dat de geheime sleutel wordt getoond. Plak hem in de instellingen van de HelderDNS-extensie. Sluit dit venster pas nadat je hem hebt opgeslagen.</p><label class="field">API-token<textarea id="extensionTokenSecret" readonly rows="4" spellcheck="false">${esc(result.token)}</textarea></label>${btn('copy-api-token', 'copy', 'Token kopiëren')}`,
        'Klaar',
        async () => { dialog.close(); },
        'primary'
      );
    }
  );
}
function updateProgressMarkup(progress = { state: 'idle' }) {
  if (!progress.state || progress.state === 'idle') return '';
  const value = Math.max(0, Math.min(100, Number(progress.progress) || 0));
  const failed = progress.state === 'failed', succeeded = progress.state === 'succeeded';
  return `<section class="panel pad stack updateProgressPanel"><div class="feedName"><h3>${failed ? 'Update mislukt' : succeeded ? 'Update afgerond' : 'GitHub-update in uitvoering'}</h3>${chip(`${value}%`, failed ? 'red' : succeeded ? 'green' : 'blue')}</div><progress class="updateProgressBar" max="100" value="${value}"></progress><small>De balk volgt updatefasen; compileren kan binnen een fase even stil lijken te staan.</small><p>${esc(progress.message || 'Status wordt opgehaald…')}</p><small>Fase: ${esc(progress.phase || 'onbekend')}${progress.target ? ` · bron: ${esc(progress.target)}` : ''}${progress.updatedAt ? ` · bijgewerkt ${stamp(progress.updatedAt)}` : ''}</small>${failed ? '<small>Bekijk in de LXC: <code>journalctl -u helderdns-update.service</code> en <code>journalctl -u helderdns -n 50</code>.</small>' : ''}</section>`;
}
function availableUpdate() {
  const gh = S?.github;
  if (S?.demo || !gh?.updateAvailable || !gh.availableVersion || gh.currentVersion !== S.version) return '';
  return gh.availableVersion.replace(/^v/, '') === S.version ? '' : gh.availableVersion;
}

function updatesPanel() {
  const gh = S.github;
  const available = availableUpdate();
  const running = ['queued', 'running'].includes(S.updateProgress?.state);
  const githubVersion = available || (gh?.githubVersion ? 'v' + gh.githubVersion : '–');
  const status = S.demo
    ? notice('Updatecontrole en bijwerken zijn uitgeschakeld in deze demo.')
    : gh?.checkFailed
      ? notice('De versiecontrole is mislukt. Eerdere resultaten blijven zichtbaar.', 'warn')
      : !gh
        ? notice('GitHub controleren…')
        : available
          ? notice(`HelderDNS ${esc(available)} kan worden gedownload.`, 'good')
          : notice('Er is geen nieuwere versie beschikbaar.');
  const controls = !S.demo && S.user.role === 'admin'
    ? `<div class="actions">${btn('github-check', 'refresh-cw', 'Controleer GitHub', '', disabled(running))}${btn('github-update', 'download', 'GitHub-update uitvoeren', available ? 'primary' : '', disabled(S.updating || (!available && !gh?.checkFailed)))}</div>`
    : '';
  return `<section class="panel pad stack">
    ${titleRow('Versiecontrole', '', 'server')}
    <div class="two">${mini('server', 'blue', 'Geïnstalleerde versie', 'v' + S.version)}${mini('download', available ? 'green' : 'blue', 'GitHub-versie', githubVersion)}</div>
    ${status}
    ${!S.demo && gh?.retryAt > Date.now() / 1000 ? notice('GitHub-API-limiet bereikt. Volgende API-controle mogelijk vanaf ' + esc(new Date(gh.retryAt * 1000).toLocaleString('nl-NL')) + '.', 'warn') : ''}
    ${!S.demo && gh?.viaGit && !gh.checkFailed ? notice('Versies gecontroleerd via Git. Je kunt updates gewoon downloaden.') : ''}
    ${gh?.tagVersionMismatch ? notice('De versie in de nieuwste tag komt niet overeen met de broncode. Deze tag wordt overgeslagen.', 'warn') : ''}
    ${S.demo ? '' : `<small>HelderDNS controleert elk uur op updates.${gh?.checkedAt ? ' Laatste geslaagde controle op ' + stamp(gh.checkedAt) + '.' : ''}</small>`}
    ${controls}
    ${!S.demo && S.user.role === 'admin' && !running && S.updating ? notice('Bijwerken kan zodra de domeinscan is afgerond.') : ''}
    <div id="updateProgressSlot">${updateProgressMarkup(S.updateProgress)}</div>
    ${S.demo ? '' : '<small>Tijdens de installatie herstart HelderDNS kort. Daarna moet je mogelijk opnieuw inloggen.</small>'}
  </section>`;
}

function backupTimes() {
  const b = S.backup || {};
  return pair('Laatste configuratieback-up', b.lastCreated ? stamp(b.lastCreated) : 'Nog niet gemaakt') +
    pair('Laatste configuratieherstel', b.lastRestored ? stamp(b.lastRestored) : 'Nog niet hersteld');
}

function backupPanel(controls = '') {
  if (S.demo) return '';
  return `<section class="panel pad stack">${titleRow('Back-upstatus', '', 'hard-drive')}
    <div id="backupTimes">${backupTimes()}</div>
    ${controls}
  </section>`;
}

async function settings() {
  const cfg = S.config.settings;
  const auth = await accountPanel();
  const info = `<section class="panel pad">${titleRow('Serverinformatie', chip(S.demo ? 'Demomodus' : 'Online', S.demo ? 'blue' : 'green'), 'server')}
    <div>${pair('HelderDNS', 'v' + esc(S.version))}${pair('IP-adres', S.ips.map((ip) => esc(ip)).join('<br>') || '–')}${pair('Upstream', esc(S.upstream))}${pair('Cache', num(S.cache) + ' / 8.192')}${pair('Gestart', stamp(S.started))}${pair('Gemiste logregels', num(S.dropped))}</div></section>`;
  if (!S.demo && S.user.role !== 'admin')
    return `<div class="optionsGrid"><div class="stack">${auth}</div><div class="stack">${info}${notice('Dit account heeft alleen-lezen toegang. Vraag een beheerder om wijzigingen in DNS, filters of accounts.')}</div></div>${backupPanel()}`;
  const extensionTokens = S.demo ? '' : extensionTokenPanel(await get('tokens'));
  const dns = `<form id="settings" class="panel pad stack">${titleRow('DNS en filtering', '', 'globe')}
    <label class="field">Upstream DNS-server<select id="upstream" name="upstream">${opts(providers, cfg.upstream)}</select><small>DNS-over-TLS versleutelt de verbinding met de gekozen provider. Daarvoor moet TCP-poort 853 naar buiten open zijn.</small></label>
    <label class="field" id="customField" ${cfg.upstream === 'custom' ? '' : 'hidden'}>IP-adres van de DNS-server<input name="custom" placeholder="192.168.178.2" value="${esc(cfg.custom)}" ${cfg.upstream === 'custom' ? 'required' : ''}><small>Gebruik geen adres dat weer naar HelderDNS doorstuurt.</small></label>
    <label class="field">Antwoord bij blokkade<select id="response" name="response">${opts({ smart: 'Slim blokkeren', nxdomain: 'NXDOMAIN · domein bestaat niet', zero: 'Nuladres · 0.0.0.0 of ::', portal: 'HelderDNS-blokkeerpagina' }, cfg.response)}</select></label>
    <div id="smartInfo" ${cfg.response === 'smart' ? '' : 'hidden'}>${notice('Algemene lijsten blokkeren stil met NXDOMAIN. Zo verwijzen advertenties en trackers op die lijsten niet naar je lokale netwerk. Handmatige blokkades, veiligheidslijsten en themalijsten tonen de blokkeerpagina. Na opslaan kun je dit per lijst wijzigen onder <b>Blokkeerlijsten</b>. Een stil geblokkeerd domein toont ook bij direct bezoek geen blokkeerpagina.')}</div>
    <div class="notice warn"><b>iPhone/iPad zonder installatie:</b> kies <b>NXDOMAIN</b>. Een HTTP-blokkeerpagina is alleen zichtbaar bij echte HTTP-sites. Moderne websites gebruiken HTTPS; zonder een vertrouwde HelderDNS-root-CA toont iOS dan bewust een certificaat- of verbindingsfout, geen eigen blokkeerpagina.</div>
    <div id="portalFields" class="stack" ${usesPortal(cfg.response) ? '' : 'hidden'}>
      <small>Ook bij een HTTP-adres kan je browser eerst HTTPS proberen. Om dan direct de blokkeerpagina te zien, schakel je hieronder HTTPS in en vertrouw je het HelderDNS-rootcertificaat op elk beheerd apparaat.</small>
      ${notice(`De pagina luistert op TCP-poort 80. Blokkeer-IP: <b>${esc(S.portalIP || 'geen IPv4-adres gevonden')}</b>. Sta TCP 80 en bij HTTPS ook TCP 443 toe vanaf je LAN.`)}
      <label class="field">Koptekst<input name="portalTitle" maxlength="120" value="${esc(cfg.portalTitle)}" placeholder="Sorry: Je hebt geen toestemming om deze website te bezoeken."></label>
      <label class="field">Bericht en HTML-fragment<textarea name="portalMessage" maxlength="4000" rows="8" placeholder="De website is geblokkeerd.">${esc(cfg.portalMessage)}</textarea><small>Je kunt gewone tekst of basis-HTML gebruiken, zoals &lt;h2&gt;, &lt;p&gt;, &lt;div&gt;, &lt;strong&gt; en inline stijlen voor kleur, achtergrond, kader, afronding en padding. Scripts, formulieren, afbeeldingen en externe CSS worden verwijderd. HTML wordt opgeschoond voordat het wordt getoond.</small></label>
      <label class="checkboxLine"><input name="portalShowReason" type="checkbox"${checked(cfg.portalShowReason)}> Toon de blokkeerreden (regel of lijst)</label><small>De bron van blokkades uit de HaGeZi Fake-domeinenlijst wordt altijd vermeld, zodat duidelijk is waarom zo'n domein is geblokkeerd.</small>
      <label class="checkboxLine"><input id="httpsPortal" name="httpsPortal" type="checkbox"${checked(cfg.httpsPortal)} ${usesPortal(cfg.response) ? '' : 'disabled'}> Toon de HelderDNS-blokkeerpagina ook voor HTTPS (TLS-inspectie)</label>
      <div id="blockCAInfo" class="stack" ${cfg.httpsPortal ? '' : 'hidden'}>${notice('Dit is optionele TLS-terminatie voor alleen geblokkeerde hosts. Installeer en vertrouw de lokale HelderDNS-root-CA handmatig op ieder beheerd apparaat. De CA kan technisch certificaten voor andere hostnamen ondertekenen; bescherm de LXC-backup en CA-sleutel. Apps met certificate pinning kunnen weigeren. De wijziging gaat direct na opslaan in.')}
        <strong>${S.httpsPortalListening ? 'HTTPS actief op poort 443. Controleer het certificaat op dit apparaat.' : 'HTTPS is nog niet actief. Sla de instellingen op om de pagina te starten.'}</strong>
        ${S.blockCAFingerprint ? `<p class="smaller">SHA-256 root-CA: <code class="break">${esc(S.blockCAFingerprint)}</code></p><a class="btn" href="/api/block-ca.crt" download>Root-CA-certificaat downloaden</a>` : '<p class="smaller">Sla deze instelling op om de CA aan te maken en de vingerafdruk te tonen.</p>'}
        <small>Vergelijk de vingerafdruk met <code>helderdns block-ca-fingerprint</code> in de LXC voordat je de CA vertrouwt. Download bevat alleen het publieke certificaat, nooit de private sleutel.</small>
        <small><b>Windows (Chrome en Edge)</b> · Open na controle <code>certmgr.msc</code> voor je eigen account. Importeer het certificaat onder <b>Vertrouwde basiscertificeringsinstanties → Certificaten</b>. Bij automatische plaatsing kan het onder tussenliggende instanties terechtkomen. Dan blijft de browser waarschuwen.</small>
      </div>
    </div>
    <label class="toggleLine"><span>DNS-cache<small>Bewaar geldige antwoorden tijdelijk in het geheugen.</small></span><input name="cache" class="switch" type="checkbox"${checked(cfg.cache)}></label>
    <div class="divider"></div>${titleRow('Privacy', '', 'lock-keyhole')}
    <label class="field">DNS-logboek bewaren<select name="days">${opts({ 0: 'Uit · alle verzoeken wissen', 1: '1 dag', 3: '3 dagen', 7: '7 dagen', 14: '14 dagen', 30: '30 dagen' }, String(cfg.days))}</select><small>Maximaal circa 500.000 verzoeken. Bij een kortere termijn worden oudere vermeldingen ook nu gewist. Zonder logboek zijn er geen statistieken.</small></label>
    <button type="submit" class="btn primary">${ic('save', 16)}Instellingen opslaan</button></form>`;
  const backup = S.demo ? '' : `<div class="stack"><div class="actions">${btn('backup-export', 'download', 'Versleutelde configuratieback-up')}${btn('backup-pick', 'upload', 'Configuratie herstellen')}</div><input id="backupFile" type="file" accept=".helderdns-backup,text/plain" hidden><small>Omvat DNS-instellingen, regels, lokale records, apparaatprofielen, beleidsprofielen, tijdschema’s en lijstconfiguratie. Het bestand is met een eigen wachtwoord versleuteld. DNS-logboek, accounts en TLS-certificaten en de private HTTPS-blokkeer-CA-sleutel zijn geen onderdeel van deze configuratieback-up; bij herstel op een andere LXC moet je diens CA op clients vertrouwen. Lokale logboeken blijven staan (onder de herstelde bewaartermijn) en blokkeellijsten worden opnieuw opgehaald.</small></div>`;
  const tools = `<section class="panel pad stack">${titleRow('Beheer', '', 'settings-2')}<div class="actions">${btn('cache', 'rotate-ccw', 'Cache legen')}${btn('clear', 'trash-2', 'Logboek wissen', 'danger')}</div>
    ${S.demo ? notice('Voorbeeldomgeving zonder DNS-dienst of echte accounts. Wijzigingen zijn tijdelijk. Gebruik geen privégegevens.') : ''}
    <p>Op de MikroTik: geef bij <b>IP → DHCP Server → Networks</b> het vaste IP-adres van HelderDNS op als enige DNS-server voor de clients. Zie <b>installatie.md</b> voor IPv6, updates en herstel.</p></section>`;
  return `<div class="optionsGrid">${dns}<div class="stack">${info}${extensionTokens}${tools}${auth}</div></div>${backupPanel(backup)}`;
}
async function renderPage() {
  if (['domeinen', 'logboek', 'veiligheid', 'beleid'].includes(page) && !reportsTab()) {
    const devices = await get('groups', { by: 'client' });
    clientChoices = devices.rows.map((x) => x.key);
  }
  switch (page) {
    case 'overzicht': {
      const [a, g] = await Promise.all([get('stats'), get('log')]);
      clientChoices = a.devices.map((g) => g.key);
      const first =
        !a.summary.n && S.config.settings.days
          ? notice(
              'Wacht op de eerste DNS-verzoeken. Stel <b>' +
                esc(S.ips[0] || 'het containeradres') +
                '</b> rechtstreeks op één testapparaat in als DNS-server en vraag <b>controle.helderdns.test</b> op.'
            )
          : '';
      return (
        first +
        metrics(a) +
        `<div class="charts">${chart(a)}${donut(a.summary)}</div><div class="half">${ranking(a.domains, false)}${ranking(a.devices, true)}</div>` +
        eventTable(g, true) +
        moreStats(a)
      );
    }
    case 'logboek':
      return eventTable(await get('log', f));
    case 'apparaten':
    case 'domeinen':
      return browse();
    case 'veiligheid':
      return safety();
    case 'regels':
      return rules();
    case 'beleid':
      return policyPage();
    case 'lijsten':
      return lists();
    case 'lokaal':
      return records();
    case 'updates':
      return updatesPanel();
    case 'instellingen':
      return settings();
  }
}
async function load(soft = false) {
  const token = ++cycle;
  pending = true;
  clearTimeout(refreshTimer);
  if (!soft) {
    $('[data-action="refresh"]')?.classList.add('spinning');
    $('#content').setAttribute('aria-busy', 'true');
  }
  try {
    const next = await request('state');
    if (token !== cycle) return;
    S = next;
    const html = await renderPage();
    if (token !== cycle) return;
    const active = document.activeElement,
      search = active?.id === 'search',
      caret = search ? [active.selectionStart, active.selectionEnd] : null;
    $('#loading').hidden = $('#login').hidden = true;
    $('#app').hidden = false;
    loaded = true;
    sidebar();
    header();
    notices();
    $('#content').innerHTML = html;
    if (!S.demo && S.user?.role === 'viewer') {
      const allowed = new Set([
        'nav',
        'tab',
        'refresh',
        'event',
        'device',
        'domain',
        'blocked-domains',
        'querytype',
        'full-log',
        'status',
        'clear-domain',
        'reset-filters',
        'prev',
        'next',
        'series',
        'pick-report',
        'wipe-report',
        'about',
        'menu',
        'close-menu',
      ]);
      $$('button[data-action]', $('#content')).forEach((el) => {
        if (!allowed.has(el.dataset.action)) el.hidden = true;
      });
      $$('[data-toggle]', $('#content')).forEach((el) => {
        el.disabled = true;
      });
    }
    insidePlot = false;
    bindPlot();
    if (search && $('#search')) {
      $('#search').focus({ preventScroll: true });
      $('#search').setSelectionRange(...caret);
    }
  } catch (err) {
    if (token !== cycle) return;
    if (!loaded) {
      $('#loading').hidden = false;
      $('#loading').innerHTML = empty(
        'Kan HelderDNS niet laden',
        err.message,
        'triangle-alert',
        btn('refresh', 'refresh-cw', 'Opnieuw proberen')
      );
    } else if (['queued', 'running'].includes(S?.updateProgress?.state) && err.cause === 'offline') {
      showRestartNotice();
    } else if (!soft) {
      $('#content').innerHTML =
        `<div class="panel">${empty('Pagina niet beschikbaar', err.message, 'triangle-alert', btn('refresh', 'refresh-cw', 'Opnieuw proberen'))}</div>`;
      sidebar();
      header();
    } else toast(err.message, true);
  } finally {
    if (token === cycle) {
      pending = false;
      $('#content').removeAttribute('aria-busy');
      $('[data-action="refresh"]')?.classList.remove('spinning');
      if (['lijsten', 'updates'].includes(page) && S?.updating && !['queued', 'running'].includes(S.updateProgress?.state))
        refreshTimer = setTimeout(() => {
          if (!dialog.open && !document.activeElement?.matches('[data-feed-response]')) load(true);
        }, 1000);
    }
  }
}
// Explicit confirmations for exceptions, destructive changes and pausing.
function modal(title, body, submit = '', handle = null, tone = 'primary') {
  dialog.innerHTML = `<form id="dialogForm"><div class="modalHead"><h2 id="dialogTitle">${esc(title)}</h2>${iconBtn('close', 'x', 'Sluiten')}</div><div class="modalBody">${body}<div class="form-error" id="formError" role="alert"></div></div>${submit ? `<div class="modalFoot">${btn('close', '', 'Annuleren')}<button type="submit" class="btn ${tone}">${esc(submit)}</button></div>` : ''}</form>`;
  const form = $('#dialogForm');
  form.onsubmit = async (e) => {
    e.preventDefault();
    if (!handle) return;
    const b = $('[type=submit]', form);
    b.disabled = true;
    $('#formError').textContent = '';
    try {
      await handle(Object.fromEntries(new FormData(form)), form);
    } catch (err) {
      if (dialog.open) $('#formError').textContent = err.message;
      else toast(err.message, true);
    } finally {
      b.disabled = false;
    }
  };
  if (!dialog.open) dialog.showModal();
  dialog.scrollTop = 0;
  const input = $('textarea, input:not([type=checkbox]):not([readonly])', form);
  if (input) input.focus();
}
function confirmAction(title, text, confirm, fn, tone = 'red') {
  modal(title, `<p class="break">${text}</p>`, confirm, fn, tone);
}
const domainInput = (domain = '', readOnly = false) =>
  `<label class="field">Domeinnaam<input name="domain" placeholder="voorbeeld.nl" required spellcheck="false" maxlength="253" autocapitalize="none" value="${esc(domain)}" ${readOnly ? 'readonly' : ''}><small>Gebruik alleen de naam, zonder https:// of een pad.</small></label>`;
function ipField(ip = '', fixed = false, required = false) {
  const known = [...new Set([...Object.keys(S.config.clients), ...clientChoices])];
  return `<label class="field">${required ? 'IP-adres van het apparaat' : 'Apparaat (optioneel)'}<input list="knownClients" name="client" value="${esc(ip)}" spellcheck="false" ${fixed ? 'readonly' : ''} ${required ? 'required' : ''} maxlength="45" placeholder="${required ? '192.168.178.21' : 'Alle apparaten'}"><datalist id="knownClients">${known.map((x) => `<option value="${esc(x)}">${esc(profile(x).name || '')}</option>`).join('')}</datalist>${required ? '' : `<small>${fixed ? (ip ? 'Alleen voor dit IP-adres.' : 'Geldt voor alle apparaten.') : 'Kies of typ een IP-adres. Laat leeg voor het hele netwerk.'}</small>`}</label>`;
}
// Strip paths and query strings in the browser so only hostnames reach the API.
function ruleDomains(input) {
  const domains = new Set();
  for (const [index, raw] of input.split(/\r?\n/).entries()) {
    const line = raw.trim();
    if (!line) continue;
    // Commas and semicolons are also valid inside URLs.
    const items = /[/?#]/.test(line) ? [line] : line.split(/[,;\s]+/);
    for (const item of items) {
      if (!item) continue;
      let host;
      try {
        if (/[\s\\]/.test(item) || item.startsWith('/') || /[,;]https?:\/\//i.test(item)) throw Error();
        const url = new URL(/^https?:\/\//i.test(item) ? item : 'https://' + item);
        host = url.hostname.replace(/\.$/, '');
        if (url.username || url.password || host.length > 253 || !host.includes('.') ||
            /^\d+(\.\d+){3}$/.test(host) ||
            host.split('.').some((label) => !/^[a-z0-9_](?:[a-z0-9_-]{0,61}[a-z0-9_])?$/.test(label))) throw Error();
      } catch {
        throw Error(`Regel ${index + 1} is ongeldig. Vul een domein of één http(s)-URL per regel in.`);
      }
      domains.add(host);
    }
  }
  if (!domains.size) throw Error('Vul minstens één domein of URL in.');
  return [...domains];
}

function ruleDialog(action = 'block', domain = '', ip = '', old = null) {
  const choices = opts({ block: 'Blokkeren', allow: 'Toestaan' }, action);
  const field = old ? domainInput(domain, true) :
    `<label class="field">Domeinen of URL’s<textarea name="domains" rows="5" required spellcheck="false" autocapitalize="none" placeholder="voorbeeld.nl&#10;https://www.voorbeeld.org/nieuws">${esc(domain)}</textarea>
    <small>Plak één URL per regel. Losse domeinen mogen ook met komma’s, puntkomma’s of spaties ertussen. Alleen de hostnaam telt. De regel geldt voor de hele host, inclusief alle pagina’s.</small></label>
    <small id="domainCount" role="status"></small>`;
  modal(
    old ? 'Regel bewerken' : action === 'allow' ? 'Domeinen toestaan' : 'Domeinen blokkeren',
    field +
      `<label class="field">Actie<select name="action">${choices}</select></label>` +
      ipField(ip, !!old) +
      `<label class="checkboxLine"><input type="checkbox" name="sub" ${checked(old ? old.sub : true)}>Ook toepassen op subdomeinen</label>` +
      '<small>De gekozen instellingen gelden voor alle ingevoerde domeinen en alle DNS-recordtypen. Een bestaande regel voor hetzelfde domein en apparaat wordt vervangen.</small>',
    old ? 'Regel opslaan' : 'Regels opslaan',
    (x) => {
      if (old) return commit('rule', { ...x, sub: !!x.sub }, 'Filterregel opgeslagen.');
      const domains = ruleDomains(x.domains);
      return commit('rules', { ...x, domains, sub: !!x.sub },
        domains.length === 1 ? 'Filterregel opgeslagen.' : `${num(domains.length)} filterregels opgeslagen.`);
    }
  );
  if (!old) {
    const input = $('textarea[name="domains"]', dialog);
    const updateCount = () => {
      $('#formError').textContent = '';
      try {
        const count = input.value.trim() ? ruleDomains(input.value).length : 0;
        $('#domainCount').textContent = count === 1 ? '1 uniek domein' : `${num(count)} unieke domeinen`;
      } catch (err) {
        $('#domainCount').textContent = err.message;
      }
    };
    input.addEventListener('input', updateCount);
    updateCount();
  }
}
function recordDialog(record) {
  modal(
    record ? 'Lokaal record bewerken' : 'Lokaal record toevoegen',
    domainInput(record?.domain, !!record) +
      `<label class="field">IPv4- of IPv6-adres<input name="ip" spellcheck="false" required value="${esc(record?.ip)}" placeholder="192.168.178.12" maxlength="45"></label><small>Dit vervangt het eventuele bestaande record voor dezelfde naam.</small>`,
    'Record opslaan',
    (x) => commit('record', x, 'Lokaal record opgeslagen.')
  );
}
function clientDialog(ip = '') {
  const cl = profile(ip);
  modal(
    ip ? 'Apparaat bewerken' : 'Apparaat benoemen',
    ipField(ip, !!ip, true) +
      `<label class="field">Weergavenaam<input name="name" maxlength="64" placeholder="Bijv. Laptop woonkamer" value="${esc(cl.name)}"></label><label class="field">Type<select name="kind">${opts(kinds, cl.kind || 'monitor')}</select></label><label class="field">Beleidsschema<select name="scheduleId"><option value="">Standaardschema voor het netwerk</option>${(S.config.schedules || []).map((s) => `<option value="${esc(s.id)}"${selected(cl.scheduleId === s.id)}>${esc(s.name)}</option>`).join('')}</select><small>Wijs hetzelfde schema toe aan meerdere apparaten om ze samen te beheren. Koppel bij voorkeur een vaste DHCP-reservering.</small></label><label class="toggleLine"><span>Uitzonderen van filtering<small>Hiermee schakel je blokkades voor dit IP-adres uit, ook veiligheidslijsten en profielcategorieën. DNS-logging volgt de algemene instelling.</small></span><input type="checkbox" class="switch" name="bypass" ${checked(cl.bypass)}></label>` +
      notice(
        'Koppel dit IP-adres op je router aan een vaste DHCP-lease. Anders kan de regel op een ander apparaat terechtkomen.'
      ),
    'Opslaan',
    (x) =>
      commit(
        'client',
        { ip: x.client, name: x.name, kind: x.kind, bypass: !!x.bypass, scheduleId: x.scheduleId || '' },
        'Apparaatprofiel opgeslagen.'
      )
  );
  if (!ip)
    $('input[name=client]', dialog).onchange = (e) => {
      const cl = profile(e.target.value);
      $('input[name=name]', dialog).value = cl.name || '';
      $('select[name=kind]', dialog).value = cl.kind || 'monitor';
      $('select[name=scheduleId]', dialog).value = cl.scheduleId || '';
      $('input[name=bypass]', dialog).checked = !!cl.bypass;
    };
}
function queryDialog(e) {
  if (!e) return;
  modal(
    'DNS-verzoek',
    `<div>${pair('Domein', esc(e.domain))}${pair('Apparaat', esc(displayName(e.ip)))}${profile(e.ip).name ? pair('IP-adres', esc(e.ip)) : ''}${pair('Tijd', esc(date(e.at) + ' · ' + shortTime(e.at)))}${pair('Type', esc(e.type))}${pair('Status', status(e.status))}${pair('Bron', esc(e.reason))}${pair('Antwoordcode', esc(e.rcode))}${pair('Verwerking', dec(e.us / 1000, 2) + ' ms')}</div><div class="actions">${btn('allow', 'shield-check', 'Toestaan', '', `data-key="${esc(e.domain)}" data-ip="${esc(e.ip)}"`)}${btn('block', 'ban', 'Blokkeren', 'danger', `data-key="${esc(e.domain)}" data-ip="${esc(e.ip)}"`)}</div><small>Deze DNS-aanvraag bewijst niet dat iemand de site heeft bezocht. Apps, voorladen en achtergrondprocessen vragen ook domeinen op.</small>`
  );
}
function checkDialog() {
  modal(
    'Domein testen',
    domainInput() +
      ipField() +
      '<small>Controleert de huidige regels, lijsten en lokale records. Er wordt geen DNS-verzoek verstuurd en er worden geen aliassen gevolgd.</small><div id="checkResult" aria-live="polite" hidden></div>',
    'Controleren',
    async (x) => {
      const result = $('#checkResult');
      result.hidden = true;
      const d = await get('check', x);
      result.hidden = false;
      result.innerHTML = notice(
        `<b>${{ allow: 'Toegestaan', pass: 'Niet geblokkeerd', block: 'Geblokkeerd', local: 'Lokaal antwoord' }[d.action]}</b><br>${esc(d.reason)}`,
        d.action === 'block' ? 'warn' : 'good'
      );
    }
  );
}
function addListDialog() {
  if (S.demo) {
    modal(
      'Blokkeerlijst toevoegen',
      notice(
        'In de demo worden geen externe lijsten gedownload. Je kunt de twee voorbeeldlijsten wel in- en uitschakelen.'
      ) +
        '<p>Op je eigen server kun je een lijst een naam geven, een openbare HTTPS-link invoeren en kiezen of de lijst ook in Veiligheid moet meetellen.</p>'
    );
    return;
  }
  modal(
    'Blokkeerlijst toevoegen',
    `<label class="field">Naam<input name="name" required maxlength="64" placeholder="Bijv. Extra phishinglijst"></label><label class="field">Directe HTTPS-link<input name="url" required type="url" placeholder="https://voorbeeld.nl/hosts.txt" maxlength="1024" spellcheck="false"><small>Openbaar tekstbestand. Geen sleutels of inloggegevens in de link. Maximaal 24 MiB per bestand en 3 miljoen lijstregels in totaal.</small></label><label class="field">Categorie<select name="category">${opts({ general: 'Algemene lijst', security: 'Veiligheid · algemeen', threat: 'Dreigingsinformatie', adult: 'Volwassen inhoud', gambling: 'Gokken', social: 'Sociale netwerken', piracy: 'Piraterij en illegale streaming' }, 'general')}</select><small>De categorie kan via een beleidsprofiel alleen op ingestelde tijden actief zijn.</small></label><label class="field">Markering<select name="kind">${opts({ general: 'Algemene blokkade', security: 'Veiligheidsmelding in dashboard' }, 'general')}</select><small>Kies Veiligheidsmelding alleen voor een bron over phishing/malware. Dit label verandert niets aan de blocklistmatching.</small></label><label class="checkboxLine"><input type="checkbox" name="enabled" checked> Altijd actief, ook buiten een tijdschema</label><small>Als je dit uitzet, wordt de feed alleen gebruikt door een actief profiel dat de gekozen categorie bevat.</small>`,
    'Toevoegen',
    (x) => commit('list', { ...x, enabled: x.enabled === 'on' }, 'Lijst toegevoegd. De download start op de achtergrond.')
  );
}
function passwordDialog() {
  modal(
    'Wachtwoord wijzigen',
    `<label class="field">Huidig wachtwoord<input name="old" autocomplete="current-password" type="password" required maxlength="256"></label><label class="field">Nieuw wachtwoord<input name="password" autocomplete="new-password" type="password" required minlength="12" maxlength="256"><small>Minimaal 12 tekens. Kies een uniek wachtwoord.</small></label><label class="field">Herhaal het wachtwoord<input name="again" autocomplete="new-password" type="password" required maxlength="256"></label><p>Andere sessies worden uitgelogd.</p>`,
    'Wijzigen',
    (x) => {
      if (x.password !== x.again) throw Error('De wachtwoorden komen niet overeen.');
      return commit('password', { old: x.old, password: x.password }, 'Wachtwoord gewijzigd.');
    }
  );
}
function addUserDialog() {
  modal(
    'Gebruiker toevoegen',
    `<label class="field">Gebruikersnaam<input name="username" required minlength="3" maxlength="32" pattern="[A-Za-z0-9][A-Za-z0-9._-]{2,31}" autocomplete="off" spellcheck="false"><small>3–32 letters, cijfers, punt, streepje of underscore.</small></label>
    <label class="field">Rechten<select name="role">${opts({ admin: 'Beheerder · volledige toegang', viewer: 'Alleen-lezen · dashboard en logboek' }, 'viewer')}</select></label>
    <small>Er wordt een sterk, eenmalig wachtwoord gemaakt. Deel dit veilig; de gebruiker kan het na aanmelding wijzigen.</small>`,
    'Account maken',
    async (x) => {
      const result = await request('users', { username: x.username, role: x.role });
      await load();
      modal(
        'Account aangemaakt',
        `<p>Bewaar dit tijdelijke wachtwoord en deel het via een beveiligd kanaal. Het wordt maar één keer getoond.</p><label class="field">Gebruikersnaam<input readonly value="${esc(result.username)}"></label><label class="field">Eenmalig wachtwoord<input readonly value="${esc(result.password)}"></label><p>Laat de gebruiker na het inloggen direct een eigen wachtwoord instellen en optioneel 2FA activeren.</p>`
      );
    }
  );
}
function totpEnableDialog() {
  modal(
    'Authenticator instellen',
    `<label class="field">Huidig wachtwoord<input name="password" type="password" autocomplete="current-password" required maxlength="256"></label><small>Na bevestiging blijft aanmelden met een authenticatorcode verplicht totdat je 2FA uitschakelt.</small>`,
    'Sleutel tonen',
    async (x) => {
      const setup = await request('totp/setup', { password: x.password });
      modal(
        'Authenticator bevestigen',
        `<p>Voeg HelderDNS handmatig toe in je TOTP-app met deze geheime sleutel. Bewaar hem niet in een gedeelde notitie.</p><label class="field">Geheime sleutel<input readonly value="${esc(setup.secret)}"></label><p>Type daarna de actuele 6-cijferige code uit je authenticator om 2FA te activeren.</p><label class="field">Authenticatorcode<input name="code" inputmode="numeric" autocomplete="one-time-code" pattern="[0-9]{6}" minlength="6" maxlength="6" required></label><small>Compatibel met TOTP, SHA-1, 6 cijfers en een tijdstap van 30 seconden. Controleer eerst dat je hersteltoegang tot de app hebt.</small>`,
        '2FA activeren',
        async (v) => {
          await request('totp/enable', { code: v.code });
          dialog.close();
          toast('Tweestapsverificatie is ingeschakeld.');
          await load();
        }
      );
    }
  );
}
function totpDisableDialog() {
  modal(
    '2FA uitschakelen',
    `<p>Bevestig met je wachtwoord en de huidige authenticatorcode.</p><label class="field">Huidig wachtwoord<input name="password" type="password" autocomplete="current-password" required maxlength="256"></label><label class="field">Authenticatorcode<input name="code" inputmode="numeric" autocomplete="one-time-code" pattern="[0-9]{6}" minlength="6" maxlength="6" required></label>`,
    '2FA uitschakelen',
    async (x) => {
      await request('totp/disable', x);
      dialog.close();
      toast('Tweestapsverificatie uitgeschakeld.');
      await load();
    },
    'red'
  );
}
async function readReport(file) {
  if (!file) return;
  if (file.size > 160000) throw Error('Kies een klein JSON-rapport van Formulierwacht.');
  let data;
  try {
    data = JSON.parse(await file.text());
  } catch {
    throw Error('Het bestand is geen geldig JSON-rapport.');
  }
  if (
    data?.format !== 'helderdns-formulieren-1' ||
    !Array.isArray(data.rows) ||
    data.rows.length > 200 ||
    data.rows.some(
      (r) =>
        !r ||
        typeof r.host !== 'string' ||
        !/^[a-z0-9.\[\]:_-]{1,253}$/i.test(r.host) ||
        !['http-page', 'http-form'].includes(r.issue) ||
        typeof r.day !== 'string' ||
        !/^\d{4}-\d{2}-\d{2}$/.test(r.day)
    )
  ) {
    throw Error('Kies een ongewijzigd rapport van Formulierwacht.');
  }
  report = data.rows.map(({ host, issue, day }) => ({ host, issue, day }));
  $('#content').innerHTML =
    tabs('forms', { dns: 'DNS-meldingen', forms: 'Onveilige formulieren' }) + formsPanel();
  toast('Rapport lokaal geopend.');
}
function usesPortal(response) {
  return response === 'portal' || response === 'smart';
}
function settingsSubmit(form) {
  const x = Object.fromEntries(new FormData(form));
  x.days = Number(x.days);
  x.cache = !!x.cache;
  x.portalShowReason = !!x.portalShowReason;
  x.httpsPortal = !!x.httpsPortal;
  const save = () => commit('settings', x, x.httpsPortal && !S.httpsPortalListening ? 'HTTPS-blokkeerpagina gestart. Controleer het rootcertificaat op elk beheerd apparaat.' : 'Instellingen opgeslagen.');
  if (x.days < S.config.settings.days) {
    confirmAction(
      'Bewaartermijn verkorten',
      x.days
        ? `Verzoeken ouder dan ${x.days} dag(en) worden meteen verwijderd. Dit kun je niet ongedaan maken.`
        : 'Alle DNS-verzoeken en statistieken worden verwijderd. Nieuwe verzoeken worden niet bewaard. De filter blijft werken.',
      'Bevestigen',
      save
    );
    return;
  }
  save().catch((err) => toast(err.message, true));
}
function pauseDialog() {
  modal(
    'Filter pauzeren',
    '<p>Alle apparaten krijgen tijdelijk ongefilterde DNS-antwoorden. Ook veiligheidslijsten zijn uitgeschakeld. Het logboek blijft ongewijzigd.</p><div class="choices">' +
      [5, 15, 30, 60, 120]
        .map(
          (m) =>
            `<button type="button" data-action="set-pause" data-key="${m}" class="choice">${ic('clock', 17)}${m < 60 ? m + ' minuten' : m / 60 + ' uur'}<small>Tot ${time(S.now + m * 60)}</small>${ic('chevron-right', 15)}</button>`
        )
        .join('') +
      '</div>'
  );
}
function clearFilters() {
  f = {
    ...newFilter(),
    ...(detail() ? (page === 'apparaten' ? { client: f.client } : { domain: f.domain }) : {}),
  };
  load();
}
document.addEventListener('click', async (e) => {
  const button = e.target.closest('[data-action]');
  if (!button || button.disabled || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
  e.preventDefault();
  const { action, key, ip, to, index, kind, name } = button.dataset;
  try {
    switch (action) {
      case 'eye': {
        const field = $('#loginPassword'),
          hidden = field.type === 'password';
        field.type = hidden ? 'text' : 'password';
        button.innerHTML = ic(hidden ? 'eye-off' : 'eye', 18);
        button.setAttribute('aria-label', hidden ? 'Wachtwoord verbergen' : 'Wachtwoord tonen');
        break;
      }
      case 'menu':
        document.body.classList.add('menuOpen');
        break;
      case 'close-menu':
        document.body.classList.remove('menuOpen');
        break;
      case 'nav':
        nav(to);
        break;
      case 'close':
        dialog.close();
        break;
      case 'back':
        nav(page);
        break;
      case 'live':
        auto = !auto;
        header();
        toast(auto ? 'Automatisch vernieuwen aan.' : 'Weergave stilgezet. De DNS-dienst blijft actief.');
        if (auto) await load();
        break;
      case 'refresh':
        await load();
        break;
      case 'scan-network':
        confirmAction('Netwerk scannen?', 'HelderDNS controleert op verzoek maximaal 2048 privéadressen binnen HD_LAN met ICMP-ping en TCP-poort 53. Dit is geen volledige apparaatscan of DNS-lektest. Apparaten die ping blokkeren én geen TCP 53 aanbieden kunnen ontbreken.', 'Scan starten', async () => {
          const result = await request('discovery/scan', {});
          dialog.close();
          toast(`${num(result.responded)} IP-adressen met een waargenomen signaal.`);
          await load();
        }, 'primary');
        break;
      case 'device':
        nav('apparaten', { client: key });
        break;
      case 'domain':
        nav('domeinen', { domain: key });
        break;
      case 'blocked-domains':
        nav('domeinen', { status: 'blocked' });
        break;
      case 'querytype':
        nav('logboek', { type: key });
        break;
      case 'full-log':
        nav('logboek', { client: f.client, domain: f.domain });
        break;
      case 'status':
        nav('logboek', { status: key });
        break;
      case 'event':
        queryDialog(lastEvents[Number(index)]);
        break;
      case 'clear-domain':
        f.domain = '';
        f.page = 1;
        await load();
        break;
      case 'reset-filters':
        clearFilters();
        break;
      case 'prev':
      case 'next':
        f.page = Math.max(1, f.page + (action === 'next' ? 1 : -1));
        await load();
        $('.tablePanel')?.scrollIntoView({ block: 'start' });
        break;
      case 'tab':
        nav(page, {}, true, key);
        break;
      case 'series':
        if (key === 'allowed') {
          showAllowed = !showAllowed;
          if (!showAllowed) showBlocked = true;
        } else {
          showBlocked = !showBlocked;
          if (!showBlocked) showAllowed = true;
        }
        $('.chartPanel').outerHTML = chart(plotData.a);
        insidePlot = false;
        bindPlot();
        break;
      case 'pause':
        document.body.classList.remove('menuOpen');
        pauseDialog();
        break;
      case 'resume':
        await commit('pause', { minutes: 0 }, 'Bescherming hervat.');
        break;
      case 'set-pause':
        await commit('pause', { minutes: Number(key) }, 'Filter tijdelijk gepauzeerd.');
        break;
      case 'block':
      case 'allow':
      case 'rule':
        ruleDialog(
          action === 'allow' || (action === 'rule' && tab === 'allow') ? 'allow' : 'block',
          key || '',
          ip || ''
        );
        break;
      case 'edit-rule': {
        const r = S.config.rules.find((r) => r.id === key);
        if (r) ruleDialog(r.action, r.domain, r.client, r);
        break;
      }
      case 'check':
        checkDialog();
        break;
      case 'record':
      case 'edit-record':
        recordDialog(S.config.records.find((r) => r.id === key));
        break;
      case 'edit-client':
        clientDialog(key);
        break;
      case 'add-policy-profile':
        policyProfileDialog();
        break;
      case 'edit-policy-profile':
        policyProfileDialog(S.config.policyProfiles.find((x) => x.id === key));
        break;
      case 'add-policy-schedule':
        policyScheduleDialog();
        break;
      case 'edit-policy-schedule':
        policyScheduleDialog(S.config.schedules.find((x) => x.id === key));
        break;
      case 'save-default-schedule':
        await request('policy-default', { id: $('#defaultPolicySchedule').value });
        toast('Standaardschema opgeslagen.');
        await load();
        break;
      case 'delete':
        confirmAction(
          'Verwijderen?',
          `Wil je <b>${esc(name)}</b> verwijderen? Dit werkt onmiddellijk voor nieuwe verzoeken.`,
          'Verwijderen',
          () => commit('delete', { kind, id: key }, 'Verwijderd.')
        );
        break;
      case 'add-list':
        addListDialog();
        break;
      case 'create-api-token':
        createExtensionTokenDialog();
        break;
      case 'revoke-api-token':
        confirmAction('Extensietoken intrekken?', `De extensie <b>${esc(name)}</b> kan daarna niet meer met HelderDNS verbinden.`, 'Intrekken', async () => {
          await request('tokens/revoke', { id: key });
          dialog.close();
          toast('Extensietoken ingetrokken.');
          await load();
        });
        break;
      case 'copy-api-token': {
        const secret = $('#extensionTokenSecret', dialog)?.value;
        if (!secret) throw Error('Het token is niet meer beschikbaar; maak een nieuw token.');
        await navigator.clipboard.writeText(secret);
        toast('Token gekopieerd.');
        break;
      }
      case 'github-check':
        button.disabled = true;
        try {
          const result = await get('github-check');
          if (!S || result.currentVersion !== S.version) break;
          S.github = result;
          sidebar();
          if (page === 'updates') $('#content').innerHTML = updatesPanel();
          toast(result.checkFailed ? 'De versiecontrole is mislukt.' : availableUpdate() ? 'Nieuwe versie ' + availableUpdate() + ' gevonden.' : 'Geen nieuwere versie gevonden.');
        } finally {
          button.disabled = false;
        }
        break;
      case 'github-update':
        if (S.demo) { toast('Bijwerken is uitgeschakeld in de demo.', true); break; }
        button.disabled = true;
        try {
          await request('update', {});
        } catch (err) {
          await load(true);
          throw err;
        }
        await load(true);
        toast('GitHub-update gestart. Volg de fasen en voortgang hieronder; tijdens de herstart kan het dashboard kort niet bereikbaar zijn.');
        break;
      case 'retry-list':
        await commit('refresh', { id: button.dataset.id }, 'Deze lijst wordt opnieuw geladen.');
        break;
      case 'update-lists':
        if (S.demo) toast('De demo gebruikt vaste voorbeeldlijsten.');
        else await commit('refresh', {}, 'Bijwerken aangevraagd.');
        break;
      case 'pick-report':
        $('#report').click();
        break;
      case 'backup-export':
        modal(
          'Versleutelde backup maken',
          '<p>Stel een uniek wachtwoord in van minimaal 12 tekens. Zonder dit wachtwoord is het bestand niet te herstellen. Bewaar backup en wachtwoord apart.</p><label class="field">Backupwachtwoord<input type="password" name="password" minlength="12" maxlength="128" autocomplete="new-password" required></label><label class="field">Herhaal wachtwoord<input type="password" name="confirm" minlength="12" maxlength="128" autocomplete="new-password" required></label>',
          'Backup downloaden',
          async (x) => {
            if (x.password !== x.confirm) throw Error('De wachtwoorden komen niet overeen.');
            const result = await request('backup/export', { password: x.password });
            const blob = new Blob([result.backup + '\\n'], { type: 'application/octet-stream' });
            const url = URL.createObjectURL(blob);
            const link = document.createElement('a');
            link.href = url;
            link.download = `helderdns-config-${new Date().toISOString().slice(0, 10)}.helderdns-backup`;
            link.click();
            setTimeout(() => URL.revokeObjectURL(url), 1000);
            dialog.close();
            toast('Versleutelde configuratieback-up gedownload.');
            if (S && result.status && $('#backupTimes')) {
              S.backup = result.status;
              $('#backupTimes').innerHTML = backupTimes();
            }
          }
        );
        break;
      case 'backup-pick':
        $('#backupFile').click();
        break;
      case 'wipe-report':
        report = null;
        await load();
        break;
      case 'cache':
        await commit('cache', {}, 'DNS-cache geleegd.');
        break;
      case 'clear':
        confirmAction(
          'Logboek wissen?',
          'Alle DNS-verzoeken en statistieken worden definitief uit het actieve logboek verwijderd. Instellingen, regels en apparaatnamen blijven behouden.',
          'Logboek wissen',
          () => commit('clear', {}, 'Logboek gewist.')
        );
        break;
      case 'password':
        passwordDialog();
        break;
      case 'add-user':
        addUserDialog();
        break;
      case 'delete-user':
        confirmAction(
          'Account verwijderen?',
          `Wil je account <b>${esc(name)}</b> verwijderen? Alle actieve sessies van deze gebruiker worden ingetrokken.`,
          'Account verwijderen',
          async () => {
            await request('users/delete', { username: name });
            dialog.close();
            toast('Account verwijderd.');
            await load();
          }
        );
        break;
      case 'totp-enable':
        totpEnableDialog();
        break;
      case 'totp-disable':
        totpDisableDialog();
        break;
      case 'logout':
        await request('logout', {});
        showLogin();
        break;
      case 'about':
        modal(
          'Over deze demo',
          notice(
            'Je bekijkt een interactieve demo met fictieve apparaten en voorbeeldverzoeken. Er is geen actieve DNS-server en er worden geen lijsten gedownload.'
          ) +
            '<p>Wijzigingen zijn tijdelijk. Vul geen persoonlijke gegevens in. Je eigen installatie gebruikt HTTPS en een uniek wachtwoord. Volg de stappen in <b>installatie.md</b>.</p>'
        );
        break;
    }
  } catch (err) {
    if (dialog.open) $('#formError').textContent = err.message;
    else toast(err.message, true);
  }
});
document.addEventListener('change', async (e) => {
  const el = e.target;
  try {
    if (el.id === 'range') {
      period = el.value;
      f.page = 1;
      await load();
    }
    if (el.id === 'localRecordSort') {
      localRecordSort = el.value;
      await load();
    }
    if (el.dataset.filter) {
      f[el.dataset.filter] = el.value;
      f.page = 1;
      await load();
    }
    if (el.id === 'upstream') {
      $('#customField').hidden = el.value !== 'custom';
      $('input[name=custom]').required = el.value === 'custom';
    }
    if (el.id === 'response') {
      $('#smartInfo').hidden = el.value !== 'smart';
      $('#portalFields').hidden = !usesPortal(el.value);
      $('input[name="httpsPortal"]').disabled = !usesPortal(el.value);
    }
    if (el.id === 'httpsPortal') $('#blockCAInfo').hidden = !el.checked;
    if (el.hasAttribute('data-account-role')) {
      el.disabled = true;
      try {
        await request('users/role', { username: el.dataset.username, role: el.value });
        await load();
      } catch (err) {
        el.value = el.dataset.current;
        throw err;
      }
    }
    if (el.dataset.feedResponse) {
      const id = el.dataset.feedResponse;
      pendingResponses.set(id, el.value);
      el.disabled = true;
      try {
        await request('list-response', { id, response: el.value });
        toast('Blokkeerantwoord opgeslagen.');
      } finally {
        pendingResponses.delete(id);
        await load(true);
      }
    }
    if (el.dataset.toggle) {
      const id = el.dataset.toggle, enabled = el.checked;
      pendingToggles.set(id, enabled);
      el.disabled = true;
      el.closest('.feedRow').querySelector('.feedProgress').textContent = feedProgress(id);
      try {
        await request('toggle', { id, enabled });
        toast(enabled ? (S.demo ? 'Lijst ingeschakeld.' : 'Lijst ingeschakeld. Domeinscan aangevraagd.') : 'Lijst uitgeschakeld.');
      } catch (err) {
        toast(err.message, true);
      } finally {
        pendingToggles.delete(id);
        await load(true);
      }
    }
    if (el.id === 'report') {
      await readReport(el.files[0]);
      el.value = '';
    }
    if (el.id === 'backupFile' && el.files?.[0]) {
      const file = el.files[0];
      el.value = '';
      if (file.size > 4 * 1024 * 1024) throw Error('Dit backupbestand is te groot.');
      const backupText = await file.text();
      modal(
        'Configuratie herstellen?',
        '<p><b>Dit vervangt de huidige DNS-instellingen, regels, lokale records, apparaatprofielen, beleidsprofielen, tijdschema’s en blokkeerlijstconfiguratie.</b> Bestaande DNS-logboeken, gebruikersaccounts en TLS-certificaten/CA-sleutel worden niet uit de backup gehaald of vervangen; bewaartermijninstellingen uit de backup gelden wel. Lijstinhoud wordt na herstel opnieuw gedownload. Als HTTPS-blokkade in de backup aanstaat, vertrouw dan de CA van deze server alleen na controle van de vingerafdruk en herstart HelderDNS wanneer daarom wordt gevraagd.</p>' +
          '<label class="field">Backupwachtwoord<input type="password" name="password" minlength="12" maxlength="128" autocomplete="current-password" required></label>',
        'Herstellen',
        async (x) => {
          await request('backup/import', { backup: backupText, password: x.password });
          dialog.close();
          toast('Configuratie hersteld. Blokkeerlijsten worden opnieuw opgehaald.');
          await load();
        },
        'danger'
      );
    }
  } catch (err) {
    toast(err.message, true);
  }
});
document.addEventListener('input', (e) => {
  if (e.target.id === 'search') {
    clearTimeout(searchTimer);
    f.q = e.target.value;
    f.page = 1;
    searchTimer = setTimeout(() => load(), 300);
  }
});
document.addEventListener('submit', (e) => {
  if (e.target.id === 'settings') {
    e.preventDefault();
    settingsSubmit(e.target);
  }
});
document.addEventListener('keydown', (e) => {
  if (e.key === 'Escape') document.body.classList.remove('menuOpen');
});
dialog.addEventListener('click', (e) => {
  if (e.target === dialog) {
    const r = dialog.getBoundingClientRect();
    if (e.clientX < r.left || e.clientX > r.right || e.clientY < r.top || e.clientY > r.bottom)
      dialog.close();
  }
});
setInterval(() => {
  if (
    !loaded ||
    pending ||
    dialog.open ||
    document.hidden ||
    insidePlot ||
    document.body.classList.contains('menuOpen') ||
    document.activeElement?.matches('input,select')
  )
    return;
  if (
    (((overview() || (page === 'logboek' && f.page === 1)) && auto) ||
      (page === 'lijsten' && S.updating)) &&
    !document.activeElement?.closest('table')
  )
    load(true);
}, 12000);
function showRestartNotice() {
  const slot = $('#updateProgressSlot');
  if (slot) slot.innerHTML = updateProgressMarkup(S.updateProgress) +
    notice('Verbinding tijdelijk onderbroken tijdens de update. HelderDNS probeert opnieuw verbinding te maken.');
}

// Only the server contacts GitHub. Refresh the cached result without
// replacing form fields on other pages.
let nextStatusCheck = 0, checkingStatus = false;
setInterval(async () => {
  if (!loaded || !S || S.demo || pending || checkingStatus || document.hidden) return;
  const state = S;
  const running = ['queued', 'running'].includes(state.updateProgress?.state);
  if (!running && state.github && Date.now() < nextStatusCheck) return;
  checkingStatus = true;
  try {
    if (running) {
      const progress = await request('update-progress');
      if (state !== S) return;
      state.updateProgress = progress;
      const slot = $('#updateProgressSlot');
      if (slot) slot.innerHTML = updateProgressMarkup(progress);
      if (!['queued', 'running'].includes(progress.state)) {
        nextStatusCheck = 0;
        if (page === 'updates' || page === 'lijsten') await load(true);
      }
    } else {
      nextStatusCheck = Date.now() + 60000;
      const result = await request('github-status');
      if (state !== S) return;
      if (result.version !== S.version) {
        if (page === 'updates') await load(true);
        return;
      }
      if (result.github?.checkedAt === S.github?.checkedAt && result.github?.checkFailed === S.github?.checkFailed && result.github?.retryAt === S.github?.retryAt && result.github?.viaGit === S.github?.viaGit) return;
      S.github = result.github;
      sidebar();
      if (page === 'updates' && !pending) $('#content').innerHTML = updatesPanel();
    }
  } catch {
    if (running && state === S) showRestartNotice();
  } finally {
    checkingStatus = false;
  }
}, 2000);
setInterval(() => {
  if (!S || !paused() || pending) return;
  if (S.config.pausedUntil <= Math.floor(Date.now() / 1000) && !dialog.open) {
    if (page === 'instellingen') {
      request('state')
        .then((x) => {
          S = x;
          sidebar();
          notices();
        })
        .catch(() => {});
    } else load(true);
  }
}, 3000);
load();
