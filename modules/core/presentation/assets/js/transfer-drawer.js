(() => {
  if (window.__iotaTransferDrawerInstalled) return;
  window.__iotaTransferDrawerInstalled = true;

  const formSelector = 'form[data-iota-transfer-form]';
  const destinationSelector = 'select[data-iota-transfer-destination]';

  function updateDestinationAmount(form) {
    const amount = parseFloat(form.elements.Amount.value) || 0;
    const rate = parseFloat(form.elements.ExchangeRate.value) || 1;
    form.elements.DestinationAmount.value = (amount * rate).toFixed(2);
  }

  function updateExchangeRate(form) {
    const amount = parseFloat(form.elements.Amount.value) || 0;
    const destination = parseFloat(form.elements.DestinationAmount.value) || 0;
    if (amount > 0) form.elements.ExchangeRate.value = (destination / amount).toFixed(6);
  }

  function updateCurrency(select) {
    const form = select.form;
    const source = select.dataset.sourceCurrency;
    const destination = select.selectedOptions[0]?.dataset.currency;
    const isExchange = Boolean(source && destination && source !== destination);
    form.querySelector('[data-iota-transfer-exchange]').hidden = !isExchange;
    form.elements.IsExchange.value = String(isExchange);
    if (isExchange) {
      const rate = form.elements.ExchangeRate;
      if (!Number(rate.value)) rate.value = '1.000000';
      updateDestinationAmount(form);
    }
  }

  function initialize(root) {
    for (const form of root.querySelectorAll(formSelector)) {
      updateCurrency(form.querySelector(destinationSelector));
    }
    if (root.matches?.(formSelector)) updateCurrency(root.querySelector(destinationSelector));
  }

  document.addEventListener('htmx:load', event => initialize(event.target));
  document.addEventListener('change', event => {
    if (event.target.matches(destinationSelector)) updateCurrency(event.target);
  });
  document.addEventListener('input', event => {
    const form = event.target.closest(formSelector);
    if (!form || form.elements.IsExchange.value !== 'true') return;
    if (event.target === form.elements.DestinationAmount) updateExchangeRate(form);
    if (event.target === form.elements.Amount || event.target === form.elements.ExchangeRate) {
      updateDestinationAmount(form);
    }
  });
  initialize(document);
})();
