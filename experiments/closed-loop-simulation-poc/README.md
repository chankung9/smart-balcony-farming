# Closed-loop simulation POC

Offline, deterministic Go simulation of a local autonomous irrigation node.
The node evaluates normalized observations with a limited JSON policy, applies
an independent safety guard, executes a duration-based virtual water pump, and
feeds only actual delivered water into the current environmental-model interval.
This is a software experiment, not physical validation or production control.

## Reproduce

From this directory on Windows, with Go 1.22 or later:

```powershell
$env:GOPROXY='off'
$env:GOSUMDB='off'
$env:GOTOOLCHAIN='local'
$env:GOVCS='*:off'
go test -count=1 -v .
go vet .
go run .
Get-FileHash results\baseline.json,results\closed-loop.json,results\comparison.json -Algorithm SHA256
```

`go run .` reads `experiment.json`, `policy.json`, and `policy-v2.json`, then
regenerates the three JSON files in `results\`. Re-run it and compare hashes to
verify repeatability. No wall-clock time, sleep, network, external service,
hardware, or Python runtime is required for the standalone
runner. The package's Stage 3 integration tests use local `httptest` HTTP and
the compact telemetry module with its declared codec dependencies. Go modules
are replaced from this repository checkout; keep the sibling POCs available.

The default simulation is 120 logical hours with 480 fixed 15-minute intervals.
Its start time is simulation input; timestamps in the result are logical
simulation timestamps, not execution timestamps.

## Design and data flow

For each interval, the runner observes the current soil-water state, applies any
scheduled local policy update, evaluates the active policy, checks each
duration-based pump command through the independent guard, and executes accepted
commands sequentially. The environmental model then advances once using actual
delivered irrigation, rain, and ET for that same interval. Local interval
records retain the observation, policy decision, requested and actual watering,
rejections, water-balance values, telemetry outcome, and fault events.

Within an interval, each accepted action starts at the preceding action's
actual end offset. A completed action advances the timeline by its requested
duration; a partial actuator failure advances it only by actual runtime. A
safety-rejected command records its start and proposed end but consumes no
interval time, so later, shorter commands may still fit. Cooldown is measured
from the previous action's actual end. The environmental model advances once
after all accepted actions, using only total actual delivery.

The Go observation provider maps model VWC to the existing
`soil_water_content` contract (`m3/m3`) by identity and preserves timestamp,
quality, provider, source, spatial support, and temporal resolution. Valid
zero, missing, invalid, and unsupported values remain distinct. The policy
engine sees observations only; it has no access to model storage.

The policy format is intentionally narrow: policy ID/version, finite numeric
parameters, ordered metric conditions and ordered `water_pump` actions. Unknown
fields, metrics, operators, and actuators are rejected. An invalid update is
reported and does not replace the active policy. No script execution is
supported.

The pump uses a configured flow rate in L/min. Requested seconds are converted
to requested volume, while actual duration determines delivered volume. The
guard enforces valid soil-water observations, maximum pump duration, maximum
daily delivered volume, minimum cooldown, and a per-interval action-duration
limit. Its daily accounting follows 24-hour logical simulation days and splits
delivered water at a logical day boundary when necessary.

## Stage 3 compact-telemetry integration

The test-only adapter in `stage3_integration_test.go` maps the existing
soil-water observation into the compact telemetry contract and records actual
delivered irrigation as `irrigation_depth` (`mm`). It uses the R06
`LocalJournal` and the existing Stage 2 bounded HTTP synchronizer. Synchronizing
every 120 logical steps is sequential on the simulation caller; network or
journal errors are surfaced through the existing telemetry sink and do not
stop later control steps. The IN01–IN04 tests compare per-step control state
and environmental trajectory to `results\closed-loop.json`. They establish
logical simulation independence only, not real-time scheduling or concurrent
embedded execution.

Run the integration and schema compatibility checks with:

```powershell
go test -count=1 -run '^TestStage3(IN0[1-4].*|MinimalSchemaCompatibility)$' -v .
```

Reproducible Stage 3 details and results are stored in the adjacent compact
telemetry POC at
`..\compact-telemetry-poc\results\v2\stage3\`.

## Results

- `results\baseline.json`: no-policy reference run.
- `results\closed-loop.json`: autonomous run, including active policy version
  changes and interval decisions.
- `results\comparison.json`: shared baseline/closed-loop summary.

The balance tolerance is the predecessor model's `1e-10 L`. Residuals are
recorded per interval and cumulatively in the summary.

## Limits

The bucket model and forcing are synthetic. This experiment does not validate
sensor accuracy, plant stress, hydraulic dynamics, physical pump flow, firmware,
electrical safety, network behavior, fleet management, or remote updates. It
does not implement any central service, gateway, hardware integration, or
actuator other than the virtual water pump. See `PLAN.md`, `REPORT.md`, and
`../../docs/decisions/ADR-005-autonomous-edge-and-closed-loop-simulation.md`.
