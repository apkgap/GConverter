# BUILDLOG_SHELL — internal/shell reconciliation + root-settings-command hotfix (2026-11-29)

Scope owner: reconciliation agent (Crush). Write scope honoured: `internal/shell/**`,
this log, and one appended open-issue note in `documentation/history/PROGRESS.md`. NOTHING else touched
(no `internal/converter`, `internal/mwmanager`, `app*.go`, `main.go`, `frontend/**`,
`internal/domain`, `docs/**`, `go.mod`, `FileConverter/`). No git commits made.

---

## 0. Repro status vs. the dispatch brief

The brief reported `go test -count=1 ./internal/shell/...` FAILING with 4 tests
(`TestRegistryStoreRealHKCU` root label empty, `TestBuildVerbTreeShape` missing
`Classes\*\shell\GConverter\Audio|` category label, `TestBuildVerbTreeDirectoryExtendedAndIcons`
no Icon on preset leaves, `TestRegisterSyncUnregisterCycle` class `*` label empty).

Measured on arrival: **the suite was already GREEN** (`ok github.com/apkgap/gconverter/internal
shell 0.591s`, 15/15 PASS, no cached run — `-count=1`). File mtimes explain why the brief was
stale: the editing IDE touched the IMPLEMENTATION first (`register.go` 00:29:20, `registry.go`
00:29:07, `store_windows.go` 00:29:17, `store_other.go` 00:29:08, `verbs.go` 00:29 batch), which
broke the old-shape tests — the state the brief sampled — and then rewrote the TESTS to its new
shape (`registry_real_test.go` 01:35:49; `verbs.go` + `verbs_entries_test.go` re-saved together
at 01:59:44/45), restoring green. The one genuine module-wide failure observed at baseline was
`internal/mwmanager` (other agent's work area, transient — green again by session end; untouched).

The remaining REAL gaps were contract gaps, not red tests:

1. Contract §1 — the root `"(Default)" = "GConverter"` label had been **deleted** by the edit
   (and the package doc asserted the opposite: “MUST NOT set (Default)”).
2. Contract §5/§6 — the live-registry hotfix (root `\command` → `"…gconverter-launcher.exe"
   --settings`) existed **neither in source nor in the live registry** (see § 2 forensics).

## 1. What the other IDE actually changed (forensic delta vs. documented last-shape)

No git history exists in `file-converter-go` (zero commits), so the delta was reconstructed by
diffing current behaviour against (a) `documentation/history/BUILDLOG_C.md` “ACTUAL” registry layout, (b)
`documentation/reports/QA_RELEASE_REPORT.md` § 9 (G6) + Rebrand addendum R2/R6 (the 161-subkey live verification),
and (c) the live HKCU trees (`reg.exe query /s`, read-only; dumps in
`%TEMP%\gc_star2.txt`).

| # | Delta found | Evidence / verdict |
|---|---|---|
| 1 | **Verb-entry shape rewritten**: every cascading node moved from direct `\shell\GConverter\<Name>` keys to numbered `\shell\GConverter\shell\NN_<Name>` subkeys; labels moved from the `(Default)` value to `MUIVerb`; `SubCommands=""` added to every cascade parent; `MultiSelectModel=Player` added to leaves; `CommandFlags=0x20` (ECF_SEPARATORBEFORE) on `99_ConfigurePresets`. | Live tree (registered 2026-11-29 ≈03:03 local, 33 subkeys/class) matches this shape exactly — it is what the last live-green build actually shipped. **KEPT.** |
| 2 | **16-item cumulative budget**: new `buildBalancedCompactTree` — when the catalog exceeds `MaxShellSubItems` (16), emits Images(5)/Video(3)/Audio(3)/To Pdf/Configure (16 cumulative) instead of all 76 presets. | Explains the live 33-subkey vs. rebrand-era 161-subkey tree. Fixes silent shell32 dropping of items #17+ (Audio/Documents/Configure were being dropped before). Self-consistent and live-verified. **KEPT.** |
| 3 | **Root `(Default)` label REMOVED** + package doc claimed a cascading root must never set Default. | Breaks contract §1 / PROGRESS NAME MAPPING (“label GConverter”) and the QA-era `TestRegistryStoreRealHKCU` root-label pin — this is exactly the `TestRegistryStoreRealHKCU`/`TestRegisterSyncUnregisterCycle` “root label empty — file not found” symptom the brief sampled. **RESTORED** (§ 3.1). |
| 4 | Folder/leaf `(Default)` labels removed (labels now via MUIVerb only). | Kept (their shape): MUIVerb is Windows' canonical label source for SubCommands cascades; adding Defaults on command-less folder keys would resurrect the ERROR_NO_ASSOCIATION click bug on every submenu header. Documented as a deliberate single-shape choice (§ 2.2). |
| 5 | **Icons**: leaf/folder `Icon = "<exe>,0"` gated on `DisplayPresetIcons` — absent in the 00:29 intermediate state (the sampled `TestBuildVerbTreeDirectoryExtendedAndIcons` failure), restored in the 01:59 pass binding to the MAIN EXE (`exePath + ",0"`), root/folders/leaves/settings all gated correctly. | Compatible with contract §3 + BUILDLOG_C “Icon=<exe>,0” + live root Icon (`…\gconverter.exe,0`). **KEPT as-is** (see judgment J-3 on “launcher icon” wording). |
| 6 | `register.go`: `extensionPath` argument-slot now understands a LAUNCHER path (`isLauncherBinaryPath`) and re-resolves exe/launcher siblings; app `Path` value therefore records the MAIN EXE even when `--register-shell-extension` is handed the launcher (fixes the R2.2 clobbered-Path self-spawn hazard at the writer). Unregister courtesy rules (`commandReferencesOurBinary`, `assertManagedPath`/`assertManagedDeletionPath` split, legacy app key never written/deleted) are UNCHANGED. | Contract §4 + registry-separation contract intact. **KEPT.** |
| 7 | `registry.go`/`store_windows.go`/`store_other.go`: `NewRegistryStoreAt` test-root seam on both platforms, recursive `deleteTreeRecursive` (regdelete is not transitive here), `processEnsureMultiSelectLimit` (raises Explorer `MultipleInvokePromptMinimum` to 4096 ONLY when `store.base == defaultStoreBase()` — never during isolated test runs). Guards semantics unchanged; legacy `Software\FileConverter` still refused by `assertManagedPath` even for deletions. | Compatible hardening. **KEPT.** `store_other.go` was left un-formatted by the editor; fixed by `gofmt -w` (whitespace only). |
| 8 | Test-root pattern moved to `HKCU\Software\gconverter-tests\run-<rand>` (the old `file-converter-go-tests` survives only in a stale comment in `store_windows.go`). | Verified NO pollution: live `shell\GConverter` key last-write timestamps are byte-identical before/after `-count=3` runs, and both test-container keys are absent post-run (self-cleaning defer). |

## 2. Shape decision (contract §2: “both sides must agree on ONE shape”)

**Kept the other IDE's shape** — MUIVerb-labelled `\shell\NN_` cascade + SubCommands="" +
16-item balanced compaction — because it is (i) what the LIVE registry was last registered with
today and QA-verified (G6 + `tests/stress/contextmenu_test.go` were both already rewritten to
it), (ii) strictly better (fixes the shell32 16-item silent-drop bug), and (iii) self-consistent
across implementation + unit tests + real-registry tests + stress harness + live machine. Reverting
to the BUILDLOG_C `(Default)`-label shape would instead have diverged source from the shipped,
working UX and from the untouched (out-of-scope) stress test.

The ONE place their shape conflicts with the non-negotiable contract is the root label — resolved
by restoring `"(Default)" = "GConverter"` **alongside** `MUIVerb` (§1: “MUIVerb set as before”),
which is exactly what the §5 root `\command` enables: a Default label is only safe on a key that
owns a `\command`, and the root now does. The package doc rule 1 was rewritten to state this
rule + root exception, so the next reader does not “fix” it back.

Folder nodes keep MUIVerb-only labels (no `(Default)`): they own no command, and a Default on a
command-less parent is precisely the ERROR_NO_ASSOCIATION trap. Tests assert this both ways.

### 2.1 Root-command hotfix diff (contract §5/§6 — NEW behaviour)

`verbs.go` — every class root (`*`, `Directory`, `Drive`) tree now additionally emits:

```go
out = append(out,
    VerbEntry{Key: rootKey, Name: DefaultRegValue, Value: MenuTitle},   // §1 label, restored
    VerbEntry{Key: rootKey, Name: MUIVerbValueName, Value: MenuTitle},
    VerbEntry{Key: rootKey, Name: SubCommandsValueName, Value: ""},
    VerbEntry{Key: rootKey, Name: MultiSelectModelValueName, Value: MultiSelectModelPlayer},
)
…
verbTarget := launcherPath
if verbTarget == "" { verbTarget = exePath }
if verbTarget != "" {                                                 // §5/§6 hotfix
    out = append(out, VerbEntry{Key: commandRel(rootKey), Name: DefaultRegValue,
        Value: QuoteExe(verbTarget) + " --settings"})
}
```

i.e. `HKCU\Software\Classes\{*,Directory,Drive}\shell\GConverter\command` `(Default)` =
`"<full path to gconverter-launcher.exe>" --settings` (quoted; launcher-first, main-exe fallback —
same resolution the preset leaves use). `cmd/shell-launcher` already handles `--settings`
standalone (`main.go` `hasSettingsFlag` → pipe-forward or spawn main exe), so the click works.

Propagation is structural: `Register` and `SyncFromPresets` both write exactly `BuildVerbTree`
output, and `Unregister` `DeleteTree`s the class root — the `\command` child dies with the tree
(memStore prefix delete + real-store recursive delete). `IsRegistered` now also treats the root
`\command` subkey itself as registration evidence, while deliberately keeping a root-without-command
(pre-hotfix) tree “registered” so `SyncFromPresets`/`resyncContextMenu` repair it in place instead
of stranding it (a stricter gate would freeze stale trees, since `app_bound.go` — out of my write
scope — skips resync when `IsRegistered()` is false).

### 2.2 Tests added / changed

- `TestBuildVerbTreeShape`: root `(Default)`=GConverter + root `\command` pinned; the
  “root MUST NOT set (Default)” assertion inverted to “root MUST set it; folders MUST NOT”
  (plus a nested-folder negative).
- `TestBuildVerbTreeDirectoryExtendedAndIcons`: Directory-root label + exe-fallback root
  command pinned (§6); leaf Icon check kept.
- NEW `TestBuildVerbTreeRootSettingsCommandHotfix`: all three classes, launcher path quoting,
  no-launcher exe fallback, no-binary-no-command; Icon gating untouched.
- NEW `TestPreHotfixTreeStaysRegisteredAndRepairs`: pre-hotfix tree → `IsRegistered` true →
  `SyncFromPresets` delivers root label+command → unregister removes them; isolated root
  `\command` alone counts as registered.
- `TestRegisterSyncUnregisterCycle`: per-class root label+command after Register; survival across
  Sync; removal (HKCU **and** HKLM mirror) after Unregister.
- `TestRegistryStoreRealHKCU` (real registry, isolated `Software\gconverter-tests\run-<rand>`
  root, self-cleaning): asserts root `(Default)` = "GConverter", real `…GConverter\command`
  default = quoted launcher `--settings`, and both gone after Unregister. Legacy-tree separation
  assertions unchanged.

## 3. Per-test reconciliation decisions (the 4 originally-sampled failures)

| Test | Sampled failure | Decision |
|---|---|---|
| `TestRegistryStoreRealHKCU` | root label empty (“file not found”) | **Restored contract**: implementation writes root `(Default)`=“GConverter” (not test-deletion of the label check). Hotfix `\command` also pinned here + cleanup asserted. |
| `TestBuildVerbTreeShape` | `Classes\*\shell\GConverter\Audio\|` (per-node Default label) missing | **Kept their shape**: category labels live in MUIVerb under `\shell\NN_` keys (live-verified, cap-safe, self-consistent with the other three test files + stress harness). Contract §2 satisfied via MUIVerb labels; old direct-key/Default shape rejected and the doc now records why. Root exception per §1 added. |
| `TestBuildVerbTreeDirectoryExtendedAndIcons` | no Icon on preset leaves | **Kept their (restored) behaviour** — the 01:59 pass re-bound `Icon=<exe>,0` on leaves/folders/settings under `DisplayPresetIcons`; Extended + exe-fallback command + root label additionally pinned. |
| `TestRegisterSyncUnregisterCycle` | class `*` label empty | **Restored contract** (same as test 1) + extended with §5/§6 root-command lifecycle coverage incl. HKLM mirror removal. |

## 4. Judgment calls (J-list)

- **J-1 (shape)**: kept the other IDE's numbered `\shell\NN_` + MUIVerb cascade rather than
  restoring BUILDLOG_C's `(Default)`-label direct keys — “clearly an improvement AND
  self-consistent” escape clause of contract §2, corroborated by the live-registered tree.
  BUILDLOG_C § “ACTUAL signatures” now describes the PRE-rebrand shape; this log + `verbs.go`'s
  package doc are the current authority for `internal/shell` (docs/ are out of my write scope).
- **J-2 (root Default + SubCommands coexist)**: the root keeps BOTH `(Default)` and `MUIVerb`
  plus `SubCommands=""`; clickability is granted only because the root owns a `\command` (§5).
  Folders/leaves: labels only where Windows needs them (MUIVerb); `(Default)` only on keys that
  own a `\command`. One coherent rule, encoded in the package doc + asserted both directions.
- **J-3 (icon target wording)**: contract §3 says “launcher icon”; implemented as the icon-BEARING
  binary `gconverter.exe,0` (the `rsrc_windows_amd64.syso` app icon ships in the main exe;
  `gconverter-launcher.exe` is built without an icon resource — binding leaves to it would render
  the generic Windows app icon). This matches BUILDLOG_C (“Icon=<exe>,0”), the live root Icon, and
  the other IDE's own 01:59 tests — i.e. “the launcher tree's icon file”, not the launcher PE.
  Documented deviation from the literal reading.
- **J-4 (IsRegistered leniency)**: pre-hotfix trees stay “registered” (repair-friendly); root
  `\command` is additionally accepted as evidence. Chosen because the sole in-repo consumer
  (`app_bound.go` `resyncContextMenu`, out of scope) gates re-sync on this bool — a strict
  command-required rule would silently kill menu resync for existing installs. Documented on the
  method.
- **J-5 (live machine)**: the hotfix is present in SOURCE now, but the live registry as sampled
  has NO root `\command` (nor root `(Default)`) — a click on the root on this machine still shows
  the popup until a re-registration (Register button / `scripts/Install-ContextMenu.bat` /
  `gconverter.exe --register-shell-extension …` with a rebuilt exe) is performed. I deliberately
  did NOT write to the live production trees (read-only forensics only; rebuilding/relocating the
  shipped `build/bin` exes is out of scope). → logged as PROGRESS open issue.
- **J-6**: `store_windows.go` keeps a stale comment naming the old test root
  (`file-converter-go-tests`); current tests use `gconverter-tests`. Left as a comment-only wart
  (comment precision vs. churn), noted here. `processEnsureMultiSelectLimit` is production-hive
  only and cannot fire under the test root (base equality guard) — contract §3 “legacy never
  written” + no-pollution gates verified empirically.

## 5. Gate outputs (final source, all from `file-converter-go/`)

```text
CGO_ENABLED=0 go vet ./internal/shell/...            RC=0   (no output)
CGO_ENABLED=0 go test -count=3 ./internal/shell/...  RC=0
  ok  	github.com/apkgap/gconverter/internal/shell	0.640s
  (verbose -count=1 earlier: 17/17 PASS incl. TestRegistryStoreRealHKCU,
   TestBuildVerbTreeRootSettingsCommandHotfix, TestPreHotfixTreeStaysRegisteredAndRepairs)
CGO_ENABLED=0 go build ./...                          RC=0   (whole module green)
gofmt -l internal/shell                               → empty
CGO_ENABLED=0 go test -count=1 ./... (module)         RC=0 — all 12 pkgs ok
  (baseline note: internal/mwmanager failed once at session start — other agent's area,
   self-resolved, never touched here)
git -C ../FileConverter status --short                → empty (legacy untouched)

No-pollution verification (real HKCU, before vs. after -count=3):
  HKCU\Software\Classes\{*,Directory,Drive}\shell\GConverter last-write UTC unchanged
  (2026-11-28 20:03:20/20:03:20/20:03:20); HKCU\Software\GConverter untouched (18:36:38);
  legacy HKCU\Software\FileConverter untouched (17:10:14);
  Software\gconverter-tests + Software\file-converter-go-tests ABSENT post-run (self-cleaned).
Anti-slop grep over internal/shell (TODO|FIXME|not implemented|omitted…): 0 hits.
```

## 6. Files changed in this pass

| File | Change |
|---|---|
| `internal/shell/verbs.go` | package doc rule 1 rewritten (root exception); root `(Default)` label entry restored; root `\command` hotfix entry (§5/§6) added; `BuildVerbTree` doc updated |
| `internal/shell/register.go` | `IsRegistered` hotfix-aware (root `\command` accepted as evidence, pre-hotfix trees stay registered); doc comments on Register/SyncFromPresets updated — no other logic touched |
| `internal/shell/verbs_entries_test.go` | shape assertions updated to ONE agreed shape incl. root label/command; 2 new tests (§ 2.2); map literals reformatted |
| `internal/shell/registry_real_test.go` | real-registry pins for root `(Default)` + `\command` value + removal; doc header extended |
| `internal/shell/store_other.go` | `gofmt -w` whitespace only |
| `documentation/history/BUILDLOG_SHELL.md` | this ledger (new) |
| `documentation/history/PROGRESS.md` | open-issue note appended (hotfix live-parity pending re-registration) |


---

# APPENDIX 2026-11-29 (late): root-command hotfix REVERSED — submenu expansion regression

## 1. What happened

Production feedback after the §5/§6 hotfix shipped: **hovering the GConverter entry in classic
context menus shows no submenu at all.** Root cause: a classic Windows context-menu verb that owns
BOTH a `command` subkey AND submenu children under `shell\` never expands its submenu. The manual
live deletion of the three root `command` keys restored the flyout, proving the contract inversion:
the root must be a PURE cascade parent (MUIVerb + SubCommands + shell children, NO command).
Settings access is not lost — the `99_ConfigurePresets` leaf already carries `"<gconverter.exe>"
--settings`, and it is the sole Settings entry point now.

## 2. Source diff (internal/shell — the only code touched)

- `verbs.go`
  - package doc rule 1: "The root can still carry a command subkey for opening Settings directly"
    → root is a pure cascade parent and must NOT own a `\command` (regression documented).
  - `BuildVerbTree`: DELETED the root-settings-command emission block
    (`VerbEntry{Key: commandRel(rootKey), … QuoteExe(verbTarget) + " --settings"}`, was lines
    400–407). Nothing else changed — root keeps MUIVerb/SubCommands/MultiSelectModel/Icon/Position
    (+Extended for Directory/Drive); leaf emission incl. the 99_ConfigurePresets `--settings`
    command is untouched.
  - `BuildVerbTree` doc comment rewritten to the pure-parent contract.
- `register.go`
  - `IsRegistered`: registration is now probed as root key exists + GConverter label
    (`MUIVerb`, or the pre-revert `(Default)` generation) + ≥1 child under `root\shell` —
    the root `\command` is NO LONGER evidence (new helper `cascadePresent`).
  - `Unregister`: added an explicit defensive sweep deleting `commandRel(rel)` per class/root so
    isolated pre-revert remnants from the previous build fully clean.
  - Register/SyncFromPresets doc comments rewritten (delete-then-write replaces old hotfix trees,
    dropping the stray command).
- `registry.go` (memStore only): `SetString`/`Ensure` now materialise ancestor key entries,
  mirroring the real registry, so `Has`/`SubKeys` agree with the live hive and the new
  `IsRegistered` probe is testable against the in-memory store.

No frontend changes (the verb-shape change is registry-only; nothing in `frontend/src` references
the root command). `internal/domain`, `main.go`/`app*.go`, legacy `FileConverter/` untouched.

## 3. Tests rewritten to the corrected shape

- `TestBuildVerbTreeShape`: root-command pin removed; new negatives (no root `\command` entry,
  folders never `(Default)`) + ConfigurePresets leaf `--settings` positive.
- `TestBuildVerbTreeRootCascadeAndSettingsCommand` → **`TestBuildVerbTreeRootIsPureCascadeParent`**:
  all 3 classes: root leaves `(Default)` unset, carries MUIVerb+SubCommands="", owns NO command;
  structural submenu contract = root SubCommands + `shell\99_ConfigurePresets` leaf with
  `--settings`; launcher-less + binary-less variants keep the root command-free.
- `TestBuildVerbTreeDirectoryExtendedAndIcons`: exe-fallback moved from root command to the
  ConfigurePresets leaf.
- `TestPreHotfixTreeStaysRegisteredAndRepairs` → **`TestHotfixEraTreeStaysRegisteredAndIsCleaned`**:
  trees owning a stray root `\command` (hotfix-era) and `(Default)`-labelled trees stay
  REGISTERED; Sync replaces them without the command; an isolated root `\command` alone is no
  longer registration evidence but Unregister sweeps it.
- `TestRegisterSyncUnregisterCycle`: root-command pins inverted to command-free (+ HKLM mirror,
  post-sync, post-unregister sweeps).
- `TestRegistryStoreRealHKCU` (real registry, isolated + self-cleaning): plants a pre-revert stray
  root `\command` before Register, asserts all 3 class roots are command-free after Register,
  `shell\` cascade children present, 99_ConfigurePresets leaf contains `--settings`, IsRegistered
  true after register / false after unregister.

## 4. Gate outputs (2026-11-29, all from `file-converter-go/`)

```text
CGO_ENABLED=0 go build ./...                          RC=0   (no output)
CGO_ENABLED=0 go vet ./internal/shell/...             RC=0   (no output)
gofmt -l internal/shell                               → empty
CGO_ENABLED=0 go test -count=3 ./internal/shell/...   RC=0
  ok  github.com/apkgap/gconverter/internal/shell  0.500s
  TOTAL PASS: 51 (17 tests × 3 runs incl. TestRegistryStoreRealHKCU real-HKCU self-clean) FAIL: 0 SKIP: 0
CGO_ENABLED=0 go test -count=1 ./...                  RC=0 — all test-bearing pkgs ok (app,
  cmd/shell-launcher, clipboard, config, converter, diagnostics, engine, ipc, mwmanager,
  pathutil, shell, tests/stress [skip: FC_QA_STRESS unset]); FAIL count 0
git -C ../FileConverter status --short                → empty (legacy untouched)
```

## 5. Live rebuild + re-register + verification

```text
CGO_ENABLED=0 go build -tags production -trimpath -buildvcs=false -ldflags "-s -w -H windowsgui"
  build/bin/gconverter.exe           13,649,920 B  sha256 9ef16a419f7cadc52c4c7d10c1ee169d613b1bdfde895a6233925deec9f4229b
  build/bin/gconverter-launcher.exe   3,293,184 B  sha256 3e0f3c8e89cca89aaf9f87d87feccc2d0e830872f23881bfc2e7b1122255e810
  (SUBSYSTEM=2 GUI verified on both via PE header parse)
gconverter.exe --version                            rc=0  ("GConverter v2.2 (64 bits)")
gconverter.exe --unregister-shell-extension <exe>   rc=0
gconverter.exe --register-shell-extension   <exe>   rc=0   (exe = build\bin\gconverter.exe, matches how the live tree was created)
```

python-winreg verification, HKCU `Software\Classes\{*,Directory,Drive}\shell\GConverter`:

```text
root `command` subkey      = ABSENT          (×3) ✔
root MUIVerb               = "GConverter"    (×3) ✔  [display label; root (Default) stays unset —
                                                    adding it is the documented submenu-skip risk and
                                                    the source/tests pin it absent]
root SubCommands           = ""              (×3) ✔
cascade children           = 01_Images, 02_Video, 03_Audio, 04_To Pdf, 99_ConfigurePresets (×3) ✔
leaf `command` entries     = 13 per class, none at root level ✔
99_ConfigurePresets command = "…build\bin\gconverter.exe" --settings (×3) ✔
HKLM trees absent (non-elevated, expected); HKCU\Software\GConverter Path = build\bin\gconverter.exe ✔
```

Explorer restarted (`taskkill /f /im explorer.exe` + relaunch) so the submenu state is clean for
the user. The live tree is now GENERATED-correct from source (not hand-edited): re-verified
command-free after the rebuild+re-register.

## 6. Supersessions

- This appendix SUPERSEDES §2.1/§5/§6 (root-settings-command hotfix) and judgment calls J-2
  (root Default+command coexistence) and J-4 (root `\command` as registration evidence) above.
- PROGRESS.md open issue **S-1 is closed-as-reversed**: no live parity delivery was wanted; the
  hotfix itself is what got removed.
- J-2-era note: some intermediate trees may still carry a root `(Default)`="GConverter"; the new
  `IsRegistered` accepts them (repair-friendly) and Register/Sync rewrite them to the MUIVerb-only
  pure-parent shape.

---

# APPENDIX 2026-11-29 (full-menu): the 16-item "cap" DELETED presets — full tree registered again

## 1. Regression (user-visible, confirmed live)

`buildBalancedCompactTree` treated Windows' Win11-NEW-menu display clip (first 16 items of a
`SubCommands=""` level) as a hard REGISTRATION budget and clipped the catalog: the live HKCU tree
shipped **12 preset leaves + Configure** against the 76-preset catalog — Scale 75%/25%/720p/1080p,
Rotate left/right (18 presets), Tempo - Pitch, the DVD/CDA extracts and Ogg/Aac/Avi… were
unreachable from the right-click menu ENTIRELY, even though the classic "show more options"
cascade (no item limit) and the original File Converter (161 subkeys, QA_REPORT § 9 G6 + rebrand
R6 live check) show them all. The cap premise was wrong: shell32 clips the NEW menu's DISPLAY at
16 items per level; it does not drop registered subkeys, and the classic menu never clips.

## 2. Source change (internal/shell/verbs.go — the only impl file touched)

- `buildBalancedCompactTree`, `countCumulativeNodes` and the `MaxShellSubItems` const are
  DELETED (no half-measures; nothing referenced them outside `verbs.go` + its tests).
- New `buildFullMenuTree(parsed)` is the single tree composer used by `BuildVerbTree` for every
  catalog size: **every preset in the catalog is registered** (dedup on FullName preserved).
- Ordering, per level, so the Win11 clip keeps the useful subset (package doc rule 3 rewritten):
  - root: `01_Images`, `02_Video`, `03_Audio`, then `Documents` (single `To Pdf` collapses to a
    direct leaf → `04_To Pdf`), then every remaining root entry — the `Extract`/`Other` category
    groups and the catalog folder groups — alphabetically (case-insensitive), `99_ConfigurePresets`
    LAST;
  - inside a category group: `categoryPriority` usage order (Images = Webp/Png/Jpg/Gif/Avif at
    **01–05**, then Ico, then catalog-order rest), then catalog order;
  - catalog folder presets keep their **verbatim cascades** (`11_Scale 75%\shell\02_To Mp4`,
    `06_Rotate left\shell\02_Archives\shell\…`) in catalog order.
- Untouched, by design (B3-era contract): numbered `shell\NN_Name` children + `MUIVerb` labels,
  `SubCommands=""` on every cascade parent (never a `(Default)` label), `MultiSelectModel=Player`
  on preset leaves, `Icon=<main exe>,0` gated on `DisplayPresetIcons`, `CommandFlags=0x20`
  separator on Configure, root = PURE cascade parent with NO root `\command` (reverted hotfix),
  Settings solely via the `99_ConfigurePresets` `--settings` leaf. `register.go`
  (Register/Sync/Unregister/IsRegistered) needed no logic change — they consume `BuildVerbTree`.

## 3. Tests

- `verbs_entries_test.go`:
  - `TestBuildVerbTreeRespects16ItemCap` (the cap pin) DELETED. Replaced by
    `TestBuildVerbTreeRegistersEveryPresetNoDeletion` (22-preset / 2-folder-group fixture: every
    preset has a leaf command, exact root-children order, Images 01–05 pins, collapsed single
    leaves, folder cascades catalog-ordered),
    `TestBuildVerbTreeRealCatalogAllPresetsRegistered` (embedded 76-preset
    `assets.SettingsDefaultXML` catalog → 76 preset commands + exact root list `01_Images …
    12_Tempo - Pitch 99_ConfigurePresets`, Scale 75%/Extract/Tempo cascades pinned), and
    `TestBuildVerbTreeHundredPresetCatalogNoneDropped` (synthetic 100-preset catalog — nothing
    silently dropped, Images still leads, Configure still last).
  - `TestBuildVerbTreeShape` updated to the new numbering (single `To Webp` = collapsed Images →
    `01_To Webp`, folder cascade after it); `TestRegisterSyncUnregisterCycle` pins `02_Audio` +
    the new `01_To Png` collapsed leaf. Pure-parent/Extended/Icon/duplicate/legacy-key pins kept.
  - New shared helpers `childKeys` / `registeredPresets` derive menu order + reachable presets
    straight from the emitted entries.
- `registry_real_test.go` (isolated `HKCU\Software\gconverter-tests\run-<rand>` root,
  self-cleaning): fixture settings grow to 21 presets (4 categories + 2 folder groups + a
  3-deep `Rotate left/Archives/Sub/To Zip` cascade); NEW real-registry pins — exact
  `root\shell` child list and `countPresetCommands == 21` (> the retired 16-node budget) — while
  every no-pollution / separation / cleanup assertion (planted legacy trees, stray root
  `\command` sweep, sibling snapshot, app-key prune) stays.

## 4. Gate outputs (2026-11-29, all from `file-converter-go/`)

```text
CGO_ENABLED=0 go vet ./...                            RC=0 (no output)
go build ./...                                        RC=0 (no output)
CGO_ENABLED=0 go test -count=1 ./...                  RC=0 — all test-bearing pkgs ok:
  ok github.com/apkgap/gconverter 0.903s · cmd/shell-launcher 0.351s · internal/clipboard 0.344s
  internal/config 0.557s · internal/converter 3.704s · internal/diagnostics 6.747s
  internal/engine 2.579s · internal/ipc 1.158s · internal/mwmanager 1.353s · internal/pathutil 1.414s
  internal/shell 0.441s · tests/perf 0.450s · tests/stress 0.607s (FC_QA_STRESS unset → skip)
gofmt -l internal/shell                               → empty
race: PATH+=C:\Users\akega\tools\w64devkit\bin (gcc 16.2.0) CGO_ENABLED=1
      go test -race -count=1 ./internal/shell/ ./     RC=0
  ok github.com/apkgap/gconverter/internal/shell 1.582s · ok github.com/apkgap/gconverter 2.137s
git -C ../FileConverter status --short                → empty (legacy untouched)
```

## 5. Live rebuild + re-register + winreg verification

```text
CGO_ENABLED=0 go build -tags production -trimpath -buildvcs=false -ldflags "-s -w -H windowsgui"
  build/bin/gconverter.exe   13,775,360 B  sha256 6d1eabd38d28883fba6c948465eeec4e5dc1cb58c14f1039c000cfc842e169dc
  SUBSYSTEM=2 (GUI) verified via PE header parse; --version rc 0 ("GConverter v2.2 (64 bits)")
  build/bin/gconverter-launcher.exe NOT rebuilt (launcher untouched)
gconverter.exe --unregister-shell-extension <build\bin\gconverter.exe>  rc 0
gconverter.exe --register-shell-extension   <build\bin\gconverter.exe>  rc 0   (same exe-path arg convention as the previous live tree)
```

python-winreg verification, HKCU `Software\Classes\{*,Directory,Drive}\shell\GConverter`:

```text
* tree: root\shell children = 01_Images 02_Video 03_Audio 04_To Pdf 05_Extract
        06_Rotate left 07_Rotate right 08_Scale 1080p 09_Scale 25% 10_Scale 720p
        11_Scale 75% 12_Tempo - Pitch 99_ConfigurePresets          (13 groups, 0 clipped)
preset leaf command keys = 76  (+ 99_ConfigurePresets --settings = 77 command keys)  [was 12]
tree subkeys = 178 (vs 34 capped / 161 pre-rebrand classic)
sample restored paths: 11_Scale 75%\shell\02_To Mp4\command =
  "\"…build\bin\gconverter-launcher.exe\" --conversion-preset \"Scale 75%/To Mp4\" \"%1\""
  05_Extract\shell\01_Extract DVD to Mp4, 12_Tempo - Pitch\shell\01_To Mp3 (25% slower)  [all present]
root \command child ABSENT ×3 classes (pure cascade parent); Directory/Drive trees present,
  Extended keyword intact; Images leads with 01_To Webp…05_To Avif (new-menu clip subset)
HKCU\Software\GConverter Path = …build\bin\gconverter.exe (unchanged convention)
explorer restarted (taskkill /f /im explorer.exe + start explorer.exe)
```

## 6. Supersessions

- This appendix SUPERSEDES § 1 row 2 and § 2 ("16-item balanced compaction KEPT") of the main
  log: the compaction was NOT a fix — the 16 limit is a Win11-new-menu display clip only, and the
  budget DELETED presets. Everything else (numbered MUIVerb modernization, pure-parent root,
  separation/migration rules, B3-era shape decisions J-1/J-3) stands.
- PROGRESS.md: S-2's "cap-safe" rationale for keeping the shape is amended — shape kept, cap
  removed; roster row `full-menu-tree-regression-fix` records this pass.
