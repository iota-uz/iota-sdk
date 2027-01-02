(() => {
  if (window.__iotaTaskTimes) {
    window.__iotaTaskTimes();
    return;
  }

  let format;
  try {
    format = new Intl.RelativeTimeFormat(document.documentElement.lang || navigator.language, { numeric: 'auto' });
  } catch {
    return;
  }

  function update() {
    const now = Date.now();
    for (const element of document.querySelectorAll('[data-relative-time]')) {
      const at = Date.parse(element.dataset.relativeTime);
      if (Number.isNaN(at)) continue;
      const minutes = Math.round((at - now) / 60000);
      const distance = Math.abs(minutes);
      element.textContent = distance < 60 ? format.format(minutes, 'minute')
        : distance < 2880 ? format.format(Math.round(minutes / 60), 'hour')
        : format.format(Math.round(minutes / 1440), 'day');
    }
  }

  window.__iotaTaskTimes = update;
  setInterval(update, 60000);
})();
