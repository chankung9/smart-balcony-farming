# Closed-loop simulation POC report

## Recommendation

**GO for technical review of the isolated offline simulation POC. NO-GO for
physical irrigation control, hardware integration, or fleet deployment.** The
simulation verifies deterministic software behavior against the synthetic
bucket model; it does not establish sensor, plant, or hardware accuracy.

## Implementation

- Issue: [#10](https://github.com/chankung9/smart-balcony-farming/issues/10)
- Approved base: `main` at
  `1eed1262f0baaa0e20754067f926f87704ec6e15`
- Feature branch: `feature/closed-loop-simulation-poc`
- Experiment: this directory; generated runs are under `results\`.
- Go runtime used: Go 1.27.1, Windows amd64. The module declares Go 1.22.
- Standalone runner dependencies: Go standard library and the repository-local
  `container-water-balance-poc/model` package. The test module also imports
  `compact-telemetry-poc` for Stage 3 integration; its pinned codec dependencies
  are used by tests, not by the standalone simulation runner.

The implementation provides a logical clock, stateful interval simulation,
normalized Go observation provider, constrained/versioned JSON policy engine,
autonomous node, independent safety guard, duration-based virtual pump, local
telemetry sink, fault records, baseline runner, and JSON evidence. The
container-model equations are extracted into an importable package and the
predecessor keeps its original `Config`, `Flux`, `Balance`, and `Step` API.
The virtual-device POC informed observation and sequential-replay semantics;
the Python virtual-sensor adapter and observation contract are reused by shape,
not duplicated or imported at runtime.

Architecture decisions D01-D08 and the unimplemented long-term edge/control
plane/fleet direction are recorded in
[`ADR-005`](../../docs/decisions/ADR-005-autonomous-edge-and-closed-loop-simulation.md)
and summarized in the updated
[`SYSTEM_ARCHITECTURE.md`](../../docs/architecture/SYSTEM_ARCHITECTURE.md).

## Code-review revision

This revision addresses review findings against commit
`8effa554b07f8003fd1410b2df1d667fe2ab80df`.

- Sequential node actions carry cumulative logical offsets. Successful actions
  consume their actual duration; partial failures consume only the duration
  before failure. The following action starts at that actual end, and cooldown
  is checked against it. A safety-rejected action records its start and
  proposed end but consumes no time or water budget; later actions are checked
  against the unchanged remaining interval.
- The guard projects requested volume across logical-day boundaries and records
  actual volume by the day segment where it was delivered. This preserves
  conservative pre-execution safety checks and correct post-failure accounting.
- The comparison now checks each run's full recorded configuration against the
  shared expected configuration; initial model/storage; expected start-derived
  timestamp and step sequence for every interval; interval count and step size;
  rain litres per interval; and ET demand as `ETL + UnmetETL`.
  `InitialConditionsMatch` covers initial model configuration and starting
  storage. `ForcingAndClockMatch` covers configuration, time grid, rain, and ET
  forcing; both must be true to report a comparable setup. The JSON exposes
  each check separately.
- Added tests cover collectively overlong/fitting actions, rejection timeline,
  cooldown, partial failure followed by another action, daily volume across
  intervals and midnight, and mismatched timestamps/count/step/model/initial
  storage/rain/ET/configured start. These are in addition to the S01-S08
  scenario tests.

## Verification

All Go commands used offline module settings:
`GOPROXY=off`, `GOSUMDB=off`, `GOTOOLCHAIN=local`, and `GOVCS=*:off`.

| Command (from the stated directory) | Result |
|---|---|
| `go test -count=1 -v .` (this directory) | Passed after revision; includes S01-S08, sequential timing/cooldown/partial-failure cases, safety day-boundary accounting, and baseline mismatch cases. |
| `go vet .` (this directory) | Passed. |
| `go run .` (this directory), twice | Passed; all three generated JSON artifacts had identical per-file SHA-256 hashes across both runs. |
| Artifact balance verification (this directory) | Passed; all 480 interval residuals in each run and both cumulative residual summaries were 0 L, within `1e-10 L`. |
| `go list -m all` (this directory) | Only this POC and the local container water-balance replacement. |
| `go test -count=1 .`, `go test -count=1 ./model`, and `go vet . ./model` (container water-balance POC) | Passed; the model package has no separate test files. |
| `go test -count=1 .` and `go vet .` (virtual-device POC) | Passed. |
| `go test -count=1 -run '^TestStage3(IN0[1-4].*|MinimalSchemaCompatibility)$' -v .` (this directory) | Passed; IN01–IN04 and minimal schema compatibility passed. |
| `python.exe -B -S -m unittest -v test_adapter` (virtual-sensor adapter POC) | Not run: this Windows environment resolves `python.exe` to the Microsoft Store execution alias, and no Python interpreter was found in the standard installation locations. The subsequent provider command was not reached. |

Before this revision, the Python adapter suite had passed 10 tests and the
provider suite had 4 passing tests plus the known Windows CRLF/LF committed
artifact byte-comparison failure; normalized generated content matched. Those
historical results are not a rerun of this revision. The new POC sets
`results\*.json` to LF through its local `.gitattributes` so its own generated
hashes remain reproducible on Windows.

## Stage 3 compact-telemetry integration

The test-only adapter in `stage3_integration_test.go` reuses the actual
closed-loop simulation, R06 `LocalJournal`, grouped-JSON HTTP codec, and
Stage 2 `SynchronizeLocalJournal`. It records the existing soil-water
observation each step and records the actual delivered irrigation as an
`irrigation_depth` (`mm`) observation when an actuator execution occurs.
Synchronization is attempted sequentially every 120 logical intervals and at
the final interval. Storage and network errors are returned through the
existing telemetry sink; the simulation records those errors and proceeds to
the next control step.

All four scenarios use 480 logical 15-minute steps and exactly match the
checked-in `results\closed-loop.json` control trajectory and water-balance
records. Normal outcomes are one watering event, 1.2 L delivered, zero safety
rejections, zero water-balance residual, and final VWC
`0.37000000000000854`.

| Test | Result |
|---|---|
| `TestStage3IN01NormalOperation` | PASS; 481 telemetry records synchronized/acknowledged in eight HTTP requests. |
| `TestStage3IN02BackendOffline` | PASS; four sync failures at logical steps 119, 239, 359, and 479; all 481 records remain retained within configured bounds. |
| `TestStage3IN03StorageFailure` | PASS; 475 actual journal capacity rejections are surfaced; all 480 control steps still match baseline. An additional 8-step storage-failure probe safety-rejects all eight overlong commands without actuator execution. |
| `TestStage3IN04Reconnect` | PASS; two offline failures precede reconnection; 481 retained identities/content are accepted and reclaimed in eight successful batch requests. |
| `TestStage3MinimalSchemaCompatibility` | PASS; retained content decodes unchanged and schema 999 is rejected with HTTP 415 and zero ingestion. |

This is a deterministic sequential logical-time test, not a real-time or
concurrent embedded scheduling guarantee. Exact commands/results and
machine-readable outcomes are stored in
`../compact-telemetry-poc/results/v2/stage3/`. No existing simulation,
policy, safety, actuator, or water-balance source was modified.

## Baseline and closed-loop evidence

Both runs use the same explicit setup, preserved in `results\comparison.json`:
10 L substrate, 0.05 m2 area, initial VWC 0.40, capacity 0.45, saturation
0.65, start `2026-01-01T00:00:00+07:00`, 120 hours, 15-minute steps, ET
6 mm/day, and rain 0 mm/day. Both contain 480 intervals. The baseline has no
policy or irrigation; the closed-loop run activates policy `1.0.0` and then
`2.0.0`.

| Measure | Baseline | Closed loop |
|---|---:|---:|
| Final soil water content (m3/m3) | 0.25000000000000855 | 0.37000000000000854 |
| Time below 0.30 VWC | 39.75 hours | 0 hours |
| Requested water | 0 L | 1.2 L |
| Actual delivered water | 0 L | 1.2 L |
| Watering events | 0 | 1 |
| Safety rejections | 0 | 0 |
| Fault events | 0 | 0 |
| Active policy versions | none | `1.0.0`, `2.0.0` |
| Maximum absolute interval residual | 0 L | 0 L |
| Maximum absolute cumulative residual | 0 L | 0 L |

Soil-water observations are interval-start values; balance fields are
interval-end values after current-interval irrigation, ET, and rain. Time below
threshold counts valid interval-start samples. The model's existing
`1e-10 L` tolerance is checked for each step and cumulative residual.

Repeated artifact hashes (SHA-256):

```text
results/baseline.json    06d0d7395aaa8904879cb91ecf9bb6f87b6ecc1f3b97884f2af5023498fcd02b
results/closed-loop.json 6a12125c444e44cc939341f832985477ced9f6c81a240f9d743051180f724ed7
results/comparison.json  53f61ec3eaed4a49b81aad2c7e3b5212d5f527dbed23427d6d995910b1bdc077
```

## Acceptance scenarios

| Scenario | Evidence | Result |
|---|---|---|
| S01 Normal Drying | `TestAcceptanceScenarios/S01_NormalDrying` | Passed; baseline dries over 480 intervals with no watering and conserved water. |
| S02 Automatic Watering | `TestAcceptanceScenarios/S02_AutomaticWatering` | Passed; dry policy triggers and actual delivery is applied in the same interval. |
| S03 Sufficient Moisture | `TestAcceptanceScenarios/S03_SufficientMoisture` | Passed; no command is issued when the current observation is above threshold. |
| S04 Invalid or Missing Observation | `TestAcceptanceScenarios/S04_InvalidOrMissingObservation` | Passed; missing/invalid actions are skipped, unsupported is rejected, and each fault is recorded. |
| S05 Safety Limit Enforcement | `TestAcceptanceScenarios/S05_SafetyLimitEnforcement` | Passed; tests maximum pump duration, interval maximum, required observation, daily water cap, and cooldown. |
| S06 Actuator Failure and Actual Water Delivery | `TestAcceptanceScenarios/S06_ActuatorFailureAndActualDelivery` | Passed; a 120-second request fails after 30 seconds, delivers 0.3 L, and only 0.3 L reaches the model. |
| S07 Policy Version Change | `TestAcceptanceScenarios/S07_PolicyVersionChange` | Passed; version `2.0.0` activates locally and is reported; a separate test confirms rejected updates retain `1.0.0`. |
| S08 Telemetry Failure and Continued Autonomous Operation | `TestAcceptanceScenarios/S08_TelemetryFailureContinuesAutonomously` | Passed; telemetry failure is recorded while subsequent intervals and watering continue. |

## Review notes

- Simulation time is logical and distinct from wall-clock execution time. No
  runtime network, central server, external service, or real-time delay is used.
- Safety daily volume resets on 24-hour logical days from simulation start.
  Pump flow rate and policy/safety thresholds are synthetic experiment inputs.
- Sequential action timing is logical only. No waiting is simulated to satisfy
  cooldown; commands that violate cooldown are rejected without advancing the
  interval timeline. A later command can still run if it independently passes
  safety and fits the unchanged remaining time.
- Observation support is initially limited to identity-mapped
  `soil_water_content`; other contract metrics are represented as unsupported.
- Policy syntax is deliberately constrained; there is no arbitrary script or
  general-purpose expression execution.
- The new importable model subpackage and compatibility wrapper are a direct
  reuse-enabling change to the predecessor POC. Its behavior and existing Go
  regression suite pass.
- No central control plane, gateway, fleet manager, remote update, firmware,
  physical actuator, or additional actuator was implemented. The 1,000-node /
  1,000-rai example remains illustrative only.
- No physical accuracy, agronomic suitability, hardware safety, or production
  readiness is claimed. No other deviations or known implementation bugs are
  identified; the Windows CRLF mismatch in the existing Python provider
  artifact test remains an unrelated regression-test limitation.
