import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";
import vm from "node:vm";

const source = readFileSync(new URL("../modules/core/presentation/assets/js/alpine.js", import.meta.url), "utf8");
const start = source.indexOf("let datePicker =");
const end = source.indexOf("\nlet navTabs", start);
const factorySource = source.slice(start, end).replaceAll("import(", "__import(");

function setup(component) {
  const calls = [];
  let release;
  const gate = new Promise((resolve) => { release = resolve; });
  const flatpickr = (...args) => { calls.push(args); return { destroy() {}, selectedDates: [] }; };
  flatpickr.localize = () => {};
  flatpickr.formatDate = () => "";
  const factory = vm.runInNewContext(`${factorySource}; datePicker`, {
    __import: async () => { await gate; return { default: flatpickr }; },
    JSON,
  });
  const c = factory({ locale: "en" });
  Object.assign(c, { $watch() {}, $nextTick() {} }, component);
  return { c, calls, release };
}

test("destroy before imports resolve does not call flatpickr", async () => {
  const { c, calls, release } = setup({ $el: { isConnected: true }, $refs: { input: { isConnected: true } } });
  const p = c.init();
  c.destroy();
  release();
  await p;
  assert.equal(calls.length, 0);
});

test("disconnected element does not call flatpickr", async () => {
  const $el = { isConnected: true };
  const { c, calls, release } = setup({ $el, $refs: { input: { isConnected: true } } });
  const p = c.init();
  $el.isConnected = false;
  release();
  await p;
  assert.equal(calls.length, 0);
});

test("missing input ref does not call flatpickr or throw", async () => {
  const $refs = { input: { isConnected: true } };
  const { c, calls, release } = setup({ $el: { isConnected: true }, $refs });
  const p = c.init();
  delete $refs.input;
  release();
  await p;
  assert.equal(calls.length, 0);
});

test("detached input element does not call flatpickr", async () => {
  const input = { isConnected: true };
  const { c, calls, release } = setup({ $el: { isConnected: true }, $refs: { input } });
  const p = c.init();
  input.isConnected = false;
  release();
  await p;
  assert.equal(calls.length, 0);
});

test("connected component with input initializes flatpickr", async () => {
  const input = { isConnected: true };
  const { c, calls, release } = setup({ $el: { isConnected: true }, $refs: { input } });
  const p = c.init();
  release();
  await p;
  assert.equal(calls.length, 1);
  assert.equal(calls[0][0], input);
});
