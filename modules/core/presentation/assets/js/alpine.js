import "./lib/alpine.lib.min.js";
import "./lib/alpine-focus.min.js";
import "./lib/alpine-anchor.min.js";
import "./lib/alpine-mask.min.js";
import "./lib/alpine-collapse.min.js";
import Sortable from "./lib/alpine-sort.js";

// Shortcut ownership: an embedded surface (the automation editor) claims shortcuts with
// data-claim-shortcuts="mod+k ..." on its root. A claim holds for events inside it, and for events with
// no focused target while it is on the page; an event a handler already took is skipped too. The same
// rule is solid-ui's isShortcutClaimed (web/solid-ui/src/internal/shortcuts.ts).
function shortcutClaimed(event, combo) {
  if (event.defaultPrevented) return true;
  const selector = `[data-claim-shortcuts~="${combo}"]`;
  const target = event.target;
  if (!target || target === document || target === document.body || target === document.documentElement) {
    return document.querySelector(selector) !== null;
  }
  return typeof target.closest === 'function' && target.closest(selector) !== null;
}

let dateTimeFormat = () => ({
  format(dateStr = new Date().toISOString(), locale = document.documentElement.lang || "ru") {
    const date = new Date(dateStr);
    return date.toLocaleString(locale, {
      day: '2-digit',
      month: '2-digit',
      year: 'numeric',
      hour: '2-digit',
      minute: '2-digit',
      timeZoneName: 'short'
    });
  }
})

let relativeFormat = () => ({
  format(dateStr = new Date().toISOString(), locale = document.documentElement.lang || "ru") {
    let date = new Date(dateStr);
    let timeMs = date.getTime();
    let delta = Math.round((timeMs - Date.now()) / 1000);
    let cutoffs = [
      60,
      3600,
      86400,
      86400 * 7,
      86400 * 30,
      86400 * 365,
      Infinity,
    ];
    let units = ["second", "minute", "hour", "day", "week", "month", "year"];
    let unitIdx = cutoffs.findIndex((cutoff) => cutoff > Math.abs(delta));
    let divisor = unitIdx ? cutoffs[unitIdx - 1] : 1;
    let rtf = new Intl.RelativeTimeFormat(locale, { numeric: "auto" });
    return rtf.format(Math.floor(delta / divisor), units[unitIdx]);
  },
});

let dateFns = () => ({
  formatter: new Intl.DateTimeFormat(document.documentElement.lang || "ru", {
    year: "numeric",
    month: "numeric",
    day: "numeric",
    hour: "numeric",
    minute: "numeric",
    second: "numeric"
  }),
  now() {
    return this.formatter.format(new Date());
  },
  startOfDay(days = 0) {
    let date = new Date();
    date.setDate(date.getDate() - days);
    date.setHours(0, 0, 0, 0);
    return date.toISOString();
  },
  endOfDay(days = 0) {
    let date = new Date();
    date.setDate(date.getDate() - days);
    date.setHours(24, 0, 0, 0);
    return date.toISOString();
  },
  startOfWeek(factor = 0) {
    let date = new Date();
    const daysSinceMonday = (date.getDay() + 6) % 7;
    date.setDate(date.getDate() - daysSinceMonday - factor * 7);
    date.setHours(0, 0, 0, 0);
    return date.toISOString();
  },
  endOfWeek(factor = 0) {
    const date = new Date(this.startOfWeek(factor));
    date.setDate(date.getDate() + 7);
    return date.toISOString();
  },
  startOfMonth(months = 0) {
    let date = new Date();
    let newDate = new Date(date.getFullYear(), date.getMonth() - months, 1);
    newDate.setHours(0, 0, 0, 0);
    return newDate.toISOString();
  },
  endOfMonth(months = 0) {
    let date = new Date();
    let newDate = new Date(date.getFullYear(), date.getMonth() + months + 1, 0);
    newDate.setHours(24, 0, 0, 0);
    return newDate.toISOString();
  }
});

let passwordVisibility = () => ({
  toggle(e) {
    let inputId = e.target.value;
    let input = document.getElementById(inputId);
    if (input) {
      if (e.target.checked) input.setAttribute("type", "text");
      else input.setAttribute("type", "password");
    }
  },
});

let dialogEvents = {
  closing: new Event("closing"),
  closed: new Event("closed"),
  opening: new Event("opening"),
  opened: new Event("opened"),
  removed: new Event("removed"),
};

async function animationsComplete(el) {
  return await Promise.allSettled(
    el.getAnimations().map((animation) => animation.finished)
  );
}

// Below the md breakpoint a focused field opens the on-screen keyboard or a
// date picker, so dialogs focus their heading instead of the first control.
let isCompactViewport = () =>
  window.matchMedia("(max-width: 767px)").matches;

function dialogHeading(dialog) {
  return dialog.querySelector("[data-dialog-title], h1, h2, h3");
}

function focusDialogHeading(dialog) {
  let target = dialogHeading(dialog);
  if (!target) {
    target = dialog;
  }
  if (!target.hasAttribute("tabindex")) target.setAttribute("tabindex", "-1");
  target.focus({ preventScroll: true });
}

// showModal() moves focus to the first focusable descendant on its own, so the
// heading is marked as the autofocus delegate before the dialog opens.
function prepareDialogFocus(dialog) {
  if (!isCompactViewport()) return;
  let heading = dialogHeading(dialog);
  if (!heading) return;
  if (!heading.hasAttribute("tabindex")) heading.setAttribute("tabindex", "-1");
  heading.setAttribute("autofocus", "");
}

let dialog = (initialState) => ({
  open: initialState || false,
  toggle() {
    this.open = !this.open;
  },
  attrsObserver: new MutationObserver((mutations) => {
    mutations.forEach(async (mutation) => {
      if (mutation.attributeName === "open") {
        let dialog = mutation.target;
        let isOpen = dialog.hasAttribute("open");
        if (!isOpen) return;

        dialog.removeAttribute("inert");

        if (isCompactViewport()) {
          focusDialogHeading(dialog);
        } else {
          let focusTarget = dialog.querySelector("[autofocus]");
          let dialogBtn = dialog.querySelector("button");
          if (focusTarget) focusTarget.focus();
          else if (dialogBtn) dialogBtn.focus();
        }

        dialog.dispatchEvent(dialogEvents.opening);
        await animationsComplete(dialog);
        dialog.dispatchEvent(dialogEvents.opened);
      }
    });
  }),
  deleteObserver: new MutationObserver((mutations) => {
    mutations.forEach((mutation) => {
      mutation.removedNodes.forEach((removed) => {
        if (removed.nodeName === "DIALOG") {
          removed.removeEventListener("click", this.lightDismiss);
          removed.removeEventListener("close", this.close);
          removed.dispatchEvent(dialogEvents.removed);
        }
      });
    });
  }),
  lightDismiss({ target: dialog }) {
    if (dialog.nodeName === "DIALOG") {
      dialog.close("dismiss");
    }
  },
  async close({ target: dialog }) {
    dialog.setAttribute("inert", "");
    dialog.dispatchEvent(dialogEvents.closing);
    await animationsComplete(dialog);
    dialog.dispatchEvent(dialogEvents.closed);
    this.open = false;
  },
  dialog: {
    ["x-effect"]() {
      if (this.open) {
        prepareDialogFocus(this.$el);
        if (!this.$el.open) this.$el.showModal();
      } else this.$el.close();
    },
    async ["x-init"]() {
      this.attrsObserver.observe(this.$el, {
        attributes: true,
      });
      this.deleteObserver.observe(document.body, {
        attributes: false,
        subtree: false,
        childList: true,
      });
      await animationsComplete(this.$el);
    },
    ["@click"](e) {
      this.lightDismiss(e);
    },
    ["@close"](e) {
      this.close(e);
    },
  },
});

let combobox = (searchable = false, canCreateNew = false) => ({
  open: false,
  openedWithKeyboard: false,
  options: [],
  allOptions: [],
  activeIndex: null,
  selectedIndices: new Set(),
  selectedValues: new Map(),
  activeValue: null,
  multiple: false,
  observer: null,
  searchQuery: '',
  searchable,
  canCreateNew,
  init() {
    // Reposition the (top-layer) dropdown when the page scrolls/resizes while open.
    this._reflow = (e) => {
      // A scroll *inside* the open dropdown must not trigger a reposition:
      // positionDropdown() clears then re-applies max-height, which resets the
      // list's scrollTop to 0. Repositioning on the list's own scroll would snap
      // the user back to the top on every wheel tick, making a long menu
      // impossible to scroll. Only reposition when an ancestor/the page scrolls.
      if (e && e.target instanceof Node && this.$refs.list && this.$refs.list.contains(e.target)) return;
      if (this.open || this.openedWithKeyboard) this.positionDropdown();
    };
    this.$watch('open', () => this.syncDropdown());
    this.$watch('openedWithKeyboard', () => this.syncDropdown());
    window.addEventListener('scroll', this._reflow, true);
    window.addEventListener('resize', this._reflow);
    // Start hidden. Popover-capable browsers also hide via UA styles; this
    // covers the in-flow fallback path. Deferred because $refs.list is a child
    // ref not yet registered when the component's init() runs.
    this.$nextTick(() => {
      if (this.$refs.list) this.$refs.list.style.display = 'none';
    });
  },
  destroy() {
    // Disconnect the <select> mutation observer set up in select x-init so it
    // isn't leaked when the combobox is removed (e.g. HTMX swaps the subtree).
    if (this.observer) this.observer.disconnect();
    if (this._reflow) {
      window.removeEventListener('scroll', this._reflow, true);
      window.removeEventListener('resize', this._reflow);
    }
    let list = this.$refs.list;
    if (this.supportsPopover(list) && list.matches(':popover-open')) {
      try { list.hidePopover(); } catch (e) { }
    }
  },
  supportsPopover(el) {
    return !!el && typeof el.showPopover === 'function' && el.hasAttribute('popover');
  },
  // Promote the option list to the top layer (Popover API) on open so it is
  // never clipped by an overflow-hidden ancestor or hidden behind a modal drawer.
  syncDropdown() {
    let list = this.$refs.list;
    if (!list) return;
    let show = this.open || this.openedWithKeyboard;
    if (show) {
      list.style.display = 'flex';
      if (this.supportsPopover(list) && !list.matches(':popover-open')) {
        try { list.showPopover(); } catch (e) { }
      }
      this.$nextTick(() => this.positionDropdown());
    } else {
      if (this.supportsPopover(list) && list.matches(':popover-open')) {
        try { list.hidePopover(); } catch (e) { }
      }
      list.style.display = 'none';
    }
  },
  // Anchor the dropdown to the trigger using viewport coordinates, flipping
  // above when there is not enough room below.
  positionDropdown() {
    let list = this.$refs.list;
    let trigger = this.$refs.trigger;
    if (!list || !trigger) return;
    // Clearing `max-height` below momentarily makes the list non-scrollable,
    // which resets its scrollTop to 0. Snapshot and restore it so a reposition
    // (resize, chip add, or an ancestor scroll) never loses the user's place.
    let prevScrollTop = list.scrollTop;
    let rect = trigger.getBoundingClientRect();
    let gap = 4;
    let edge = 8; // keep the menu clear of the viewport edge
    let isPopover = this.supportsPopover(list) && list.matches(':popover-open');
    // Reset the UA-default top-layer box (`inset:0; margin:auto`) BEFORE measuring
    // scrollWidth below: with inset:0 still active, `left`/`right` are both pinned
    // to 0 so the box (and therefore its scrollWidth) is forced to full viewport
    // width regardless of content — that previously made every popover render
    // screen-wide the instant it opened.
    if (isPopover) {
      list.style.margin = '0';
      list.style.inset = 'auto';
      list.style.position = 'fixed';
    } else {
      list.style.position = 'absolute';
      list.style.left = '0px';
      list.style.top = '100%';
    }
    // Width: at least the field width, but grow to fit the widest option so long
    // labels aren't clipped — capped to the viewport so it never overflows. Measure
    // the natural content width with the constraint cleared first. Callers passing
    // `!w-auto`/`!w-*` via ListClass still override this inline width.
    let viewportWidth = Math.max(0, window.innerWidth - 2 * edge);
    list.style.width = 'auto';
    list.style.maxWidth = viewportWidth + 'px';
    let width = Math.min(Math.max(rect.width, list.scrollWidth), viewportWidth);
    list.style.width = width + 'px';
    if (isPopover) {
      // Size the menu to the available space rather than a fixed cap: measure the
      // natural content height (bounded by any caller-supplied cap such as
      // `!max-h-60`), then clamp to whichever side of the trigger has more room.
      // Grows on tall screens; stays clip-safe (never taller than the viewport gap)
      // when forced to flip up on short ones. Applied `important` so the clip-safe
      // ceiling also wins over a caller's `!important` cap on short screens, while
      // still never exceeding that cap (it bounds contentHeight) on tall ones.
      list.style.removeProperty('max-height');
      let contentHeight = Math.min(this.dropdownMaxHeightCap(list), list.scrollHeight + 2);
      let spaceBelow = window.innerHeight - rect.bottom - gap - edge;
      let spaceAbove = rect.top - gap - edge;
      let flipUp = spaceBelow < contentHeight && spaceAbove > spaceBelow;
      let height = Math.min(contentHeight, Math.max(0, flipUp ? spaceAbove : spaceBelow));
      list.style.setProperty('max-height', height + 'px', 'important');
      // Clamp left so a menu wider than the field stays within the viewport.
      list.style.left = Math.max(edge, Math.min(rect.left, window.innerWidth - width - edge)) + 'px';
      list.style.top = (flipUp ? rect.top - height - gap : rect.bottom + gap) + 'px';
    } else {
      // Fallback (no Popover API): sit just below the field, in flow (position/left/top
      // already set above).
      list.style.removeProperty('max-height');
      let avail = Math.max(0, window.innerHeight - rect.bottom - gap - edge);
      let height = Math.min(this.dropdownMaxHeightCap(list), list.scrollHeight + 2, avail);
      list.style.setProperty('max-height', height + 'px', 'important');
    }
    // Restore the scroll position lost when max-height was cleared above.
    list.scrollTop = prevScrollTop;
  },
  dropdownMaxHeightCap(list) {
    // Caller-supplied max-height cap (e.g. ListClass `!max-h-60`) in pixels, or
    // Infinity when none. Must be read with our own inline max-height cleared.
    let cap = getComputedStyle(list).maxHeight;
    let px = cap && cap !== 'none' ? parseFloat(cap) : NaN;
    return Number.isFinite(px) ? px : Infinity;
  },
  setValue(value) {
    if (!this.options.length && this.canCreateNew && this.searchQuery.length) {
      this.$refs.createOption.click();
      return;
    }
    if (value == null || !(this.open || this.openedWithKeyboard)) return;
    let index, option
    for (let i = 0, len = this.allOptions.length; i < len; i++) {
      let o = this.allOptions[i];
      if (o.value === value) {
        index = i;
        option = o;
      }
    }
    if (index == null || index > this.allOptions.length - 1) return;
    // Disabled options (and filterbuilder group headers) can't be newly selected,
    // but an already-selected value must still be removable (e.g. an option that
    // became disabled after selection) — only block selecting a fresh one.
    if (this.allOptions[index].disabled && !this.allOptions[index].hasAttribute("selected")) return;
    if (this.multiple) {
      this.allOptions[index].toggleAttribute("selected");
      if (this.selectedValues.has(value)) {
        this.selectedValues.delete(value);
      } else {
        this.selectedValues.set(value, {
          value,
          label: option.textContent,
        });
      }
    } else {
      for (let i = 0, len = this.allOptions.length; i < len; i++) {
        let option = this.allOptions[i];
        if (option.value === value) this.allOptions[i].toggleAttribute("selected");
        else this.allOptions[i].removeAttribute("selected");
      }
      if (
        this.selectedValues.size > 0 &&
        !this.selectedValues.has(value)
      ) {
        this.selectedValues.clear();
      }
      if (this.selectedValues.has(value)) {
        this.selectedValues.delete(value);
      } else this.selectedValues.set(value, {
        value,
        label: option.textContent,
      });
    }
    // Single-select picks one value and closes. Multi-select keeps the dropdown
    // open so the user can tick several options without re-opening it each time;
    // adding a chip can grow the trigger, so re-anchor the top-layer popover.
    if (this.multiple) {
      this.$nextTick(() => this.positionDropdown());
    } else {
      this.open = false;
      this.openedWithKeyboard = false;
    }
    this.searchQuery = '';
    this.options = [...this.allOptions];
    if (this.selectedValues.size === 0) {
      this.$refs.select.value = "";
    }
    this.$refs.select.dispatchEvent(new Event("change"));
    this.activeValue = value;
    if (this.$refs.input) {
      this.$refs.input.value = "";
      this.$refs.input.focus();
    }
  },
  toggle() {
    this.open = !this.open;
  },
  setActiveIndex(value) {
    for (let i = 0, len = this.options.length; i < len; i++) {
      let option = this.options[i];
      if (option.disabled) continue;
      if (option.textContent.toLowerCase().startsWith(value.toLowerCase())) {
        this.activeIndex = i;
      }
    }
  },
  setActiveValue(value) {
    for (let i = 0, len = this.options.length; i < len; i++) {
      let option = this.options[i];
      if (option.disabled) continue;
      if (option.textContent.toLowerCase().startsWith(value.toLowerCase())) {
        this.activeValue = option.value;
        return option;
      }
    }
  },
  onInput() {
    if (!this.open) this.open = true;
  },
  onSearch(e) {
    if (!this.open) this.open = true
    let searchValue = e.target.value.trim();
    this.options = this.allOptions.filter((o) => {
      return o.textContent.toLowerCase().includes(searchValue.toLowerCase());
    });
    if (this.options.length > 0) {
      let option = this.options[0];
      this.activeValue = option.value;
    }
    if (!searchValue) {
      this.options = this.allOptions;
    }
  },
  highlightMatchingOption(pressedKey) {
    this.setActiveIndex(pressedKey);
    this.setActiveValue(pressedKey);
    let allOptions = this.$refs.list.querySelectorAll(".combobox-option");
    if (this.activeIndex !== null) {
      allOptions[this.activeIndex]?.focus();
    }
  },
  removeSelectedValue(value) {
    if (!this.selectedValues.has(value)) return;
    this.selectedValues.delete(value);

    const select = this.$refs.select;
    if (select) {
      for (const option of select.options) {
        if (option.value === value) {
          option.removeAttribute("selected");
          // select.removeChild(option); // TODO: Why removed???
          break;
        }
      }
    }
    select?.dispatchEvent(new Event("change"));
  },
  syncSelectedAttrs() {
    this.selectedValues.clear();
    for (let i = 0; i < this.allOptions.length; i++) {
      let option = this.allOptions[i];
      if (option.hasAttribute("selected")) {
        this.activeIndex = i;
        this.activeValue = option.value;
        if (!this.multiple && this.selectedValues.size > 0) break;
        this.selectedValues.set(option.value, {
          label: option.textContent,
          value: option.value,
        });
      }
    }
  },
  select: {
    ["x-init"]() {
      this.options = Array.from(this.$el.querySelectorAll("option"));
      this.allOptions = [...this.options];
      this.multiple = this.$el.multiple;
      this.$nextTick(() => this.syncSelectedAttrs());
      this.observer = new MutationObserver((mutations) => {
        if (mutations.some(m => m.type === "childList")) {
          this.options = Array.from(this.$el.querySelectorAll("option"));
          this.allOptions = [...this.options];
          if (this.$refs.input) {
            this.setActiveIndex(this.$refs.input.value);
            this.setActiveValue(this.$refs.input.value);
          }
        }
        if (mutations.some(m => m.type === "attributes")) {
          this.syncSelectedAttrs();
        }
      });
      this.observer.observe(this.$el, {
        childList: true,
        subtree: true,
        attributes: true,
        attributeFilter: ["selected"],
      });
    },
  },
});

let filtersDropdown = () => ({
  open: false,
  // Pending change accumulated while the dropdown is open. Each tick re-renders
  // the table fragment (this dropdown lives inside the HTMX swap target), which
  // would collapse the dropdown mid-selection — so we batch and apply on close.
  dirty: false,
  selected: [],
  init() {
    // Use [checked] attribute selector instead of :checked pseudo-selector
    // because Alpine's :checked binding may clear the property before init() runs
    this.selected = Array.from(this.$el.querySelectorAll('input[type=checkbox][checked]'))
      .map(el => el.value);
  },
  toggleValue(val) {
    const index = this.selected.indexOf(val);
    if (index === -1) {
      this.selected.push(val);
    } else {
      this.selected.splice(index, 1);
    }
    // Defer the reload until the dropdown closes so multiple options can be
    // ticked without the table re-rendering (and closing the dropdown) on each.
    this.dirty = true;
  },
  toggle() {
    this.open = !this.open;
    if (!this.open) this.flush();
  },
  close() {
    if (!this.open) return;
    this.open = false;
    this.flush();
  },
  flush() {
    if (!this.dirty) return;
    this.dirty = false;
    // Dispatch custom event after Alpine state is updated. We use 'filter-changed'
    // instead of 'change' to avoid a race where HTMX collects form data before
    // Alpine updates checkbox state.
    this.$nextTick(() => {
      this.$el.dispatchEvent(new CustomEvent('filter-changed', { bubbles: true }));
    });
  },
  clearAll() {
    this.selected = [];
    this.$el.querySelectorAll('input[type=checkbox]').forEach(cb => cb.checked = false);
    this.dirty = false;
    this.$nextTick(() => {
      this.$el.dispatchEvent(new CustomEvent('filter-changed', { bubbles: true }));
    });
  }
});

let checkboxes = () => ({
  children: [],
  onParentChange(e) {
    this.children.forEach(c => c.checked = e.target.checked);
  },
  onChange() {
    let allChecked = this.children.every((c) => c.checked);
    let someChecked = this.children.some((c) => c.checked);
    this.$refs.parent.checked = allChecked;
    this.$refs.parent.indeterminate = !allChecked && allChecked !== someChecked;
  },
  init() {
    this.children = Array.from(this.$el.querySelectorAll("input[type='checkbox']:not(.parent)"));
    this.onChange();
  },
  destroy() {
    this.children = [];
  }
});

let spotlight = () => ({
  isOpen: false,
  isLoading: false,
  aiLoading: false,
  aiSessionId: '',
  aiRunId: '',
  aiCandidates: [],
  aiTools: [],
  aiInput: '',
  aiError: '',
  aiActive: false,
  aiMode: false,
  expandedChip: null,
  currentProgressVerb: '',
  verbRotationTimer: null,
  verbIndex: 0,
  highlightedIndex: 0,
  query: '',
  searchId: '',
  pendingCount: 0,
  stages: [],
  eventSource: null,
  aiEventSource: null,
  debounceTimer: null,
  requestSeq: 0,
  init() {
    if (window.__spotlightConfirmBound) {
      this.bindSearchLifecycle();
      return;
    }
    window.__spotlightConfirmBound = true;

    document.addEventListener('click', (event) => {
      const button = event.target.closest('.js-spotlight-confirm[data-spotlight-url]');
      if (!button) return;
      event.preventDefault();
      const url = button.dataset.spotlightUrl || '';
      if (!url) return;
      if (window.confirm(this.localizedText('confirmOpenResult', 'Open this result?'))) {
        window.location.href = url;
      }
    });
    this.bindSearchLifecycle();
  },

  bindSearchLifecycle() {
    if (this.$refs.input) {
      this.query = this.$refs.input.value || '';
    }
    this.$watch('query', (value) => {
      if (!this.aiMode) {
        window.clearTimeout(this.debounceTimer);
        this.debounceTimer = window.setTimeout(() => {
          this.search(value);
        }, 120);
      }
    });
  },

  handleShortcut(event) {
    if ((event.ctrlKey || event.metaKey) && event.key === 'k') {
      // An embedded surface that claims mod+k keeps it, but only for the modifier it handles: ⌘ on a Mac, Ctrl
      // elsewhere. The other modifier is still the global search's (same rule as solid-ui's isShortcutClaimed).
      const mac = /mac|iphone|ipad|ipod/i.test(navigator.userAgentData?.platform ?? navigator.platform ?? '');
      const platformMod = mac ? event.metaKey : event.ctrlKey;
      if (platformMod && shortcutClaimed(event, 'mod+k')) return;
      event.preventDefault();
      this.open();
    }
  },

  open() {
    this.isOpen = true;
    this.$nextTick(() => {
      this.$refs.input?.focus();
    });
  },

  close() {
    this.isOpen = false;
    this.highlightedIndex = 0;
    window.clearTimeout(this.debounceTimer);
    this.stopStream();
    this.stopAIStream();
    this.cancelAISession();
    this.aiActive = false;
    this.aiMode = false;
    this.expandedChip = null;
    this.stopVerbRotation();
  },

  handleEscape() {
    if (this.aiMode && this.aiActive) {
      this.deactivateAI();
    } else {
      this.close();
    }
  },

  scheduleSearch(value) {
    this.query = value || '';
    // The $watch on query handles the debounced search
  },

  async search(value) {
    const query = (value || '').trim();
    this.requestSeq += 1;
    const requestSeq = this.requestSeq;
    this.stopStream();
    this.expandedChip = null;
    this.isLoading = query !== '';
    this.highlightedIndex = 0;
    this.pendingCount = 0;
    this.setResultsHTML('');

    if (!query) {
      this.searchId = '';
      return;
    }

    try {
      const response = await fetch(`/spotlight/search?q=${encodeURIComponent(query)}`, {
        headers: {
          Accept: 'application/json',
        },
        credentials: 'same-origin',
      });
      if (!response.ok) {
        throw new Error(`search failed with ${response.status}`);
      }

      const payload = await response.json();
      if (requestSeq !== this.requestSeq) {
        const staleSearchId = payload.search_id || '';
        if (staleSearchId) {
          fetch(`/spotlight/cancel?search_id=${encodeURIComponent(staleSearchId)}`, {
            method: 'POST',
            credentials: 'same-origin',
            keepalive: true,
          }).catch(() => { });
        }
        return;
      }

      this.searchId = payload.search_id || '';
      this.updatePayload(payload);

      if (this.searchId && !payload.complete) {
        this.startStream(this.searchId, requestSeq);
      }
    } catch (error) {
      console.error('spotlight search failed', error);
      if (requestSeq === this.requestSeq) {
        this.isLoading = false;
      }
    }
  },

  startStream(searchId, requestSeq) {
    if (!searchId) return;
    const source = new EventSource(`/spotlight/stream?search_id=${encodeURIComponent(searchId)}`);
    this.eventSource = source;

    source.addEventListener('update', (event) => {
      if (requestSeq !== this.requestSeq) {
        return;
      }
      try {
        const payload = JSON.parse(event.data || '{}');
        this.updatePayload(payload);
        if (payload.complete) {
          this.stopStream();
        }
      } catch (error) {
        console.error('spotlight stream update failed', error);
      }
    });

    source.onerror = () => {
      if (requestSeq !== this.requestSeq) {
        return;
      }
      this.isLoading = false;
      this.stopStream();
    };
  },

  stopStream() {
    const previousSearchId = this.searchId;
    this.searchId = '';
    if (this.eventSource) {
      this.eventSource.close();
      this.eventSource = null;
    }
    if (previousSearchId) {
      fetch(`/spotlight/cancel?search_id=${encodeURIComponent(previousSearchId)}`, {
        method: 'POST',
        credentials: 'same-origin',
        keepalive: true,
      }).catch(() => { });
    }
  },

  async triggerAI() {
    const query = (this.query || '').trim();
    if (!query || this.aiActive) return;

    this.stopAIStream();
    this.aiActive = true;
    this.aiLoading = true;
    this.aiError = '';
    this.aiSessionId = '';
    this.aiRunId = '';
    this.aiCandidates = [];
    this.aiTools = [];
    this.aiInput = '';
    this.expandedChip = null;
    this.startVerbRotation();

    try {
      const response = await fetch('/spotlight/ai/sessions', {
        method: 'POST',
        headers: {
          'Content-Type': 'application/json',
          Accept: 'application/json',
        },
        credentials: 'same-origin',
        body: JSON.stringify({ q: query }),
      });
      if (!response.ok) {
        throw new Error(`AI search failed with ${response.status}`);
      }
      const payload = await response.json();
      this.updateAISnapshot(payload);
      if (this.aiSessionId && this.aiRunId && !payload.complete) {
        this.startAIStream(this.aiSessionId, this.aiRunId);
      }
    } catch (error) {
      console.error('spotlight ai search failed', error);
      this.aiLoading = false;
      this.stopVerbRotation();
      this.aiError = this.localizedText('aiStartFailed', 'Could not start AI search');
    }
  },

  deactivateAI() {
    this.aiActive = false;
    this.expandedChip = null;
    this.stopVerbRotation();
    this.stopAIStream();
    this.cancelAISession();
    this.aiLoading = false;
    this.aiInput = '';
  },

  startVerbRotation() {
    this.stopVerbRotation();
    const root = this.$root || this.$el;
    this.progressVerbs = [
      root?.dataset?.['i18nAiProgressSearching'] || 'Searching records...',
      root?.dataset?.['i18nAiProgressChecking'] || 'Checking database...',
      root?.dataset?.['i18nAiProgressBuilding'] || 'Building results...',
    ];
    this.verbIndex = 0;
    this.currentProgressVerb = this.progressVerbs[0];
    this.verbRotationTimer = window.setInterval(() => {
      this.verbIndex = (this.verbIndex + 1) % this.progressVerbs.length;
      this.currentProgressVerb = this.progressVerbs[this.verbIndex];
    }, 3000);
  },

  stopVerbRotation() {
    if (this.verbRotationTimer) {
      window.clearInterval(this.verbRotationTimer);
      this.verbRotationTimer = null;
    }
    this.currentProgressVerb = '';
  },

  toggleChip(candidateId) {
    this.expandedChip = this.expandedChip === candidateId ? null : candidateId;
  },

  confidenceDot(candidate) {
    const conf = (candidate.confidence || '').toLowerCase();
    if (conf.includes('exact') || conf.includes('strong')) {
      return 'bg-emerald-400 dark:bg-emerald-300';
    }
    if (conf.includes('related') || conf.includes('partial')) {
      return 'bg-amber-400 dark:bg-amber-300';
    }
    return 'bg-slate-300 dark:bg-slate-500';
  },

  entityChipIcon(candidate) {
    const type = (candidate.entity_type || '').toLowerCase();
    const map = {
      contract: 'C',
      policy: 'P',
      vehicle: 'V',
      claim: 'X',
      chat: '💬',
      organization: 'O',
      client: 'U',
      person: 'U',
      user: 'S',
    };
    return map[type] || '?';
  },

  entityChipClass(candidate) {
    const type = (candidate.entity_type || '').toLowerCase();
    switch (type) {
      case 'contract':
      case 'policy':
        return 'bg-sky-100 text-sky-600 dark:bg-sky-500/15 dark:text-sky-300';
      case 'vehicle':
        return 'bg-amber-100 text-amber-600 dark:bg-amber-500/15 dark:text-amber-300';
      case 'claim':
        return 'bg-rose-100 text-rose-600 dark:bg-rose-500/15 dark:text-rose-300';
      case 'chat':
        return 'bg-fuchsia-100 text-fuchsia-600 dark:bg-fuchsia-500/15 dark:text-fuchsia-300';
      case 'organization':
        return 'bg-violet-100 text-violet-600 dark:bg-violet-500/15 dark:text-violet-300';
      case 'client':
      case 'person':
      case 'user':
        return 'bg-emerald-100 text-emerald-600 dark:bg-emerald-500/15 dark:text-emerald-300';
      default:
        return 'bg-slate-100 text-slate-500 dark:bg-slate-500/15 dark:text-slate-400';
    }
  },

  switchMode(toAI) {
    this.aiMode = toAI;
    this.$nextTick(() => {
      this.$refs.input?.focus();
    });
  },

  async submitAIQuery() {
    const query = (this.query || '').trim();
    if (!query) return;

    if (this.aiActive && this.aiSessionId) {
      // Already have a session - treat as follow-up
      this.aiInput = query;
      this.query = '';
      await this.sendAIMessage();
      return;
    }

    // Start new AI session
    await this.triggerAI();
  },

  canSendAI() {
    return !!this.aiSessionId && !this.aiLoading && (this.aiInput || '').trim() !== '';
  },

  async sendAIMessage() {
    if (!this.canSendAI()) return;

    const message = (this.aiInput || '').trim();
    this.aiInput = '';
    this.stopAIStream();
    this.aiLoading = true;
    this.aiError = '';
    this.expandedChip = null;
    this.startVerbRotation();

    try {
      const response = await fetch('/spotlight/ai/messages', {
        method: 'POST',
        headers: {
          'Content-Type': 'application/json',
          Accept: 'application/json',
        },
        credentials: 'same-origin',
        body: JSON.stringify({
          session_id: this.aiSessionId,
          message,
        }),
      });
      if (!response.ok) {
        throw new Error(`AI follow-up failed with ${response.status}`);
      }
      const payload = await response.json();
      this.updateAISnapshot(payload);
      if (this.aiSessionId && this.aiRunId && !payload.complete) {
        this.startAIStream(this.aiSessionId, this.aiRunId);
      }
    } catch (error) {
      console.error('spotlight ai message failed', error);
      this.aiLoading = false;
      this.stopVerbRotation();
      this.aiError = this.localizedText('aiMessageFailed', 'Could not send AI message');
    }
  },

  startAIStream(sessionId, runId) {
    if (!sessionId || !runId) return;
    const source = new EventSource(`/spotlight/ai/stream?session_id=${encodeURIComponent(sessionId)}&run_id=${encodeURIComponent(runId)}`);
    this.aiEventSource = source;

    source.addEventListener('update', (event) => {
      try {
        const payload = JSON.parse(event.data || '{}');
        this.updateAISnapshot(payload);
        if (payload.completed) {
          this.stopAIStream();
        }
      } catch (error) {
        console.error('spotlight ai stream update failed', error);
      }
    });

    source.onerror = () => {
      this.aiLoading = false;
      this.stopAIStream();
    };
  },

  stopAIStream() {
    if (this.aiEventSource) {
      this.aiEventSource.close();
      this.aiEventSource = null;
    }
  },

  cancelAISession() {
    if (!this.aiSessionId) return;
    const sessionId = this.aiSessionId;
    const runId = this.aiRunId;
    fetch(`/spotlight/ai/cancel?session_id=${encodeURIComponent(sessionId)}&run_id=${encodeURIComponent(runId)}`, {
      method: 'POST',
      credentials: 'same-origin',
      keepalive: true,
    }).catch(() => { });
  },

  updateAISnapshot(snapshot) {
    this.aiSessionId = snapshot.session_id || '';
    this.aiRunId = snapshot.run_id || '';
    this.aiCandidates = Array.isArray(snapshot.candidates) ? snapshot.candidates : [];
    this.aiTools = Array.isArray(snapshot.tools) ? snapshot.tools : [];
    this.aiLoading = Boolean(snapshot.loading) && !snapshot.completed;
    this.aiError = snapshot.error || '';
    if (!this.aiLoading) {
      this.stopVerbRotation();
    }
  },

  updatePayload(payload) {
    this.pendingCount = Number(payload.pending || 0);
    this.stages = payload.stages || [];
    this.setResultsHTML(payload.html || '');
    this.isLoading = Boolean(payload.loading) && !payload.complete;
  },

  setResultsHTML(html) {
    const list = this.$refs.results;
    if (!list) return;
    const items = this._items();
    const currentItem = items[this.highlightedIndex];
    const currentKey = currentItem?.querySelector('[data-spotlight-key]')?.dataset?.spotlightKey || '';

    // Save which collapse groups were expanded (by group header text)
    const wasExpanded = new Set();
    list.querySelectorAll('[data-spotlight-more]').forEach((el) => {
      if (el.style.display !== 'none') {
        const groupKey = this._collapseGroupKey(el);
        if (groupKey) wasExpanded.add(groupKey);
      }
    });

    list.innerHTML = html || '';
    this.$nextTick(() => {
      // Initialize Alpine tree first so x-show/x-collapse are processed
      if (window.Alpine && typeof window.Alpine.initTree === 'function') {
        window.Alpine.initTree(list);
      }

      // Restore expanded state for collapse groups
      if (wasExpanded.size > 0) {
        list.querySelectorAll('[data-spotlight-more]').forEach((el) => {
          const groupKey = this._collapseGroupKey(el);
          if (groupKey && wasExpanded.has(groupKey)) {
            const data = el.closest('[x-data]')?._x_dataStack?.[0];
            if (data) data.expanded = true;
          }
        });
      }

      const nextItems = Array.from(this._items());
      if (nextItems.length === 0) {
        this.highlightedIndex = 0;
      } else if (currentKey) {
        const nextIndex = nextItems.findIndex((item) => item.querySelector('[data-spotlight-key]')?.dataset?.spotlightKey === currentKey);
        this.highlightedIndex = nextIndex >= 0 ? nextIndex : 0;
      } else if (this.highlightedIndex >= nextItems.length) {
        this.highlightedIndex = 0;
      }
      // Ensure highlight lands on a visible item
      if (nextItems.length > 0 && !this._isItemVisible(nextItems[this.highlightedIndex])) {
        for (let i = 0; i < nextItems.length; i++) {
          if (this._isItemVisible(nextItems[i])) {
            this.highlightedIndex = i;
            break;
          }
        }
      }
    });
  },

  applySuggestion(value) {
    this.query = value || '';
    if (this.$refs.input) {
      this.$refs.input.focus();
    }
    this.search(this.query);
  },

  localeCode() {
    return (document.documentElement.lang || 'en').toLowerCase();
  },

  localizedText(key, fallback = '') {
    const attr = `i18n${key.charAt(0).toUpperCase()}${key.slice(1)}`;
    const root = this.$root || this.$el;
    return root?.dataset?.[attr] || fallback;
  },

  translate(map) {
    const locale = this.localeCode();
    if (map[locale]) return map[locale];
    const short = locale.slice(0, 2);
    if (map[short]) return map[short];
    return map.en;
  },

  statusLabel() {
    if (!this.query) {
      return '';
    }
    if (this.isLoading) {
      if (this.pendingCount > 0) {
        return `${this.localizedText('statusSearchingMore')} · ${this.pendingCount}`;
      }
      return this.localizedText('statusFindingMatches');
    }
    return this.localizedText('statusSearchComplete');
  },

  hasResults() {
    return this._items().length > 0;
  },

  _items() {
    const list = this.$refs.results || document.getElementById(this.$id('spotlight'));
    if (!list) return [];
    return list.querySelectorAll('[data-spotlight-item]');
  },

  _collapseGroupKey(moreEl) {
    // Walk up from [data-spotlight-more] to find the nearest group header text.
    // Structure: <li class="sticky...">TITLE</li> ... <li><ul data-spotlight-more>
    const wrapper = moreEl.closest('li');
    if (!wrapper) return null;
    let sibling = wrapper.previousElementSibling;
    while (sibling) {
      if (sibling.classList.contains('sticky')) return sibling.textContent.trim();
      sibling = sibling.previousElementSibling;
    }
    return null;
  },

  _isItemVisible(item) {
    const more = item.closest('[data-spotlight-more]');
    return !more || more.style.display !== 'none';
  },

  _expandCollapseFor(item) {
    const more = item.closest('[data-spotlight-more]');
    if (!more || more.style.display !== 'none') return;
    const wrapper = more.closest('[x-data]');
    const data = wrapper?._x_dataStack?.[0];
    if (data) data.expanded = true;
  },

  highlightNext() {
    const items = this._items();
    if (items.length === 0) return;
    let next = (this.highlightedIndex + 1) % items.length;
    if (!this._isItemVisible(items[next])) {
      this._expandCollapseFor(items[next]);
    }
    // Fallback: if expand failed or timing issue, skip hidden items
    let attempts = 0;
    while (attempts < items.length && !this._isItemVisible(items[next])) {
      next = (next + 1) % items.length;
      attempts++;
    }
    this.highlightedIndex = next;

    this.$nextTick(() => {
      const item = items[this.highlightedIndex];
      if (item) {
        item.scrollIntoView({ block: 'nearest', behavior: 'auto' });
      }
    });
  },

  highlightPrevious() {
    const items = this._items();
    if (items.length === 0) return;
    let prev = (this.highlightedIndex - 1 + items.length) % items.length;
    if (!this._isItemVisible(items[prev])) {
      this._expandCollapseFor(items[prev]);
    }
    // Fallback: if expand failed or timing issue, skip hidden items
    let attempts = 0;
    while (attempts < items.length && !this._isItemVisible(items[prev])) {
      prev = (prev - 1 + items.length) % items.length;
      attempts++;
    }
    this.highlightedIndex = prev;

    this.$nextTick(() => {
      const item = items[this.highlightedIndex];
      if (item) {
        item.scrollIntoView({ block: 'nearest', behavior: 'auto' });
      }
    });
  },

  goToLink() {
    const items = this._items();
    if (items.length === 0) return;
    const item = items[this.highlightedIndex];
    if (item) {
      const clickable = item.querySelector('a, button');
      if (clickable) clickable.click();
    }
  }
});

let datePicker = ({
  locale = 'ru',
  mode = 'single',
  dateFormat = 'Y-m-d',
  labelFormat = 'F j, Y',
  minDate = '',
  maxDate = '',
  selectorType = 'day',
  selected = [],
} = {}) => ({
  fp: null,
  _destroyed: false,
  selected: [],
  localeMap: {
    ru: {
      path: '/ru.js',
      key: 'ru'
    },
    uz: {
      path: '/uz.js',
      key: 'uz_latn'
    },
  },
  async init() {
    mode = mode || 'single';
    selectorType = selectorType || 'day';
    labelFormat = labelFormat || 'F j, Y';
    dateFormat = dateFormat || 'z';

    let { default: flatpickr } = await import("./lib/flatpickr/index.js");
    let found = this.localeMap[locale];
    if (found) {
      let { default: localeData } = await import(`./lib/flatpickr/locales/${found.path}`);
      flatpickr.localize(localeData[found.key]);
    }
    let plugins = [];
    if (selectorType === 'month') {
      let { default: monthSelect } = await import('./lib/flatpickr/plugins/month-select.js');
      plugins.push(monthSelect({
        altFormat: labelFormat,
        dateFormat: dateFormat,
        shortHand: true,
      }))
    } else if (selectorType === 'week') {
      let { default: weekSelect } = await import('./lib/flatpickr/plugins/week-select.js');
      plugins.push(weekSelect())
    } else if (selectorType === 'year') {
      let { default: yearSelect } = await import('./lib/flatpickr/plugins/year-select.js');
      plugins.push(yearSelect())
    }
    // The component may be destroyed or detached while the imports were pending.
    if (this._destroyed || !this.$el?.isConnected || !this.$refs?.input || !this.$refs.input.isConnected) {
      return;
    }
    if (selected) {
      this.selected = selected;
    }
    let self = this;
    this.fp = flatpickr(this.$refs.input, {
      altInput: true,
      static: true,
      altInputClass: "form-control-input input outline-none w-full",
      altFormat: labelFormat,
      dateFormat: dateFormat,
      mode,
      minDate: minDate || null,
      maxDate: maxDate || null,
      defaultDate: selected,
      plugins,
      onChange(selected = []) {
        let formattedDates = selected.map((s) => flatpickr.formatDate(s, dateFormat));
        if (JSON.stringify(self.selected) === JSON.stringify(formattedDates)) {
          return;
        }
        if (!formattedDates.length) {
          self.selected = [];
        } if (mode === 'single') {
          self.selected = [formattedDates[0]];
        } else if (mode === 'range') {
          if (formattedDates.length === 2) self.selected = formattedDates;
          else return;
        } else {
          self.selected = formattedDates
        }
        self.$nextTick(() => {
          self.$el.dispatchEvent(new CustomEvent('date-selected', {
            bubbles: true,
            detail: { selected: self.selected }
          }));
        });
      },
    });

    this.$watch("selected", (newVal) => {
      if (!this.fp) return;
      if (!newVal || newVal.length === 0) {
        this.fp.clear();
        return;
      }
      let currentFpDates = this.fp.selectedDates.map(d =>
        flatpickr.formatDate(d, dateFormat)
      );
      if (JSON.stringify(newVal) != JSON.stringify(currentFpDates)) {
        this.fp.setDate(newVal, false);
      }
    })
  },
  destroy() {
    this._destroyed = true;
    if (this.fp) this.fp.destroy();
  }
})

let navTabs = (defaultValue = '') => ({
  activeTab: defaultValue,
  backgroundStyle: { left: 0, width: 0, opacity: 0 },
  restoreHandler: null,
  resizeObserver: null,

  init() {
    this.$nextTick(() => {
      this.updateBackground();
      const tabsContainer = this.$refs.tabsContainer;
      if (tabsContainer) {
        this.resizeObserver = new ResizeObserver(() => this.updateBackground());
        this.resizeObserver.observe(tabsContainer);
      }
    });

    // Listen for restore-tab event on document since it bubbles up
    this.restoreHandler = (event) => {
      if (event.detail && event.detail.value) {
        this.activeTab = event.detail.value;
        this.$nextTick(() => this.updateBackground());
      }
    };

    document.addEventListener('restore-tab', this.restoreHandler);
  },

  destroy() {
    if (this.resizeObserver) this.resizeObserver.disconnect();
    if (this.restoreHandler) {
      document.removeEventListener('restore-tab', this.restoreHandler);
    }
  },

  setActiveTab(tabValue) {
    this.activeTab = tabValue;
    this.$nextTick(() => this.updateBackground());
    // Emit event for parent components to handle
    this.$dispatch('tab-changed', { value: tabValue });
  },

  updateBackground() {
    const tabsContainer = this.$refs.tabsContainer;
    if (!tabsContainer) return;

    const activeButton = tabsContainer.querySelector(`button[data-tab-value="${this.activeTab}"]`);
    if (activeButton) {
      this.backgroundStyle = {
        left: activeButton.offsetLeft,
        width: activeButton.offsetWidth,
        opacity: 1
      };
    }
  },

  isActive(tabValue) {
    return this.activeTab === tabValue;
  },

  getTabClasses(tabValue) {
    return this.isActive(tabValue)
      ? 'text-slate-900'
      : 'text-gray-400 hover:text-slate-200';
  }
})

// Helper function to determine sidebar initial state with 3-state priority
// Make globally available for use in templates
window.initSidebarCollapsed = function() {
  // Priority 1: Check server hint (overrides localStorage)
  const el = document.querySelector('[data-sidebar-state]');
  const serverState = el?.dataset.sidebarState;

  if (serverState === 'collapsed') {
    return true;
  } else if (serverState === 'expanded') {
    return false;
  }

  // Priority 2: Fall back to localStorage (only when serverState is 'auto' or missing)
  const stored = localStorage.getItem('sidebar-collapsed');
  if (stored !== null) {
    return stored === 'true';
  }

  // Priority 3: Default to expanded
  return false;
}

let createAnchoredOverlayPositioner = ({ gap = 8, minTop = 8 } = {}) => ({
  rightStart(anchorEl) {
    if (!anchorEl) return null;
    const rect = anchorEl.getBoundingClientRect();
    return {
      left: rect.right + gap,
      top: Math.max(minTop, rect.top),
    };
  },
});

let sidebarCollapsedMenus = () => ({
  menusByNav: {},
  overlayPositioner: createAnchoredOverlayPositioner({ gap: 8, minTop: 8 }),

  open(navKey, anchorEl, groupId, depth, isCollapsed) {
    if (!isCollapsed || !navKey || !groupId || Number.isNaN(depth)) return;

    const menus = this.menusByNav?.[navKey] || [];
    const current = menus[depth];
    if (current && current.id === groupId) {
      this.setMenus(navKey, menus.slice(0, depth));
      return;
    }

    const position = this.overlayPositioner.rightStart(anchorEl);
    if (!position) return;

    const nextMenus = menus.slice(0, depth);
    nextMenus[depth] = {
      id: groupId,
      left: position.left,
      top: position.top,
    };
    this.setMenus(navKey, nextMenus);
  },

  close(navKey) {
    if (!navKey || !this.menusByNav?.[navKey]) return;

    const next = { ...this.menusByNav };
    delete next[navKey];
    this.menusByNav = next;
  },

  closeAll() {
    this.menusByNav = {};
  },

  setMenus(navKey, menus) {
    const next = { ...this.menusByNav };
    if (menus.length === 0) {
      delete next[navKey];
    } else {
      next[navKey] = menus;
    }
    this.menusByNav = next;
  },

  navKeyForElement(el) {
    if (!el) return "";

    return el.dataset.sidebarNavInstanceId || "";
  },

  menuForElement(el) {
    if (!el) return null;

    const navKey = this.navKeyForElement(el);
    const groupId = el.dataset.groupId;
    const depth = Number(el.dataset.depth || 0);
    // Read the reactive store map unconditionally so Alpine tracks `menusByNav`
    // as a dependency even on the first evaluation — when a teleported flyout's
    // x-bind dataset attributes are not applied yet and navKey is still empty.
    // Without this, the early return below skips the reactive read and x-show
    // never re-evaluates after the store updates (collapsed flyouts never open).
    const menusForNav = this.menusByNav?.[navKey];
    if (!navKey || !groupId || Number.isNaN(depth)) return null;

    const menu = menusForNav?.[depth];
    if (!menu || menu.id !== groupId) return null;

    return menu;
  },

  isOpenFor(el) {
    return Boolean(this.menuForElement(el));
  },

  styleFor(el) {
    const menu = this.menuForElement(el);
    if (!menu) return {};

    return {
      left: `${menu.left}px`,
      top: `${menu.top}px`,
    };
  },
});

let sidebarShell = () => ({
  isCollapsed: initSidebarCollapsed(),
  storedTab: localStorage.getItem('sidebar-active-tab') || null,

  toggle() {
    this.isCollapsed = !this.isCollapsed;
    localStorage.setItem('sidebar-collapsed', this.isCollapsed.toString());
  },

  handleSidebarClick(event) {
    const interactive = 'a, button, input, summary, [role="button"], .btn';
    if (event.target.closest(interactive)) return;
    this.toggle();
    this.$dispatch('sidebar-toggle');
  },

  handleTabChange(event) {
    // Save the selected tab to localStorage
    if (event.detail && event.detail.value) {
      localStorage.setItem('sidebar-active-tab', event.detail.value);
      this.storedTab = event.detail.value;
    }
  },

  getStoredTab() {
    return this.storedTab;
  },

  initSidebarShell() {
    // Apply initial state class to prevent flash
    this.$nextTick(() => {
      if (this.isCollapsed) {
        this.$el.classList.add('sidebar-collapsed');
      }

      // Only restore tab if there are multiple tab buttons rendered
      if (this.storedTab && this.$el.querySelector('[role="tablist"]')) {
        // Wait a bit for navTabs to initialize
        setTimeout(() => {
          this.$dispatch('restore-tab', { value: this.storedTab });
        }, 100);
      }
    });
  },
})

let sidebarNavigation = () => ({
  navID: "",
  navInstanceID: "",
  outsideClickHandler: null,
  escapeHandler: null,

  onCollapsedGroupTrigger(event) {
    const trigger = event.currentTarget;
    if (!trigger) return;

    const navKey = trigger.dataset.sidebarNavInstanceId || this.navInstanceID;
    const groupId = trigger.dataset.groupId;
    const depth = Number(trigger.dataset.depth || 0);
    if (!groupId || Number.isNaN(depth)) return;

    this.openCollapsedMenu(navKey, trigger, groupId, depth);
  },

  openCollapsedMenu(navKey, anchorEl, groupId, depth) {
    this.$store.sidebarCollapsedMenus.open(navKey, anchorEl, groupId, depth, this.isCollapsed);
  },

  closeCollapsedMenus() {
    this.$store.sidebarCollapsedMenus.close(this.navInstanceID);
  },

  isCollapsedMenuOpen(groupId, depth) {
    if (!this.isCollapsed) return false;

    const menu = this.$store.sidebarCollapsedMenus.menusByNav?.[this.navInstanceID]?.[depth];
    return menu?.id === groupId;
  },

  isCollapsedMenuOpenFor(el) {
    return this.isCollapsed && this.$store.sidebarCollapsedMenus.isOpenFor(el);
  },

  collapsedMenuStyleFor(el) {
    return this.$store.sidebarCollapsedMenus.styleFor(el);
  },

  handleCollapsedMenuOutsideClick(event) {
    if (!this.isCollapsed || !this.$store.sidebarCollapsedMenus?.menusByNav?.[this.navInstanceID]?.length) return;

    const target = event.target;
    if (
      target.closest('[data-sidebar-collapsed-menu="true"]') ||
      target.closest('[data-sidebar-collapsed-group-trigger="true"]')
    ) {
      return;
    }

    this.closeCollapsedMenus();
  },

  handleCollapsedMenuEscape(event) {
    if (event.key === 'Escape') {
      this.closeCollapsedMenus();
    }
  },

  initSidebarNavigation() {
    this.navID = this.$el.dataset.sidebarNavId || this.$el.id || "";
    this.navInstanceID = `${this.navID || 'sidebar-nav'}-${Math.random().toString(36).slice(2)}`;
    this.$el.dataset.sidebarNavInstanceId = this.navInstanceID;
    this.outsideClickHandler = this.handleCollapsedMenuOutsideClick.bind(this);
    this.escapeHandler = this.handleCollapsedMenuEscape.bind(this);
    document.addEventListener('click', this.outsideClickHandler);
    document.addEventListener('keydown', this.escapeHandler);
    this.$watch('isCollapsed', () => {
      this.closeCollapsedMenus();
    });
    this.$watch('storedTab', () => {
      this.closeCollapsedMenus();
    });
  },

  destroy() {
    this.closeCollapsedMenus();
    if (this.outsideClickHandler) {
      document.removeEventListener('click', this.outsideClickHandler);
      this.outsideClickHandler = null;
    }
    if (this.escapeHandler) {
      document.removeEventListener('keydown', this.escapeHandler);
      this.escapeHandler = null;
    }
  },
})

let disableFormElementsWhen = (query) => ({
  matches: window.matchMedia(query).matches,
  media: null,
  observer: null,
  changeHandler: null,
  onChange() {
    this.matches = window.matchMedia(query).matches;
    this.disableAllFormElements();
  },
  disableAllFormElements() {
    let elements = this.$el.querySelectorAll('input,select,textarea,button');
    for (let element of elements) {
      element.disabled = this.matches;
    }
  },
  init() {
    this.media = window.matchMedia(query);
    this.changeHandler = this.onChange.bind(this);
    this.media.addEventListener('change', this.changeHandler);
    this.observer = new MutationObserver(() => this.disableAllFormElements());
    this.observer.observe(this.$el, { childList: true, subtree: true });
    this.disableAllFormElements();
  },
  destroy() {
    if (this.media == null) return;
    if (this.changeHandler) {
      this.media.removeEventListener('change', this.changeHandler);
      this.changeHandler = null;
    }
    if (this.observer) {
      this.observer.disconnect();
      this.observer = null;
    }
    this.media = null;
  }
})

let editableTableRows = ({ rows, emptyRow } = { rows: [], emptyRow: '' }) => ({
  emptyRow,
  rows,
  addRow() {
    this.rows.push({ id: Math.random().toString(32).slice(2), html: this.emptyRow })
  },
  removeRow(id) {
    this.rows = this.rows.filter((row) => row.id !== id);
  }
});

let kanban = () => ({
  col: {
    key: '',
    oldIndex: 0,
    newIndex: 0
  },
  card: {
    key: '',
    newCol: '',
    oldCol: '',
    oldIndex: 0,
    newIndex: 0,
  },
  changeCol(col) {
    this.col = col;
  },
  changeCard(card) {
    this.card = card;
  },
  // Where the dragged item came from, so a refused move can be undone.
  grab(event) {
    event.item.__kanbanOrigin = { container: event.from, next: event.item.nextElementSibling };
  },
  drop(event) {
    const item = event.item;
    const origin = item.__kanbanOrigin;
    delete item.__kanbanOrigin;
    return () => {
      if (!origin || !origin.container.isConnected) return;
      const ref = origin.next && origin.next.parentNode === origin.container ? origin.next : null;
      origin.container.insertBefore(item, ref);
    };
  },
  // commit posts a move; the trigger element undoes it when the server refuses.
  commit(trigger, name, undo) {
    this.$nextTick(() => {
      const el = document.querySelector(trigger);
      if (!el) return;
      el.__kanbanUndo = undo;
      htmx.trigger(el, name);
    });
  },
  // A request keeps its own undo: a later move must not be undone in its place.
  sent(event) {
    event.detail.xhr.__kanbanUndo = event.currentTarget.__kanbanUndo;
  },
  // The reason is shown by the global HTMX error toast.
  refused(event) {
    const xhr = event.detail.xhr;
    const undo = xhr && xhr.__kanbanUndo;
    if (!undo) return;
    delete xhr.__kanbanUndo;
    undo();
  },
  // A check before the move failed. A string is a reason written for the user.
  checkFailed(undo, reason) {
    undo();
    if (typeof reason !== 'string') console.error(reason);
    htmxErrorToast.saveFailed(typeof reason === 'string' ? reason : '');
  }
})

let moneyInput = (config = {}) => ({
  displayValue: '',
  amountInCents: config.value || 0,
  min: config.min ?? null,
  max: config.max ?? null,
  decimal: config.decimal || '.',
  thousand: config.thousand || ',',
  precision: config.precision || 2,
  conversionRate: config.conversionRate || 0,
  convertTo: config.convertTo || '',
  convertedAmount: 0,
  validationError: '',

  // Helper to calculate divisor (reduces code duplication)
  getDivisor() {
    return Math.pow(10, this.precision);
  },

  // Convert cents to formatted display value
  centsToDisplay(cents) {
    return (cents / this.getDivisor()).toFixed(this.precision);
  },

  // Parse display value to cents
  displayToCents(value) {
    // Remove all non-numeric characters except decimal point and minus sign
    const cleaned = value.replace(/[^0-9.-]/g, '');

    // Handle edge cases: multiple decimals, multiple minus signs
    const parts = cleaned.split(this.decimal);
    let normalized = parts[0] || '0';
    if (parts.length > 1) {
      // Take only the first decimal part
      normalized += '.' + parts[1];
    }

    // Handle negative sign (should only be at start)
    const isNegative = normalized.startsWith('-');
    const absoluteValue = normalized.replace(/-/g, '');
    const finalValue = (isNegative ? '-' : '') + absoluteValue;

    const floatValue = parseFloat(finalValue) || 0;
    return Math.round(floatValue * this.getDivisor());
  },

  init() {
    this.displayValue = this.centsToDisplay(this.amountInCents);
    this.updateConversion();

    // Watch amountInCents for external changes (e.g., from calculator scripts)
    // Only update displayValue if it doesn't match the current amountInCents
    // This prevents circular updates during user input
    this.$watch('amountInCents', (value) => {
      const expectedDisplay = this.centsToDisplay(value);
      // Only update if displayValue differs (accounting for formatting)
      if (this.displayToCents(this.displayValue) !== value) {
        this.displayValue = expectedDisplay;
        this.updateConversion();
      }
    });
  },

  onInput(event) {
    this.amountInCents = this.displayToCents(event.target.value);
    this.validateMinMax();
    this.updateConversion();

    // Dispatch custom event so parent scopes can react to user input
    const hiddenInput = event.target.closest('[x-data]').querySelector('input[type="hidden"]');
    if (hiddenInput) {
      hiddenInput.dispatchEvent(new CustomEvent('money-changed', {
        bubbles: true,
        detail: { amountInCents: this.amountInCents }
      }));
    }
  },

  validateMinMax() {
    this.validationError = '';

    if (this.min !== null && this.amountInCents < this.min) {
      const minDisplay = this.centsToDisplay(this.min);
      this.validationError = `Minimum amount is ${minDisplay}`;
    }

    if (this.max !== null && this.amountInCents > this.max) {
      const maxDisplay = this.centsToDisplay(this.max);
      this.validationError = `Maximum amount is ${maxDisplay}`;
    }
  },

  updateConversion() {
    if (this.conversionRate > 0) {
      const floatValue = this.amountInCents / this.getDivisor();
      this.convertedAmount = floatValue * this.conversionRate;
    } else {
      this.convertedAmount = 0;
    }
  },

  // Format conversion amount for display (handles negative values)
  formatConversion() {
    if (this.convertedAmount === 0) return '0';

    const absValue = Math.abs(this.convertedAmount);
    const sign = this.convertedAmount < 0 ? '-' : '';
    return sign + absValue.toFixed(this.precision);
  }
});

let dateRangeButtons = ({ formID, hiddenStartID, hiddenEndID } = {}) => ({
  formatDate(d) {
    const year = d.getFullYear();
    const month = String(d.getMonth() + 1).padStart(2, '0');
    const day = String(d.getDate()).padStart(2, '0');
    return `${year}-${month}-${day}`;
  },
  updateDateRange(startDate, endDate) {
    const startStr = this.formatDate(startDate);
    const endStr = this.formatDate(endDate);

    document.getElementById(hiddenStartID).value = startStr;
    document.getElementById(hiddenEndID).value = endStr;

    const fpElements = document.querySelectorAll('.flatpickr-input');
    fpElements.forEach(fp => {
      if (fp._flatpickr) {
        fp._flatpickr.setDate([startDate, endDate], true);
      }
    });

    const form = document.getElementById(formID);
    if (form) {
      // Small delay to ensure flatpickr has updated the form inputs
      setTimeout(() => {
        if (typeof htmx !== 'undefined') {
          htmx.trigger(form, 'dateRangeChange');
        } else {
          const event = new Event('change', { bubbles: true });
          form.dispatchEvent(event);
        }
      }, 50);
    }
  },
  applyDays(days) {
    const today = new Date();
    const endDate = new Date(today.getFullYear(), today.getMonth(), today.getDate());
    const startDate = new Date(today.getFullYear(), today.getMonth(), today.getDate() - (days - 1));
    this.updateDateRange(startDate, endDate);
  },
  applyMonths(months) {
    const today = new Date();
    const endDate = new Date(today.getFullYear(), today.getMonth(), today.getDate());
    const startDate = new Date(today.getFullYear(), today.getMonth() - months, today.getDate());
    this.updateDateRange(startDate, endDate);
  },
  applyFiscalYear() {
    const today = new Date();
    const endDate = new Date(today.getFullYear(), today.getMonth(), today.getDate());
    const startDate = new Date(today.getFullYear(), 0, 1);
    this.updateDateRange(startDate, endDate);
  },
  applyCurrentMonth() {
    const today = new Date();
    const endDate = new Date(today.getFullYear(), today.getMonth(), today.getDate());
    const startDate = new Date(today.getFullYear(), today.getMonth(), 1);
    this.updateDateRange(startDate, endDate);
  },
  applyAllTime() {
    // Clear hidden fields
    const hiddenStart = document.getElementById(hiddenStartID);
    const hiddenEnd = document.getElementById(hiddenEndID);
    if (hiddenStart) hiddenStart.value = '';
    if (hiddenEnd) hiddenEnd.value = '';

    // Clear all flatpickr instances
    const fpElements = document.querySelectorAll('.flatpickr-input');
    fpElements.forEach(fp => {
      if (fp._flatpickr) {
        fp._flatpickr.clear();
      }
    });

    // Trigger form update
    const form = document.getElementById(formID);
    if (form) {
      setTimeout(() => {
        if (typeof htmx !== 'undefined') {
          htmx.trigger(form, 'dateRangeChange');
        } else {
          const event = new Event('change', { bubbles: true });
          form.dispatchEvent(event);
        }
      }, 50);
    }
  }
});

// Shared CSS classes for toggle switch visual states
const TOGGLE_CLASSES = {
  checked: "relative w-11 h-6 rounded-full after:content-[''] after:absolute after:top-[2px] after:left-[2px] after:bg-white after:border after:rounded-full after:h-5 after:w-5 after:transition-all bg-brand-600 after:translate-x-full after:border-white",
  unchecked: "relative w-11 h-6 rounded-full after:content-[''] after:absolute after:top-[2px] after:left-[2px] after:bg-white after:border after:rounded-full after:h-5 after:w-5 after:transition-all bg-gray-200 after:border-gray-300"
};

/**
 * Creates Alpine.js data for managing a permission set (group of related permissions)
 * Each set has a unique ID to prevent cross-contamination when toggling
 */
function createPermissionSetData(allChecked, someChecked, permissionIds, setId) {

  return {
    // Component state
    expanded: false,
    allChecked: allChecked,
    someChecked: someChecked,
    permissionIds: permissionIds,
    setId: setId,

    // Initialize component
    init() {
      this.$nextTick(() => this.updateState());
    },

    // Toggle all permissions in this set on/off
    toggleAll() {
      const newState = !this.allChecked;
      this.setAllPermissions(newState);
    },

    // Set all permissions to a specific state
    setAllPermissions(checked) {
      this.allChecked = checked;
      this.someChecked = false;

      // Update each permission checkbox
      const checkboxes = this.getPermissionCheckboxes();
      checkboxes.forEach(checkbox => {
        if (checkbox) {
          checkbox.checked = checked;
          checkbox.dispatchEvent(new Event('change', { bubbles: true }));
        }
      });

      this.updateVisualToggle();
    },

    // Get all checkbox elements for this permission set
    getPermissionCheckboxes() {
      return this.permissionIds.map(permId =>
        document.querySelector(`#${this.setId}-perm-${permId}`)
      );
    },

    // Update component state based on checkbox states
    updateState() {
      const checkboxes = this.getPermissionCheckboxes();
      const checkedCount = checkboxes.filter(cb => cb?.checked).length;
      const totalCount = checkboxes.filter(cb => cb !== null).length;

      this.allChecked = totalCount > 0 && checkedCount === totalCount;
      this.someChecked = checkedCount > 0 && checkedCount < totalCount;

      this.updateVisualToggle();
    },

    // Update the visual toggle switch appearance
    updateVisualToggle() {
      const toggleVisual = this.$el.querySelector('[id^="toggle-visual-"]');
      if (toggleVisual) {
        toggleVisual.className = this.allChecked
          ? TOGGLE_CLASSES.checked
          : TOGGLE_CLASSES.unchecked;
      }
    }
  };
}

/**
 * None / View / Manage choice of one section in the role editor.
 *
 * One permission may belong to several sets, and the server grants it when any
 * of its checkboxes is checked. So the shown state is computed over all copies
 * in the form. Lowering a level also clears the copies in other sets, except in
 * a set or level that is granted in full: that one keeps the permission, and
 * the section names it.
 *
 * Permissions the user may not grant have no checkbox, and saving keeps them.
 * hidden counts those the role holds per level; data-permission-missing on a
 * set lists the levels that lack one, so such a level is never complete.
 */
function createPermissionLevelData({ level, granted, hidden }) {
  const MAX_NAMES = 3;
  const setOf = (input) => input.closest('[data-permission-set-label]');
  const inputsIn = (el) => Array.from(el.querySelectorAll('input[data-permission-id]'));
  const allChecked = (inputs) => inputs.length > 0 && inputs.every((input) => input.checked);
  const missingIn = (set) => (set.dataset.permissionMissing || '').split(' ').filter(Boolean);

  // Whether the set that contains input is granted in full and so needs it.
  const isHeld = (input) => {
    const set = setOf(input);
    const inputs = inputsIn(set);
    const missing = missingIn(set);
    if (missing.length === 0 && allChecked(inputs)) return true;
    return input.dataset.permissionLevel === 'view'
      && !missing.includes('view')
      && allChecked(inputs.filter((other) => other.dataset.permissionLevel === 'view'));
  };

  return {
    level,
    granted,
    otherSets: '',

    form() {
      return this.$root.closest('form') || document;
    },

    choose(next) {
      const own = inputsIn(this.$root);
      const wanted = (input) => next === 'manage'
        || (next === 'view' && input.dataset.permissionLevel === 'view');
      own.forEach((input) => { input.checked = wanted(input); });
      this.release(own.filter((input) => !input.checked));
    },

    // Clears the other copies of the given unchecked permissions.
    release(inputs) {
      const ids = new Set(inputs.map((input) => input.dataset.permissionId));
      if (ids.size === 0) return;
      const own = setOf(this.$root);
      const changedSets = new Set();
      inputsIn(this.form())
        .filter((copy) => copy.checked && ids.has(copy.dataset.permissionId) && setOf(copy) !== own && !isHeld(copy))
        .forEach((copy) => {
          copy.checked = false;
          changedSets.add(setOf(copy));
        });
      changedSets.forEach((set) => set.dispatchEvent(new Event('change', { bubbles: true })));
    },

    // Runs for every change in the form.
    onChange(event) {
      const input = event.target;
      if (input.matches?.('input[data-permission-id]') && !input.checked) {
        if (this.$root.contains(input)) {
          this.release([input]);
        } else if (!input.dataset.permissionLevel) {
          inputsIn(this.$root)
            .filter((copy) => copy.dataset.permissionId === input.dataset.permissionId && copy.checked && !isHeld(copy))
            .forEach((copy) => { copy.checked = false; });
        }
      }
      // Other sections may still clear their copies for this event.
      this.$nextTick(() => this.refresh());
    },

    refresh() {
      const own = inputsIn(this.$root);
      const ids = new Set(own.map((input) => input.dataset.permissionId));
      const grantedBy = new Map();
      inputsIn(this.form()).forEach((input) => {
        const id = input.dataset.permissionId;
        if (!input.checked || !ids.has(id)) return;
        if (!grantedBy.has(id)) grantedBy.set(id, new Set());
        grantedBy.get(id).add(setOf(input));
      });

      const isGranted = (input) => grantedBy.has(input.dataset.permissionId);
      const view = own.filter((input) => input.dataset.permissionLevel === 'view');
      const extra = own.filter((input) => input.dataset.permissionLevel === 'manage');
      const missing = missingIn(this.$root);
      const viewGranted = !missing.includes('view') && view.every(isGranted);
      const extraGranted = !missing.includes('manage') && extra.every(isGranted);

      this.granted = own.filter(isGranted).length + hidden.view + hidden.manage;
      if (this.granted === 0) this.level = 'none';
      else if (viewGranted && extraGranted) this.level = 'manage';
      else if (viewGranted && hidden.manage === 0 && !extra.some(isGranted)) this.level = 'view';
      else this.level = 'partial';

      this.$root.querySelectorAll('input[data-access-level]').forEach((radio) => {
        radio.checked = radio.value === this.level;
      });

      const names = new Set();
      own.filter((input) => !input.checked && isGranted(input)).forEach((input) => {
        grantedBy.get(input.dataset.permissionId).forEach((set) => names.add(set.dataset.permissionSetLabel));
      });
      const list = Array.from(names, (name) => `«${name}»`);
      this.otherSets = list.slice(0, MAX_NAMES).join(', ')
        + (list.length > MAX_NAMES ? ` +${list.length - MAX_NAMES}` : '');
    }
  };
}

/**
 * Creates Alpine.js data for managing an entire resource group (contains multiple permission sets)
 * Handles the resource-level "select all" functionality
 */
function createPermissionFormData(allChecked, someChecked, permissionIds) {
  return {
    // Component state
    allChecked: allChecked,
    someChecked: someChecked,
    permissionIds: permissionIds,

    // Initialize component
    init() {
      this.$nextTick(() => this.updateState());
    },

    // Toggle all permissions in this resource group on/off
    toggleAll() {
      const newState = !this.allChecked;
      this.setAllPermissions(newState);
      this.updateNestedPermissionSets(newState);
    },

    // Set all permissions to a specific state
    setAllPermissions(checked) {
      this.allChecked = checked;

      // Update all permission checkboxes in this resource
      const checkboxes = this.getPermissionCheckboxes();
      checkboxes.forEach(checkbox => {
        checkbox.checked = checked;
        checkbox.dispatchEvent(new Event('change', { bubbles: true }));
      });

      this.updateVisualToggle();
    },

    // Get all checkbox elements for this resource group
    getPermissionCheckboxes() {
      return this.permissionIds
        .map(permId => document.querySelector(`input[name="Permissions[${permId}]"]`))
        .filter(checkbox => checkbox !== null);
    },

    // Update nested permission set components to reflect new state
    updateNestedPermissionSets(checked) {
      const nestedComponents = this.$el.querySelectorAll('[x-data]');

      nestedComponents.forEach(el => {
        // Skip self and check if it's an Alpine component with our data structure
        if (el === this.$el) return;

        const alpineData = el._x_dataStack?.[0];
        if (alpineData && typeof alpineData.allChecked !== 'undefined') {
          alpineData.allChecked = checked;
          alpineData.someChecked = false;
          alpineData.updateState?.();
        }
      });
    },

    // Update component state based on checkbox states
    updateState() {
      const checkboxes = this.getPermissionCheckboxes();
      const checkedCount = checkboxes.filter(cb => cb.checked).length;
      const totalCount = checkboxes.length;

      this.allChecked = totalCount > 0 && checkedCount === totalCount;
      this.someChecked = checkedCount > 0 && checkedCount < totalCount;

      this.updateVisualToggle();
    },

    // Update the visual toggle switch appearance
    updateVisualToggle() {
      const toggleVisual = this.$el.querySelector('[id^="toggle-visual-"]');
      if (toggleVisual) {
        toggleVisual.className = this.allChecked
          ? TOGGLE_CLASSES.checked
          : TOGGLE_CLASSES.unchecked;
      }
    }
  };
}

let fillerRows = (rowHeight = 49) => ({
  _resizeHandler: null,
  _settleHandler: null,
  init() {
    this.$nextTick(() => this.fillGrid());
    this._resizeHandler = this._debounce(() => this.fillGrid(), 150);
    window.addEventListener('resize', this._resizeHandler);
    this._settleHandler = () => {
      this.$nextTick(() => this.fillGrid());
    };
    document.addEventListener('htmx:afterSettle', this._settleHandler);
  },
  destroy() {
    if (this._resizeHandler) window.removeEventListener('resize', this._resizeHandler);
    if (this._settleHandler) document.removeEventListener('htmx:afterSettle', this._settleHandler);
  },
  fillGrid() {
    const wrapper = this.$el;
    const tbody = wrapper.querySelector('tbody#table-body');
    const thead = wrapper.querySelector('thead');
    if (!tbody || !thead) return;
    tbody.querySelectorAll('.grid-filler').forEach(r => r.remove());
    const scEl = wrapper.querySelector('[x-ref=sc]');
    if (getComputedStyle(thead).display === 'none') {
      if (scEl) scEl.style.overflowY = '';
      return;
    }
    if (tbody.querySelector('tr:not(.hidden) > td[colspan]')) {
      if (scEl) scEl.style.overflowY = 'hidden';
      return;
    }
    if (scEl) scEl.style.overflowY = '';
    const ths = thead.querySelector('tr').children;
    const colCount = ths.length;
    const stickyInfo = [];
    for (let i = 0; i < colCount; i++) {
      const cs = getComputedStyle(ths[i]);
      stickyInfo.push({
        isSticky: cs.position === 'sticky',
        right: cs.right !== 'auto' && cs.right !== '' ? cs.right : null,
        left: cs.left !== 'auto' && cs.left !== '' ? cs.left : null
      });
    }
    const wrapperH = scEl ? scEl.clientHeight : wrapper.offsetHeight;
    const theadH = thead.offsetHeight;
    let dataH = 0;
    for (const row of tbody.children) {
      if (!row.classList.contains('grid-filler') && !row.classList.contains('hidden')) {
        dataH += row.offsetHeight;
      }
    }
    const emptySpace = wrapperH - theadH - dataH;
    const count = Math.max(0, Math.floor(emptySpace / rowHeight));
    const frag = document.createDocumentFragment();
    for (let i = 0; i < count; i++) {
      const tr = document.createElement('tr');
      tr.className = 'grid-filler';
      for (let j = 0; j < colCount; j++) {
        const td = document.createElement('td');
        if (stickyInfo[j].isSticky && stickyInfo[j].right !== null) {
          td.className = 'grid-sticky-right';
        }
        tr.appendChild(td);
      }
      frag.appendChild(tr);
    }
    tbody.appendChild(frag);
  },
  _debounce(fn, ms) {
    let t;
    return (...a) => { clearTimeout(t); t = setTimeout(() => fn.apply(this, a), ms); };
  }
});

let tableConfig = (id) => ({
  get key() {
    return "iota-table-config-" + (id || (window.location.origin + window.location.pathname))
  },
  columns: [],
  fixedColumns: [],
  grid: { verticalLines: true, horizontalLines: true },
  table: null,
  rootEl: null,
  observer: null,
  toggleGridVertical() {
    this.grid.verticalLines = !this.grid.verticalLines;
    this.save();
    this.applyGridClasses();
  },
  toggleGridHorizontal() {
    this.grid.horizontalLines = !this.grid.horizontalLines;
    this.save();
    this.applyGridClasses();
  },
  applyGridClasses() {
    let el = this.rootEl;
    if (!el) return;
    el.classList.toggle('table-grid-no-vertical', !this.grid.verticalLines);
    el.classList.toggle('table-grid-no-horizontal', !this.grid.horizontalLines);
  },
  toggleColumn(colKey) {
    let col = this.columns.find(c => c.key === colKey);
    if (!col) return;
    col.visible = !col.visible;
    // Mark as user-controlled so an explicit show overrides responsive
    // (max-*:hidden) auto-hiding via inline display.
    col.userSet = true;
    this.save();
    this.applyConfiguration();
  },

  moveColumn(fromIndex, toIndex, sync = false) {
    if (fromIndex < 0 || toIndex < 0 || fromIndex >= this.columns.length || toIndex >= this.columns.length) {
      return;
    }
    if (fromIndex === toIndex) return;
    // Sticky (pinned) columns are fixed walls: a column may not be reordered
    // across one. Clamp the target into the segment bounded by the nearest
    // sticky columns on each side of the source position.
    if (this.columns[fromIndex] && this.columns[fromIndex].sticky) return;
    let lo = 0, hi = this.columns.length - 1;
    for (let i = 0; i < this.columns.length; i++) {
      if (!this.columns[i] || !this.columns[i].sticky) continue;
      if (i < fromIndex) lo = Math.max(lo, i + 1);
      else if (i > fromIndex) hi = Math.min(hi, i - 1);
    }
    toIndex = Math.max(lo, Math.min(hi, toIndex));
    if (fromIndex === toIndex) return;
    let [col] = this.columns.splice(fromIndex, 1);
    this.columns.splice(toIndex, 0, col);
    this.columns = this.normalizeColumnOrder(this.columns);
    if (sync) {
      this.fixedColumns = [...this.columns];
    }
    this.save();
    this.applyConfiguration();
  },

  normalizeColumnOrder(columns) {
    let leftSticky = [];
    let regular = [];
    let rightSticky = [];

    columns.forEach(col => {
      if (col.stickyPos === 'left') {
        leftSticky.push(col);
      } else if (col.stickyPos === 'right') {
        rightSticky.push(col);
      } else {
        regular.push(col);
      }
    });

    return [...leftSticky, ...regular, ...rightSticky];
  },

  reorderRow(row) {
    let cells = Array.from(row.children);
    let cellMap = new Map();

    cells.forEach((cell, index) => {
      let key = cell.dataset.col || `col-${index}`;
      cellMap.set(key, cell);
    });

    let fragment = document.createDocumentFragment();

    this.columns.forEach(col => {
      let cell = cellMap.get(col.key);
      if (cell) {
        if (!col.visible) {
          // Explicitly hidden by the user.
          cell.style.display = 'none';
        } else if (col.userSet) {
          // User explicitly showed it: force visible, beating the
          // responsive max-*:hidden class.
          cell.style.display = 'table-cell';
        } else {
          // Let CSS (incl. responsive priority classes) govern visibility.
          cell.style.display = '';
        }
        fragment.appendChild(cell);
      }
    });

    cellMap.forEach((cell, key) => {
      if (!this.columns.find(c => c.key === key)) {
        fragment.appendChild(cell);
      }
    });

    row.innerHTML = '';
    row.appendChild(fragment);
  },

  syncInlineSettingsClearance() {
    if (!this.table || !this.rootEl || !this.rootEl.querySelector("[data-header-table-settings]")) return;
    let tHead = this.table.querySelector("thead");
    if (!tHead) return;
    let headerRows = tHead.querySelectorAll("tr");
    headerRows.forEach(row => {
      let headers = Array.from(row.querySelectorAll("th"));
      let lastVisible = null;
      headers.forEach(th => {
        th.classList.remove("pr-11");
        let isHidden = th.style.display === "none" || window.getComputedStyle(th).display === "none";
        if (!isHidden) {
          lastVisible = th;
        }
      });
      if (lastVisible) {
        lastVisible.classList.add("pr-11");
      }
    });
  },

  applyConfiguration() {
    if (!this.table) return;

    let tHead = this.table.querySelector("thead");
    if (tHead) {
      let headerRows = tHead.querySelectorAll("tr");
      headerRows.forEach(row => this.reorderRow(row));
    }

    let tBodies = this.table.querySelectorAll("tbody");
    tBodies.forEach(tbody => {
      let rows = tbody.querySelectorAll("tr");
      rows.forEach(row => this.reorderRow(row));
    });

    let tFoot = this.table.querySelector("tfoot");
    if (tFoot) {
      let footerRows = tFoot.querySelectorAll("tr");
      footerRows.forEach(row => this.reorderRow(row));
    }

    this.syncInlineSettingsClearance();
  },

  syncConfiguration(domColumns) {
    let savedConfig = window.localStorage.getItem(this.key);

    if (!savedConfig) {
      savedConfig = this.save();
    }

    try {
      let saved = JSON.parse(savedConfig);
      let savedColumns = saved.columns || [];
      let savedColumnMap = new Map(savedColumns.map(c => [c.key, c]));
      let mergedColumns = [];

      if (saved.grid) {
        this.grid.verticalLines = saved.grid.verticalLines !== false;
        this.grid.horizontalLines = saved.grid.horizontalLines !== false;
      }

      savedColumns.forEach(savedCol => {
        let domCol = domColumns.find(c => c.key === savedCol.key);
        if (domCol) {
          mergedColumns.push({
            ...domCol,
            sticky: savedCol.sticky != undefined ? savedCol.sticky : domCol.sticky,
            stickyPos: domCol.stickyPos,
            visible: savedCol.visible != undefined ? savedCol.visible : true,
            // userSet defaults to false for legacy configs that predate it.
            userSet: savedCol.userSet === true,
            // priority ALWAYS comes from the DOM (never stale localStorage) so
            // developer-changed priorities take effect on next render.
            priority: domCol.priority,
          });
        }
      });

      domColumns.forEach(domCol => {
        if (!savedColumnMap.has(domCol.key)) {
          mergedColumns.push(domCol);
        }
      });

      return this.normalizeColumnOrder(mergedColumns);
    } catch (e) {
      console.error('Failed to parse saved table config:', e);
      return this.normalizeColumnOrder(domColumns);
    }
  },

  extractColumnsFromDOM() {
    let table = this.$el.querySelector("table");
    if (!table) return [];

    let headerRow = table.querySelector("thead tr");
    if (!headerRow) return [];

    let columns = [];
    let headerCells = headerRow.querySelectorAll("th");

    headerCells.forEach((th, index) => {
      let key = th.dataset.col || `col-${index}`;
      let sticky = th.dataset.colSticky != undefined;
      let stickyPos = '';
      if (sticky) {
        let className = th.getAttribute('class') || '';
        if (className.includes('right-0')) {
          stickyPos = 'right';
        } else if (className.includes('left-0')) {
          stickyPos = 'left';
        }
      }
      let defaultHidden = th.dataset.colHidden != undefined;
      let priority = parseInt(th.dataset.colPriority || '0', 10) || 0;
      columns.push({
        key,
        label: th.textContent.trim(),
        sticky,
        stickyPos,
        priority,
        // userSet tracks whether the user explicitly toggled this column,
        // which lets an explicit "show" override responsive auto-hiding.
        userSet: false,
        visible: !defaultHidden,
      });
    });

    return this.normalizeColumnOrder(columns);
  },


  resetConfiguration() {
    window.localStorage.removeItem(this.key);
    window.location.reload();
  },

  save() {
    let config = JSON.stringify({ key: this.key, columns: this.columns, grid: this.grid });
    try {
      window.localStorage.setItem(this.key, config);
    } catch (e) {
      console.warn('Failed to save table config:', e);
    }
    return config;
  },

  init() {
    this.rootEl = this.$el;
    this.table = this.$el.querySelector("table");
    if (!this.table) return;

    let tBodies = this.table.querySelectorAll("tbody");
    if (!tBodies.length) return;

    if (!this.columns || this.columns.length === 0) {
      this.columns = this.extractColumnsFromDOM();
    }

    this.columns = this.syncConfiguration(this.columns);
    this.fixedColumns = [...this.columns];
    this.save();
    this.applyConfiguration();
    this.applyGridClasses();

    this.observer = new MutationObserver((mutations) => {
      for (let mutation of mutations) {
        if (mutation.type === "childList") {
          for (let node of mutation.addedNodes) {
            if (node.tagName === "TR") {
              this.reorderRow(node);
            }
          }
        }
      }
    });

    for (let body of tBodies) {
      this.observer.observe(body, { childList: true });
    }

    if (this.rootEl && this.rootEl.querySelector("[data-header-table-settings]")) {
      this._onClearanceResize = () => this.syncInlineSettingsClearance();
      window.addEventListener("resize", this._onClearanceResize);
    }
  },

  destroy() {
    if (this.observer) this.observer.disconnect();
    if (this._onClearanceResize) {
      window.removeEventListener("resize", this._onClearanceResize);
      this._onClearanceResize = null;
    }
  },
})

// cellTruncate enables a tooltip ONLY when a truncated cell's content actually
// overflows. x-tooltip (Tippy) disables itself when overflowText is falsy.
let cellTruncate = () => ({
  overflowText: '',
  // Declared so the writes in init() stay in this cell instead of landing on
  // the enclosing table wrapper's scope (see emptyStateCentering).
  _measure: null,
  _schedule: null,
  _raf: 0,
  _ro: null,
  init() {
    this._measure = () => {
      const el = this.$el;
      if (!el) return;
      this.overflowText = el.scrollWidth > el.clientWidth ? el.textContent.trim() : '';
    };
    // Coalesce ResizeObserver callbacks into a single rAF so a burst of resize
    // notifications (container reflow, gear toggles) does one layout read, not
    // a forced reflow per callback.
    this._schedule = () => {
      if (this._raf) return;
      this._raf = requestAnimationFrame(() => { this._raf = 0; this._measure(); });
    };
    this.$nextTick(() => this._measure());
    this._ro = new ResizeObserver(() => this._schedule());
    this._ro.observe(this.$el);
  },
  destroy() {
    if (this._ro) this._ro.disconnect();
    if (this._raf) cancelAnimationFrame(this._raf);
  },
});

// scrollAffordance powers the horizontal scroll gradient overlays for the plain
// (non-ScrollbarUnderHeader) table wrapper. The ScrollbarUnderHeader branch
// folds this logic into its own inline x-data instead.
let scrollAffordance = () => ({
  canScrollLeft: false,
  canScrollRight: false,
  stickyR: 0,
  sbGap: 0,
  // Declared so that components nested in the table (emptyStateCentering,
  // cellTruncate) keep their own observers instead of overwriting these.
  sc: null,
  _ro: null,
  _mo: null,
  init() {
    this.sc = this.$refs.sc;
    if (!this.sc) return;
    this.$nextTick(() => this.measure());
    this._ro = new ResizeObserver(() => this.measure());
    this._ro.observe(this.sc);
    this._mo = new MutationObserver(() => requestAnimationFrame(() => this.measure()));
    this._mo.observe(this.sc.querySelector('tbody') || this.sc, { childList: true, subtree: true });
  },
  destroy() {
    if (this._ro) this._ro.disconnect();
    if (this._mo) this._mo.disconnect();
  },
  measure() {
    const sc = this.sc;
    if (!sc || !sc.isConnected) return;
    this.sbGap = sc.offsetWidth - sc.clientWidth;
    let sr = 0;
    sc.querySelectorAll('thead th').forEach(th => {
      const s = getComputedStyle(th);
      if (s.position === 'sticky' && s.right !== 'auto') sr += th.offsetWidth;
    });
    this.stickyR = sr;
    this.onScroll();
  },
  onScroll() {
    const sc = this.sc;
    if (!sc) return;
    const overflow = sc.scrollWidth - sc.clientWidth > 2;
    this.canScrollLeft = overflow && sc.scrollLeft > 1;
    this.canScrollRight = overflow && (sc.scrollLeft + sc.clientWidth < sc.scrollWidth - 2);
  },
});

// emptyStateCentering keeps the table empty-state centered in the visible
// horizontal scroll viewport. The empty-state lives in a <td> that spans the
// full (often much wider than the screen) table, so a plain justify-center
// centers it across the entire scroll width and pushes it off to the right /
// clips it. We pin the wrapper sticky to the scrollport's left edge and size it
// to the scroll container's visible width so its own justify-center lands in
// view. Mirrors scrollAffordance's ResizeObserver approach; works for both
// scroll-wrapper variants since the wrapper is always the <table>'s parent.
//
// Every key is declared up front. This component always sits inside the
// table wrapper's own x-data, and Alpine writes an undeclared key into the
// nearest enclosing scope that already owns it: assigning this.measure in
// init() replaced the wrapper's measure(), so the proxy scrollbar under a
// sticky header never learned the table width and rendered 0px wide.
let emptyStateCentering = () => ({
  sc: null,
  _ro: null,
  init() {
    const table = this.$el.closest("table");
    this.sc = table && table.parentElement;
    this.$nextTick(() => this.measure());
    if (this.sc) {
      this._ro = new ResizeObserver(() => this.measure());
      this._ro.observe(this.sc);
    }
  },
  measure() {
    if (!this.sc || !this.sc.isConnected) return;
    this.$el.style.width = this.sc.clientWidth + "px";
  },
  destroy() {
    if (this._ro) this._ro.disconnect();
  },
});
Alpine.data("emptyStateCentering", emptyStateCentering);

// Filter fields inside the mobile filter sheet. Programmatic edits (Reset, chip
// removal) send their input/change events with detail.silent so the table form's
// hx-trigger ignores them and the form is submitted once, by "filter-changed".
const filterFieldSelector = 'select, input, textarea';

function isFilterField(el) {
  if (el.closest('[data-fb-popover]') || el.disabled) return false;
  return !['hidden', 'button', 'submit', 'reset', 'file'].includes(el.type);
}

function clearFilterField(el) {
  // A multi-select dropdown keeps its selection in Alpine state; flipping the
  // checkbox through its change handler would toggle it back.
  let dropdown = el.closest('[x-data="filtersDropdown"]');
  if (dropdown) {
    let data = Alpine.$data(dropdown);
    data.selected = data.selected.filter((value) => value !== el.value);
    data.dirty = false;
    el.checked = false;
    return;
  }
  if (el.tagName === 'SELECT') {
    let blank = Array.from(el.options).find((o) => o.defaultSelected && o.disabled) ||
      Array.from(el.options).find((o) => o.value === '');
    if (blank) blank.selected = true;
    else el.selectedIndex = 0;
  } else if (el.type === 'checkbox' || el.type === 'radio') {
    el.checked = false;
  } else {
    el.value = '';
  }
  for (let type of ['input', 'change']) {
    el.dispatchEvent(new CustomEvent(type, { bubbles: true, detail: { silent: true } }));
  }
}

function submitFilters(el) {
  el.dispatchEvent(new CustomEvent('filter-changed', { bubbles: true }));
}

// filtersSheet drives the Apply and Reset buttons of the mobile filter sheet.
let filtersSheet = () => ({
  apply() {
    submitFilters(this.$el);
    this.toggle();
  },
  reset() {
    let fields = Array.from(this.$root.querySelectorAll(filterFieldSelector)).filter(isFilterField);
    fields.forEach(clearFilterField);
    submitFilters(this.$el);
  },
});
Alpine.data("filtersSheet", filtersSheet);

// activeFilterChips mirrors the filled fields of the filter sheet as removable
// chips above the table. The fields stay the single source of truth; the DOM
// nodes live outside Alpine's reactive state.
const chipFields = new WeakMap();

let activeFilterChips = () => ({
  chips: [],
  removeLabel: '',
  init() {
    let root = this.$el;
    let form = root.closest('form');
    if (!form) return;
    this.removeLabel = root.dataset.removeLabel || '';
    let sheetFields = () => Array.from(form.querySelectorAll('[data-filter-fields] :is(select, input, textarea)')).filter(isFilterField);
    let labelOf = (el) => {
      let holder = el.closest('label');
      let text = holder && holder.querySelector('[data-filter-label]');
      return (text && text.textContent.trim()) || el.getAttribute('aria-label') || '';
    };
    let compute = () => {
      let elements = [];
      let chips = [];
      let add = (el, value) => {
        let label = labelOf(el);
        elements.push(el);
        chips.push({ id: elements.length - 1, text: label ? label + ': ' + value : value });
      };
      for (let el of sheetFields()) {
        if (el.tagName === 'SELECT') {
          for (let opt of el.selectedOptions) {
            if (opt.value !== '' && !opt.disabled) add(el, opt.textContent.trim());
          }
        } else if (el.type === 'checkbox' || el.type === 'radio') {
          if (!el.checked) continue;
          let text = el.closest('label')?.textContent.trim() || el.value;
          add(el, text);
        } else if (el.value.trim() !== '') {
          add(el, el.value.trim());
        }
      }
      chipFields.set(root, elements);
      this.chips = chips;
    };
    let refresh = () => this.$nextTick(compute);
    for (let type of ['input', 'change', 'filter-changed', 'htmx:afterSettle']) {
      form.addEventListener(type, refresh);
    }
    compute();
  },
  remove(chip) {
    let el = (chipFields.get(this.$root) || [])[chip.id];
    if (!el) return;
    clearFilterField(el);
    submitFilters(el.closest('form'));
  },
});
Alpine.data("activeFilterChips", activeFilterChips);

// notificationRule powers the recipient picker of a notification rule form:
// chips for chosen users/groups/roles, a searchable list for the rest, and
// hidden inputs that keep the posted form fields unchanged.
let notificationRule = (cfg = {}) => ({
  initial: cfg.items || [],
  items: (cfg.items || []).map((i) => ({ ...i })),
  options: cfg.options || [],
  manage: cfg.manage !== false,
  q: "",
  open: false,
  hi: 0,
  dirty: false,
  people: [],
  peopleQuery: null,
  peopleHasMore: false,
  peopleLoading: false,
  peopleFailed: false,
  peopleRequest: 0,
  peopleTimer: null,
  get results() {
    const q = this.q.trim().toLowerCase();
    const taken = new Set(this.items.map((i) => i.kind + ":" + i.id));
    const free = (o) => !taken.has(o.kind + ":" + o.id);
    const audience = this.options.filter((o) => free(o) && (!q || o.name.toLowerCase().includes(q)));
    const people = this.peopleQuery === this.q.trim() ? this.people.filter(free) : [];
    return [...people, ...audience];
  },
  async fetchPeople(query, offset) {
    const request = ++this.peopleRequest;
    this.peopleLoading = true;
    this.peopleFailed = false;
    try {
      const params = new URLSearchParams({ q: query, offset: String(offset) });
      const response = await fetch(this.$root.dataset.recipientsUrl + "?" + params, { headers: { Accept: "application/json" } });
      if (!response.ok) throw new Error("recipients: " + response.status);
      const page = await response.json();
      if (request !== this.peopleRequest) return;
      this.people = offset ? [...this.people, ...page.items] : page.items;
      this.peopleQuery = query;
      this.peopleHasMore = page.has_more;
    } catch (error) {
      if (request !== this.peopleRequest) return;
      console.error(error);
      this.peopleFailed = true;
      if (!offset) {
        this.people = [];
        this.peopleQuery = null;
        this.peopleHasMore = false;
      }
    } finally {
      if (request === this.peopleRequest) this.peopleLoading = false;
    }
  },
  loadPeople() {
    const query = this.q.trim();
    if (query !== this.peopleQuery) this.fetchPeople(query, 0);
    else this.peopleLoading = false;
  },
  searchPeople() {
    clearTimeout(this.peopleTimer);
    this.peopleLoading = true;
    this.peopleTimer = setTimeout(() => this.loadPeople(), 250);
  },
  loadMorePeople() {
    if (!this.peopleLoading) this.fetchPeople(this.peopleQuery || "", this.people.length);
  },
  field(kind) {
    return { user: "user_ids", group: "group_ids", role: "role_ids" }[kind];
  },
  label(key) {
    return this.$root.dataset["label" + key.charAt(0).toUpperCase() + key.slice(1)] || "";
  },
  removeLabel(item) {
    return this.label("remove") + " " + item.name;
  },
  add(o) {
    this.items.push({ ...o });
    this.q = "";
    this.hi = 0;
    this.dirty = true;
    clearTimeout(this.peopleTimer);
    this.loadPeople();
    this.$nextTick(() => this.$refs.input && this.$refs.input.focus());
  },
  remove(i) {
    this.items.splice(i, 1);
    this.dirty = true;
  },
  removeGone() {
    this.items = this.items.filter((i) => !i.gone);
    this.dirty = true;
  },
  reset(form) {
    this.items = this.initial.map((i) => ({ ...i }));
    this.q = "";
    this.open = false;
    this.dirty = false;
    form.reset();
  },
  key(e) {
    const n = this.results.length;
    if (e.key === "ArrowDown") {
      e.preventDefault();
      this.open = true;
      this.hi = n ? (this.hi + 1) % n : 0;
    } else if (e.key === "ArrowUp") {
      e.preventDefault();
      this.hi = n ? (this.hi - 1 + n) % n : 0;
    } else if (e.key === "Enter") {
      if (this.open && n) {
        e.preventDefault();
        this.add(this.results[this.hi]);
      } else {
        e.preventDefault();
      }
    } else if (e.key === "Escape") {
      this.open = false;
    } else if (e.key === "Backspace" && !this.q && this.items.length) {
      this.remove(this.items.length - 1);
    }
  },
});
Alpine.data("notificationRule", notificationRule);

// tableKeyboardNav adds arrow-key row navigation + Enter-to-open for drawer
// rows. Attached to the TBODY (not the configurable container) to avoid x-data
// collision with tableConfig. It acts only when focus is on a [data-row-drawer]
// row, so drawerless tables and inputs are never affected.
let tableKeyboardNav = () => ({
  lastRow: null,
  init() {
    this._onDrawerClosed = (event) => {
      // Only react when the swap actually targeted the drawer, otherwise
      // unrelated table swaps (infinite-scroll, filter, search) would steal
      // focus back to the last clicked row.
      if (event?.detail?.target?.id !== 'view-drawer') return;
      const drawer = document.getElementById('view-drawer');
      const empty = !drawer || drawer.children.length === 0;
      if (empty && this.lastRow && this.lastRow.isConnected) {
        this.lastRow.focus();
      }
    };
    // Refocus the originating row when the drawer is cleared/closed.
    document.addEventListener('htmx:afterSwap', this._onDrawerClosed);
  },
  destroy() {
    document.removeEventListener('htmx:afterSwap', this._onDrawerClosed);
  },
  rows() {
    return Array.from(this.$el.querySelectorAll('[data-row-drawer]'));
  },
  onKey(e) {
    const active = document.activeElement;
    if (!active || !active.matches || !active.matches('[data-row-drawer]')) return;
    // Guard against the handler running more than once for the same keypress
    // (e.g. if htmx-alpine-init re-initialises the tbody and binds a second
    // @keydown listener). Both listeners share the event object, so a one-shot
    // flag keeps a single ArrowDown/ArrowUp to exactly one row of movement.
    if (e.__rowNavHandled) return;
    const rows = this.rows();
    const idx = rows.indexOf(active);
    if (idx === -1) return;
    if (e.key === 'ArrowDown' || e.key === 'ArrowUp' || e.key === 'Enter') {
      e.__rowNavHandled = true;
    }
    if (e.key === 'ArrowDown') {
      e.preventDefault();
      const next = rows[idx + 1];
      if (next) next.focus();
    } else if (e.key === 'ArrowUp') {
      e.preventDefault();
      const prev = rows[idx - 1];
      if (prev) prev.focus();
    } else if (e.key === 'Enter') {
      e.preventDefault();
      this.lastRow = active;
      active.click();
    }
  },
});

// filterBuilder powers components/scaffold/filterbuilder: a chip-based
// filter constructor. Chips are server-rendered; this factory only manages
// popover state, writes the hidden `f` inputs (pkg/filterq URL codec) and
// dispatches a bubbling `filter-changed` event so the enclosing HTMX form
// resubmits.
let filterBuilder = () => ({
  adding: false,
  editing: null, // chip index with an open edit popover
  draftField: null, // field key picked in the add popover (stage 2)
  fieldSearch: '',
  openAdd() {
    this.editing = null;
    this.draftField = null;
    this.fieldSearch = '';
    this.adding = !this.adding;
    if (this.adding) this.$nextTick(() => this.$refs.fieldSearchInput?.focus());
  },
  edit(i) {
    this.adding = false;
    this.draftField = null;
    this.editing = this.editing === i ? null : i;
  },
  closeAll() {
    this.adding = false;
    this.editing = null;
    this.draftField = null;
  },
  fieldMatches(el) {
    const q = this.fieldSearch.trim().toLowerCase();
    return !q || (el.dataset.fbLabel || '').toLowerCase().includes(q);
  },
  // groupMatches hides a whole field group (incl. its header) when the search
  // filters out every field in it, so no empty group heading lingers.
  groupMatches(el) {
    const q = this.fieldSearch.trim().toLowerCase();
    if (!q) return true;
    return Array.from(el.querySelectorAll('[data-fb-label]'))
      .some((n) => (n.dataset.fbLabel || '').toLowerCase().includes(q));
  },
  // Mirror of pkg/filterq EncodeCondition. Encode-only on purpose: decoding
  // lives exclusively in Go, the server re-render is the source of truth.
  encode({ field, op, values }) {
    const esc = (v) => String(v).replaceAll('%', '%25').replaceAll(',', '%2C');
    return field + ':' + op + ':' + values.map(esc).join(',');
  },
  // onClear removes the edited condition ("all time" of a date field).
  onClear(detail) {
    if (detail && detail.chip >= 0) this.remove(detail.chip);
    else this.closeAll();
  },
  applyFlag(field) {
    this.onApply({ field, op: 'is', values: ['true'], chip: -1 });
  },
  onApply(detail) {
    if (!detail || !detail.values) return;
    // "is empty" carries no values; every other operator needs at least one.
    if (!detail.values.length && detail.op !== 'empty') return;
    const enc = this.encode(detail);
    if (detail.chip >= 0) {
      const input = this.$root.querySelector(`input[name="f"][data-fb-chip="${detail.chip}"]`);
      if (input) input.value = enc;
    } else {
      // Only "is" / "is not" conditions of one field merge on the server; for
      // any other operator a second one is dropped, so replace the first.
      const prefix = detail.field + ':' + detail.op + ':';
      const same = detail.op === 'is' || detail.op === 'isnot' ? null
        : Array.from(this.$root.querySelectorAll('input[name="f"]')).find((i) => i.value.startsWith(prefix));
      const input = same || document.createElement('input');
      input.value = enc;
      if (!same) {
        input.type = 'hidden';
        input.name = 'f';
        this.$root.appendChild(input);
      }
    }
    this.closeAll();
    this.submit();
  },
  remove(i) {
    // Capture nodes before deferring: Alpine magics ($root) are unavailable
    // inside the $nextTick callback, and removing the wrapper (which contains
    // the clicked button) synchronously would trip Alpine on the orphaned
    // node and abort before the submit.
    const root = this.$root;
    const input = root.querySelector(`input[name="f"][data-fb-chip="${i}"]`);
    const wrapper = input?.closest('[data-fb-chip-wrapper]');
    this.closeAll();
    this.$nextTick(() => {
      wrapper?.remove();
      root.dispatchEvent(new CustomEvent('filter-changed', { bubbles: true }));
    });
  },
  clearAll() {
    const root = this.$root;
    this.closeAll();
    this.$nextTick(() => {
      root.querySelectorAll('[data-fb-chip-wrapper]').forEach((el) => el.remove());
      root.querySelectorAll('input[name="f"]').forEach((el) => el.remove());
      root.dispatchEvent(new CustomEvent('filter-changed', { bubbles: true }));
    });
  },
  submit() {
    this.$root.dispatchEvent(new CustomEvent('filter-changed', { bubbles: true }));
  },
});

// Back to a page with filter chips. The builder edits the chips in the page
// (clear all, remove, apply) before its request, and htmx stores its history
// snapshot after that: a restored snapshot showed the old URL's rows without
// its chips. Chips and rows are built by the server from the URL, so a page
// with a builder restored from history — cache hit or miss — is reloaded.
if (typeof document !== 'undefined') {
  document.addEventListener('htmx:historyRestore', () => {
    if (document.querySelector('[x-data="filterBuilder"]')) window.location.reload();
  });
}

// fbPanel is the polymorphic operator+value editor inside filterBuilder
// popovers. It collects values from its nameless embedded controls and hands
// them up to filterBuilder via the `fb-apply` event.
let fbPanel = (cfg = {}) => ({
  op: cfg.op,
  // Current value of a flag chip ("true" / "false"); its editor presses it.
  value: cfg.value || '',
  applyBool(v) {
    this.value = v;
    // Keep the chip's operator: a field that allows only "is not" stores
    // "Yes" as "is not false".
    const op = this.op === 'isnot' ? 'isnot' : 'is';
    const stored = op === 'isnot' ? (v === 'true' ? 'false' : 'true') : v;
    this.$dispatch('fb-apply', { field: cfg.field, op, values: [stored], chip: cfg.chip });
  },
  apply() {
    // Enter on a Yes / No button: the panel's keydown handler stops the
    // button's own click, so apply the focused value here.
    if (cfg.type === 'bool') {
      const focused = this.$root.ownerDocument?.activeElement;
      const v = focused && focused.dataset ? focused.dataset.fbBool : '';
      if (v === 'true' || v === 'false') this.applyBool(v);
      return;
    }
    if (this.op === 'empty') {
      this.$dispatch('fb-apply', { field: cfg.field, op: 'empty', values: [], chip: cfg.chip });
      return;
    }
    const values = this.collect();
    if (!values.length) return;
    this.$dispatch('fb-apply', { field: cfg.field, op: this.op, values, chip: cfg.chip });
  },
  variantEl() {
    const variant = this.op === 'between' ? 'range' : 'single';
    return this.$root.querySelector(`[data-fb-variant="${variant}"]`);
  },
  collect() {
    switch (cfg.type) {
      case 'reference': {
        const checkboxes = this.$root.querySelectorAll('input[type="checkbox"][data-fb-value]');
        if (checkboxes.length) {
          return Array.from(checkboxes).filter((c) => c.checked).map((c) => c.value);
        }
        // The value select: multi-select for most fields, a plain select for
        // single-value fields; never the operator select (data-fb-op).
        const select = this.$root.querySelector('select:not([data-fb-op])');
        return Array.from(select?.selectedOptions ?? [])
          .map((o) => o.value)
          .filter((v) => v && !v.startsWith('__group:'));
      }
      case 'number': {
        const inputs = this.variantEl()?.querySelectorAll('input[data-fb-value]') ?? [];
        return Array.from(inputs).map((i) => i.value.trim()).filter(Boolean);
      }
    }
    return [];
  },
});

// fbDatePanel is the date editor of filterBuilder: ready periods, editable
// dates and a calendar. Dates are "YYYY-MM-DD" strings and all arithmetic is
// in UTC, so the browser's zone never moves a day; "today" and the dates of a
// relative period come from the server.
let fbDatePanel = (cfg = {}) => ({
  op: cfg.op,
  preset: cfg.preset || '',
  from: cfg.from || '',
  to: cfg.to || '',
  today: cfg.today,
  text: { from: '', to: '' },
  invalid: { from: false, to: false },
  dirty: false, // something was typed or the operator changed: offer "Apply"
  hover: '',
  month: '', // "YYYY-MM" on screen
  focused: '', // day the keyboard stands on
  // The calendar is drawn only in an open window: htmx keeps a history
  // snapshot of the page, and Alpine cannot revive x-for copies found in it.
  shown: false,
  init() {
    this.reset();
    // Every opening starts from the applied condition and stays on screen.
    const opened = () => (cfg.chip >= 0 ? this.editing === cfg.chip : this.draftField === cfg.field);
    this.$watch(cfg.chip >= 0 ? 'editing' : 'draftField', () => {
      this.shown = opened();
      if (!this.shown) {
        // The "add filter" window is shared by every field: give it back.
        const shared = cfg.chip < 0 && this.$root.closest('[data-fb-popover]');
        if (shared) shared.style.marginLeft = '';
        return;
      }
      this.reset();
      this.$nextTick(() => requestAnimationFrame(() => this.place()));
    });
  },
  reset() {
    this.op = cfg.op;
    this.preset = cfg.preset || '';
    this.from = cfg.from || '';
    this.to = cfg.to || '';
    this.invalid = { from: false, to: false };
    this.dirty = false;
    this.hover = '';
    this.focused = '';
    this.sync();
    const current = this.from && this.to && this.from <= this.today && this.today <= this.to;
    this.month = (current || !this.from ? this.today : this.from).slice(0, 7);
  },
  // place keeps the wide window inside the screen and shows the chosen period
  // in the scrolled list of a phone.
  place() {
    const popover = this.$root.closest('[data-fb-popover]');
    const builder = this.$root.closest('[x-data="filterBuilder"]');
    if (!popover || !builder) return;
    popover.style.marginLeft = '';
    const rect = popover.getBoundingClientRect();
    const over = rect.right - (document.documentElement.clientWidth - 8);
    const room = Math.max(0, rect.left - builder.getBoundingClientRect().left);
    if (over > 0) popover.style.marginLeft = -Math.min(over, room) + 'px';
    const list = this.$root.querySelector('[data-fb-presets]');
    const chosen = list?.querySelector('[aria-pressed="true"]');
    if (chosen) list.scrollTop = chosen.offsetTop - list.offsetTop - list.clientHeight / 2;
  },
  get isRange() {
    return this.op === 'between';
  },
  // active is the highlighted ready period; periods are ranges, so another
  // operator highlights none.
  get active() {
    return this.isRange ? this.preset : '';
  },
  get canApply() {
    // A new "is empty" filter has nothing to edit first.
    if (this.op === 'empty') return this.dirty || !(cfg.chip >= 0);
    return this.dirty && (!!this.from && (!this.isRange || !!this.to));
  },

  // Calendar.
  date(iso) {
    return new Date(iso + 'T00:00:00Z');
  },
  iso(date) {
    return date.toISOString().slice(0, 10);
  },
  addDays(iso, n) {
    const date = this.date(iso);
    date.setUTCDate(date.getUTCDate() + n);
    return this.iso(date);
  },
  label(iso, options) {
    return new Intl.DateTimeFormat(cfg.locale, { ...options, timeZone: 'UTC' }).format(this.date(iso));
  },
  get monthLabel() {
    const month = this.label(this.month + '-01', { month: 'long' });
    return month.charAt(0).toLocaleUpperCase(cfg.locale) + month.slice(1) + ' ' + this.month.slice(0, 4);
  },
  get weekdays() {
    if (!this.shown) return [];
    // 2024-01-01 is a Monday: weeks start on Monday, like the week periods.
    return Array.from({ length: 7 }, (_, i) => this.label(this.addDays('2024-01-01', i), { weekday: 'short' }));
  },
  get todayLabel() {
    return this.label(this.today, { day: 'numeric', month: 'long' });
  },
  longDate(iso) {
    return this.label(iso, { day: 'numeric', month: 'long', year: 'numeric' });
  },
  get days() {
    if (!this.shown) return [];
    const first = this.month + '-01';
    const days = [];
    for (let iso = first; iso.slice(0, 7) === this.month; iso = this.addDays(iso, 1)) {
      days.push({ iso, number: days.length + 1, column: iso === first ? ((this.date(iso).getUTCDay() + 6) % 7) + 1 : 0 });
    }
    return days;
  },
  shiftMonth(n) {
    const date = this.date(this.month + '-01');
    date.setUTCMonth(date.getUTCMonth() + n);
    this.month = this.iso(date).slice(0, 7);
    this.focused = '';
  },
  // bounds is the highlighted span: the chosen range, or while its second day
  // is being picked, the span up to the day under the pointer.
  get bounds() {
    if (!this.isRange || !this.from) return [this.from, this.from];
    const end = this.to || this.hover || this.from;
    return this.from <= end ? [this.from, end] : [end, this.from];
  },
  isEdge(iso) {
    return !!iso && this.bounds.includes(iso);
  },
  isInside(iso) {
    const [start, end] = this.bounds;
    return !!start && start < iso && iso < end;
  },
  get focusable() {
    const inMonth = (iso) => !!iso && iso.slice(0, 7) === this.month;
    return [this.focused, this.from, this.today].find(inMonth) || this.month + '-01';
  },
  moveFocus(event) {
    const step = { ArrowLeft: -1, ArrowRight: 1, ArrowUp: -7, ArrowDown: 7 }[event.key];
    const day = event.target?.dataset?.fbDay;
    if (!step || !day) return;
    event.preventDefault();
    const next = this.addDays(day, step);
    this.month = next.slice(0, 7);
    this.focused = next;
    const root = this.$root;
    this.$nextTick(() => root.querySelector(`[data-fb-day="${next}"]`)?.focus());
  },
  pick(iso) {
    this.preset = '';
    this.invalid = { from: false, to: false };
    if (this.isRange && (!this.from || this.to)) {
      this.from = iso;
      this.to = '';
      this.hover = '';
      this.sync();
      return;
    }
    if (this.isRange) this.to = iso;
    else this.from = iso;
    this.apply();
  },

  // Typed dates.
  format(iso) {
    if (!iso) return '';
    const [y, m, d] = iso.split('-');
    return cfg.pattern.replace('yyyy', y).replace('mm', m).replace('dd', d);
  },
  // parse reads the locale's format (with any separator or none) and ISO.
  parse(text) {
    const value = text.trim();
    const dayFirst = cfg.pattern.startsWith('dd');
    const iso = value.match(/^(\d{4})[-./](\d{1,2})[-./](\d{1,2})$/)
      || (!dayFirst && value.match(/^(\d{4})(\d{2})(\d{2})$/));
    const local = dayFirst && (value.match(/^(\d{1,2})[-./ ](\d{1,2})[-./ ](\d{4})$/)
      || value.match(/^(\d{2})(\d{2})(\d{4})$/));
    const parts = iso ? [iso[1], iso[2], iso[3]] : local ? [local[3], local[2], local[1]] : null;
    if (!parts) return '';
    const result = parts[0] + '-' + parts[1].padStart(2, '0') + '-' + parts[2].padStart(2, '0');
    const date = this.date(result);
    // February 30 rolls over to March: not a date.
    return !Number.isNaN(date.getTime()) && this.iso(date) === result ? result : '';
  },
  sync() {
    this.text = { from: this.format(this.from), to: this.format(this.to) };
  },
  typed(bound) {
    this.preset = '';
    this.dirty = true;
    this.invalid[bound] = false;
    this[bound] = this.parse(this.text[bound]);
    if (this[bound]) this.month = this[bound].slice(0, 7);
  },
  settle(bound) {
    this.invalid[bound] = !!this.text[bound].trim() && !this[bound];
    if (this[bound]) this.text[bound] = this.format(this[bound]);
  },

  // Result.
  apply() {
    let values = [];
    if (this.op !== 'empty') {
      this.invalid = { from: !this.from, to: this.isRange && !this.to };
      if (this.invalid.from || this.invalid.to) return;
      // Enter on an untouched relative period keeps it relative.
      if (this.active) values = ['preset:' + this.preset];
      else if (this.isRange) values = [this.from, this.to].sort();
      else values = [this.from];
    }
    this.$dispatch('fb-apply', { field: cfg.field, op: this.op, values, chip: cfg.chip });
  },
  applyPreset(token) {
    this.op = 'between';
    this.preset = token;
    this.$dispatch('fb-apply', { field: cfg.field, op: 'between', values: ['preset:' + token], chip: cfg.chip });
  },
  clear() {
    this.$dispatch('fb-clear', { chip: cfg.chip });
  },
});

// searchField backs the clearable search input of a table toolbar.
let searchField = (value = '') => ({ searchVal: value });

// actionMenu is a button with a list of actions (scaffold/table ActionMenu).
// The list is fixed to the viewport, so a panel with overflow-hidden does not
// clip it.
let actionMenu = () => ({
  open: false,
  left: 0,
  top: 0,
  maxHeight: 320,
  items() {
    return Array.from(this.$refs.menu.querySelectorAll('a[href], button:not([disabled])'));
  },
  toggle() {
    if (this.open) this.close();
    else this.show();
  },
  show(focus) {
    this.open = true;
    this.$nextTick(() => {
      this.place();
      if (focus) this.items().at(focus === 'last' ? -1 : 0)?.focus();
    });
  },
  close(restoreFocus = false) {
    if (!this.open) return;
    this.open = false;
    if (restoreFocus) this.$refs.trigger.focus();
  },
  place() {
    const gutter = 8;
    const gap = 4;
    const viewport = document.documentElement;
    const anchor = this.$refs.trigger.getBoundingClientRect();
    const menu = this.$refs.menu;
    // Right edges meet; on a phone, where that leaves the screen, left edges do.
    const left = anchor.right - menu.offsetWidth;
    const rightmost = viewport.clientWidth - gutter - menu.offsetWidth;
    this.left = Math.max(gutter, Math.min(left < gutter ? anchor.left : left, rightmost));
    const below = viewport.clientHeight - anchor.bottom - gap - gutter;
    const above = anchor.top - gap - gutter;
    const openAbove = below < 160 && above > below;
    this.maxHeight = Math.max(96, openAbove ? above : below);
    this.top = openAbove
      ? Math.max(gutter, anchor.top - gap - Math.min(menu.scrollHeight, this.maxHeight))
      : anchor.bottom + gap;
  },
  onKey(event) {
    if (!this.open) {
      if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
        event.preventDefault();
        this.show(event.key === 'ArrowUp' ? 'last' : 'first');
      }
      return;
    }
    if (event.key === 'Escape') {
      event.preventDefault();
      event.stopPropagation();
      this.close(true);
      return;
    }
    if (event.key === 'Tab') {
      this.close();
      return;
    }
    const items = this.items();
    if (items.length === 0) return;
    const current = items.indexOf(document.activeElement);
    const next = {
      ArrowDown: current < 0 ? 0 : (current + 1) % items.length,
      ArrowUp: current <= 0 ? items.length - 1 : current - 1,
      Home: 0,
      End: items.length - 1,
    }[event.key];
    if (next === undefined) return;
    event.preventDefault();
    items[next].focus();
  },
});

// The remembered choice of an export window. The solid-ui ExportDialog reads
// and writes the same keys and shape.
const exportChoice = {
  key: (cfg) => `iota-export-${cfg.user || 'anonymous'}-${cfg.id}`,
  load(cfg) {
    const defaults = cfg.columns.filter((column) => column.selected).map((column) => column.key);
    const choice = { format: cfg.formats[0] || '', columns: defaults };
    try {
      const saved = JSON.parse(window.localStorage.getItem(this.key(cfg)));
      if (!saved) return choice;
      if (cfg.formats.includes(saved.format)) choice.format = saved.format;
      if (Array.isArray(saved.columns) && Array.isArray(saved.known)) {
        // A column added to the register after the choice was saved keeps its default.
        choice.columns = cfg.columns
          .filter(({ key, selected }) => (saved.known.includes(key) ? saved.columns.includes(key) : selected))
          .map((column) => column.key);
      }
    } catch (e) {
      console.warn('Failed to read the saved export choice:', e);
    }
    return choice;
  },
  save(cfg, choice) {
    try {
      window.localStorage.setItem(this.key(cfg), JSON.stringify({
        format: choice.format,
        columns: choice.columns,
        known: cfg.columns.map((column) => column.key),
      }));
    } catch (e) {
      console.warn('Failed to save the export choice:', e);
    }
  },
};

// exportDialog drives components/export Dialog on top of the shared dialog.
let exportDialog = (cfg) => ({
  ...dialog(false),
  view: 'export',
  format: '',
  selected: [],
  busy: false,
  error: null,
  count: null,
  countFailed: false,
  jobsLoading: false,
  jobsFailed: false,
  countRequest: null,
  jobsRequest: null,
  init() {
    Object.assign(this, this.choice());
  },
  choice() {
    const { format, columns } = exportChoice.load(cfg);
    return { format, selected: columns };
  },
  show() {
    if (!this.busy) Object.assign(this, this.choice(), { error: null });
    this.view = 'export';
    this.open = true;
    this.loadCount();
  },
  hide() {
    this.open = false;
  },
  selectAll() {
    this.selected = cfg.columns.map((column) => column.key);
  },
  canSubmit() {
    return !this.busy && this.format !== '' && this.count !== 0 && (cfg.columns.length === 0 || this.selected.length > 0);
  },
  submitOnEnter(event) {
    if (!event.target.matches('input')) return;
    event.preventDefault();
    this.submit();
  },
  countText() {
    return this.count === null ? '' : new Intl.NumberFormat(document.documentElement.lang || undefined).format(this.count);
  },
  // The filters the register shows now: the query of the page overlaid with
  // the filter form, the sort of the table, and no paging.
  filters() {
    const form = cfg.formId ? document.getElementById(cfg.formId) : this.$root.closest('form');
    if (cfg.formId && !(form instanceof HTMLFormElement)) {
      // Exporting by the URL alone could give more rows than the user sees.
      throw new Error(`export dialog: "${cfg.formId}" is not a form`);
    }
    const params = new URLSearchParams(window.location.search);
    if (form) {
      const fields = new URLSearchParams(new FormData(form));
      // The form decides about its own filters, the cleared ones too: with
      // WithoutPushURL the address may still carry them.
      const names = [...fields.keys(), ...Array.from(form.elements, (element) => element.name).filter(Boolean)];
      if (names.includes('fb')) names.push('f'); // the chips of filterbuilder.Builder
      names.forEach((key) => params.delete(key));
      fields.forEach((value, key) => params.append(key, value));
      const table = form.querySelector('[data-table-sort]');
      if (table && form.matches('[data-register]')) applyTableSort(table, params);
    }
    ['page', 'limit', 'per_page'].forEach((key) => params.delete(key));
    return params;
  },
  withQuery(url, params) {
    const target = new URL(url, window.location.href);
    new Set(params.keys()).forEach((key) => target.searchParams.delete(key));
    params.forEach((value, key) => target.searchParams.append(key, value));
    return target.href;
  },
  async loadCount() {
    if (!cfg.countUrl) return;
    this.countRequest?.abort();
    const request = new AbortController();
    this.countRequest = request;
    this.count = null;
    this.countFailed = false;
    try {
      const response = await fetch(this.withQuery(cfg.countUrl, this.filters()), {
        credentials: 'same-origin',
        headers: { Accept: 'application/json' },
        signal: request.signal,
      });
      if (!response.ok) throw new Error(`row count failed: ${response.status}`);
      const { count } = await response.json();
      if (typeof count !== 'number') throw new Error('row count is not a number');
      if (this.countRequest === request) this.count = count;
    } catch (e) {
      if (request.signal.aborted) return;
      console.error('export dialog:', e);
      this.countFailed = true;
    }
  },
  async submit() {
    if (!this.canSubmit()) return;
    const columns = cfg.columns.map((column) => column.key).filter((key) => this.selected.includes(key));
    exportChoice.save(cfg, { format: this.format, columns });
    this.error = null;
    this.busy = true;
    // The user may pick another format while the file is being prepared.
    const format = this.format;
    try {
      const params = this.filters();
      params.set('format', format);
      if (cfg.columns.length > 0) {
        params.set('ExportColumnsMode', 'selected');
        params.delete('ExportColumns');
        columns.forEach((key) => params.append('ExportColumns', key));
      }
      const url = this.withQuery(cfg.url, params);
      if (cfg.background) await this.queue(url);
      else await this.download(url, format);
      this.hide();
    } catch (e) {
      console.error('export dialog:', e);
      this.error = e.userMessage || '';
      // Closed while the file was being prepared: the error needs the window.
      this.view = 'export';
      this.open = true;
    } finally {
      this.busy = false;
    }
  },
  async request(url, options) {
    const response = await fetch(url, { credentials: 'same-origin', ...options });
    if (!response.ok) {
      const error = new Error(`export request failed: ${response.status}`);
      const type = response.headers.get('content-type') || '';
      const text = type.startsWith('text/plain') ? (await response.text()).trim() : '';
      if (text.length <= 300) error.userMessage = text;
      throw error;
    }
    return response;
  },
  async queue(url) {
    const response = await this.request(url, {
      method: 'POST',
      headers: { Accept: 'text/html', 'HX-Request': 'true' },
    });
    // An expired session answers with the sign-in page after a redirect.
    if (response.redirected) throw new Error('export request was redirected');
    this.insert(this.$refs.stack, await response.text(), 'afterbegin');
  },
  async download(url, format) {
    const response = await this.request(url);
    if ((response.headers.get('content-type') || '').startsWith('text/html')) {
      throw new Error('export answered with a page instead of a file');
    }
    const blob = await response.blob();
    const link = document.createElement('a');
    link.href = URL.createObjectURL(blob);
    link.download = exportFileName(response.headers.get('content-disposition'))
      || `export.${format === 'excel' ? 'xlsx' : format}`;
    document.body.appendChild(link);
    link.click();
    link.remove();
    setTimeout(() => URL.revokeObjectURL(link.href), 1000);
  },
  showJobs() {
    this.view = 'jobs';
    this.loadJobs();
  },
  async loadJobs() {
    this.jobsRequest?.abort();
    const request = new AbortController();
    this.jobsRequest = request;
    this.jobsLoading = true;
    this.jobsFailed = false;
    try {
      const response = await this.request(cfg.jobsUrl, {
        headers: { Accept: 'text/html', 'HX-Request': 'true' },
        signal: request.signal,
      });
      if (response.redirected) throw new Error('export list was redirected');
      const html = await response.text();
      this.$refs.jobs.replaceChildren();
      this.insert(this.$refs.jobs, html, 'beforeend');
    } catch (e) {
      if (request.signal.aborted) return;
      console.error('export dialog:', e);
      this.jobsFailed = true;
    } finally {
      if (this.jobsRequest === request) this.jobsLoading = false;
    }
  },
  insert(container, html, position) {
    container.insertAdjacentHTML(position, html);
    window.htmx.process(container);
  },
  destroy() {
    this.countRequest?.abort();
    this.jobsRequest?.abort();
  },
});

// exportFileName reads the name from Content-Disposition, RFC 5987 form first.
function exportFileName(disposition) {
  if (!disposition) return '';
  const encoded = disposition.match(/filename\*=(?:UTF-8|utf-8)''([^;]+)/);
  const plain = disposition.match(/filename="([^"]*)"/) || disposition.match(/filename=([^;]+)/);
  const name = ((encoded || plain || [])[1] || '').trim();
  if (!encoded) return name;
  try {
    return decodeURIComponent(name);
  } catch {
    return name;
  }
}

function applyTableSort(table, params) {
  const { tableSort, tableOrder } = table.dataset;
  params.delete('sort');
  params.delete('order');
  if (!tableSort) return;
  params.set('sort', tableSort);
  params.set('order', tableOrder);
}

// A register keeps the sort of its table when the search or the filters
// change: the form has no field for it.
document.addEventListener("htmx:configRequest", (event) => {
  const form = event.detail.elt;
  if (!form.matches?.("form[data-register]")) return;
  const table = form.querySelector("[data-table-sort]");
  if (table) applyTableSort(table, event.detail.parameters);
});

// New content of a register has a new scroll container. The columns stay where
// they were; so do the rows when the content is only refreshed (a host event
// after a save). Another search, filter or sort starts from the first row.
const registerScroll = new WeakMap();
const registerScroller = (form) => form.querySelector("[data-register-body] .table-scroll-wrap > [x-ref='sc']");
const registerQueryEvents = new Set(["input", "change", "filter-changed", "dateRangeChange", "date-range-selected", "submit"]);

document.addEventListener("htmx:beforeSwap", (event) => {
  const { target, xhr, requestConfig } = event.detail;
  const form = target?.closest?.("form[data-register]");
  const scroller = form && registerScroller(form);
  if (!scroller || !target.contains(scroller)) return;
  const newQuery = target.id === "sortable-table-container"
    || registerQueryEvents.has(requestConfig?.triggeringEvent?.type);
  registerScroll.set(xhr, { form, left: scroller.scrollLeft, top: newQuery ? 0 : scroller.scrollTop });
});

document.addEventListener("htmx:afterSettle", (event) => {
  const { xhr } = event.detail;
  const kept = xhr && registerScroll.get(xhr);
  if (!kept) return;
  registerScroll.delete(xhr);
  const scroller = registerScroller(kept.form);
  if (scroller) scroller.scrollTo({ left: kept.left, top: kept.top, behavior: "instant" });
});

// Infinite scroll: a failed request for the next rows shows the error row with
// a retry (scaffold/table InfiniteScrollSpinner) and keeps the loaded rows.
const infiniteScrollError = (row) =>
  row && row.matches && row.matches("tr[data-infinite-next]")
    ? row.parentElement?.querySelector("[data-infinite-error]") || null
    : null;

document.addEventListener("htmx:beforeRequest", (event) => {
  infiniteScrollError(event.detail.elt)?.removeAttribute("data-visible");
});

document.addEventListener("htmx:afterRequest", (event) => {
  if (event.detail.successful) return;
  infiniteScrollError(event.detail.elt)?.setAttribute("data-visible", "");
});

document.addEventListener("click", (event) => {
  const retry = event.target.closest?.("[data-infinite-retry]");
  if (!retry) return;
  const rows = retry.closest("tbody").querySelectorAll("tr[data-infinite-next]");
  const last = rows[rows.length - 1];
  if (last) window.htmx.trigger(last, "infinite-retry");
});

// Global HTMX failure feedback. htmx drops 4xx/5xx and network failures
// silently, so a failed save looked like a dead button. Opt a request out with
// `data-htmx-error-toast="off"` on the element or any ancestor, or call
// preventDefault() on the event from an earlier listener.
const htmxErrorToast = (() => {
  let lastKey = "";
  let lastAt = 0;

  const container = () => document.querySelector("[data-toast-container]");
  const text = (name, fallback) => container()?.dataset[name] || fallback;

  const plainMessage = (xhr) => {
    const body = (xhr && xhr.responseText || "").trim();
    if (!body || body.startsWith("<")) return "";
    const type = (xhr.getResponseHeader("Content-Type") || "").toLowerCase();
    if (type.includes("json")) {
      try {
        const data = JSON.parse(body);
        // {"message"}, {"error": "..."} or {"error": {"code", "message"}}.
        const nested = data && data.error && typeof data.error === "object" ? data.error.message : "";
        const value = data && (data.message || nested || data.error || data.detail);
        return typeof value === "string" ? value.slice(0, 300) : "";
      } catch {
        return "";
      }
    }
    return body.length <= 300 ? body : "";
  };

  const isRead = (event) => {
    const verb = event.detail?.requestConfig?.verb;
    return !verb || verb.toLowerCase() === "get";
  };

  // "off" covers background reads only: a container can hold both a polling
  // GET and write forms, and a failed write must always be reported.
  // "banner" is a screen whose own banner (with Retry) reports a lost
  // connection and an unavailable server (network errors, timeouts, 5xx),
  // reads and writes, so a toast would only repeat it; any other failure
  // (a 4xx such as 403 HUMAN_REQUIRED) the banner does not show keeps the
  // toast.
  const optedOut = (event, bannerHandles) => {
    const elt = event.detail && (event.detail.elt || event.target);
    if (!elt || !elt.closest) return false;
    // The error row of the infinite scroll reports it in place.
    if (infiniteScrollError(elt)) return true;
    if (bannerHandles && elt.closest('[data-htmx-error-toast="banner"]')) return true;
    return isRead(event) && !!elt.closest('[data-htmx-error-toast="off"]');
  };

  const notify = (title, message) => {
    const key = title + "\u0000" + message;
    const now = Date.now();
    if (key === lastKey && now - lastAt < 1500) return;
    lastKey = key;
    lastAt = now;
    window.dispatchEvent(
      new CustomEvent("notify", { detail: { variant: "error", title, message } })
    );
  };

  return {
    saveFailed: (message) => notify(text("errorSaveFailed", "Could not save changes"), message),
    responseError(event) {
      const status = event.detail && event.detail.xhr ? event.detail.xhr.status : 0;
      if (event.defaultPrevented || optedOut(event, status >= 500)) return;
      const title = isRead(event)
        ? text("errorLoadFailed", "Could not load data")
        : text("errorSaveFailed", "Could not save changes");
      // The SDK 403 answer is a page; its reason is worth repeating.
      const reason = plainMessage(event.detail.xhr) || (status === 403 ? text("errorForbidden", "") : "");
      notify(title, reason);
    },
    sendError(event) {
      if (event.defaultPrevented || optedOut(event, true)) return;
      notify(
        text("errorNetwork", "No connection to the server"),
        text("errorNetworkHint", "Check your connection and try again.")
      );
    },
  };
})();

document.addEventListener("htmx:responseError", htmxErrorToast.responseError);
document.addEventListener("htmx:sendError", htmxErrorToast.sendError);
document.addEventListener("htmx:timeout", htmxErrorToast.sendError);

// A modal <dialog> is in the top layer and makes the rest of the page inert, so
// a toast outside it is covered and cannot be clicked. While a modal is open the
// toast region lives inside it, as a popover above its content, and it returns
// to its own place when the modal closes or is removed.
const toastRegionPlacement = (() => {
  let home = null;
  // The browser's own popover styles the region classes do not set.
  const popoverReset = { left: "auto", background: "none", color: "inherit", overflow: "visible" };

  const region = () => document.querySelector("[data-toast-container]");

  const topModal = () => {
    const modals = [...document.querySelectorAll("dialog:modal")];
    const focused = document.activeElement && document.activeElement.closest("dialog:modal");
    return focused || modals[modals.length - 1] || null;
  };

  const place = (host) => {
    const el = region();
    if (!el || !el.showPopover) return;
    if (!host) {
      if (!home) return;
      if (el.matches(":popover-open")) el.hidePopover();
      el.removeAttribute("popover");
      Object.keys(popoverReset).forEach((name) => { el.style[name] = ""; });
      home.append(el);
      home = null;
      return;
    }
    home ||= el.parentElement;
    if (el.parentElement !== host) {
      if (el.matches(":popover-open")) el.hidePopover();
      host.append(el);
    }
    el.setAttribute("popover", "manual");
    Object.assign(el.style, popoverReset);
    if (!el.matches(":popover-open")) el.showPopover();
  };

  return {
    update: () => place(topModal()),
    // The element is about to be removed with the region inside it.
    leaving: (removed) => {
      const el = region();
      if (home && el && removed !== el && removed.contains(el)) place(null);
    },
  };
})();

window.addEventListener("notify", toastRegionPlacement.update);
// A modal opened over a visible toast, and one closed under it.
document.addEventListener("toggle", (event) => {
  if (event.target.nodeName === "DIALOG") toastRegionPlacement.update();
}, true);
document.addEventListener("close", (event) => {
  if (event.target.nodeName === "DIALOG") toastRegionPlacement.update();
}, true);
document.addEventListener("htmx:beforeCleanupElement", (event) => {
  toastRegionPlacement.leaving(event.target);
});

// The SDK 403 screen (X-Iota-Access-Denied: page | fragment) replaces what a
// GET (boosted navigation or a region) targeted, so the user sees the reason
// and the access request instead of an error toast. A denied mutation, boosted
// forms included, keeps the page and the toast.
document.addEventListener("htmx:beforeSwap", (event) => {
  const detail = event.detail || {};
  const xhr = detail.xhr;
  if (!xhr || xhr.status !== 403) return;
  const kind = xhr.getResponseHeader("X-Iota-Access-Denied");
  const verb = detail.requestConfig && detail.requestConfig.verb;
  if ((kind !== "page" && kind !== "fragment") || verb !== "get") return;
  detail.shouldSwap = true;
  detail.isError = false;
});

// History restore of a page htmx did not snapshot (the access request page
// opts out) refetches it; htmx drops a 403 answer there without beforeSwap,
// leaving the previous page under the restored URL. A full load of that URL
// renders the SDK 403 screen it answered.
document.addEventListener("htmx:historyCacheMissLoadError", (event) => {
  const xhr = event.detail && event.detail.xhr;
  if (!xhr || xhr.status !== 403) return;
  const kind = xhr.getResponseHeader("X-Iota-Access-Denied");
  if (kind !== "page" && kind !== "fragment") return;
  window.location.reload();
});

// After a submission (HX-Trigger-After-Settle iota:access-request-changed with
// the Target key) the other request controls of the same Target refresh.
document.addEventListener("iota:access-request-changed", (event) => {
  const key = event.detail && event.detail.key;
  document.querySelectorAll("[data-access-request]").forEach((control) => {
    if (!key || control.dataset.accessRequest === key) {
      htmx.trigger(control, "iota:access-request-refresh");
    }
  });
});

// Refresh only the regions a host names. A response sends
// `HX-Trigger: {"iota:refresh": {"targets": ["#orders-table"]}}` (see
// htmx.RefreshTargets); each matching element re-runs its own request when it
// listens for the event (delivered to that element only, without bubbling), e.g. `hx-get="/orders" hx-trigger="iota:refresh"`.
document.addEventListener("iota:refresh", (event) => {
  const targets = event.detail && event.detail.targets;
  if (!Array.isArray(targets)) return;
  targets.forEach((selector) => {
    document.querySelectorAll(selector).forEach((el) => {
      // Non-bubbling: only the matched region reloads, never an enclosing
      // region that also listens for the event.
      el.dispatchEvent(new CustomEvent("iota:refresh", { bubbles: false }));
    });
  });
});

Alpine.data("dateTimeFormat", dateTimeFormat)
Alpine.data("relativeformat", relativeFormat);
Alpine.data("passwordVisibility", passwordVisibility);
Alpine.data("dialog", dialog);
Alpine.data("combobox", combobox);
Alpine.data("filtersDropdown", filtersDropdown);
Alpine.data("checkboxes", checkboxes);
Alpine.data("spotlight", spotlight);
Alpine.data("dateFns", dateFns);
Alpine.data("datePicker", datePicker);
Alpine.data("navTabs", navTabs);
Alpine.store("sidebarCollapsedMenus", sidebarCollapsedMenus());
Alpine.data("sidebarShell", sidebarShell);
Alpine.data("sidebarNavigation", sidebarNavigation);
Alpine.data("disableFormElementsWhen", disableFormElementsWhen);
Alpine.data("editableTableRows", editableTableRows);
Alpine.data("kanban", kanban);
Alpine.data("moneyInput", moneyInput);
Alpine.data("dateRangeButtons", dateRangeButtons);
Alpine.data("createPermissionFormData", createPermissionFormData);
Alpine.data("createPermissionSetData", createPermissionSetData);
Alpine.data("createPermissionLevelData", createPermissionLevelData);
Alpine.data("fillerRows", fillerRows);
Alpine.data("tableConfig", tableConfig);
Alpine.data("cellTruncate", cellTruncate);
Alpine.data("scrollAffordance", scrollAffordance);
Alpine.data("tableKeyboardNav", tableKeyboardNav);
Alpine.data("filterBuilder", filterBuilder);
Alpine.data("fbPanel", fbPanel);
Alpine.data("fbDatePanel", fbDatePanel);
Alpine.data("searchField", searchField);
Alpine.data("actionMenu", actionMenu);
Alpine.data("exportDialog", exportDialog);
Sortable(Alpine);

Alpine.data("crmChatList", () => ({
  selectedChatID: new URLSearchParams(window.location.search).get("chat_id"),
  selectChat(id) {
    this.selectedChatID = id;
    if (window.matchMedia("(min-width: 768px)").matches) return;
    const chat = this.$root.closest("#chat");
    const list = chat?.querySelector("[data-chat-list]");
    const contents = chat?.querySelector("[data-chat-contents]");
    if (list && contents) {
      list.classList.add("hidden");
      contents.classList.remove("hidden");
      contents.classList.add("flex", "flex-col");
    }
  },
}));

Alpine.data("searchSelect", () => ({
  open: false,
  query: "",
  selectedId: "",
  openResults() {
    this.open = true;
    if (this.query.length >= 2) this.fetchResults();
  },
  async fetchResults() {
    const results = this.$refs.results;
    const query = this.query;
    const showMessage = message => {
      const row = document.createElement("li");
      row.className = "p-2 text-gray-300";
      row.textContent = message;
      results.replaceChildren(row);
    };
    if (query.length < 2) {
      showMessage("No results found.");
      return;
    }
    try {
      const url = new URL(this.$root.getAttribute("endpoint"), window.location.href);
      url.searchParams.set("q", query);
      const response = await fetch(url);
      if (!response.ok) throw new Error(`Search failed (${response.status})`);
      const html = await response.text();
      if (this.query === query) results.innerHTML = html;
    } catch {
      if (this.query === query) showMessage("Error loading results.");
    }
  },
  selectResult(name, id) {
    this.query = name;
    this.selectedId = id;
    this.open = false;
    this.$refs.results.replaceChildren();
  },
}));
