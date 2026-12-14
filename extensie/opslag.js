// Alleen lokaal in dit browserprofiel; geen DNS-server of andere ontvanger.
if (chrome.storage.local.setAccessLevel) {
  chrome.storage.local.setAccessLevel({ accessLevel: 'TRUSTED_CONTEXTS' }).catch(() => {});
}
let writes = Promise.resolve();
chrome.runtime.onMessage.addListener((message, sender, respond) => {
  if (sender.id !== chrome.runtime.id || !sender.tab || sender.tab.incognito || sender.frameId !== 0)
    return;
  const { host, issue } = message;
  if (
    typeof host !== 'string' ||
    !/^[a-z0-9.\[\]:_-]{1,253}$/i.test(host) ||
    !['http-form', 'http-page'].includes(issue)
  )
    return;
  writes = writes
    .catch(() => {})
    .then(async () => {
      const { rows = [] } = await chrome.storage.local.get('rows');
      const day = new Date().toISOString().slice(0, 10);
      const keep = rows.filter((row) => row.host !== host || row.issue !== issue);
      await chrome.storage.local.set({ rows: [{ host, issue, day }, ...keep].slice(0, 200) });
      await chrome.action.setBadgeBackgroundColor({ tabId: sender.tab.id, color: '#b03516' });
      await chrome.action.setBadgeText({ tabId: sender.tab.id, text: '!' });
    });
  writes.then(
    () => respond(true),
    () => respond(false)
  );
  return true;
});
