# Soha plugin UI SDK

This ES module connects a static plugin page to the Web or Wails host through the browser's message channel. It has no runtime dependencies.

On the host, create a new iframe for each verified release and activation. Set `sandbox="allow-scripts"`. Use `const activation = preparePluginFrame(verifiedEntryURL)` and load `activation.url`. Serve the verified entry directly, without redirects. The activation secret lives in the entry URL fragment and must stay with the intended document. In its initial load handler call `attachPluginFrame({ frame, documentNonce: activation.documentNonce, pluginId, version, context, actions, getActiveVersion, invoke })`. The bridge binds the exact child window, opaque origin and a fresh channel nonce. A subsequent load closes this attachment. Dispose it explicitly when disabling, upgrading or unmounting the plugin. Supply the current active version through the synchronous getter. Route the allowed action to a server or desktop bridge that validates the user's current authorization, plugin identity, active version and action at execution. Honor the provided abort signal and return JSON (or null). Use `updateContext` to propagate new theme tokens or language.

In the plugin, call `connectPlugin({ pluginId, version, onContext })` using the release's identity. The first `onContext` indicates readiness. It receives `{ theme, locale, tokens }` at initialization and on changes. Call `await bridge.invokePluginAction(actionId, payload)` after initialization. `stale_version` asks the user to refresh the page. Dispose the bridge on teardown. An optional `parentOrigin` pins a known host origin. Otherwise the page learns it from the embedding parent at initialization. Each invocation has a bounded lifetime and a per-channel request number.

The host uses a wildcard window message to discover the opaque frame. The page transfers a new MessagePort back to its parent after checking the discovery message. The host accepts that port only from the intended frame and opaque origin with the matching activation secret and challenge. Theme data, actions and replies travel over the document-held port with the negotiated nonce. A newly navigated document cannot inherit the port. Timeouts and teardown signal cancellation to the host. Dispatch checks plugin identity, active version, allowed actions and request numbers. Authentication tokens and native handles belong to the host.

## Sync host appearance

Pass the resolved light/dark mode and the top-bar preferences into the builder. It normalizes host locale codes (`zh_CN` or `zh` to `zh-CN`, `en_US` or `en` to `en-US`; unsupported languages fall back to English). In Web and Wails, `css` can be a computed style declaration. An explicit `tokens` record overrides matching CSS values. Call `updateContext` whenever the host preferences or the resolved theme change, after the host CSS is updated.

```js
import { attachPluginFrame, buildHostPluginContext } from "@opensoha/plugin-ui-sdk";

const snapshot = (resolvedMode, preferences) => buildHostPluginContext({
  ...preferences, // localeCode, accentColor, lightCanvas, lightCanvasColor, darkCanvasColor, cornerRadius, paperGrain
  theme: resolvedMode,
  css: getComputedStyle(document.documentElement),
});
const bridge = attachPluginFrame({ ...hostOptions, context: snapshot(mode, prefs) });
// In the host's preference subscription:
bridge.updateContext(snapshot(nextMode, nextPrefs));
```

The optional `palette` can contain `accentId`, `accentColor`, `canvasPreset`, `canvasColor`, `cornerRadius` and `paperGrain`. IDs are 1–64 ASCII letters, digits, underscores or hyphens and start with a letter or digit. Colors use three- or six-digit hex, radius is a finite number from 0 to 128 px, and grain is a boolean. The context snapshot has a 64 KiB serialized limit. Publish appearance tokens only.

```js
import { connectPlugin } from "@opensoha/plugin-ui-sdk";

const bridge = connectPlugin({
  pluginId: "example.panel", version: "1.0.0", autoApplyTheme: true,
  onContext(context) {
    document.documentElement.lang = context.locale;
  },
});
```

`autoApplyTheme` applies initialization and updates before `onContext`. It targets the page document element by default. Use `themeRoot` to target a subtree or manually call `applyPluginTheme(context, element)`. The helper sets `data-soha-theme`, `data-soha-locale`, `color-scheme`, the supplied tokens, and derived `--soha-palette-accent`, `--soha-palette-canvas`, and `--soha-palette-radius` when their values are supplied. It removes tokens managed by earlier snapshots when they disappear. `getContext()` returns a copy of the last snapshot, or `undefined` before the handshake.

Action failures reject with an `Error` whose `message` and `code` are equal. The stable codes are `action_denied`, `action_failed`, `stale_version`, `busy`, `invalid_payload`, `request_timeout`, and `channel_closed`. Calls made before the channel is ready or after it has closed still reject with `channel_not_ready`. When `error.isStaleVersion` is true, ask the user to reopen the plugin from the host so it can load and authenticate the active release.
