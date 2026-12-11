(() => {
  if (window.__iotaUploadInputInstalled) return;
  window.__iotaUploadInputInstalled = true;

  if (typeof window.__upload === 'undefined') {
    window.__upload = (function () {
      function acceptMatches(file, accept) {
        if (!accept) return true;
        var name = (file.name || '').toLowerCase();
        var type = (file.type || '').toLowerCase();
        var tokens = accept.split(',').map(function (s) { return s.trim().toLowerCase(); }).filter(Boolean);
        return tokens.some(function (t) {
          if (t.charAt(0) === '.') return name.endsWith(t);
          if (t.endsWith('/*')) return type.indexOf(t.slice(0, -1)) === 0;
          return type === t;
        });
      }

      function readConfig(input) {
        return {
          maxSize: parseInt(input.dataset.uploadMaxSize, 10) || 0,
          accept: input.dataset.uploadAccept || '',
          slot: input.dataset.uploadSlot || '',
          labels: parseLabels(input.dataset.uploadLabels),
        };
      }

      function parseLabels(raw) {
        try { return raw ? JSON.parse(raw) : {}; } catch (e) { return {}; }
      }

      function setError(slotId, msg) {
        var slot = slotId && document.getElementById(slotId);
        if (slot) {
          slot.textContent = msg;
          slot.classList.remove('hidden');
        }
        window.dispatchEvent(new CustomEvent('notify', { detail: { variant: 'error', message: msg } }));
      }

      function clearError(slotId) {
        var slot = slotId && document.getElementById(slotId);
        if (slot) {
          slot.textContent = '';
          slot.classList.add('hidden');
        }
      }

      function dragover(event) {
        event.preventDefault();
        event.stopPropagation();
      }

      function dragenter(el, event) {
        event.preventDefault();
        event.stopPropagation();
        el.classList.add('border-brand');
      }

      function dragleave(el, event) {
        if (event.target === el) el.classList.remove('border-brand');
      }

      function drop(el, event, inputId) {
        event.preventDefault();
        event.stopPropagation();
        el.classList.remove('border-brand');
        var inp = document.getElementById(inputId);
        if (!inp || !event.dataTransfer || !event.dataTransfer.files || !event.dataTransfer.files.length) return;
        try {
          inp.files = event.dataTransfer.files;
        } catch (e) {
          if (typeof DataTransfer !== 'function') return;
          var dt = new DataTransfer();
          for (var i = 0; i < event.dataTransfer.files.length; i++) {
            dt.items.add(event.dataTransfer.files[i]);
          }
          inp.files = dt.files;
        }
        inp.dispatchEvent(new Event('change', { bubbles: true }));
      }

      function beforeRequest(input, event) {
        var cfg = readConfig(input);
        clearError(cfg.slot);
        var errs = [];
        var files = input.files || [];
        for (var i = 0; i < files.length; i++) {
          var f = files[i];
          if (cfg.maxSize > 0 && f.size > cfg.maxSize) {
            errs.push((cfg.labels.sizeRejected || '{name} is too large')
              .replace('{name}', f.name)
              .replace('{size}', (f.size / 1048576).toFixed(1))
              .replace('{limit}', (cfg.maxSize / 1048576).toFixed(1)));
            continue;
          }
          if (cfg.accept && !acceptMatches(f, cfg.accept)) {
            errs.push((cfg.labels.typeRejected || '{name} unsupported').replace('{name}', f.name));
          }
        }
        if (errs.length) {
          setError(cfg.slot, errs.join('; '));
          input.value = '';
          event.preventDefault();
        }
      }

      function pickResponseMessage(xhr, labels) {
        var status = xhr ? xhr.status : 0;
        var body = xhr ? (xhr.responseText || '') : '';
        if (status === 413) return labels.tooLargeStatus || 'File too large';
        if (status === 415) return labels.unsupportedType || 'Unsupported file type';
        if (status >= 500) return labels.serverError || 'Server error';
        if (body && body.length < 200 && body.indexOf('<') === -1) return body.trim();
        return labels.genericError || 'Upload failed';
      }

      function onResponseError(input, event) {
        var cfg = readConfig(input);
        var xhr = event && event.detail && event.detail.xhr;
        setError(cfg.slot, pickResponseMessage(xhr, cfg.labels));
      }

      function onSendError(input) {
        var cfg = readConfig(input);
        setError(cfg.slot, cfg.labels.networkError || 'Network error');
      }

      return {
        acceptMatches: acceptMatches,
        dragover: dragover,
        dragenter: dragenter,
        dragleave: dragleave,
        drop: drop,
        beforeRequest: beforeRequest,
        onResponseError: onResponseError,
        onSendError: onSendError,
        setError: setError,
        clearError: clearError,
      };
    })();
  }

  document.addEventListener('click', event => {
    const browse = event.target.closest('[data-iota-upload-browse]');
    if (browse) {
      document.getElementById(browse.dataset.iotaUploadBrowse)?.click();
      return;
    }
    event.target.closest('[data-iota-upload-remove]')?.closest('[data-iota-upload-row]')?.remove();
  });

  document.addEventListener('dragenter', event => {
    const dropzone = event.target.closest('[data-iota-upload-drop]');
    if (dropzone) window.__upload.dragenter(dropzone, event);
  });
  document.addEventListener('dragover', event => {
    if (event.target.closest('[data-iota-upload-drop]')) window.__upload.dragover(event);
  });
  document.addEventListener('dragleave', event => {
    const dropzone = event.target.closest('[data-iota-upload-drop]');
    if (dropzone) window.__upload.dragleave(dropzone, event);
  });
  document.addEventListener('drop', event => {
    const dropzone = event.target.closest('[data-iota-upload-drop]');
    if (dropzone) window.__upload.drop(dropzone, event, dropzone.dataset.iotaUploadDrop);
  });

  const uploadEvents = {
    'htmx:beforeRequest': (input, event) => window.__upload.beforeRequest(input, event),
    'htmx:afterRequest': input => { input.value = ''; },
    'htmx:responseError': (input, event) => window.__upload.onResponseError(input, event),
    'htmx:sendError': input => window.__upload.onSendError(input),
  };
  for (const [type, handle] of Object.entries(uploadEvents)) {
    document.addEventListener(type, event => {
      const input = event.detail?.elt;
      if (input?.matches('input[type="file"][data-iota-upload-input]')) handle(input, event);
    });
  }
})();
