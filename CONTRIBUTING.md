# Contributing to KeeRelay

Thank you for your help. This file tells you how contributions work in
this repository.

## Before you start

1. Open an issue before a large change. Describe the problem and your
   idea. A large change is a new feature, a change to the merge rules, a
   change to a file format or a change to a public API.
2. Wait for a maintainer to agree on the approach.
3. Small fixes, such as a typo or a failing test, do not need an issue.

## Set up

1. Install the Go version in `go.mod`.
2. Clone the repository.
3. Run `make hooks`. This turns on the git hooks in `.githooks`.
4. Run `make check`. All checks must pass before you change code.

## Make a change

1. Make a branch with the name `type/name`, for example
   `feat/merge-engine` or `fix/report-order`. The types are `feat`,
   `fix`, `docs` and `chore`.
2. Make your change. Add or change tests for it.
3. Run `make check`.
4. Make commits with a short subject that starts with the type, for
   example `fix(merge): keep tombstones of kept groups`.
5. Push the branch and open a pull request.

The rules for code, comments, commits and pull requests are in
[CLAUDE.md](CLAUDE.md). Tools enforce these rules. If a check fails,
read its message, fix the problem and push again.

## Pull requests

- Keep each pull request to one topic.
- Start the title with the type, as for commits.
- Tell what changed and why. Tell how you tested it.
- Link the issue, for example `Fixes #12`.
- CI runs `make check` and checks the title, the text and the branch
  name. A maintainer reviews the pull request when CI passes.

## Security and secrets

- Never put a real database, password, key file or other secret in an
  issue, a pull request or a test. Use test databases with test
  passwords only.
- Report a security problem in private to the maintainer at
  t.stepien@fireside.sh. Do not open a public issue for it.

## AI-assisted contributions

We welcome contributions made with the help of artificial intelligence
(AI), including contributions generated entirely by AI and reviewed by a
person.

Quality is a shared responsibility. The use of AI does not change that.

When you submit a contribution, you take responsibility for its content,
regardless of how you created it. AI is a tool, not a substitute for
accountability.

Before you submit a contribution:

- Understand the changes and their purpose.
- Review and verify the content.
- Verify technical claims, examples, and references.
- Make sure that the contribution complies with the project license and
  guidelines.
- Be prepared to explain your decisions, answer questions, and address
  review feedback.

Do not submit content that you have not reviewed or do not understand.
"AI wrote it" is not a justification for errors, incorrect information,
or poor quality.

Maintainers evaluate all contributions against the same quality
standards, regardless of the tools used to create them. Contributors,
reviewers, and maintainers share responsibility for the quality of this
project.

You can delegate the work, but not the responsibility.

### Why the repository has no agent attribution

Commits and pull requests in this repository do not name AI tools. They
have no `Co-Authored-By` lines for agents, no "Generated with" footers
and no links to agent sessions. The checks block this text.

The reason is the rule above. The person who submits a contribution is
responsible for it. The history must show that person, not the tool.
An agent line can make it look as if the tool shares the
responsibility. It does not.

This does not go against the license. The AGPL requires that copies
keep the copyright and license notices. An agent line in a commit is
not a copyright notice. It is data about the commit. Never remove a
copyright or license notice that is in a file, for example in
`third_party/`.

You can use any tool that you want. You do not have to tell us which
tool you used. If you want to, write it in the pull request text in
your own words.

## License

KeeRelay uses the GNU Affero General Public License, version 3 or later.
See [LICENSE](LICENSE). When you contribute, you agree that your
contribution uses the same license. You must have the right to give
your contribution under this license.

## Releases

Only a maintainer makes a release. `.github/workflows/build.yml` builds it.

| Release | How to make it | Server image |
| --- | --- | --- |
| `edge` | Merge to `main`. | `edge` |
| `v0.1.0` | Push a tag such as `v0.1.0`. | `latest`, `v0.1.0` |

There is one `edge` prerelease. Each new build replaces its files. A
version stays as it is.

1. Select a commit on `main`. The workflow refuses other commits.
2. Make the tag and push it:

   ```sh
   git tag v0.1.0 origin/main
   git push origin v0.1.0
   ```

3. The workflow runs `make check` and publishes the release only if it
   passes.
