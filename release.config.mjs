// semantic-release configuration. Pushes to `dev` publish prereleases
// (X.Y.Z-dev.N); pushes to `main` publish stable releases. The workflow in
// .github/workflows/release.yml runs scripts/release.mjs in plan (dry-run) and
// publish modes around the Docker image build.
const preset = 'conventionalcommits';
const types = [
  { type: 'feat', section: 'Features' },
  { type: 'fix', section: 'Bug Fixes' },
  { type: 'perf', section: 'Performance' },
  { type: 'revert', section: 'Reverts' },
  { type: 'chore', scope: 'deps', section: 'Dependencies' },
];

export default {
  branches: ['main', { name: 'dev', prerelease: true }],
  tagFormat: 'v${version}',
  plugins: [
    ['@semantic-release/commit-analyzer', {
      preset,
      releaseRules: [
        { breaking: true, release: 'major' },
        { type: 'revert', release: 'patch' },
        { type: 'chore', scope: 'deps', release: 'patch' },
      ],
    }],
    ['@semantic-release/release-notes-generator', { preset, presetConfig: { types } }],
    {
      // Refuse to tag a version other than the one the images were built with.
      verifyRelease(_, { options, env, nextRelease }) {
        if (!options.dryRun && nextRelease.version !== env.APP_VERSION) {
          throw new Error(`Refusing to publish ${nextRelease.version}: built ${env.APP_VERSION}`);
        }
      },
    },
    '@semantic-release/changelog',
    ['@semantic-release/git', {
      assets: ['CHANGELOG.md'],
      message: 'chore(release): ${nextRelease.version}',
    }],
    ['@semantic-release/github', {
      successComment: false,
      failComment: false,
      releasedLabels: false,
    }],
  ],
};
