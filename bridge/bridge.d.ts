export interface Step {
  /** Click the first element matching this selector. */
  click?: string;
  /** Type into a field: [selector, text]. */
  type?: [string, string];
  /** Call one of the `actions` given to connectPreview: [name, ...args]. */
  call?: [string, ...unknown[]];
  /** Wait this many milliseconds. */
  wait?: number;
}
export interface Scene {
  id: string;
  title?: string;
  group?: string;
  path: string;
  /** Scenes with different sessions are separated by a full reload. */
  session?: string;
  steps?: Step[];
  /**
   * Makes this a scene for one message at a time: it is offered for any key that
   * matches and appears nowhere else, with "{key}" in its steps filled in.
   */
  match?: string;
}
export interface PreviewOptions {
  /** `createI18n(...)`'s result, or its `.global`. */
  i18n: unknown;
  /** vue-router instance, used to move between scenes. */
  router?: unknown;
  /** Origin of the HomeTranslate site. Defaults to window.__HT__.parentOrigin. */
  parentOrigin?: string;
  /** App-specific things a scene can do, such as opening a dialog. */
  actions?: Record<string, (...args: any[]) => unknown>;
  /** Runs before each scene, for example to close open dialogs. */
  reset?: () => unknown;
}
export function connectPreview(options: PreviewOptions): void;
export function currentSession(): string;
