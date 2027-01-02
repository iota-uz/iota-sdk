import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";
import vm from "node:vm";

const source = readFileSync(new URL("../modules/core/presentation/assets/js/alpine.js", import.meta.url), "utf8");
const start = source.indexOf("let fbPanel =");
const factorySource = source.slice(start, source.indexOf("\n});", start) + 4);
const factory = vm.runInNewContext(`${factorySource}; fbPanel`);

function panel({ checkboxes = [], selected = [] }) {
  const dispatched = [];
  const instance = factory({ field: "status", type: "reference", op: "is", chip: 3 });
  instance.$root = {
    querySelectorAll: (selector) => (selector === 'input[type="checkbox"][data-fb-value]' ? checkboxes : []),
    // The value select (multi or single) is found by excluding the operator
    // select, which a real panel also renders.
    querySelector: (selector) => (selector === "select:not([data-fb-op])" ? { selectedOptions: selected } : null),
  };
  instance.$dispatch = (name, detail) => dispatched.push({ name, detail });
  return { instance, dispatched };
}

test("checkbox list applies only the checked values", () => {
  const { instance, dispatched } = panel({
    checkboxes: [
      { value: "1", checked: true },
      { value: "2", checked: false },
      { value: "3", checked: true },
    ],
  });
  instance.apply();
  assert.equal(dispatched.length, 1);
  assert.equal(dispatched[0].name, "fb-apply");
  assert.deepEqual(JSON.parse(JSON.stringify(dispatched[0].detail)), {
    field: "status",
    op: "is",
    values: ["1", "3"],
    chip: 3,
  });
});

test("checkbox list with nothing checked applies nothing", () => {
  const { instance, dispatched } = panel({ checkboxes: [{ value: "1", checked: false }] });
  instance.apply();
  assert.deepEqual(dispatched, []);
});

test("combobox selection still applies and skips group headers", () => {
  const { instance, dispatched } = panel({
    selected: [{ value: "__group:Mandatory" }, { value: "EEIU" }],
  });
  instance.apply();
  assert.deepEqual(Array.from(dispatched[0].detail.values), ["EEIU"]);
});

test("single-value select applies its one selected value", () => {
  const { instance, dispatched } = panel({ selected: [{ value: "EEIU" }] });
  instance.apply();
  assert.equal(dispatched.length, 1);
  assert.deepEqual(Array.from(dispatched[0].detail.values), ["EEIU"]);
});

test("an empty value select applies nothing", () => {
  const { instance, dispatched } = panel({ selected: [{ value: "" }] });
  instance.apply();
  assert.deepEqual(dispatched, []);
});

function flagPanel(value, focused, op = "is") {
  const dispatched = [];
  const instance = factory({ field: "overdue", type: "bool", op, chip: 0, value });
  instance.$root = { ownerDocument: { activeElement: focused } };
  instance.$dispatch = (name, detail) => dispatched.push({ name, detail });
  return { instance, dispatched };
}

test("flag editor knows the current value and switches it", () => {
  const { instance, dispatched } = flagPanel("true");
  assert.equal(instance.value, "true");
  instance.applyBool("false");
  assert.equal(instance.value, "false");
  assert.deepEqual(JSON.parse(JSON.stringify(dispatched[0].detail)), { field: "overdue", op: "is", values: ["false"], chip: 0 });
});

test("a flag chip stored as is-not keeps its operator when edited", () => {
  const { instance, dispatched } = flagPanel("false", undefined, "isnot");
  instance.applyBool("true");
  assert.equal(instance.value, "true");
  assert.deepEqual(JSON.parse(JSON.stringify(dispatched[0].detail)), { field: "overdue", op: "isnot", values: ["false"], chip: 0 });
});

test("Enter on a focused Yes / No button applies that value", () => {
  const { instance, dispatched } = flagPanel("true", { dataset: { fbBool: "false" } });
  instance.apply();
  assert.deepEqual(Array.from(dispatched[0].detail.values), ["false"]);
  const idle = flagPanel("true", { dataset: {} });
  idle.instance.apply();
  assert.deepEqual(idle.dispatched, []);
});

test("a page with filter chips restored from history is reloaded", () => {
  const begin = source.indexOf("// Back to a page with filter chips.");
  const snippet = source.slice(begin, source.indexOf("// fbPanel is the polymorphic", begin));
  for (const [hasBuilder, want] of [[true, 1], [false, 0]]) {
    const listeners = {};
    let reloads = 0;
    const document = {
      addEventListener: (name, fn) => { listeners[name] = fn; },
      querySelector: (selector) => (hasBuilder && selector === '[x-data="filterBuilder"]' ? {} : null),
    };
    vm.runInNewContext(snippet, { document, window: { location: { reload: () => { reloads++; } } } });
    listeners["htmx:historyRestore"]();
    assert.equal(reloads, want);
  }
});

const dateStart = source.indexOf("let fbDatePanel =");
const dateSource = source.slice(dateStart, source.indexOf("\n});", dateStart) + 4);
const dateFactory = vm.runInNewContext(`${dateSource}; fbDatePanel`);

function datePanel(cfg) {
  const dispatched = [];
  const instance = dateFactory({
    field: "paid_at", chip: 0, op: "between", preset: "", from: "", to: "",
    today: "2026-12-25", locale: "ru-RU", pattern: "dd.mm.yyyy", ...cfg,
  });
  instance.$watch = () => {};
  instance.$dispatch = (name, detail) => dispatched.push({ name, detail: JSON.parse(JSON.stringify(detail)) });
  instance.init();
  return { instance, dispatched };
}

const applied = (op, values) => [{ name: "fb-apply", detail: { field: "paid_at", op, values, chip: 0 } }];
const type = (instance, bound, text) => {
  instance.text[bound] = text;
  instance.typed(bound);
  instance.settle(bound);
};

test("a ready period applies at once and stays relative", () => {
  const { instance, dispatched } = datePanel({ op: "before", from: "2026-01-01" });
  instance.applyPreset("this_year");
  assert.deepEqual(dispatched, applied("between", ["preset:this_year"]));
});

test("a reopened relative period shows its dates and stays relative on Enter", () => {
  const { instance, dispatched } = datePanel({ preset: "this_month", from: "2026-12-01", to: "2026-12-31" });
  assert.equal(instance.active, "this_month");
  assert.deepEqual({ ...instance.text }, { from: "01.12.2026", to: "31.12.2026" });
  assert.equal(instance.month, "2026-12");
  assert.ok(instance.isEdge("2026-12-01") && instance.isEdge("2026-12-31") && instance.isInside("2026-12-25"));
  assert.ok(!instance.isInside("2026-12-01"));
  instance.apply();
  assert.deepEqual(dispatched, applied("between", ["preset:this_month"]));
});

test("a past range opens on its own month", () => {
  assert.equal(datePanel({ from: "2025-02-03", to: "2025-04-01" }).instance.month, "2025-02");
  assert.equal(datePanel({ from: "2026-01-01", to: "2026-12-31" }).instance.month, "2026-12", "the current one when inside");
});

test("two days make a range in either order", () => {
  for (const [first, second] of [["2026-12-03", "2026-12-10"], ["2026-12-10", "2026-12-03"]]) {
    const { instance, dispatched } = datePanel({ preset: "this_month", from: "2026-12-01", to: "2026-12-31" });
    instance.pick(first);
    assert.deepEqual(dispatched, []);
    assert.equal(instance.active, "");
    instance.hover = second;
    assert.ok(instance.isInside("2026-12-05"), "the span is highlighted while picking");
    instance.pick(second);
    assert.deepEqual(dispatched, applied("between", ["2026-12-03", "2026-12-10"]));
  }
});

test("a single-date operator applies the clicked day", () => {
  const { instance, dispatched } = datePanel({ op: "after", from: "2026-12-01" });
  instance.pick("2026-12-07");
  assert.deepEqual(dispatched, applied("after", ["2026-12-07"]));
});

test("typed dates apply only when both are real dates", () => {
  const { instance, dispatched } = datePanel({});
  type(instance, "from", "29.02.2024");
  assert.equal(instance.month, "2024-02");
  type(instance, "to", "30.02.2024");
  assert.equal(instance.invalid.to, true);
  assert.equal(instance.canApply, false);
  instance.apply();
  assert.deepEqual(dispatched, []);
  type(instance, "to", "1.3.2024");
  assert.equal(instance.text.to, "01.03.2024");
  assert.equal(instance.canApply, true);
  instance.apply();
  assert.deepEqual(dispatched, applied("between", ["2024-02-29", "2024-03-01"]));
});

test("typed dates read the locale's format, digits only and ISO", () => {
  const ru = datePanel({}).instance;
  for (const text of ["05.12.2026", "5/12/2026", "05122026", "2026-12-05"]) assert.equal(ru.parse(text), "2026-12-05", text);
  const iso = datePanel({ pattern: "yyyy-mm-dd" }).instance;
  for (const text of ["2026-12-05", "20261205", "2026.12.5"]) assert.equal(iso.parse(text), "2026-12-05", text);
  for (const text of ["", "05.12", "29.02.2026", "31.04.2026", "00.01.2026", "abc"]) assert.equal(ru.parse(text), "", text);
});

test("the calendar starts on Monday and knows leap February", () => {
  const { instance } = datePanel({ from: "2024-02-01", to: "2024-02-02" });
  assert.equal(instance.days.length, 0, "a closed window draws no days");
  instance.shown = true;
  const days = instance.days;
  assert.equal(days.length, 29);
  assert.equal(days[0].column, 4, "2024-02-01 is a Thursday");
  assert.equal(instance.monthLabel, "Февраль 2024");
  assert.equal(instance.weekdays[0], "пн");
  instance.shiftMonth(-2);
  assert.equal(instance.month, "2023-12");
  instance.shiftMonth(1);
  assert.equal(instance.month, "2024-01");
});

test("is empty applies without dates, all time removes the condition", () => {
  const { instance, dispatched } = datePanel({ preset: "today", from: "2026-12-25", to: "2026-12-25" });
  instance.op = "empty";
  instance.dirty = true;
  assert.equal(instance.active, "");
  assert.equal(instance.canApply, true);
  instance.apply();
  instance.clear();
  assert.deepEqual(dispatched, [...applied("empty", []), { name: "fb-clear", detail: { chip: 0 } }]);
});

test("a new filter that can only be empty is applied without edits", () => {
  const { instance, dispatched } = datePanel({ op: "empty", chip: -1 });
  assert.equal(instance.canApply, true);
  instance.apply();
  assert.deepEqual(dispatched[0].detail, { field: "paid_at", op: "empty", values: [], chip: -1 });
  assert.equal(datePanel({ op: "empty" }).instance.canApply, false, "an applied one has nothing to apply");
  assert.equal(datePanel({ chip: -1 }).instance.canApply, false, "dates still have to be entered");
});

test("a second period of a field replaces the first, another field is kept", () => {
  const begin = source.indexOf("let filterBuilder =");
  const builderFactory = vm.runInNewContext(`${source.slice(begin, source.indexOf("\n});", begin) + 4)}; filterBuilder`, {
    document: { createElement: () => ({}) }, CustomEvent: class {},
  });
  const inputs = [{ value: "paid_at:between:preset:today" }, { value: "due_at:between:preset:today" }];
  const builder = builderFactory();
  builder.$root = { querySelectorAll: () => inputs, appendChild: (i) => inputs.push(i), dispatchEvent: () => {} };
  builder.onApply({ field: "paid_at", op: "between", values: ["preset:this_week"], chip: -1 });
  assert.deepEqual(inputs.map((i) => i.value), ["paid_at:between:preset:this_week", "due_at:between:preset:today"]);
  builder.onApply({ field: "paid_at", op: "before", values: ["2026-01-01"], chip: -1 });
  assert.equal(inputs.length, 3);
});
