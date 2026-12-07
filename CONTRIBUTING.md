# Contributing

Thanks for your interest in the Plivo CLI.

## How to contribute

This repository is the official, Plivo-maintained distribution of the CLI and is **read-only for the community**. We don't accept external pull requests.

We maintain the CLI as a curated surface — each command's shape, output schema, and error envelope is part of a stable contract for AI coding agents and automation scripts. External PRs would fragment that contract, so we triage requests through issues and ship them ourselves.

- **Found a bug?** Open a [bug report](https://github.com/plivo/plivo-cli/issues/new/choose).
- **Want a feature?** Open a [feature request](https://github.com/plivo/plivo-cli/issues/new/choose). Before filing, please check [CHANGELOG.md](CHANGELOG.md) — it may already be shipped.
- **Found a security issue?** Please follow [SECURITY.md](SECURITY.md) — do not file a public issue.

Clear, reproducible issues are the most valuable contribution you can make. Include your `plivo --version`, OS/architecture, the exact command, and the output.

### Triage and release cadence

Issues are triaged weekly. Critical bug fixes ship as patch releases as needed; accepted features ship in the next minor release.

Releases follow [Semantic Versioning](https://semver.org); see [CHANGELOG.md](CHANGELOG.md) for what changed in each one. Now that v1.0 has shipped, breaking changes to the command surface wait for a major version. Release artifacts are built from `main`, signed, and published to GitHub Releases; maintainers cutting one should follow [RELEASING.md](RELEASING.md).

## Development (for Plivo maintainers)

Requirements: Go (see `go.mod` for the pinned version). The CLI is a pure-Go, statically linked binary (`CGO_ENABLED=0`).

```bash
# Build the public binary
go build .

# Test (race detector)
go test ./... -race

# Formatting + vet
gofmt -l .
go vet ./...

# Regenerate command help snapshots after any command-tree change
go test ./cmd/ -update

# Regenerate the public command reference
make docs
```

### Skills layout

Each agent skill is a folder, `skills/plivo-*/`, holding a `SKILL.md` and, for some, reference files beside it. Those folders are the source: the binary embeds every file in them (`skills/embed.go`), and the Gemini extension and `npx skills add` read them as they are. Edit those files, then run `make plugin-skills skill-hashes` (after `git fetch origin`). A new reference file must not start with `.` or `_`, which the embed skips (`TestEmbeddedFilesMatchDisk`), and a skill with more than a `SKILL.md` needs its file list in `skills.sh` (`TestSkillsShFileLists`).

`plugin/skills/` (the plugin marketplaces: Cursor, Codex and others) and `antigravity/plivo/skills/` (Google Antigravity) are copies that `make plugin-skills` writes. Those tools install from fixed folders and cannot follow links out of them, so the copies stay. `TestPluginSkillsMatchBundled` fails when one is stale, and `.gitattributes` makes GitHub fold them in a PR diff: review the files in `skills/`.

### When QA finds a bug

`make qa` runs the QA suite (`cmd/qa_*_test.go`), and CI runs it on every pull request as `qa-suite`. It runs every command in-process against a local server, with nothing set from your `PLIVO_*` variables and no network, and checks what each command sends, its exit code and its output. It ends with how many checks each pending finding skipped.

- **Add a case** for each finding to the round's table, `cmd/qa_r<N>_test.go`, named `r<N>/<QA's id>`: the command QA ran, the API's answer if it matters, and what must happen now (the requests sent, the exit code, text that must or must not be printed; for docs and skills, key terms with `qaLineHas`, not whole sentences). Check that it fails without the fix. A new round gets its own file and `r<N>Cases()`, added to the list in `TestQA_regressions` (`cmd/qa_test.go`).
- **Not fixed yet?** Add the id to `qaPending` in `cmd/qa_test.go`, with what is still wrong and the pull request with its fix (`(#123)`, or `(no fix yet)`). A pending case still runs: it is skipped while it fails and fails the suite once it passes, so the pull request with the fix deletes the entry.
- **A new command** needs a sample invocation in `cmd/qa_samples_test.go` (or a reason in `qaLocalOnly`), so the sweeps run it: odd IDs, `--dry-run`, `--yes` on deletes and spends, secrets in every output format, tokens in debug output, API errors and exit codes. A fix that changes a sample's flags puts the new sample in `qaAfterFix`.
- **What the CLI sends and reads** is held to the Plivo Go SDK in `cmd/testdata/plivo-go` (`make sdk-params SDK=<checkout>` regenerates `requests.json`). What it finds today is listed in `qaKnownGaps`, under a pending finding; each gap must still turn up, so a fix deletes its gaps along with its `qaPending` entry.
- **What works and must keep working** goes in `cmd/qa_keep_test.go`.

### Command grammar

User-facing commands follow `plivo <service> <resource> <verb>` (for example `plivo voice calls list`); messaging is the shorter `plivo messaging send` (protocol via `--type`).

By contributing you agree to abide by our [Code of Conduct](CODE_OF_CONDUCT.md).
