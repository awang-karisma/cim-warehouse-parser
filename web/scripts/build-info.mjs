// Build metadata baked into the frontend at build time (see vite.config.ts).
// CI and the Docker build pass APP_VERSION, APP_COMMIT and APP_BUILD_DATE;
// local builds fall back to "dev", the git checkout and the current time.
import { execFileSync } from 'node:child_process';

function gitShortSha() {
  try {
    return execFileSync('git', ['rev-parse', '--short=7', 'HEAD'], {
      encoding: 'utf8',
      stdio: ['ignore', 'pipe', 'ignore'],
    }).trim();
  } catch {
    return '';
  }
}

// Placeholders the Go build uses when a value is unknown.
const unset = (value) => {
  const v = value?.trim() ?? '';
  return v === '' || v === 'none' || v === 'unknown' ? '' : v;
};

/** @returns {{ version: string; commit: string; buildDate: string }} */
export function resolveBuildInfo(env = process.env) {
  return {
    version: unset(env.APP_VERSION) || 'dev',
    commit: (unset(env.APP_COMMIT) || unset(env.GITHUB_SHA) || gitShortSha()).slice(0, 7),
    buildDate: unset(env.APP_BUILD_DATE) || new Date().toISOString(),
  };
}

/** Vite `define` entries for the globals declared in src/build-info.d.ts. */
export function buildInfoDefines(info = resolveBuildInfo()) {
  return {
    __APP_VERSION__: JSON.stringify(info.version),
    __APP_COMMIT__: JSON.stringify(info.commit),
    __APP_BUILD_DATE__: JSON.stringify(info.buildDate),
  };
}
