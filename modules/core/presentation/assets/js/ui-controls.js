(() => {
  if (window.__iotaUIControlsInstalled) return;
  window.__iotaUIControlsInstalled = true;

  document.addEventListener('click', event => {
    if (event.target.closest('[data-iota-history-back]')) {
      event.preventDefault();
      history.back();
      return;
    }
    if (event.target.closest('[data-iota-reload]')) {
      window.location.reload();
      return;
    }
    if (event.target.closest('[data-iota-print]')) {
      window.print();
      return;
    }
    const recoveryCodes = event.target.closest('[data-iota-copy-recovery-codes]')
      ?.closest('[data-iota-recovery-codes]');
    if (recoveryCodes) {
      const codes = Array.from(recoveryCodes.querySelectorAll('[data-iota-recovery-code]'),
        code => code.textContent.trim()).join('\n');
      navigator.clipboard.writeText(codes).then(() => {
        alert('Recovery codes copied to clipboard');
      });
    }
  });

  function refreshNotifications() {
    if (document.querySelector('[data-testid="notification-bell"]')) {
      document.body.dispatchEvent(new CustomEvent('notificationsChanged', { bubbles: true }));
    }
  }
  document.addEventListener('htmx:wsOpen', refreshNotifications);
  document.addEventListener('htmx:wsBeforeMessage', event => {
    let message;
    try {
      message = JSON.parse(event.detail.message);
    } catch {
      return;
    }
    if (message?.type !== 'notification.changed' || !document.querySelector('[data-testid="notification-bell"]')) return;
    event.preventDefault();
    refreshNotifications();
    const notification = message.notification;
    if (notification) {
      window.dispatchEvent(new CustomEvent('notify', {
        detail: { title: notification.title, message: notification.body, variant: notification.level || 'info' },
      }));
    }
  });
})();
