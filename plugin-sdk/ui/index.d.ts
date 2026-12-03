export type Json = null | boolean | number | string | Json[] | { [key: string]: Json };
export type PluginLocale = "zh-CN" | "en-US";
export interface PluginPalette {
  accentId?: string;
  accentColor?: string;
  canvasPreset?: string;
  canvasColor?: string;
  cornerRadius?: number;
  paperGrain?: boolean;
}
export interface PluginContext {
  theme: "light" | "dark";
  locale: PluginLocale;
  tokens: Record<string, string>;
  palette?: PluginPalette;
}
export interface HostPluginContextInput extends PluginPalette {
  theme: PluginContext["theme"];
  locale?: string;
  localeCode?: string;
  lightCanvas?: string;
  lightCanvasColor?: string;
  darkCanvasColor?: string;
  palette?: PluginPalette;
  tokens?: PluginContext["tokens"];
  css?: Pick<CSSStyleDeclaration, "length" | "item" | "getPropertyValue">;
}
export function normalizePluginLocale(locale: string): PluginLocale;
export function buildHostPluginContext(input: HostPluginContextInput): PluginContext;
export function applyPluginTheme(context: PluginContext, root?: HTMLElement | null): void;
export type PluginActionErrorCode =
  | "action_denied" | "action_failed" | "stale_version" | "busy"
  | "invalid_payload" | "request_timeout" | "channel_closed" | "channel_not_ready";
export interface PluginActionError extends Error {
  code: PluginActionErrorCode;
  isStaleVersion: boolean;
}
export interface PageOptions {
  pluginId: string;
  version: string;
  parentOrigin?: string;
  onContext?(context: PluginContext): void;
  autoApplyTheme?: boolean;
  themeRoot?: HTMLElement | null;
  timeoutMs?: number;
  window?: Window;
}
export function connectPlugin(options: PageOptions): {
  invokePluginAction(actionId: string, payload?: Json): Promise<Json>;
  getContext(): PluginContext | undefined;
  dispose(): void;
};
export function preparePluginFrame(entryURL: string | URL): { url: string; documentNonce: string };
export interface HostOptions {
  documentNonce: string;
  frame: HTMLIFrameElement;
  pluginId: string;
  version: string;
  context: PluginContext;
  actions: Iterable<string>;
  getActiveVersion(): string | undefined;
  invoke(actionId: string, payload: Json, call: { pluginId: string; version: string; signal: AbortSignal }): Promise<Json> | Json;
  timeoutMs?: number;
}
export function attachPluginFrame(options: HostOptions): {
  updateContext(context: PluginContext): void;
  dispose(): void;
};
