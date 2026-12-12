// Alleen de aanwezigheid van HTML-elementen en het schema van de actie.
// Geen veldinhoud, invoergebeurtenissen, verzendacties of netwerkverkeer.
(() => {
  'use strict';
  if (window.top !== window || chrome.extension.inIncognitoContext) return;
  const http = location.protocol === 'http:';
  let pending = false,
    done = false;
  const observer = new MutationObserver(() => {
    if (pending || done) return;
    pending = true;
    setTimeout(check, 500);
  });
  function check() {
    pending = false;
    const unsafe = http
      ? document.querySelector('input[type="password" i]')
      : document.querySelector('form[action^="http:" i] input[type="password" i]');
    if (!unsafe || !document.body || done) return;
    done = true;
    observer.disconnect();
    const issue = http ? 'http-page' : 'http-form';
    chrome.runtime.sendMessage({ host: location.hostname, issue }).catch(() => {});
    const box = document.createElement('aside');
    box.style.cssText =
      'all:initial!important;position:fixed!important;inset:12px 12px auto auto!important;z-index:2147483647!important;display:block!important;max-width:min(375px,94vw)!important';
    const root = box.attachShadow({ mode: 'closed' });
    const banner = document.createElement('div');
    banner.setAttribute('role', 'alert');
    banner.style.cssText =
      'padding:16px 20px;background:#fff7ee;color:#7a2e10;font:15px/1.5 system-ui;border-radius:14px;border:2px solid #f08f4c;box-shadow:0 6px 26px #1d234033';
    const heading = document.createElement('strong');
    heading.textContent = 'HelderDNS · Vul geen wachtwoord in';
    const body = document.createElement('div');
    body.textContent = http
      ? 'Deze pagina gebruikt onbeveiligd HTTP. Sluit de pagina en gebruik een vertrouwd HTTPS-adres.'
      : 'Dit formulier verwijst naar onbeveiligd HTTP. Gebruik een ander, vertrouwd inlogpunt.';
    const close = document.createElement('button');
    close.type = 'button';
    close.textContent = 'Melding sluiten';
    close.style.cssText =
      'margin-top:10px;padding:6px 10px;background:white;border-radius:6px;cursor:pointer;border:1px solid #eac2a8;color:#7a2e10';
    close.onclick = () => box.remove();
    banner.append(heading, body, close);
    root.append(banner);
    document.body.append(box);
  }
  observer.observe(document, {
    subtree: true,
    childList: true,
    attributes: true,
    attributeFilter: ['type', 'action'],
  });
  check();
})();
