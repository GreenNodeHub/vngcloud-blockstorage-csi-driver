// semantic-release configuration (the "release" job in .gitlab-ci.yml).
//
// Release notes (GitLab release and CHANGELOG.md) list every Conventional Commit since the last tag, grouped by
// type, each with its merge request, author and commit, plus the first paragraph of the commit body.
//
// Plain Node only (no require of npm packages): the CI job runs semantic-release through npx, so packages are not
// resolvable from this directory.
const { execFileSync } = require('node:child_process');

// Shown in the notes, in this order. chore stays hidden: it is the release commit itself.
const types = [
  { type: 'feat', section: 'Features' },
  { type: 'fix', section: 'Bug Fixes' },
  { type: 'perf', section: 'Performance Improvements' },
  { type: 'revert', section: 'Reverts' },
  { type: 'build', section: 'Build System' },
  { type: 'refactor', section: 'Code Refactoring' },
  { type: 'ci', section: 'Continuous Integration' },
  { type: 'test', section: 'Tests' },
  { type: 'docs', section: 'Documentation' },
  { type: 'chore', section: 'Miscellaneous Chores', hidden: true },
  { type: 'style', section: 'Styles', hidden: true },
];

function git(...args) {
  return execFileSync('git', args, { encoding: 'utf8', maxBuffer: 64 * 1024 * 1024 });
}

// Commit -> merge request iid, from the merge commits GitLab writes on the first-parent line
// ("See merge request <project>!<iid>"): every commit the merge brought in belongs to that MR.
function mergeRequestsByCommit() {
  const byCommit = {};
  let log;
  try {
    log = git('log', '--first-parent', '--merges', '--format=%H%x00%B%x1e');
  } catch {
    return byCommit; // no history (shallow clone): notes without MR links
  }
  for (const record of log.split('\x1e')) {
    const [sha, body = ''] = record.trim().split('\x00');
    const mr = /See merge request \S+!(\d+)/.exec(body);
    if (!sha || !mr) continue;
    for (const commit of git('rev-list', `${sha}^1..${sha}`).split('\n').filter(Boolean)) {
      byCommit[commit] = mr[1];
    }
  }
  return byCommit;
}

// The first paragraph of the body, on one line, without the lines GitLab adds.
function bodyLead(body) {
  const lead = (body || '').split(/\n\s*\n/)[0] || '';
  if (/^(See merge request|\(cherry picked from|Merged-by:|Co-authored-by:)/i.test(lead.trim())) return '';
  const line = lead.replace(/\s+/g, ' ').trim();
  return line.length > 300 ? `${line.slice(0, 297)}...` : line;
}

const mrUrl = '{{@root.host}}/{{@root.owner}}/{{@root.repository}}/-/merge_requests/{{mr}}';
const commitUrl = '{{@root.host}}/{{@root.owner}}/{{@root.repository}}/-/commit/{{hash}}';
const commitPartial =
  '*{{#if scope}} **{{scope}}:**{{/if}} {{#if subject}}{{subject}}{{else}}{{header}}{{/if}}' +
  ' ({{#if mr}}[!{{mr}}](' + mrUrl + '), {{/if}}{{#if author.name}}{{author.name}}, {{/if}}' +
  '[{{shortHash}}](' + commitUrl + '))\n' +
  '{{#if lead}}\n  {{lead}}\n\n{{/if}}';

let mrs;
function finalizeContext(context) {
  mrs = mrs || mergeRequestsByCommit();
  for (const group of context.commitGroups || []) {
    group.commits = group.commits.map((commit) => ({ ...commit, mr: mrs[commit.hash], lead: bodyLead(commit.body) }));
  }
  return context;
}

module.exports = {
  // One line for every farm (the same image runs on the old and the new platform): released from main only.
  branches: ['main'],
  // https, not the runner's http:// origin: @semantic-release/git pushes with RELEASE_TOKEN in this URL.
  repositoryUrl: `https://${process.env.CI_SERVER_HOST}/${process.env.CI_PROJECT_PATH}.git`,
  tagFormat: 'v${version}',
  plugins: [
    ['@semantic-release/commit-analyzer', {
      preset: 'conventionalcommits',
      // Toolchain and dependency bumps carry the security fixes into the images.
      releaseRules: [{ type: 'build', release: 'patch' }],
    }],
    ['@semantic-release/release-notes-generator', {
      preset: 'conventionalcommits',
      presetConfig: { types },
      writerOpts: { commitPartial, finalizeContext },
    }],
    ['@semantic-release/changelog', { changelogFile: 'CHANGELOG.md' }],
    ['@semantic-release/git', { assets: ['CHANGELOG.md'], message: 'chore(release): ${nextRelease.version}' }],
    '@semantic-release/gitlab',
  ],
};
