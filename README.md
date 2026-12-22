# forge

GitHub & GitLab for [flint](https://flint-editor.github.io/flint): pull and merge requests in the
panel bar. Review, comment, resolve threads, approve and merge, see checks and re-run them, with
the review's threads on the lines of flint's own diff tab.

## Features

- **Sidebar** (the pull-request icon in the panel bar): the remote and the account in use, this
  branch's pull request (checks, approvals, open threads), and the lists: Review requested, Created
  by me, Assigned to me, All open. While a pull request's Files changed shows, its files are listed
  the way Source Control lists them.
- **Pull request tab**: Overview (description, comments, reviews, threads, merge readiness,
  reviewers, labels), Commits, Checks and Files changed. Its bar stays on top with three actions at
  the right:
  - **Comment** posts to the conversation.
  - **Approve ▾** submits a review (approve, request changes or comment) with a summary and the
    pending line comments. On your own pull request this is **Manage ▾**: ready for review or
    convert to draft, update branch, request reviewers, edit title, close, reopen.
  - **Merge ▾**: the methods the repository allows, delete the branch, merge when ready
    (auto-merge; GitLab: when the pipeline succeeds).
- **Review in flint's diff**: a file's changes open in flint's diff tab (unified or side by side)
  with each thread on its line. Click a thread to reply or resolve it. Alt+C (or the + by a line)
  writes a line comment, added to your pending review or posted at once.
- **Checks**: by workflow (GitHub Actions) or pipeline stage (GitLab), with each check's result,
  duration and summary. A job's log shows inline (its end) or whole in a tab. Re-run a job, a run's
  failed jobs or the whole run, or every failed run at once.
- **Hosts and accounts**: github.com, GitHub Enterprise Server, gitlab.com and self-managed GitLab.
  The remote's host decides which. Hosts gh or glab are signed in to count too, as do
  `FLINT_FORGE_GITHUB_HOSTS` and `FLINT_FORGE_GITLAB_HOSTS` (comma-separated). Several accounts per
  host: the first that can open the repository is used, and **Switch Account** picks another.
- **Check out** a pull request's branch in a terminal tab (`gh pr checkout`, `glab mr checkout`,
  else `git fetch` and `git checkout`).

Commands (command palette): GitHub & GitLab: Pull Requests, This Branch's Pull Request, Refresh,
Sign In with a Token, Sign Out, Switch Account, Switch Remote, Open on the Web.

## Signing in

- **gh**: flint's sandbox keeps extensions out of the system keychain, where gh keeps its tokens.
  **Import from gh** runs `gh auth token` for each of gh's accounts in a terminal tab (as you). The
  tokens go to the extension's state folder, from there into flint's secrets (the keychain), and the
  files are deleted. Tokens are never shown on screen.
- **A token**: **Sign in with a token** takes a personal access token (GitHub: `repo`, `read:org`;
  GitLab: `api`) and keeps it in flint's secrets.
- **The environment**: `GH_TOKEN` or `GITHUB_TOKEN` (github.com), `GH_ENTERPRISE_TOKEN`
  (GitHub Enterprise), `GITLAB_TOKEN` or `GL_TOKEN`, and glab's token for the host.

## Requirements

- flint with extension views in the panel bar (`place = rail`) and the `diff-notes` feature, which
  puts the threads in the diff. Without diff-notes everything else works, and threads show in the
  pull request tab only.
- A project whose remote is on GitHub or GitLab.
- macOS on Apple silicon or Linux x86-64 (the targets the manifest names).

What it asks for (`[needs]`):
- read access to your home folder (gh's and glab's config) and to the repository through flint
  (whether a pull request's commits are here)
- network (the hosts' APIs)
- terminal tabs: check out, import gh's accounts, and fetch a pull request's commits for the diff
  all run there, as you
- running `gh` and `glab`
- flint's secrets, for the tokens

## Install in flint

1. Click the **extensions button** in flint's title bar (or open the Extensions page from the command
   palette).
2. Choose **Install from GitHub…** and enter `flint-editor/forge` (`flint-editor/forge@vX.Y.Z` pins
   a version).
3. flint downloads the latest release's archive for your system, checks it against the release's
   `sha256sums.txt`, shows the version and what the extension asks to do, and asks. Click
   **Add extension**.

Without network access, download `forge-TARGET.tar.gz` for your system from the
[latest release](https://github.com/flint-editor/forge/releases/latest) and use **Install from
archive…**.

## Build from source

Needs Go 1.25.

```sh
go vet ./... && go test ./...
go build -o bin/forge-macos-arm64 .      # or bin/forge-linux-x86_64 on Linux
tests/check.sh                           # the protocol's conformance checker
```

To try a local build, lay it out as flint installs it (`sh tests/layout.sh DIR`, then put the
program in `DIR/bin/`) and use **Install from folder…** on the Extensions page, or **Link a folder…**
for development (rebuild, then Restart the extension).

A file named `demo` in the extension's state folder shows sample data instead of a host. Its first
line is the login to act as. An optional second line, `HEAD BASE PATH LINE`, points the sample pull
request at real commits of the project, so Open diff can be tried in flint's diff tab.

`go test -tags live -run Live -v .` reads a real repository (`FORGE_DIR` a clone, `FORGE_PR` a
number) with the accounts this machine has; it changes nothing.

## License

MIT, see [LICENSE](LICENSE).

## Releasing

1. Raise `version` in `extension.ini` (for example `version = 1.2.3`) and commit it to `main`.
2. Tag that commit with the same version and push the tag:

   ```sh
   git tag v1.2.3
   git push origin v1.2.3
   ```

The release workflow (`.github/workflows/release.yml`) runs the tests, then builds the program for
each target the manifest names. It packs each target as `forge-TARGET.tar.gz` and publishes the
archives with `sha256sums.txt` and a build attestation.
