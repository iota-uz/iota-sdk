(() => {
  if (window.__iotaMultilangInputInstalled) return;
  window.__iotaMultilangInputInstalled = true;

  // Common language codes with validation
  const commonLanguages = ['en', 'ru', 'uz', 'uz-cyrl', 'es', 'fr', 'de', 'it', 'pt', 'ja', 'ko', 'zh', 'ar'];

  // Get existing locale codes to avoid duplicates
  function getExistingLocales(container) {
    const localeInputs = container.querySelectorAll('.locale-code');
    return Array.from(localeInputs).map(input => input.value.toLowerCase().trim()).filter(Boolean);
  }

  // Validate locale code format and check for duplicates
  window.validateLocaleCode = function(input) {
    const locale = input.value.toLowerCase().trim();
    const container = input.closest('.multilang-inputs');
    const currentRow = input.closest('.locale-row');

    // Remove current input from comparison
    const otherLocales = Array.from(container.querySelectorAll('.locale-code'))
      .filter(inp => inp.closest('.locale-row') !== currentRow)
      .map(inp => inp.value.toLowerCase().trim());

    // Check for duplicates
    if (otherLocales.includes(locale)) {
      input.classList.add('border-red-500');
      input.title = 'This language code is already used';
      showValidationError(input, 'Duplicate language code');
    }
    // Check format (2-5 characters, letters and dash, like uz-cyrl)
    else if (locale && !/^[a-z]{2,5}(-[a-z]{2,8})?$/.test(locale)) {
      input.classList.add('border-red-500');
      input.title = 'Language code should be 2-5 lowercase letters, optionally with variant (e.g., en, ru, uz-cyrl)';
      showValidationError(input, 'Invalid format');
    }
    else {
      input.classList.remove('border-red-500');
      input.title = '';
      clearValidationError(input);
    }

    input.value = locale;
  }

  // Show validation error
  function showValidationError(input, message) {
    clearValidationError(input);
    const error = document.createElement('div');
    error.className = 'validation-error text-xs text-red-600 mt-1';
    error.textContent = message;
    input.closest('.locale-row').appendChild(error);
  }

  // Clear validation error
  function clearValidationError(input) {
    const existing = input.closest('.locale-row').querySelector('.validation-error');
    if (existing) existing.remove();
  }

  // Validate and update JSON
  window.validateAndUpdateJSON = function(input) {
    window.validateLocaleCode(input);
    window.updateMultilangJSON(input);
  }

  // Add a new locale input row using safe DOM manipulation
  window.addLocaleInput = function(button) {
    const container = button.closest('.multilang-field').querySelector('.multilang-inputs');
    const existingLocales = getExistingLocales(container);

    // Suggest next available common language - validate it's safe
    const suggestedLocale = commonLanguages.find(lang =>
      !existingLocales.includes(lang) && /^[a-z]{2,5}(-[a-z]{2,8})?$/.test(lang)
    ) || '';

    // Create row container
    const row = document.createElement('div');
    row.className = 'locale-row flex items-center space-x-2';

    // Create locale code input with safe value setting
    const localeInput = document.createElement('input');
    localeInput.type = 'text';
    localeInput.className = 'locale-code w-16 px-2 py-1 text-xs border border-default rounded uppercase';
    localeInput.placeholder = 'en';
    localeInput.maxLength = 5;
    localeInput.value = suggestedLocale; // Safe - no HTML injection possible

    // Create locale value input
    const valueInput = document.createElement('input');
    valueInput.type = 'text';
    valueInput.className = 'locale-value flex-1 px-3 py-2 border border-default rounded-md focus:ring-primary-500 focus:border-brand';
    valueInput.placeholder = 'Enter text in this language';

    // Create remove button
    const removeBtn = document.createElement('button');
    removeBtn.type = 'button';
    removeBtn.className = 'remove-locale-btn text-red-600 hover:text-red-800 text-sm font-bold w-6 h-6';
    removeBtn.textContent = '×'; // Safe text content assignment
    removeBtn.title = 'Remove this language';

    // Assemble the row safely
    row.appendChild(localeInput);
    row.appendChild(valueInput);
    row.appendChild(removeBtn);

    container.appendChild(row);

    // Focus on value input if locale is pre-filled, otherwise focus on locale input
    if (suggestedLocale) {
      valueInput.focus();
    } else {
      localeInput.focus();
    }

    window.updateMultilangJSON(localeInput);
  }

  // Remove a locale input row with confirmation for non-empty values
  window.removeLocaleInput = function(button) {
    const row = button.closest('.locale-row');
    const valueInput = row.querySelector('.locale-value');

    // Confirm removal if there's content
    if (valueInput.value.trim() && !confirm('Remove this translation?')) {
      return;
    }

    const field = button.closest('.multilang-field');
    row.remove();

    // Update JSON after removal - find any remaining input in the field
    const remainingInput = field.querySelector('.locale-code, .locale-value');
    if (remainingInput) {
      window.updateMultilangJSON(remainingInput);
    } else {
      // No inputs left, clear the hidden field
      const hiddenField = field.querySelector('.multilang-json');
      if (hiddenField) {
        hiddenField.value = '{}';
      }
    }
  }

  // Sanitize input to prevent XSS and injection attacks
  function sanitizeInput(input, maxLength = 1000) {
    if (typeof input !== 'string') return '';

    // Trim and limit length
    let sanitized = input.trim().substring(0, maxLength);

    // Remove null bytes and control characters except newlines and tabs
    sanitized = sanitized.replace(/[\x00-\x08\x0B\x0C\x0E-\x1F\x7F]/g, '');

    return sanitized;
  }

  // Validate locale code format
  function isValidLocaleCode(locale) {
    return typeof locale === 'string' && /^[a-z]{2,5}(-[a-z]{2,8})?$/.test(locale);
  }

  // Update the hidden JSON field when inputs change
  window.updateMultilangJSON = function(input) {
    const field = input.closest('.multilang-field');
    const rows = field.querySelectorAll('.locale-row');
    const data = {};
    let hasErrors = false;

    rows.forEach(row => {
      const localeInput = row.querySelector('.locale-code');
      const valueInput = row.querySelector('.locale-value');
      const rawLocale = localeInput.value.toLowerCase().trim();
      const rawValue = valueInput.value;

      // Check for validation errors
      if (localeInput.classList.contains('border-red-500')) {
        hasErrors = true;
        return;
      }

      // Sanitize inputs
      const locale = sanitizeInput(rawLocale, 10); // Locale codes are short
      const value = sanitizeInput(rawValue, 1000); // Reasonable limit for translations

      // Additional validation
      if (locale && value && isValidLocaleCode(locale)) {
        data[locale] = value;
      }
    });

    const hiddenField = field.querySelector('.multilang-json');

    // Only update if no validation errors
    if (!hasErrors) {
      try {
        // Use JSON.stringify safely - it handles escaping automatically
        const jsonString = JSON.stringify(data);
        // Additional safety check - ensure result is valid JSON
        JSON.parse(jsonString);
        hiddenField.value = jsonString;
      } catch (e) {
        console.warn('Failed to create valid JSON from multilang data:', e);
        // Don't update the field if JSON creation fails
      }
    }

    // Always keep add button enabled - no restrictions
    const addButton = field.querySelector('.add-locale-btn');
    if (addButton) {
      addButton.disabled = false;
      addButton.classList.remove('opacity-50', 'cursor-not-allowed');
    }
  }
  const initialized = new WeakSet();
  function initializeField(field) {
    if (initialized.has(field)) return;
    initialized.add(field);
    const inputs = field.querySelectorAll('.locale-code');
    inputs.forEach(window.validateLocaleCode);
    if (inputs.length) window.updateMultilangJSON(inputs[0]);
  }

  function initialize(root) {
    if (root.matches?.('.multilang-field')) initializeField(root);
    root.querySelectorAll('.multilang-field').forEach(initializeField);
  }

  initialize(document);
  document.addEventListener('htmx:load', event => initialize(event.target));
  document.addEventListener('click', event => {
    const add = event.target.closest('.multilang-field .add-locale-btn');
    if (add) window.addLocaleInput(add);
    const remove = event.target.closest('.multilang-field .remove-locale-btn');
    if (remove) window.removeLocaleInput(remove);
  });
  document.addEventListener('change', event => {
    if (event.target.matches('.multilang-field .locale-code')) window.validateAndUpdateJSON(event.target);
    if (event.target.matches('.multilang-field .locale-value')) window.updateMultilangJSON(event.target);
  });
  document.addEventListener('focusout', event => {
    if (event.target.matches('.multilang-field .locale-code')) window.validateLocaleCode(event.target);
  });
  document.addEventListener('input', event => {
    if (event.target.matches('.multilang-field .locale-value')) window.updateMultilangJSON(event.target);
  });
})();
