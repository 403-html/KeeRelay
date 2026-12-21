# CLAUDE.md

Rules for Claude and other agents in the KeeRelay project.

## Project

KeeRelay is an open-source, self-hosted, offline-first sync service for
KeePass (`.kdbx`) databases. It does not depend on a password manager.

- Every device keeps a full database that you can edit.
- A small Go server runs in Docker on a NAS or a private server.
- Merges are three-way and entry-level. Conflicts are explicit.
- Zero-knowledge: only client devices encrypt, decrypt and merge.
- Changes sync when the device is online again.
- Writes keep revision history, block concurrent writes and can be recovered.
- Clients: background daemon, CLI and system tray client.
- License: AGPL-3.0-or-later. See `LICENSE`.

## Communication

Use this style for docs, code comments, commit messages, PR text and
replies.

- Write short sentences. Use 20 words or less in an instruction and
  25 words or less in a description.
- Write one instruction in each sentence. Start an instruction with the
  verb, for example "Run `make check`."
- Use the active voice. Say who or what does the action.
- Use simple, common words. Give each word only one meaning.
- Use the same term for the same thing every time. Do not use synonyms.
- Use the present tense for facts and the simple past for past events.
- Do not leave out "the", "a" or "an".
- Do not use more than 3 nouns in a row. Rewrite "database entry history
  merge rule" as "the rule for entry history in a merge".
- Write one topic in each paragraph. Use 6 sentences or less.
- Put steps in a numbered list, in the order the reader does them.
- Put a warning or a caution before the step that it is for.

## UI and UX work

- For UI, UX, flow or screen work, use the `ux-laws` skill in
  `.claude/skills/ux-laws/SKILL.md`.
- Use only the UX laws that apply. Tell what is evidence and what is guidance.
- The `ux-laws` skill does not cover Nielsen heuristics or WCAG.
  Do those reviews separately.

## Commits and pull requests

- Do not add `Co-Authored-By` or `Claude-Session` lines to commits.
- Do not add "Requested by" lines, "Generated with Claude Code" footers or
  Claude session links to PR text.
- Keep commit messages short. The subject has 72 characters or less.
  The body has 5 lines or less. Trailers do not count.
- Start each commit subject and PR title with a type:
  `feat:`, `fix:`, `docs:` or `chore:`. A scope is optional.
  Example: `feat(merge): add three-way entry merge`.
- Name branches `type/name` with the same types, for example
  `feat/merge-engine`. Do not use a `claude/` prefix.
- Run `make check` before each commit. All checks must pass.
- Do not push until the maintainer tells you to.

## Checks

- This file describes the rules. Tools enforce them. Do not rely on an
  agent's interpretation to decide if the code is correct.
- `make check` runs the same checks as CI:
  - `make cross`: `go vet` for Linux, Windows and macOS.
  - `go vet` and `go mod tidy -diff`.
  - `golangci-lint` (`.golangci.yml`): gofmt, errcheck, staticcheck,
    revive, mnd (magic numbers), depguard (architecture) and
    complexity limits.
  - `tools/conventions`: comment size, name length, license headers,
    loops that can grow without end and GitHub Actions without a commit
    SHA.
  - `go test -race` for the project and for `third_party/gokeepasslib`.
- `make mutation` runs mutation tests with `gremlins` on `core/merge`,
  `core/vault`, `core/retention`, `core/replica`, `core/status`,
  `core/setup`, `app/relay`, `app/client` and `app/daemon`. It is slow, so
  `make check` does not run it. Run it when you change these packages.
  - The tests of each package must kill 100% of the mutants and reach
    100% of them.
  - A mutant that no test can kill is a sign of code that is too
    complex. Simplify the code. Do not exclude the mutant.
  - A mutant that times out fails the run. Make each loop end by its
    structure, not only by a condition inside it.
  - A loop that appends must use `range` or a counter (`init; condition;
    post`). A mutant can make another loop endless, and it then fills
    the memory of the computer. `tools/conventions` checks this.
  - Run mutation tests only with `make mutation`. Do not run `gremlins`
    directly. On Linux, `make mutation` stops at `MUTATION_MEMORY` (8G)
    with `systemd-run`. A lower limit can kill normal mutants.
- Hooks block forbidden text before it is written:
  - `.githooks/commit-msg` checks each commit message. Run `make hooks`
    once after you clone.
  - `.claude/settings.json` has a Claude Code hook. It blocks a commit,
    PR or issue command with forbidden text in it or in its files.
- `make commits` checks commit messages. `make branch` checks the branch
  name. CI also checks the PR title, the PR text and the PR branch.
- If you add a rule, add a check for it to a tool and to `make check`.
- Agents can review code. Agent reviews add to the checks. They do not
  replace them.

## Architecture

KeeRelay uses a hexagonal architecture. See `docs/architecture.md`.

- `core/` is the domain. It has the merge rules and does no I/O.
- `app/` has the use cases and the ports. A port is an interface.
- `adapter/` implements the ports, for example for files.
- `cmd/` connects the adapters to the use cases.
- Dependencies point inward: `cmd` to `adapter` and `app`, then to `core`.
  `depguard` in `.golangci.yml` enforces this.

## Code

- Go. Use the Go version in `go.mod`.
- Do not implement KDBX encryption. Use `github.com/tobischo/gokeepasslib/v3`.
  The project uses a patched copy in `third_party/`. See
  `third_party/PATCHES.md`.
- Comments: 3 lines or less in each comment block. 80 columns or less.
- Names: use names with 3 or more letters that tell what the value is.
  Only `i`, `j`, `ok`, `id`, `db`, `err` and `t *testing.T` are shorter.
- Numbers: give each number other than 0 and 1 a named constant.
- Complexity: cyclomatic 10 or less, cognitive 15 or less, functions
  60 lines or less. Split a function before you raise a limit.
- Each `.go` file starts with this license header:

  ```go
  // SPDX-License-Identifier: AGPL-3.0-or-later
  // Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>
  ```

- Never log, print or write credentials, field values or attachment data
  to reports, logs or errors. Use entry UUIDs only.
- Never change input databases. Write output to a temporary file, then
  rename it.
- Tests must not use the network.
