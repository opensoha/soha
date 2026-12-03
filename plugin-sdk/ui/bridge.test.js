import assert from "node:assert/strict";
import test from "node:test";
import { applyPluginTheme, attachPluginFrame, buildHostPluginContext, preparePluginFrame, connectPlugin, normalizePluginLocale } from "./index.js";

const id = { pluginId: "example.panel", version: "1.0" };
const light = { theme: "light", locale: "en-US", tokens: { "--soha-text": "#222" } };
const hostOrigin = "https://soha.example";
const tick = () => new Promise(resolve => setTimeout(resolve, 0));

function fixture({ invoke = (_action, value) => value, timeoutMs = 1000, pageOptions = {} } = {}) {
  const host = new EventTarget(), page = new EventTarget(), frame = new EventTarget();
  const log = [], contexts = [];
  let active = id.version, transferred;
  function deliver(target, source, origin, message, ports = []) {
    const event = Object.assign(new Event("message"), { source, origin, ports, data: structuredClone(message) });
    target.dispatchEvent(event);
  }
  const activation = preparePluginFrame("https://soha.example/plugins/panel/index.html");
  page.location = new URL(activation.url);
  page.parent = host;
  page.postMessage = (message, target) => {
    assert.equal(target, "*");
    log.push(message);
    queueMicrotask(() => deliver(page, host, hostOrigin, message));
  };
  host.postMessage = (message, target, ports = []) => {
    if (ports.length) transferred = ports[0];
    assert.ok(target === "*" || target === hostOrigin);
    log.push(message);
    queueMicrotask(() => deliver(host, page, "null", message, ports));
  };
  Object.assign(frame, { contentWindow: page, ownerDocument: { defaultView: host }, sandbox: { length: 1, contains: x => x === "allow-scripts" } });
  const opts = { ...id, frame, documentNonce: activation.documentNonce, context: light, actions: ["storage.probe"], getActiveVersion: () => active, invoke, timeoutMs };
  const author = connectPlugin({ ...id, window: page, parentOrigin: hostOrigin, onContext: c => contexts.push(c), timeoutMs, ...pageOptions });
  const channel = attachPluginFrame(opts);
  async function ready() {
    for (let i = 0; i < 100 && !contexts.length; i++) await tick();
    assert.equal(contexts.length, 1);
  }
  return { host, page, frame, opts, author, channel, deliver, contexts, log, ready, port: () => transferred, upgrade: () => { active = "2.0"; } };
}

test("page and host handshake, propagate context and correlate concurrent JSON replies", async () => {
  const f = fixture();
  await f.ready();
  assert.deepEqual(f.contexts, [light]);
  const dark = { theme: "dark", locale: "zh-CN", tokens: { "--soha-text": "#eee" } };
  f.channel.updateContext(dark);
  const calls = [1, 2, 3].map(i => f.author.invokePluginAction("storage.probe", i));
  assert.deepEqual(await Promise.all(calls), [1, 2, 3]);
  assert.deepEqual(f.contexts, [light, dark]);
  const second = fixture(); await second.ready();
  assert.notEqual(f.log.find(m => m.type === "discover").challenge, second.log.find(m => m.type === "discover").challenge);
  f.channel.dispose(); second.channel.dispose();
});

test("forged frames, origins, identities and channel nonces cannot execute; replay is ignored", async () => {
  let count = 0;
  const f = fixture({ invoke() { count++; return null; } });
  await f.ready();
  const seen = new Promise(resolve => f.port().addEventListener("message", e => resolve(e.data), { once: true }));
  await f.author.invokePluginAction("storage.probe");
  const m = await seen;
  for (const [source, origin, data] of [
    [new EventTarget(), "null", m], [f.page, hostOrigin, m], [f.page, "null", { ...m, nonce: "0".repeat(64) }],
    [f.page, "null", { ...m, pluginId: "other.page" }], [f.page, "null", { ...m, version: "2" }],
  ]) f.deliver(f.host, source, origin, { ...data, request: 2 });
  f.port().onmessage({ data: m }); // Same request number on the authenticated port.
  f.port().onmessage({ data: { ...m, request: 2, nonce: "forged" } });
  f.deliver(f.host, f.page, "null", m);
  await tick(); assert.equal(count, 1);
  await assert.rejects(f.author.invokePluginAction("forbidden"), /action_denied/);
  f.upgrade();
  await assert.rejects(f.author.invokePluginAction("storage.probe"), { message: "stale_version", code: "stale_version", isStaleVersion: true });
  assert.equal(count, 1);
  f.channel.dispose();
});

test("rogue replies have no effect, expired calls reject, and navigation revokes the channel", async () => {
  let received;
  const f = fixture({ timeoutMs: 40, invoke(_action, _payload, { signal }) { received = signal; return new Promise(resolve => signal.addEventListener("abort", () => resolve(null))); } });
  await f.ready();
  const seen = new Promise(resolve => f.port().addEventListener("message", e => resolve(e.data), { once: true }));
  const result = f.author.invokePluginAction("storage.probe", {});
  const m = await seen;
  const forged = { ...m, type: "reply", ok: true, result: "forged" };
  f.deliver(f.page, new EventTarget(), hostOrigin, forged);
  f.deliver(f.page, f.host, "https://other.example", forged);
  f.deliver(f.page, f.host, hostOrigin, { ...forged, nonce: "invalid" });
  await assert.rejects(result, { message: "request_timeout", code: "request_timeout", isStaleVersion: false });
  f.frame.dispatchEvent(new Event("load"));
  await new Promise(resolve => setTimeout(resolve, 5));
  assert.ok(received.aborted);
  await assert.rejects(f.author.invokePluginAction("storage.probe"), /channel_not_ready/);
});

test("host errors are redacted and invalid inputs never reach the action", async () => {
  let count = 0;
  const f = fixture({ invoke() { count++; throw new Error("private backend details"); } });
  await f.ready();
  const cyclic = {}; cyclic.self = cyclic;
  for (const payload of [cyclic, new Map(), [new Array(4096)], "x".repeat(65537), Infinity]) {
    await assert.rejects(f.author.invokePluginAction("storage.probe", payload), /invalid_payload/);
  }
  await assert.rejects(f.author.invokePluginAction("storage.probe"), /^Error: action_failed$/);
  assert.equal(count, 1);
  f.frame.sandbox = { length: 2, contains: () => true };
  assert.throws(() => attachPluginFrame(f.opts), /sandbox/);
  f.channel.dispose();
});

test("context exports only the documented fields and pages abort in-flight host work on dispose", async () => {
  let started;
  const pending = new Promise(resolve => { started = resolve; });
  const f = fixture({ invoke(_action, _body, { signal }) { started(signal); return new Promise(() => {}); } });
  const wider = { ...light, tokens: { "--soha-main": "#fff" }, privateKey: "never-send" };
  f.channel.updateContext(wider);
  wider.tokens["--soha-main"] = "mutated";
  await f.ready();
  assert.deepEqual(f.contexts[0], { ...light, tokens: { "--soha-main": "#fff" } });
  const result = f.author.invokePluginAction("storage.probe");
  const signal = await pending;
  const aborted = new Promise(resolve => signal.addEventListener("abort", resolve, { once: true }));
  f.author.dispose();
  await assert.rejects(result, { message: "channel_closed", code: "channel_closed", isStaleVersion: false });
  await aborted;
  f.channel.dispose();
});

test("a replacement document sharing the WindowProxy cannot claim an activation", () => {
  const f = fixture();
  const { challenge } = f.log.find(m => m.type === "discover");
  const fake = new MessageChannel();
  f.deliver(f.host, f.page, "null", { ...id, protocol: "soha.plugin-ui/1", type: "hello", boot: "b".repeat(64), documentNonce: "f".repeat(64), challenge }, [fake.port2]);
  assert.equal(fake.port2.onmessage, null);
  fake.port1.close(); fake.port2.close();
  f.author.dispose(); f.channel.dispose();
});

test("host snapshots normalize locale and choose canvas color for the resolved theme", () => {
  for (const [input, expected] of [
    ["zh", "zh-CN"], ["zh_CN", "zh-CN"], ["zh-TW", "zh-CN"], ["en", "en-US"], ["en_US", "en-US"], ["", "en-US"],
  ]) assert.equal(normalizePluginLocale(input), expected);
  const vars = { color: "red", "--soha-bg-surface": " #fafafa ", "--soha-border-color": " #ddd" };
  const css = {
    length: Object.keys(vars).length,
    item: i => Object.keys(vars)[i],
    getPropertyValue: key => vars[key],
  };
  const preferences = { accentId: "azure", accentColor: "#123456", lightCanvas: "mist", lightCanvasColor: "#eff", darkCanvasColor: "#111", cornerRadius: 0, paperGrain: false };
  const tokens = { "--soha-border-color": "#ccc" };
  const snapshot = buildHostPluginContext({ ...preferences, theme: "light", localeCode: "zh_CN", css, tokens });
  assert.deepEqual(snapshot, {
    theme: "light", locale: "zh-CN", tokens: { "--soha-bg-surface": "#fafafa", "--soha-border-color": "#ccc" },
    palette: { accentId: "azure", accentColor: "#123456", canvasPreset: "mist", canvasColor: "#eff", cornerRadius: 0, paperGrain: false },
  });
  assert.deepEqual(buildHostPluginContext({ ...preferences, theme: "dark", locale: "en_US", palette: { accentColor: "#07f" } }).palette,
    { accentId: "azure", accentColor: "#07f", canvasColor: "#111", cornerRadius: 0, paperGrain: false });
});

function themeRoot() {
  const values = new Map([["--soha-local", "#f09"], ["--other", "7"]]);
  return { dataset: {}, values, style: { setProperty: (k, v) => values.set(k, v), removeProperty: k => values.delete(k) } };
}

test("authenticated context sync reapplies the theme and removes withdrawn tokens", async t => {
  const root = themeRoot();
  const f = fixture({ pageOptions: { autoApplyTheme: true, themeRoot: root } });
  t.after(() => { f.channel.dispose(); f.author.dispose(); });
  assert.equal(f.author.getContext(), undefined);
  await f.ready();
  assert.deepEqual(root.dataset, { sohaTheme: "light", sohaLocale: "en-US" });
  assert.equal(root.values.get("--soha-text"), "#222");
  const next = { theme: "dark", locale: "zh-CN", tokens: { "--soha-bg": "#111" }, palette: { accentColor: "#27f", canvasColor: "#123", cornerRadius: 0 } };
  f.channel.updateContext(next);
  const reply = await f.author.invokePluginAction("storage.probe");
  assert.equal(reply, null);
  assert.deepEqual(root.dataset, { sohaTheme: "dark", sohaLocale: "zh-CN" });
  assert.equal(root.style.colorScheme, "dark");
  assert.equal(root.values.has("--soha-text"), false);
  assert.equal(root.values.get("--soha-palette-accent"), "#27f");
  assert.equal(root.values.get("--soha-palette-canvas"), "#123");
  assert.equal(root.values.get("--soha-palette-radius"), "0px");
  const copy = f.author.getContext();
  assert.deepEqual(copy, next);
  copy.palette.accentColor = "#fff";
  f.contexts.at(-1).tokens["--soha-bg"] = "mutated";
  assert.deepEqual(f.author.getContext(), next);

  f.channel.updateContext({ ...light, tokens: {} });
  await f.author.invokePluginAction("storage.probe");
  assert.deepEqual([...root.values], [["--soha-local", "#f09"], ["--other", "7"]]);
  assert.doesNotThrow(() => applyPluginTheme(light, null));
});

test("unsafe and oversized appearance snapshots are rejected before they can change the frame", async t => {
  const f = fixture();
  t.after(() => { f.channel.dispose(); f.author.dispose(); });
  await f.ready();
  for (const palette of [
    { accentId: "x".repeat(65) }, { canvasPreset: "x; color:red" }, { accentColor: "#123xyz" },
    { canvasColor: "url(https://example.test/)" }, { cornerRadius: Infinity }, { cornerRadius: -1 },
    { cornerRadius: 1e20 }, { paperGrain: "true" }, { unknown: "#fff" },
    JSON.parse('{"__proto__":{}}'), { constructor: null }, Object.create({ paperGrain: true }), [],
  ]) assert.throws(() => f.channel.updateContext({ ...light, palette }), /Invalid host context/);
  for (const context of [
    JSON.parse('{"__proto__":{},"theme":"light","locale":"en-US","tokens":{}}'),
    { ...light, tokens: { "--soha-text": "界".repeat(22000) } },
    { ...light, tokens: { "color": "#aaa" } },
    Object.create(light),
  ]) assert.throws(() => f.channel.updateContext(context), /Invalid host context/);

  const observed = new Promise(resolve => f.port().addEventListener("message", e => resolve(e.data), { once: true }));
  await f.author.invokePluginAction("storage.probe");
  const envelope = await observed;
  f.port().postMessage({ ...envelope, type: "context", nonce: "0".repeat(64), context: { ...light, theme: "dark" } });
  f.port().postMessage({ ...envelope, type: "context", context: { ...light, palette: { cornerRadius: -3 } } });
  await f.author.invokePluginAction("storage.probe");
  assert.deepEqual(f.contexts, [light]);
});
