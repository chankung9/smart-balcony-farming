# Acceptance evidence

## Status

**BLOCKED — acceptance evidence is incomplete.** S04 and S05 are partial: the
benchmark records aggregate allocations but not peak heap/CPU time, and the
largest simulated journal workload was not physically enqueued. The Python
regression suite could not run because no Python interpreter is installed.
These limitations are not inferred passes; see each scenario below.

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
the named tests in `codec_test.go`, `dataset_test.go`, `journal_test.go`,
`sync_test.go`, `benchmark_test.go`, and
`../closed-loop-simulation-poc/compact_telemetry_integration_test.go`, plus the
machine-readable files under `results/`. The general test precondition is a
valid seeded dataset using the five documented metrics, all quality states,
regular/irregular timestamps, and persistent logical record identity.

## Scenario results

| ID / status | Preconditions, procedure, assertions, evidence | Dependencies and limitations |
|---|---|---|
| **S01 — PASS** | Seed `20261207`; generate each of 26 case/variant combinations, then stream it through all seven forms. Require identical canonical checksums and ordering. Evidence: `dataset_test.go`, all `results/manifests/*.json`, `results/environment.json`, `results/benchmark_raw.jsonl`. | Go unit + benchmark; WP02–WP06. Deterministic synthetic data only. |
| **S02 — PASS** | Encode/decode the same records and blocks and require logical equality, including zero vs null, provenance, timestamps, quality, and schema fields. Evidence: `codec_test.go`; all 182 rows report `round_trip_equivalent=true`. | Go unit tests; WP03–WP06. Lossy encoding is not evaluated. |
| **S03 — PASS** | Measure uncompressed record and block forms with 256-record primary blocks; report payload, framing, journal estimate, per-observation bytes and JSON-relative reductions. Evidence: `results/benchmark_summary.csv`, `results/benchmark_raw.jsonl`, `results/block_size_sweep.jsonl`. | Go benchmark; WP03–WP07/WP10. Journal number is JSON logical content plus framing/state, not filesystem allocation. Compression is excluded. |
| **S04 — PARTIAL** | Warm each form once; perform three measured runs for each regular/irregular B02 dataset. Record Go encode/decode time, throughput, allocations and total allocated bytes. Evidence: `results/performance_repeats.jsonl` and `results/environment.json`. | Go benchmark; WP03–WP06/WP10. Host: Windows 11 Pro 10.0.22631, i5-12400, 12 logical CPUs, 40,701 MiB visible RAM, Go 1.27.1. Peak heap and CPU time are not measured; no ESP32 claim. Raw repeats are present, but no peak/CPU dispersion is reported. |
| **S05 — PARTIAL** | Generate and measure all 1/30/90/180/365-day cases, interval variants, and 2,628,000-record B06 cases; exercise bounded retention/loss on small journal fixtures. Evidence: manifests, benchmark files, `journal_test.go`. | Benchmark + journal tests; WP02/WP07. The maximum generated stream is not written to the journal; long-term physical accumulation, capacity behavior at that scale, and endurance remain unverified. |
| **S06 — PASS** | Enqueue records, restart the journal, and verify device identity, monotonic sequence, retained entries and acknowledgements; inject torn/corrupt segments and verify safe recovery without identity reuse. Evidence: `journal_test.go`. | Go fault-injection tests; WP07. Host filesystem tests do not establish power-loss or flash guarantees. |
| **S07 — PASS** | Corrupt a framed segment/block and decode unsupported/corrupt candidates; verify integrity errors, isolation of later segments and explicit loss reporting. Evidence: `journal_test.go`, `codec_test.go`. | Go unit/fault-injection tests; WP03–WP08. Recovery granularity follows one-record journal segments. |
| **S08 — PASS** | Send duplicate, retried and out-of-order records; verify stable record IDs and one logical acceptance per ID. Evidence: `sync_test.go`, `results/network_results.jsonl`. | HTTP integration; WP08–WP09. Receiver deduplication is in-memory and expires on receiver restart; it is not a backend idempotency proof. |
| **S09 — PASS** | Inject lost/partial acknowledgements; verify only acknowledged records are removed and retries preserve IDs/payload. Evidence: `sync_test.go`, journal tests, `results/network_results.jsonl`. | HTTP/journal integration; WP07–WP09. At-least-once applies to retained retryable records; no durable remote receiver is included. |
| **S10 — PASS** | Exercise unknown fields/metrics, schema and dictionary changes, unsupported versions, malformed and oversized data, and HTTP limits; require explicit reject or documented unknown-field handling. Evidence: `codec_test.go`, `sync_test.go`. | Go unit + HTTP integration; WP03–WP09. The test receiver is in-memory, unauthenticated, and not production hardened. |
| **S11 — PASS** | Run real closed-loop policy/safety/actuator execution while injecting capacity/write failure, corruption, offline HTTP, timeout and bounded retries. Require control execution despite telemetry faults. Evidence: `../closed-loop-simulation-poc/compact_telemetry_integration_test.go`. | Closed-loop integration; WP07–WP09. This proves simulation isolation, not physical hardware behavior. |
| **S12 — PASS** | Reuse the fixed seed/config; compare generated checksums and round-trip outputs, then preserve raw measurements and environment metadata. Timing samples are repeated, not expected to be byte-identical. Evidence: `dataset_test.go`, manifests, `environment.json`, raw benchmark files. | Go tests + benchmark; WP02–WP11. The entire full-matrix command was run once; generator determinism and all candidate checksum equivalence are tested. |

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
| `python -B -S -m unittest -v test_adapter` from `experiments/virtual-sensor-adapter-poc` | NOT RUN — Windows reported “Python was not found” (exit 9009); no interpreter/launcher is available. |

The Python adapter is outside the changed code, but its existing regression
suite remains unverified in this environment. No Python runtime or dependencies
were installed.

## Deferred checks

- `protoc` 29.3 is not installed; `.proto` generation was not executed. The
  benchmark does exercise the pinned official `protowire` implementation.
- No device, flash, power-loss, physical network, production backend, or
  PostgreSQL persistence test was performed.
