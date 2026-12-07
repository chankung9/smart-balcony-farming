# Acceptance evidence

## Revised suite v2 — BLOCKED

The historical statuses below apply only to suite v1. Revised scenario status:

| Scenario | Status | Executed evidence and remaining gap |
|---|---|---|
| S01 | PARTIAL | All 26 dataset hashes match their historical manifests for each of six codecs, and the transition fixture reproduces. Additional schema-transition fixtures are missing. |
| S02 | PARTIAL | All 156 matrix cases and 36 cross-codec fixture combinations round-trip; the complete input and schema matrix is not executed. |
| S03 | PARTIAL | All 156 prototype segment-file measurements exist, and Stage 1 has physical R06 journal accounting for B01, B02 and a 90-day workload. Grouped JSON control, comparable multi-codec complete-journal accounting and acknowledgement overhead remain missing. |
| S04 | PARTIAL | Repeated codec CPU, allocations, heap and wall evidence and single prototype append/open/scan measurements exist; repeated journal and synchronization evidence is missing. |
| S05 | PARTIAL | Historical B06 prototype runs remain available. Stage 1 measured R06 accumulation at B01, B02 and 90 days without eviction; an interrupted-retention recovery test verifies exact loss counts. Capacity-pressure physical evidence and equivalent multi-codec measurements remain missing. |
| S06 | PARTIAL | Stage 1 verifies persistent identity, references, sequence continuity and retained record IDs across restart for R01–R06, plus subprocess termination during a buffered allocation. Other write/sync interruption boundaries and the full authoritative recovery matrix remain untested. |
| S07 | PARTIAL | Stage 1 recovers valid blocks around a corrupted middle payload, reports a truncated final frame, and truncates an unlocatable corrupted header without accepting later bytes. Unsupported codec/schema references, segment quarantine and the full loss-accounting matrix remain untested. |
| S08 | PARTIAL | Re-encoding/regrouping preserves records across 36 codec pairs; a store-to-HTTP test exercises repeat requests and conflict rejection, but v2 retry integration is missing. |
| S09 | PARTIAL | The store-to-HTTP test exercises partial acknowledgement and leaves retained records intact; persistent acknowledgements and safe cleanup are not implemented. |
| S10 | PARTIAL | Selected unknown schema, field, dictionary and version cases are tested; the full matrix for every candidate is missing. |
| S11 | NOT RUN | The revised block store is not integrated into the closed-loop fault tests. |
| S12 | PARTIAL | Versioned fixture and individual physical measurements are reproducible; the full required v2 methodology and results are incomplete. |

Evidence: `columnar_codec_test.go`, `fixture_v2_test.go`,
`segment_frame_test.go`, `block_store_test.go`, `block_store_sync_test.go`,
`block_store_evidence_test.go`, and `results/v2/`. See
[FORMAT_V2.md](./FORMAT_V2.md) and [REPORT.md](./REPORT.md) for resource
boundaries. PASS requires every assertion in the revised issue, not just these
prototype checks.

Stage 1 focused evidence is in `local_journal_test.go`:
`TestLocalJournalIdentityProtectedStateAndCodecRestart`,
`TestLocalJournalRecoversInterruptedRetentionAfterDurableIncomingBlock`, and
`TestLocalJournalRecoversSequenceAfterAbruptProcessExit`. These tests are not
physical workload measurements and do not complete S03, S05, S06 or S07.

## Historical suite v1

## Status

**BLOCKED — acceptance evidence is incomplete.** S03 has measured encoded
bytes but journal-storage figures for most cases are estimates. S05 does not
physically exercise the largest simulated journal workload. S10 does not yet
demonstrate the complete schema-evolution matrix for every candidate. These
limitations are not inferred passes; see each scenario below.

## Reproduction and evidence inventory

Run from this directory with Go 1.22 or later:

```powershell
go test -count=1 ./...
go vet ./...
go run ./cmd/telemetry bench -out results -block-size 256
```

The benchmark warms each of seven forms on a one-hour, one-minute regular
dataset, then measures all 13 duration/interval cases with regular and
irregular timestamps. Performance repeats use B02 (30 days) with three
iterations per variant and form. Expected checked-in outputs are 26 manifests,
182 full-matrix rows, 24 block-sweep rows, 42 repeated performance samples,
and 7 HTTP format rows. `environment.json` and `manifests/*.json` contain
dataset checksums and runtime metadata.

For S01–S10, the level is Go unit/integration testing using synthetic canonical
records; S11 also runs the adjacent closed-loop integration test. Evidence is
the named tests in `codec_test.go`, `journal_test.go`, `sync_test.go`,
`evidence_test.go`, and
`../closed-loop-simulation-poc/compact_telemetry_integration_test.go`, plus the
machine-readable files under `results/`. The general test precondition is a
valid seeded dataset using the five documented metrics, all quality states,
regular/irregular timestamps, and persistent logical record identity.

## Scenario results

| ID / status | Preconditions, procedure, assertions, evidence | Dependencies and limitations |
|---|---|---|
| **S01 — PASS** | Seed `20261207`; generate each of 26 case/variant combinations, then stream it through all seven forms. Require identical canonical checksums and ordering. Evidence: `TestDeterministicDatasetAndQualityStates` in `codec_test.go`, all `results/manifests/*.json`, `results/environment.json`, `results/benchmark_raw.jsonl`. | Go unit + benchmark; WP02–WP06. Deterministic synthetic data only. |
| **S02 — PASS** | Encode/decode the same records and blocks and require logical equality, including zero vs null, provenance, timestamps, quality, and schema fields. Evidence: `codec_test.go`; all 182 rows report `round_trip_equivalent=true`. | Go unit tests; WP03–WP06. Lossy encoding is not evaluated. |
| **S03 — PARTIAL** | Measure uncompressed record and block forms with 256-record primary blocks; report payload, framing, journal estimate, per-observation bytes and JSON-relative reductions. Physically measure the one-day and 30-day JSON journal cases. Evidence: `results/benchmark_summary.csv`, `results/benchmark_raw.jsonl`, `results/block_size_sweep.jsonl`, journal evidence files. | Go benchmark + filesystem integration; WP03–WP07/WP10. The full-matrix journal numbers are calculated content bytes rather than actual filesystem allocation for every case; the journal format is shared, not candidate-specific. Compression is excluded. |
| **S04 — PASS** | Warm each form once; perform three measured runs for each regular/irregular B02 dataset. Record encode/decode throughput, aggregate allocations, sampled heap allocation/GC live heap, wall and process CPU time. Evidence: `results/performance_repeats.jsonl`, `results/resource_evidence.json`, `TestRepresentativeResourceEvidence`. | Go benchmark; WP03–WP06/WP10. Sampling captures observed maxima, not an exact continuous peak; GC live size is from the last completed collection. Windows CPU accounting is coarse and includes measurement overhead. No ESP32 claim. See `REPORT.md` for ranges and boundaries. |
| **S05 — PARTIAL** | Generate all matrix cases. Physically write 7,200 one-day records, exercise priority retention and loss reporting, and write/recover 43,200 30-day records with explicit file/capacity caps. Evidence: `TestPhysicalOfflineJournalEvidence`, `TestMonthOfflineJournalEvidence`, `results/journal_evidence.json`, `results/journal_month_evidence.json`. | Benchmark + filesystem integration; WP02/WP07. B06 would require 2,628,000 segment files and was not physically attempted in this shared environment; maximum-scale accumulation, capacity behavior and endurance remain unverified. |
| **S06 — PASS** | Enqueue records, restart the journal, and verify device identity, monotonic sequence, retained entries and acknowledgements; inject torn/corrupt segments and verify safe recovery without identity reuse. Evidence: `journal_test.go`. | Go fault-injection tests; WP07. Host filesystem tests do not establish power-loss or flash guarantees. |
| **S07 — PASS** | Corrupt a framed segment/block and decode unsupported/corrupt candidates; verify integrity errors, isolation of later segments and explicit loss reporting. Evidence: `journal_test.go`, `codec_test.go`. | Go unit/fault-injection tests; WP03–WP08. Recovery granularity follows one-record journal segments. |
| **S08 — PASS** | Send duplicate, retried and out-of-order records; verify stable record IDs and one logical acceptance per ID. Evidence: `sync_test.go`, `results/network_results.jsonl`. | HTTP integration; WP08–WP09. Receiver deduplication is in-memory and expires on receiver restart; it is not a backend idempotency proof. |
| **S09 — PASS** | Inject lost/partial acknowledgements; verify only acknowledged records are removed and retries preserve IDs/payload. Evidence: `sync_test.go`, journal tests, `results/network_results.jsonl`. | HTTP/journal integration; WP07–WP09. At-least-once applies to retained retryable records; no durable remote receiver is included. |
| **S10 — PARTIAL** | Exercise selected unknown fields/metrics, schema and dictionary changes, unsupported versions, malformed and oversized data; generated protobuf record/block types interoperate with the existing wire codec. The unknown custom dictionary test recalculates CRC and checks the dictionary-specific rejection. Evidence: `codec_test.go`, `sync_test.go`, `proto/conformance_test.go`. | Go unit + HTTP integration; WP03–WP09. Added/removed metrics and fields, metadata changes, and forward/backward compatibility are not exhaustively tested for every candidate. The test receiver is in-memory and not production hardened. |
| **S11 — PASS** | Run real closed-loop policy/safety/actuator execution while injecting capacity/write failure, corruption, offline HTTP, timeout and bounded retries. Require control execution despite telemetry faults. Evidence: `../closed-loop-simulation-poc/compact_telemetry_integration_test.go`. | Closed-loop integration; WP07–WP09. This proves simulation isolation, not physical hardware behavior. |
| **S12 — PASS** | Reuse the fixed seed/config; compare generated checksums and round-trip outputs, then preserve raw measurements and environment metadata. Timing samples are repeated, not expected to be byte-identical. Evidence: `TestDeterministicDatasetAndQualityStates` and `TestBenchmarkMeasurementsAreFiniteAndRoundTrip` in `codec_test.go`, manifests, `environment.json`, raw benchmark files. | Go tests + benchmark; WP02–WP11. The entire full-matrix command was run once; generator determinism and all candidate checksum equivalence are tested. |

## Regression commands

| Command | Result |
|---|---|
| `go test -count=1 ./...` from `experiments/compact-telemetry-poc` | PASS |
| `go vet ./...` from `experiments/compact-telemetry-poc` | PASS |
| `go test -count=1 ./...` from `experiments/closed-loop-simulation-poc` | PASS |
| `go vet ./...` from `experiments/closed-loop-simulation-poc` | PASS |
| `go test -count=1 ./...` from `experiments/container-water-balance-poc` | PASS |
| `go vet ./...` from `experiments/container-water-balance-poc` | PASS |
| `go test -count=1 ./...` from `experiments/virtual-device-poc` | PASS |
| `go vet ./...` from `experiments/virtual-device-poc` | PASS |
| `$env:TELEMETRY_RESOURCE_EVIDENCE='results\resource_evidence.json'; go test -count=1 -run '^TestRepresentativeResourceEvidence$' -v -timeout 20m .` from the POC directory | PASS — 42 resource measurements. |
| `$env:TELEMETRY_JOURNAL_EVIDENCE='results\journal_evidence.json'; go test -count=1 -run '^TestPhysicalOfflineJournalEvidence$' -v -timeout 30m .` from the POC directory | PASS — 7,200 original records, then capacity-pressure checks. |
| `$env:TELEMETRY_MONTH_JOURNAL_EVIDENCE='results\journal_month_evidence.json'; go test -count=1 -run '^TestMonthOfflineJournalEvidence$' -v -timeout 30m .` from the POC directory | PASS — 43,200 records, recovery, identity and next-sequence checks. |
| `python -B -S -m unittest -v test_adapter` from `experiments/virtual-sensor-adapter-poc` | NOT RUN with system `python`: Windows reported “Python was not found” (exit 9009). |
| `<isolated-python.exe> -B -S -c "import sys,unittest; sys.path.insert(0,'.'); unittest.main(module='test_adapter', verbosity=2)"` from `experiments/virtual-sensor-adapter-poc` | PASS — 10 tests using isolated Python 3.12.8 embeddable distribution. The explicit `sys.path` insertion compensates for that distribution's isolated path configuration; test code and assertions are unchanged. |
| `powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\proto\verify.ps1 -Protoc <protoc.exe> -Plugin <protoc-gen-go.exe>` from the POC directory | PASS — protoc 29.3 and protoc-gen-go 1.36.6; generated record and block types exchanged data with the existing codec in both directions. |

The isolated Python interpreter and protobuf tooling were downloaded to
session-owned storage, not installed into the project or system environment.
For the recorded run, `<isolated-python.exe>` was
`C:\Users\PC\.copilot\session-state\e4728ccd-aa5a-4f9d-b3b6-fef1dfc16acf\files\python312\python.exe`.
The original unmodified Python 3.12.8 Windows embeddable ZIP had SHA-256
`8d3f33be9eb810f23c102f08475af2854e50484b8e4e06275e937be61ce3d2fb`.
The protobuf executables were in the same session's `files\protobuf29\bin`
directory; `proto\verify.ps1` verifies both versions before use.

## Deferred checks

- No device, flash, power-loss, physical network, production backend, or
  PostgreSQL persistence test was performed.
