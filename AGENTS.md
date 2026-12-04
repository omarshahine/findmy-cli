## Clawpatch Code Review

This repo uses [Clawpatch](https://clawpatch.ai) for local automated code review. Keep `.clawpatch/` ignored; it is generated runtime state containing features, findings, reports, runs, and patch attempts.

Standard workflow:

```bash
clawpatch doctor
clawpatch init          # first time only
clawpatch map
clawpatch review --limit 10
clawpatch report --output .clawpatch/reports/summary.md
clawpatch show --finding <id>
clawpatch fix --finding <id>
clawpatch revalidate --finding <id>
```

If this repo needs hand-authored feature coverage, keep those curated definitions in `tools/clawpatch/features/` and sync/copy them into `.clawpatch/features/` before review. Do not commit `.clawpatch/` generated state.


<!-- BEGIN CLAUDE MEMORY IMPORT: -Users-omarshahine-GitHub-findmy-cli -->
## Imported Claude Project Memory

Durable memory promoted from `~/.claude/projects/-Users-omarshahine-GitHub-findmy-cli/memory` during the AGENTS.md migration. Keep this section current when project-specific operating knowledge changes.

### memory/MEMORY.md

- [Homebrew tap auto-bump](homebrew-tap-autobump.md) — 6 formulas self-update on v* tag via per-repo workflow + HOMEBREW_TAP_TOKEN (in chezmoi)

### memory/homebrew-tap-autobump.md

---
name: homebrew-tap-autobump
description: How omarshahine/homebrew-tap formulas auto-update on release
metadata: 
  node_type: memory
  type: project
  originSessionId: be5786e9-1fd7-4b4a-9486-e20512188e64
---

`omarshahine/homebrew-tap` (cloned at `~/GitHub/homebrew-tap`) holds 6 formulas, each built from the source tarball (no bottles):
- findmy-cli (Go+Swift), aqara-cli (Python), lutron-cli (Python), apple-pim-cli (Swift), daikin-cli (Go), trakt-cli (Go)

Each source repo has `.github/workflows/publish-homebrew.yml`, triggered by `v*` tags. Publishing accepts only `v` followed by numeric dot parts and an optional `-prerelease` containing letters, digits or dots, for example `v1.2` or `v1.2.3-beta.1`; all other tag formats fail explicitly. It computes the GitHub source tarball sha256 and pushes a `url`+`sha256` bump to the tap. The updater validates and updates only the primary app `url`/`sha256` pair outside resource blocks, preserving vendored dependency resources.

Gated on repo secret `HOMEBREW_TAP_TOKEN`: a fine-grained PAT scoped ONLY to `homebrew-tap` with Contents: read/write (the default GITHUB_TOKEN can't push cross-repo). Stored in chezmoi as `HOMEBREW_TAP_TOKEN` in `~/.secrets-macbook-pro.env`. The SAME token value is set as a secret on all 6 source repos — reusable because it grants access to the tap, not the source repo.

To add a new project to the tap, write the formula and copy both `.github/workflows/publish-homebrew.yml` and `scripts/update-homebrew.py` into the new source repo at those same paths. The workflow requires the updater in the tagged source tree. Set `FORMULA_PATH` to the formula name, which may differ from the repo name (for example, `trakt-plugin` uses `Formula/trakt-cli.rb` and `apple-pim` uses `Formula/apple-pim-cli.rb`). Then run `printf '%s' "$HOMEBREW_TAP_TOKEN" | gh secret set HOMEBREW_TAP_TOKEN --repo omarshahine/<repo>` after sourcing the env.

apple-pim-cli formula note: Homebrew's build sandbox blocks network, so the formula vendors swift-argument-parser as a `resource` and `inreplace`s Package.swift to a local `.package(path:)` for an offline `swift build`. Verified to compile all 4 binaries (calendar/reminder/contacts/mail-cli).

<!-- END CLAUDE MEMORY IMPORT: -Users-omarshahine-GitHub-findmy-cli -->
