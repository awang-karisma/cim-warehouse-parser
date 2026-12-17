// Runs semantic-release for .github/workflows/release.yml.
//   plan:    dry run; writes version/release/target/date to $GITHUB_OUTPUT.
//   publish: commits CHANGELOG.md, tags the release and publishes GitHub notes.
import { execFileSync } from 'node:child_process';
import { appendFileSync } from 'node:fs';
import semanticRelease from 'semantic-release';

const { GITHUB_REF, GITHUB_SHA, GITHUB_EVENT_NAME, GITHUB_OUTPUT } = process.env;
const mode = process.argv[2];
if (!['plan', 'publish'].includes(mode) || !['refs/heads/main', 'refs/heads/dev'].includes(GITHUB_REF)) {
  throw new Error('Run release.mjs plan or publish on main or dev');
}

const git = (...args) => execFileSync('git', args, { encoding: 'utf8' }).trim();
if (git('rev-parse', 'HEAD') !== GITHUB_SHA || git('ls-remote', 'origin', GITHUB_REF).split('\t')[0] !== GITHUB_SHA) {
  throw new Error('Branch moved. Release the latest commit instead.');
}

// Releases continue from the existing v* tags (v0.9.0 and earlier). Without a
// reachable stable tag semantic-release would start over at 1.0.0.
try {
  git('describe', '--tags', '--abbrev=0', '--match', 'v[0-9]*.[0-9]*.[0-9]*', '--exclude', '*-*', 'HEAD');
} catch {
  throw new Error('No stable v* tag is reachable from HEAD. Fetch tags (fetch-depth: 0) before releasing.');
}

const result = await semanticRelease({ dryRun: mode === 'plan' });
if (mode === 'publish') {
  if (!result?.nextRelease) throw new Error('The planned release is no longer available.');
} else {
  const version = result?.nextRelease?.version;
  // A manual run without a bump builds images under a throwaway version and
  // never moves the release tags (latest, dev, X.Y).
  const build = GITHUB_EVENT_NAME === 'workflow_dispatch' ? `0.0.0-build.g${GITHUB_SHA.slice(0, 7)}` : '';
  appendFileSync(GITHUB_OUTPUT, [
    `version=${version || build}`,
    `release=${Boolean(version)}`,
    `target=${GITHUB_REF === 'refs/heads/main' ? 'prod' : 'dev'}`,
    `date=${new Date().toISOString()}`,
    '',
  ].join('\n'));
}
