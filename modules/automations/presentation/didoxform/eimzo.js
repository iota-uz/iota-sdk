(() => {
  'use strict';
  if (window.iotaDidoxInit) {
    window.iotaDidoxInit();
    return;
  }

  const statuses = {
    draft: 'Draft', awaiting_us: 'AwaitingUs', awaiting_partner: 'AwaitingPartner', signed: 'Signed',
    rejected: 'Rejected', cancelled: 'Cancelled', invalid: 'Invalid', draft_deleted: 'DraftDeleted',
  };

  class DisplayError extends Error {
    constructor(message, retryable = false) {
      super(message);
      this.retryable = retryable;
    }
  }

  function cryptapi(message, wait = 4500) {
    return new Promise((resolve, reject) => {
      const ws = new WebSocket('wss://127.0.0.1:64443/service/cryptapi');
      const stop = (error, response) => {
        clearTimeout(timer);
        ws.onopen = ws.onmessage = ws.onerror = ws.onclose = null;
        ws.close();
        if (error) reject(error); else resolve(response);
      };
      const timer = setTimeout(() => stop(new Error('timeout')), wait);
      ws.onopen = () => ws.send(JSON.stringify(message));
      ws.onclose = ws.onerror = () => stop(new Error('desktop'));
      ws.onmessage = event => {
        try {
          const response = JSON.parse(event.data);
          stop(response.success === false ? new Error('desktop') : null, response);
        } catch {
          stop(new Error('desktop'));
        }
      };
    });
  }

  function certificate(record, tin) {
    const parts = new Map(record.alias.split(/,(?=\s*[\w.]+\s*=)/).map(part => {
      const separator = part.indexOf('=');
      return [part.slice(0, separator).trim().toLowerCase(), part.slice(separator + 1).trim()];
    }));
    const identifiers = [parts.get('uid'), parts.get('1.2.860.3.16.1.1'), parts.get('1.2.860.3.16.1.2')].filter(Boolean);
    const expiry = parts.get('validto') || '';
    const expires = new Date(expiry.replace(/^(\d{4})\.(\d{2})\.(\d{2}) /, '$1-$2-$3T') + '+05:00');
    const notBefore = parts.get('validfrom') || '';
    const starts = new Date(notBefore.replace(/^(\d{4})\.(\d{2})\.(\d{2}) /, '$1-$2-$3T') + '+05:00');
    const matches = identifiers.includes(tin);
    const current = expires.getTime() > Date.now() && (!Number.isFinite(starts.getTime()) || starts.getTime() <= Date.now());
    return { record, cn: parts.get('cn'), organization: parts.get('o'), identifiers, expiry, disabled: !current || !matches,
      reason: current ? 'WrongCompany' : 'Expired' };
  }

  function supportsIncoming(reply) {
    const parts = String(reply.version ?? [reply.major, reply.minor, reply.patch ?? reply.revision ?? reply.build].join('.')).split('.').map(Number);
    return parts[0] > 6 || parts[0] === 6 && (parts[1] > 3 || parts[1] === 3 && parts[2] >= 5);
  }

  function mount(root) {
    const $ = selector => root.querySelector(selector);
    const settings = root.dataset;
    const labels = JSON.parse(settings.labels);
    const status = $('[data-didox-status]');
    const error = $('[data-didox-error]');
    const native = $('#didox-key');
    const enhanced = $('[data-key-select]');
    let select = native;
    const detail = $('#didox-key-details');
    const comment = $('#didox-comment');
    const confirm = $('[data-confirm]');
    const actionsBar = $('[data-actions]');
    const retry = $('[data-retry]');
    const resend = $('[data-retry-decision]');
    const recover = $('[data-reconcile]');
    const copy = $('[data-copy]');
    const buttons = Array.from(root.querySelectorAll('[data-action]'));
    const controls = $('[data-controls]');
    let keys = [], actions = [], version, busy = false, complete = false;
    let lastDecision, reviewedRevision, reconcileAction;
    const login = !settings.read;

    function say(key) { status.textContent = labels[key] || ''; }
    function hideError() { error.hidden = true; error.textContent = ''; resend.hidden = true; }
    function fail(message, focus = false) {
      error.textContent = message;
      error.hidden = false;
      if (focus) error.focus();
    }
    function updateButtons() {
      for (const button of buttons) {
        button.hidden = !actions.includes(button.dataset.action);
        button.disabled = busy || select.value === '';
      }
      $('[data-confirm-reject]').disabled = busy || select.value === '';
    }
    function setBusy(value) {
      busy = value;
      // Keep the live status outside the busy region so changes are announced while a request runs.
      controls.setAttribute('aria-busy', String(value));
      for (const control of [native, enhanced, $('[data-key-enhanced] input'), comment, retry, resend, recover, copy, $('[data-cancel]'), $('[data-view]')]) {
        if (control) control.disabled = value;
      }
      updateButtons();
    }

    async function json(url, input) {
      let response;
      try {
        response = await fetch(url, input ? {
          method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(input),
        } : undefined);
      } catch {
        throw new DisplayError(labels.Offline, true);
      }
      let result;
      try { result = await response.json(); } catch { /* Sign-in redirects can return a page. */ }
      if (!response.ok || !result) {
        throw new DisplayError(result?.message || (response.status === 404 || response.redirected ? labels.TaskUnavailable : labels.Unavailable), response.status >= 500 || result?.retryable);
      }
      return result;
    }

    async function loadDocument() {
      if (login) {
        actions = ['login'];
        return settings.tin;
      }
      const data = await json(settings.read);
      const doc = data.document;
      const number = doc.number ? ' №' + doc.number : '';
      $('[data-document-title]').textContent = (labels['Kind' + doc.doctype] || labels.Untitled) + number;
      $('[data-partner]').textContent = [doc.partner_name, doc.partner_tin].filter(Boolean).join(' · ') || labels.Empty;
      $('[data-amount]').textContent = data.amount || labels.Empty;
      $('[data-document-status]').textContent = labels[statuses[doc.status] || 'OtherStatus'];
      $('[data-document-skeleton]').hidden = true;
      $('[data-document]').hidden = false;
      $('[data-action="send"]').textContent = labels.Send + ' ' + (labels['Object' + doc.doctype] || labels.Untitled) + number;
      $('[data-action="accept"]').textContent = labels.Sign + ' ' + (labels['Object' + doc.doctype] || labels.Untitled) + number;
      if (reviewedRevision !== data.revision) {
        reviewedRevision = data.revision;
        $('[data-pdf]').href = printURL('pdf');
        const frame = $('#didox-print');
        frame.hidden = true;
        frame.removeAttribute('src');
        $('[data-view]').setAttribute('aria-expanded', 'false');
      }
      actions = data.actions;
      reconcileAction = data.reconcile;
      recover.hidden = !reconcileAction;
      $('[data-comment-field]').hidden = !actions.includes('reject');
      return data.tin;
    }

    function printURL(format) {
      return settings.read + '/print/' + format + '?' + new URLSearchParams({ revision: reviewedRevision });
    }

    function updateDetails() {
      const selected = select.value === '' ? undefined : keys[Number(select.value)];
      detail.textContent = selected ? [selected.organization, selected.identifiers.join(' / '),
        selected.expiry && labels.Expires + ' ' + selected.expiry].filter(Boolean).join(' · ') : '';
      updateButtons();
    }

    async function check() {
      if (busy || complete || location.origin !== settings.origin) return;
      hideError();
      setBusy(true);
      controls.hidden = true;
      retry.hidden = copy.hidden = $('[data-help]').hidden = true;
      native.replaceChildren();
      enhanced.replaceChildren();
      say('Loading');
      try {
        const tin = await loadDocument();
        if (actions.length === 0) {
          say(reconcileAction ? 'ReconcileHint' : 'NoActions');
          return;
        }
        say('Checking');
        try {
          if (settings.apiKey) await cryptapi({ name: 'apikey', arguments: [location.hostname, settings.apiKey] });
          version = await cryptapi({ name: 'version' });
          const response = await cryptapi({ plugin: 'pfx', name: 'list_all_certificates' });
          keys = (response.certificates || []).filter(row => typeof row.alias === 'string').map(row => certificate(row, tin));
        } catch {
          const mobile = matchMedia('(pointer: coarse)').matches;
          say(mobile ? 'Mobile' : 'Missing');
          $('[data-help]').hidden = mobile;
          retry.hidden = false;
          copy.hidden = login;
          return;
        }
        const useSearch = keys.length > 5;
        $('[data-key-native]').hidden = useSearch;
        $('[data-key-enhanced]').hidden = !useSearch;
        select = useSearch ? enhanced : native;
        $('[data-key-enhanced] input')?.setAttribute('aria-label', labels.Select);
        if (!useSearch) {
          const prompt = new Option(labels.Select, '', true, true);
          prompt.disabled = true;
          select.add(prompt);
        }
        const suitable = [];
        keys.forEach((key, i) => {
          const line = [key.cn, key.identifiers.join(' / '), key.organization,
            key.expiry && labels.Expires + ' ' + key.expiry, key.disabled && labels[key.reason]].filter(Boolean).join(' · ');
          const option = new Option(line, String(i));
          option.disabled = key.disabled;
          select.add(option);
          if (!key.disabled) suitable.push(i);
        });
        controls.hidden = keys.length === 0;
        if (suitable.length === 1) {
          select.value = String(suitable[0]);
          select.selectedOptions[0].setAttribute('selected', '');
        } else {
          select.value = '';
        }
        if (suitable.length === 0) {
          say('NoKeys');
          retry.hidden = false;
        } else {
          say('Choose');
        }
        updateDetails();
      } catch (problem) {
        say('');
        if (!login) $('[data-document-skeleton]').hidden = true;
        fail(problem instanceof DisplayError ? problem.message : labels.Unavailable);
        retry.hidden = false;
      } finally {
        setBusy(false);
      }
    }

    function closeConfirmation() {
      confirm.hidden = true;
      actionsBar.hidden = false;
      $('[data-action="reject"]').focus();
    }

    function confirmReject() {
      if (!comment.value.trim()) {
        comment.setAttribute('aria-invalid', 'true');
        fail(labels.InvalidDecision);
        comment.focus();
        return;
      }
      hideError();
      comment.removeAttribute('aria-invalid');
      actionsBar.hidden = true;
      confirm.hidden = false;
      $('[data-cancel]').focus();
    }

    function beforeUnload(event) {
      event.preventDefault();
      event.returnValue = '';
    }

    async function submit(action, reconcile = false) {
      if (busy || complete || (!reconcile && !lastDecision && select.value === '')) return;
      if (!reconcile && action === 'accept' && !supportsIncoming(version)) {
        fail(labels.Version, true);
        retry.hidden = false;
        return;
      }
      const input = { action, comment: !reconcile && action === 'reject' ? comment.value.trim() : '', confirmed: !reconcile && action === 'reject' };
      if (reconcile) input.reconcile = true;
      if (!reconcile && !lastDecision && !actions.includes(action)) return;
      if (action === 'reject' && !reconcile && !input.comment) {
        closeConfirmation();
        confirmReject();
        return;
      }
      hideError();
      setBusy(true);
      window.addEventListener('beforeunload', beforeUnload);
      const button = reconcile ? recover : action === 'reject' ? $('[data-confirm-reject]') : $(`[data-action="${action}"]`);
      const label = button.textContent;
      const move = (name) => {
        say(name);
        const spinner = document.createElement('span');
        spinner.className = 'mr-2 inline-block size-4 shrink-0 rounded-full border-2 border-current border-r-transparent motion-safe:animate-spin';
        spinner.setAttribute('aria-hidden', 'true');
        button.replaceChildren(spinner, document.createTextNode(labels[name]));
      };
      let slow;
      try {
        let attempt = lastDecision?.action === action && lastDecision?.comment === input.comment && Boolean(lastDecision.reconcile) === reconcile ? lastDecision : undefined;
        if (!attempt) {
          move(reconcile ? 'Loading' : 'Signing');
          const prep = login ? { base64: settings.content } : await json(settings.prepare, { ...input, revision: reviewedRevision });
          let signature = '';
          if (!prep.completed) {
            const key = keys[Number(select.value)].record;
            try {
              move('LocalPassword');
              const loaded = await cryptapi({plugin:'pfx',name:'load_key',arguments:[key.disk,key.path,key.name,key.alias]}, 120000);
              move('Signing');
              const signed = await cryptapi({plugin:'pkcs7',name:'create_pkcs7',arguments:[prep.base64,loaded.keyId,'no']}, 120000);
              signature = signed.pkcs7_64;
              if (!signature) throw new Error('signature');
            } catch {
              throw new DisplayError(labels.KeyError);
            }
          }
          attempt = { ...input, pkcs7: signature, proof: prep.proof };
        }
        lastDecision = login ? undefined : attempt;
        move('Sending');
        slow = setTimeout(() => say('Slow'), 4000);
        const result = await json(settings.decide, login ? { state: settings.state, pkcs7: attempt.pkcs7 } : attempt);
        lastDecision = undefined;
        complete = true;
        controls.hidden = true;
        retry.hidden = recover.hidden = true;
        say(login ? 'Connected' : 'Done');
        if (result.next) {
          window.removeEventListener('beforeunload', beforeUnload);
          location.assign(result.next);
        } else {
          document.dispatchEvent(new CustomEvent('notify', { detail: { variant: 'success', title: labels.Done } }));
          const done = $('[data-done]');
          done.hidden = false;
          done.focus();
        }
      } catch (problem) {
        if (!problem.retryable) lastDecision = undefined;
        if (!login) {
          try {
            await loadDocument();
            if (actions.length === 0) {
              controls.hidden = true;
              say(reconcileAction ? 'ReconcileHint' : 'NoActions');
              if (!reconcileAction && !lastDecision) return;
            }
          } catch { /* Preserve the reason of the original refusal. */ }
        }
        say('');
        fail(problem instanceof DisplayError ? problem.message : labels.Unavailable, true);
        resend.hidden = !lastDecision;
      } finally {
        button.textContent = label;
        clearTimeout(slow);
        window.removeEventListener('beforeunload', beforeUnload);
        setBusy(false);
      }
    }

    native.addEventListener('change', updateDetails);
    enhanced.addEventListener('change', updateDetails);
    resend.addEventListener('click', () => lastDecision && submit(lastDecision.action, Boolean(lastDecision.reconcile)));
    recover.addEventListener('click', () => reconcileAction && submit(reconcileAction, true));
    retry.addEventListener('click', check);
    copy.addEventListener('click', async () => {
      try {
        await navigator.clipboard.writeText(location.href);
        say('Copied');
      } catch { fail(labels.CopyFailed, true); }
    });
    $('[data-view]')?.addEventListener('click', event => {
      const frame = $('#didox-print');
      frame.hidden = !frame.hidden;
      if (!frame.hidden && !frame.getAttribute('src')) frame.src = printURL('html');
      event.currentTarget.setAttribute('aria-expanded', String(!frame.hidden));
    });
    $('[data-done]').addEventListener('click', () => location.assign(settings.back));
    $('[data-cancel]').addEventListener('click', closeConfirmation);
    confirm.addEventListener('keydown', event => {
      if (event.key === 'Escape' && !busy) {
        event.stopPropagation();
        closeConfirmation();
      }
    });
    $('[data-confirm-reject]').addEventListener('click', () => submit('reject'));
    buttons.forEach(button => button.addEventListener('click', () => {
      if (button.dataset.action === 'reject') confirmReject();
      else submit(button.dataset.action);
    }));
    void check();
  }

  const mounted = new WeakSet();
  window.iotaDidoxInit = () => {
    for (const root of document.querySelectorAll('[data-didox]')) {
      if (mounted.has(root)) continue;
      mounted.add(root);
      mount(root);
    }
  };
  document.addEventListener('htmx:load', window.iotaDidoxInit);
  window.iotaDidoxInit();
})();
