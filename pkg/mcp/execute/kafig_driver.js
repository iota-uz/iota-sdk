// Hardened driver for MCP execute runs inside a fresh kafig QuickJS-ng WASM sandbox.
// Captures and deletes globalThis.host before user code runs, freezes JSON,
// builds the frozen tools namespace (both flat tools.<name> and unambiguous dotted
// namespaces like tools.automation.list), emit(), and console.
(() => {
  "use strict";
  const G = globalThis;
  const H = G.host;
  delete G.host;

  const { freeze, keys, defineProperty, create } = Object;
  const JSONObj = G.JSON;
  freeze(JSONObj);
  defineProperty(G, "JSON", { value: JSONObj, writable: false, configurable: false, enumerable: false });
  const parse = JSONObj.parse;
  const stringify = JSONObj.stringify;
  const isArray = Array.isArray;
  const Str = String;
  const ErrorCtor = Error;
  const TypeErrorCtor = TypeError;
  const rpc = H.rpc;
  const rpcSync = H.rpcSync;

  const bare = (o) => {
    const out = create(null);
    const names = keys(o);
    for (let i = 0; i < names.length; i++) {
      const v = o[names[i]];
      out[names[i]] = v !== null && typeof v === "object" ? bare(v) : v;
    }
    return out;
  };

  const format = (a) => {
    if (typeof a === "string") return a;
    try {
      if (a instanceof ErrorCtor) {
        const head = Str(a.name) + ": " + Str(a.message);
        return a.stack ? head + "\n" + Str(a.stack) : head;
      }
    } catch (_) {}
    try {
      const s = stringify(a, (_, v) => (typeof v === "bigint" ? Str(v) : v));
      if (s !== undefined) return s;
    } catch (_) {}
    try {
      return Str(a);
    } catch (_) {
      return "[unprintable]";
    }
  };

  const errorInfo = (e) => {
    const info = { name: "Error", message: "", stack: "" };
    try {
      if (e !== null && (typeof e === "object" || typeof e === "function")) {
        if (e.name !== undefined) info.name = Str(e.name);
        if (e.message !== undefined) info.message = Str(e.message);
        if (e.stack !== undefined) info.stack = Str(e.stack);
        if (info.message === "" && !(e instanceof ErrorCtor)) info.message = format(e);
      } else {
        info.message = format(e);
      }
    } catch (_) {
      info.message = "[unprintable exception]";
    }
    return info;
  };

  const attachSite = (err, site) => {
    try {
      defineProperty(err, "stack", { value: site.stack, writable: true, configurable: true });
    } catch (_) {}
    return err;
  };

  const buildTools = (toolNames) => {
    const flatSet = create(null);
    const flatFns = create(null);

    const makeToolFn = (name) => async (input) => {
      const site = new ErrorCtor();
      let payload = "{}";
      if (input !== undefined && input !== null) {
        if (typeof input !== "object" || isArray(input)) {
          throw attachSite(new TypeErrorCtor("tools." + name + " expects an object argument"), site);
        }
        try {
          payload = stringify(input);
        } catch (e) {
          throw attachSite(new TypeErrorCtor("tools." + name + " arguments are not JSON: " + Str(e && e.message)), site);
        }
        if (payload === undefined) {
          payload = "{}";
        }
      }
      const req = create(null);
      req.tool = name;
      req.input = Str(payload);
      let ticket;
      try {
        ticket = rpcSync("toolStage", stringify(req));
      } catch (e) {
        throw attachSite(new TypeErrorCtor("tools." + name + " failed: " + Str(e && e.message)), site);
      }
      const raw = await rpc("toolCall", ticket);
      return parse(Str(raw));
    };

    for (let i = 0; i < toolNames.length; i++) {
      const name = Str(toolNames[i]);
      flatSet[name] = true;
      flatFns[name] = makeToolFn(name);
    }

    const nsMap = create(null);
    for (let i = 0; i < toolNames.length; i++) {
      const name = Str(toolNames[i]);
      const idx = name.indexOf("_");
      if (idx <= 0 || idx === name.length - 1) continue;
      const prefix = name.slice(0, idx);
      const rest = name.slice(idx + 1);
      if (flatSet[prefix] || prefix === "__proto__" || prefix === "constructor" || prefix === "prototype") {
        continue;
      }
      if (!nsMap[prefix]) {
        nsMap[prefix] = create(null);
      }
      if (rest !== "__proto__" && rest !== "constructor" && rest !== "prototype" && nsMap[prefix][rest] === undefined) {
        nsMap[prefix][rest] = flatFns[name];
      }
    }

    const tools = create(null);
    const prefixes = keys(nsMap);
    for (let i = 0; i < prefixes.length; i++) {
      const p = prefixes[i];
      tools[p] = freeze(nsMap[p]);
    }
    for (let i = 0; i < toolNames.length; i++) {
      const name = Str(toolNames[i]);
      tools[name] = flatFns[name];
    }
    return freeze(tools);
  };

  const makeEmit = () => (value) => {
    let text;
    if (value === undefined) {
      text = "null";
    } else {
      try {
        text = stringify(value);
      } catch (e) {
        throw new TypeErrorCtor("emit value is not JSON: " + Str(e && e.message));
      }
      if (text === undefined) {
        text = "null";
      }
    }
    rpcSync("emit", Str(text));
  };

  const makeConsole = (limits) => {
    const write = (stream, args) => {
      let line = "";
      for (let i = 0; i < args.length; i++) {
        line += (i > 0 ? " " : "") + format(args[i]);
      }
      if (line.length > limits.maxLogChars) {
        line = Str(line.slice(0, limits.maxLogChars));
      }
      rpcSync("log", bare({ stream, line: Str(line) }));
    };
    return freeze({
      log: (...args) => write("stdout", args),
      info: (...args) => write("stdout", args),
      warn: (...args) => write("stderr", args),
      error: (...args) => write("stderr", args),
    });
  };

  const run = async (entryFn, specsJSON, limitsJSON) => {
    const limits = parse(limitsJSON);
    const toolNames = parse(specsJSON);
    const tools = buildTools(toolNames);
    const emit = makeEmit();
    const consoleObj = makeConsole(limits);

    defineProperty(G, "tools", { value: tools, writable: false, configurable: false, enumerable: false });
    defineProperty(G, "emit", { value: emit, writable: false, configurable: false, enumerable: false });
    defineProperty(G, "console", { value: consoleObj, writable: false, configurable: false, enumerable: false });

    try {
      await entryFn(tools, emit, consoleObj);
    } catch (e) {
      rpcSync("__result", bare({ error: errorInfo(e) }));
      return;
    }
    rpcSync("__result", bare({ ok: true }));
  };

  defineProperty(G, "__mcpRun", { value: freeze(run), writable: false, configurable: false, enumerable: false });
})();
