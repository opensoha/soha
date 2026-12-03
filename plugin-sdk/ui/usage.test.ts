import { attachPluginFrame, preparePluginFrame, connectPlugin, type PluginContext } from "./index.js";
declare const frame: HTMLIFrameElement;
const context: PluginContext = { theme: "light", locale: "en-US", tokens: {} };
const activation = preparePluginFrame("https://soha.example/plugins/panel/index.html");
frame.src = activation.url;
const channel = attachPluginFrame({
  frame, documentNonce: activation.documentNonce, pluginId: "example.panel", version: "1.0", context,
  actions: ["probe"], getActiveVersion: () => "1.0",
  invoke: (_action, value, call) => call.signal.aborted ? null : value,
});
channel.updateContext(context);
const page = connectPlugin({ pluginId: "example.panel", version: "1.0", onContext: c => { document.documentElement.lang = c.locale; } });
void page.invokePluginAction("probe", { bucket: "demo" });
// @ts-expect-error executable values cannot cross the bridge
void page.invokePluginAction("probe", () => {});

import { applyPluginTheme, buildHostPluginContext, normalizePluginLocale } from "./index.js";
import type { PluginActionError, PluginLocale } from "./index.js";

const locale: PluginLocale = normalizePluginLocale("en_US");
const appearance = buildHostPluginContext({
  theme: "dark", locale, accentColor: "#156bdf", darkCanvasColor: "#171717", cornerRadius: 8, paperGrain: false,
  css: getComputedStyle(document.documentElement),
});
channel.updateContext(appearance);
applyPluginTheme(appearance, document.body);
const styledPage = connectPlugin({
  pluginId: "example.panel", version: "1.0", autoApplyTheme: true, themeRoot: document.body,
});
const radius: number | undefined = styledPage.getContext()?.palette?.cornerRadius;
void radius;
void styledPage.invokePluginAction("probe").catch((error: PluginActionError) => {
  if (error.isStaleVersion) console.log(error.code);
});
// @ts-expect-error the public palette uses a numeric radius
applyPluginTheme({ ...appearance, palette: { cornerRadius: "8px" } });
