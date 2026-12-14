'use strict';
(() => {
  const api = globalThis.browser || globalThis.chrome;
  const styleId = 'helderdns-advertentie-filter';
  const css = `
    .adsbygoogle,[data-ad],[data-ad-client],[data-ad-slot],.ad-container,.advertisement,.advertising,
    [id^="google_ads_"],iframe[src*="doubleclick.net"],iframe[src*="googlesyndication.com"],
    [aria-label="advertisement" i],[aria-label="advertentie" i] { display:none!important; visibility:hidden!important; }
  `;
  function apply() {
    if (document.getElementById(styleId)) return;
    const style = document.createElement('style');
    style.id = styleId;
    style.textContent = css;
    (document.head || document.documentElement).append(style);
  }
  api.runtime.onMessage.addListener((message) => {
    if (message?.type === 'helderdns-disable-ad-filter' && message.host === location.hostname.toLowerCase()) document.getElementById(styleId)?.remove();
  });
  apply();
})();
