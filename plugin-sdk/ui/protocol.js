export const protocol = "soha.plugin-ui/1";
export const maxPending = 64;
export const actionName = /^[a-zA-Z][a-zA-Z0-9._-]{0,127}$/;
export const isNonce = value => typeof value === "string" && /^[0-9a-f]{64}$/.test(value);
export function randomNonce() {
  return Array.from(crypto.getRandomValues(new Uint8Array(32)), b => b.toString(16).padStart(2, "0")).join("");
}
export function identity(pluginId, version) {
  if (typeof pluginId !== "string" || pluginId.length > 255 || !/^[a-z0-9][a-z0-9.-]*\.[a-z0-9][a-z0-9._-]*$/.test(pluginId) ||
      typeof version !== "string" || !/^[A-Za-z0-9][A-Za-z0-9.+_-]{0,127}$/.test(version)) throw new TypeError("Invalid plugin identity");
  return { protocol, pluginId, version };
}
export function matches(message, id) {
  return message?.protocol === protocol && message.pluginId === id.pluginId && message.version === id.version;
}
export function isJSON(value) {
  let nodes = 0, chars = 0;
  function visit(item, depth) {
    if (++nodes > 4096 || depth > 16 || chars > 65536) return false;
    if (item === null || typeof item === "boolean") return true;
    if (typeof item === "number") return Number.isFinite(item);
    if (typeof item === "string") { chars += item.length; return chars <= 65536; }
    if (typeof item !== "object") return false;
    if (Array.isArray(item)) {
      if (item.length > 4096) return false;
      for (let i = 0; i < item.length; i++) {
        if (!Object.hasOwn(item, i) || !visit(item[i], depth + 1)) return false;
      }
      return true;
    }
    if (![Object.prototype, null].includes(Object.getPrototypeOf(item))) return false;
    for (const key of Object.keys(item)) {
      chars += key.length;
      if (["__proto__", "constructor", "prototype"].includes(key) || !visit(item[key], depth + 1)) return false;
    }
    return true;
  }
  return visit(value, 0) && new TextEncoder().encode(JSON.stringify(value)).length <= 65536;
}
const tokenName = /^--soha-[a-z0-9-]+$/;
const paletteId = /^[a-zA-Z0-9][a-zA-Z0-9_-]{0,63}$/;
const hexColor = /^#(?:[0-9a-f]{3}|[0-9a-f]{6})$/i;
const paletteValidators = new Map([
  ["accentId", value => typeof value === "string" && paletteId.test(value)],
  ["accentColor", value => typeof value === "string" && hexColor.test(value)],
  ["canvasPreset", value => typeof value === "string" && paletteId.test(value)],
  ["canvasColor", value => typeof value === "string" && hexColor.test(value)],
  ["cornerRadius", value => typeof value === "number" && Number.isFinite(value) && value >= 0 && value <= 128],
  ["paperGrain", value => typeof value === "boolean"],
]);

function plainRecord(value) {
  return value !== null && typeof value === "object" &&
    [Object.prototype, null].includes(Object.getPrototypeOf(value));
}

function validPalette(palette) {
  return plainRecord(palette) && Reflect.ownKeys(palette).every(key =>
    paletteValidators.get(key)?.(palette[key]));
}

export function validContext(context) {
  if (!plainRecord(context) || Reflect.ownKeys(context).some(key =>
    ["__proto__", "constructor", "prototype"].includes(key))) return false;
  if (!Object.hasOwn(context, "theme") || !Object.hasOwn(context, "locale") || !Object.hasOwn(context, "tokens")) return false;
  const { theme, locale, tokens, palette } = context;
  return ["light", "dark"].includes(theme) && ["en-US", "zh-CN"].includes(locale) &&
    plainRecord(tokens) && Reflect.ownKeys(tokens).every(key =>
      typeof key === "string" && tokenName.test(key) && typeof tokens[key] === "string") &&
    (palette === undefined || validPalette(palette)) &&
    isJSON({ theme, locale, tokens, ...(palette === undefined ? {} : { palette }) });
}

export function publicContext(context) {
  if (!validContext(context)) throw new TypeError("Invalid host context");
  const { theme, locale, tokens, palette } = context;
  return { theme, locale, tokens: { ...tokens }, ...(palette === undefined ? {} : { palette: { ...palette } }) };
}

export function normalizePluginLocale(locale) {
  return typeof locale === "string" && /^zh(?:[-_]|$)/i.test(locale.trim()) ? "zh-CN" : "en-US";
}

export function buildHostPluginContext({
  theme, locale, localeCode, tokens, css, palette,
  accentId, accentColor, canvasPreset, canvasColor, lightCanvas, lightCanvasColor, darkCanvasColor,
  cornerRadius, paperGrain,
}) {
  const cssTokens = {};
  if (css) {
    for (let i = 0; i < css.length; i++) {
      const key = css.item(i);
      if (tokenName.test(key)) cssTokens[key] = css.getPropertyValue(key).trim();
    }
  }
  if (tokens !== undefined && (!plainRecord(tokens) || !isJSON(tokens))) throw new TypeError("Invalid host context");
  const preferences = Object.fromEntries(Object.entries({
    accentId, accentColor, cornerRadius, paperGrain,
    canvasPreset: canvasPreset ?? (theme === "light" ? lightCanvas : undefined),
    canvasColor: canvasColor ?? (theme === "dark" ? darkCanvasColor : lightCanvasColor),
  }).filter(([, value]) => value !== undefined));
  if (palette !== undefined && !validPalette(palette)) throw new TypeError("Invalid host context");
  Object.assign(preferences, palette);
  return publicContext({
    theme, locale: normalizePluginLocale(locale ?? localeCode),
    tokens: { ...cssTokens, ...tokens },
    ...(Object.keys(preferences).length ? { palette: preferences } : {}),
  });
}
export function timeout(value) {
  if (!Number.isInteger(value) || value < 1 || value > 300000) throw new RangeError("Invalid request timeout");
  return value;
}
