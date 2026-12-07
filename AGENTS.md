# AGENTS.md

Mixyun is a fork of MixMusic (`upstream`: fzn0x/mixmusic). Its own
repository is `origin`: Shizuku11451/mixyun.

## Landing changes

Every change reaches `main` through a pull request, never by pushing `main`:

1. Commit on a branch, never on `main`.
2. Push the branch to `origin`: `git push -u origin <branch>`.
3. Open the pull request against the fork's `main`, naming the repository:
   `gh pr create --repo Shizuku11451/mixyun --base main --head <branch>`.
4. Wait for CI (`ci.yml`, Go on Linux, Windows and macOS) to pass, then merge.
   `main` has no branch protection: a red CI does not stop the merge, so check
   it first.

## Taking from upstream

Mixyun is an independent fork: upstream is never merged whole. Its code has
diverged too far (NetEase Cloud Music added beside YouTube Music and Spotify,
our own lyrics and i18n), so upstream's work comes over by porting, in batches.
Mixyun keeps all three services, and local files and Navidrome, on every
platform it ships: a commit for YouTube Music or Spotify is in scope like any
other.

1. `git fetch upstream` (add it first if missing:
   `git remote add upstream https://github.com/fzn0x/mixmusic`).
2. Review `git log --no-merges <reviewed>..upstream/main`, where `<reviewed>`
   is the marker below. Port the fixes and the features Mixyun wants,
   Android phones included (plan: issue #63); leave iPhone, iPad, tablets
   and TV, and languages other than Simplified Chinese. Before leaving a
   commit as one Mixyun already has, or doesn't need, check Mixyun's code
   and README: a guess about its scope drops whole batches.
3. Port each commit with `git cherry-pick -x <hash>`, on a branch, landing as
   above. Conflicts in `locales/` over upstream's other languages resolve by
   deleting those files; the new strings go into `en.json` and `zh-Hans.json`.
   New Go files from upstream's root app package belong in `cmd/mixyun/`.
4. In the same pull request, move the marker to the newest upstream commit
   reviewed.

Upstream reviewed through: `5ac95179` (#749, 2026-11-16).
