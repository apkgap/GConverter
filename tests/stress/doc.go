// Package stress implements the Phase-3 real-world gates of prompts/04 § Gate 2: a 550-file
// dataset generation module (Thai Unicode + spaces + "(Batch)" directory names, odd dimensions,
// fixed historical UTC timestamps) and the scenario harnesses.
//
// Scenario layout:
//
//   - TestStress550ToWebp  — 2A: 8,000+ char CLI overflow through the REAL
//     build/bin/gconverter.exe via --conversion-preset "To Webp" --input-files <list>.
//   - TestStress550ToJpgPresets — 2A continuation: "Scale 25%/To Jpg" and "Rotate right/To Jpg"
//     (the exact catalog FullName strings; no combined scale+rotate preset exists in v2.2.0).
//   - TestIPCStorm2B — 25 concurrent shell-launcher bursts × 22 files into ONE coalesced queue.
//   - TestCancelMidBatch2C — engine-level CancelAllRequests while ffmpeg children run.
//   - TestTempArchive2D — the _TEMP dance + MoveInArchiveFolder over 50 colliding jpgs.
//
// The 550-file scenarios drive the production executable and take many minutes; they run ONLY
// when the environment variable FC_QA_STRESS=1 is set, so the routine unit gate
// (`go test -count=3 ./...`) skips them by design. scripts/run-stress-500.ps1 sets everything.
package stress
