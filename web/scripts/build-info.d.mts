export interface BuildInfo {
  version: string;
  commit: string;
  buildDate: string;
}
export function resolveBuildInfo(env?: Record<string, string | undefined>): BuildInfo;
export function buildInfoDefines(info?: BuildInfo): Record<string, string>;
