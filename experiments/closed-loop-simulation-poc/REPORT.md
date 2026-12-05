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
- Runtime dependencies: Go standard library and the repository-local
  `container-water-balance-poc/model` package only. `go list -m all` listed the
  POC module and that local replacement; there are no third-party Go modules.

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

## Verification

All Go commands used offline module settings:
`GOPROXY=off`, `GOSUMDB=off`, `GOTOOLCHAIN=local`, and `GOVCS=*:off`.

| Command (from the stated directory) | Result |
|---|---|
| `go test -count=1 -v .` (this directory) | Passed; includes explicit S01-S08 acceptance subtests, policy/safety/observation tests, five-day grid, deterministic serialization, and baseline-vs-closed-loop checks. |
| `go vet .` (this directory) | Passed. |
| `go list -m all` (this directory) | Only this POC and the local container water-balance replacement. |
| `go run .` (this directory), twice | Passed; regenerated all three result files with identical per-file SHA-256 hashes. |
| `go test -count=1 .` (container water-balance POC) | Passed. |
| `go test -count=1 ./model` and `go vet . ./model` (container water-balance POC) | Passed; shared model package compiles and predecessor static analysis is clean. |
| `go test -count=1 .` and `go vet .` (virtual-device POC) | Passed. |
| `python.exe -B -S -m unittest -v test_adapter` (virtual-sensor adapter POC) | Passed; 10 tests. |
| `python.exe -B -S -m unittest -v test_provider` (container water-balance POC) | 4 tests passed; the committed-artifact byte comparison failed because the Windows checkout has CRLF files while generated output uses LF. A separate content comparison confirmed all generated artifacts match after CRLF normalization; no predecessor artifact or line-ending change was committed. |

The Python container-provider result is not reported as a full pass. The
remaining failure is an existing checkout line-ending mismatch, not a model
content difference. The new POC sets `results\*.json` to LF through its local
`.gitattributes` so its own generated hashes remain reproducible on Windows.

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
results/baseline.json    725937dc24052db6fd259ea3d39a10695208a5270914eee0bab9264e02e9e4af
results/closed-loop.json 89db016a8e5314890b22a28aa31ed911b1ffac00e05587393ba2180624763d2d
results/comparison.json  7035100402b9e20629728779be6f76d1bc4f540acebafce212535644d5cfbba9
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
