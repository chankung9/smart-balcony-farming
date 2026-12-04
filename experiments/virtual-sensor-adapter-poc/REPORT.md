# Virtual sensor adapter report

## Recommendation

**Conditional GO** for a separate, isolated Wokwi/ESP32 *emulation experiment*
using explicitly synthetic inputs; this POC neither integrates nor validates
firmware. **NO-GO** for physical sensor equivalence, calibration, deployment,
or irrigation control. Before physical use, measure real substrate/container
and sensor behavior, spatial support, calibration, uncertainty, failure modes,
and timing, and independently review hardware and safety requirements.

## Scope and compatibility

Issue #8 and ADR-004 were reviewed. Branch base `3510e596fade0eb2d3ff3e928d1be90442f82edd`
was verified as `origin/main` and includes the AquaCrop timestamp correction.
The wrapper uses the Go container model's existing Python provider and the
unchanged AquaCrop POC `Observation` and `summarize` consumer. Identity and
biased adapter replacements both work through that consumer without modifying
it. Non-soil metrics pass through; no provider registry or extra model changes
were added. Upstream values and input run remain unchanged. Simulation
provenance and upstream provider ID remain explicit; matching interfaces do
not imply matching scientific or spatial meaning.

## Results

The `scheduled_irrigation` scenario supplies 120 hourly interval-end values,
starting `2026-01-01T01:00:00+07:00`; all use `PT60M` and `m3/m3`.
The 10 L whole-substrate model is synthetic. Configured values are seed
20261204, noise standard deviation 0.008, bias +0.015, resolution 0.01,
missing probability 0.03, invalid probability 0.02 and stuck indices `[45,54)`.

| Outcome | Count |
|---|---:|
| Valid synthetic | 111 |
| Missing | 6 |
| Invalid | 3 |
| Total input/output | 120 / 120 |

Truth ranges from approximately 0.3500 to 0.41875. The stuck interval emitted
0.40 for all nine samples, based on the previous valid output. Over valid
samples only, synthetic-minus-model mean is approximately 0.01329 and mean
absolute difference is 0.01338 `m3/m3`. These are **illustrations of chosen
synthetic parameters**, not physical error, accuracy or calibration estimates.
The [CSV](results/comparison.csv) includes unavailable states and model truth;
the [chart](results/comparison.svg) omits unavailable reading markers.

## Executed validation

Windows amd64, Python 3.12.16 and Go 1.27.1. Python commands below were run
using `C:\Users\PC\.cache\codex-runtimes\codex-primary-runtime\dependencies\python\python.exe`.
No dependencies were installed.

- From this directory: `python -B -S run.py` — passed; generated CSV and SVG.
- From this directory: `python -B -S -m unittest -v test_adapter` — **10 tests
  passed**. Covers identity, seeded noise/fault replay, bias, rounding, bounds,
  quality precedence, stuck behavior, source rejection, metadata, runtime
  observation contract, schema field/enum checks, unchanged consumer, input
  preservation, and output regeneration. A full third-party JSON Schema
  validator was not run; the existing runtime contract was used.
- From the sibling container POC: `go test -count=1 -v .` — **7 tests passed**;
  `go vet .` — passed.
- From the sibling container POC: `python -B -S -m unittest -v
  test_provider.IntegrationTests.test_contract_and_unchanged_consumer
  test_provider.IntegrationTests.test_units_and_end_timestamps
  test_provider.IntegrationTests.test_unavailable_values_and_bad_grid` —
  **3 tests passed**.
- Two `go run . scenarios.json` outputs were byte-identical and matched the
  committed `balances.json` after CRLF-to-LF normalization. The initial raw
  comparison failed because the Windows checkout uses CRLF and Go emits LF;
  parsed JSON values were identical. Two separate `python -B -S run.py`
  executions produced identical artifact hashes; comparison to committed files
  normalizes checkout line endings.

Go checks used task-local `GOCACHE` and `APPDATA` under this POC's ignored
`build` directory, `GOPROXY=off`, `GOSUMDB=off`, `GOTOOLCHAIN=local`,
`GOVCS=*:off`, and `go telemetry off` (`go env GOTELEMETRY` printed `off`).
SHA-256 of freshly generated LF output:

| File | SHA-256 |
|---|---|
| comparison.csv | `1228dcd99109820aa5d359da5aa865d8517a6e1704d49e86f6d829c430617188` |
| comparison.svg | `40004a886f3372c451796dcb5660c9b7e4e236333fb669442e1746c1c4814ffc` |

## Security and remaining limits

The adapter and generator use local files and standard-library computation;
inspection found no networking or subprocess calls in either. The artifact test
blocks Python socket creation and DNS lookup while generating twice. This is
not an OS-level network isolation test or a security audit. Go was configured
offline as above. Work was performed in the shared, non-sandboxed workspace
with user permission.

Parameters are illustrative and faults are intentionally simple: independent
per-valid-record fault draws and fixed stuck intervals, not a validated physical
failure process. Pseudorandom results depend on input order and runtime; this is
not a continuous stream. Upstream missing/invalid/unsupported values remain
unavailable, and non-simulation soil inputs are rejected rather than modified.
There is no physical sensor, external API, MQTT/HTTP, automation, actuator,
dashboard, or production integration.
