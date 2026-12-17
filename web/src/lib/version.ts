// Frontend build metadata injected by Vite `define` (web/scripts/build-info.mjs).
// Guarded with typeof so modules still load where the globals aren't defined.
function readDefine(value: unknown, fallback: string): string {
  return typeof value === 'string' && value.trim().length > 0 ? value.trim() : fallback;
}

/** semantic-release version (`0.10.0`, `0.10.0-dev.3`), or `dev` for local builds. */
export const APP_VERSION: string = readDefine(
  typeof __APP_VERSION__ === 'undefined' ? undefined : __APP_VERSION__,
  'dev',
);

/** Short git commit SHA, or '' when unknown. */
export const APP_COMMIT: string = readDefine(
  typeof __APP_COMMIT__ === 'undefined' ? undefined : __APP_COMMIT__,
  '',
);

/** ISO-8601 build timestamp, or '' when unknown. */
export const APP_BUILD_DATE: string = readDefine(
  typeof __APP_BUILD_DATE__ === 'undefined' ? undefined : __APP_BUILD_DATE__,
  '',
);

export type BuildMode = 'development' | 'production';

/** Vite build mode: `development` under `pnpm dev`, otherwise `production`. */
export const APP_BUILD_MODE: BuildMode =
  import.meta.env.MODE === 'production' ? 'production' : 'development';

/** Display label: `v0.10.0`, or `dev` for unreleased builds. */
export function formatVersionLabel(version: string): string {
  const v = version.trim();
  return v === '' || v === 'dev' ? 'dev' : v.startsWith('v') ? v : `v${v}`;
}

/** Short commit for display; '' for unknown placeholders (`none`, `unknown`). */
export function shortCommit(commit: string | undefined): string {
  const c = commit?.trim() ?? '';
  return c === '' || c === 'none' || c === 'unknown' ? '' : c.slice(0, 7);
}

/** Parsed build date, or undefined when missing or not a valid timestamp. */
export function parseBuildDate(value: string | undefined): Date | undefined {
  const v = value?.trim() ?? '';
  if (v === '' || v === 'unknown') return undefined;
  const d = new Date(v);
  return Number.isNaN(d.getTime()) ? undefined : d;
}

/** Date-and-time format for build timestamps (formatDate uses toLocaleDateString, which rejects timeStyle). */
export const BUILD_DATE_FORMAT: Intl.DateTimeFormatOptions = {
  year: 'numeric',
  month: 'short',
  day: 'numeric',
  hour: '2-digit',
  minute: '2-digit',
};
