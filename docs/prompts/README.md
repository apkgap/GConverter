# Prompt Archive — every dispatch brief used to build GConverter

This folder stores the **verbatim prompts** the orchestrator used to dispatch each AI
agent in this project (Qwen3.8-Flash agents on the Charmbracelet Crush CLI). Together
with the user-authored methodology briefs in [`documentation/prompts/methodology/`](../../documentation/prompts/methodology/), they let
anyone reproduce the entire process.

Reading order / pipeline:

| # | File | Stage | Produced |
|---|---|---|---|
| 01 | `01_phase1_engine.md` | Phase 1 analyst 1/3 | `documentation/specifications/01_COMPRESSION_ENGINE.md` |
| 02 | `02_phase1_presets_files.md` | Phase 1 analyst 2/3 | `documentation/specifications/02_PRESETS_AND_FILES.md` |
| 03 | `03_phase1_queue_system.md` | Phase 1 analyst 3/3 | `documentation/specifications/03_QUEUE_AND_SYSTEM_CONTRACT.md` |
| 04 | `04_phase15_audit_blueprint.md` | Phase 1.5 hostile auditor | `documentation/specifications/00_MASTER_BLUEPRINT_GO_WAILS.md` + `documentation/reports/AUDIT_REPORT.md` + fixes to 01–03 |
| 05 | `05_phase2_stage0_foundation.md` | Phase 2 foundation lock | `go.mod`, `internal/domain`, frontend scaffold |
| 06 | `06_phase2_workerA_config.md` | Phase 2 builder A | `internal/config`, `internal/pathutil`, `internal/diagnostics` |
| 07 | `07_phase2_workerB_engine.md` | Phase 2 builder B | `internal/converter`, `internal/engine`, `internal/clipboard` |
| 08 | `08_phase2_workerC_shell_ipc.md` | Phase 2 builder C | `main/app.go`, `internal/ipc`, `internal/shell`, `cmd/shell-launcher`, `assets/i18n` |
| 09 | `09_phase2_workerD_frontend.md` | Phase 2 builder D | `frontend/src` |
| 10 | `10_phase3_qa_release.md` | QA engineer | `documentation/reports/QA_RELEASE_REPORT.md`, release exes *(queued)* |
| 11 | `11_race_hardening.md` | post-release | data-race fixes, race-proven rebuild *(queued)* |
| 12 | `12_rebrand_gconverter.md` | post-release | GConverter rename + registry separation *(queued)* |
| 13 | `13_shell_reconciliation.md` | post-release | merge of an external session's shell rewrite + root-command hotfix *(queued)* |
| 14 | `14_middleware_distribution.md` | post-release | `internal/mwmanager` + `documentation/development/MIDDLEWARE_PLAN.md` *(queued)* |

> Archive status: files 01–09 committed verbatim; 10–14 are the post-release dispatch
> briefs (QA gates, race hardening, rebrand, shell reconciliation, middleware) and will be
> added verbatim in the next docs batch before the initial git commit — nothing referenced
> here will be missing from the repo at commit time.

Notes for faithful reproduction:

* Agents 01–03, 06–09 ran **in parallel** with strictly non-overlapping write scopes.
* Every prompt embeds the same ground rules: legacy repo read-only, zero-slop mandate
  (no TODO/stubs/“etc.”), machine-verified counts, verbatim `file:line` citations,
  per-agent checkpoint log files.
* The prompts reference absolute workspace paths from the original machine (a Thai-Unicode
  OneDrive path) — kept unredacted for authenticity; substitute your own workspace root.

The [agent prompts](../../documentation/prompts/agent/) are listed in the [documentation index](../../documentation/INDEX.md).
