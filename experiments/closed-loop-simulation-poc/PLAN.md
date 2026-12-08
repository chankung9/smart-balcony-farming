# Closed-loop simulation POC plan

## Goal and scope

Implement an isolated Go POC for deterministic autonomous control using the
existing container water-balance equations and normalized observation contract.
The simulation runs offline on a logical clock; no central service, network,
firmware, physical device, or additional actuator is in scope.

## Approved decisions

| ID | Implementation |
|---|---|
| D01 | Stateful step-based model; each interval stores water state and feeds current-interval irrigation into the model. |
| D02 | Fixed configurable logical time step; default 15 minutes, no sleeping or wall-clock scheduling. |
| D03 | Go observation provider, identity mapping of model soil-water content, and the existing normalized contract. |
| D04 | Autonomous node with local policy, safety, actuator, state, decisions, and telemetry. |
| D05 | Strict declarative JSON policy with ID/version, finite parameters, metric conditions, explicit operators, and ordered actions; invalid updates retain the active policy. |
| D06 | One duration-based `water_pump`; flow-rate conversion and deterministic partial failure. |
| D07 | Sequential execution, independent safety guard, actual-delivery-only feedback, and isolated recoverable faults. |
| D08 | Five days by default: 120 hours and 480 intervals at 15 minutes. |

The shared model is extracted into the predecessor POC's importable `model`
package. The predecessor command and its existing `Config`, `Flux`, `Balance`,
and `Step` API continue to work through a compatibility wrapper.

## Validation plan

- Unit-test clock defaults, interval grid, timezone-aware timestamps, observation
  quality states, valid zero, policy validation and activation, safety limits,
  pump duration conversion, and conservation.
- Exercise all required acceptance scenarios:
  - S01 Normal Drying
  - S02 Automatic Watering
  - S03 Sufficient Moisture
  - S04 Invalid or Missing Observation
  - S05 Safety Limit Enforcement
  - S06 Actuator Failure and Actual Water Delivery
  - S07 Policy Version Change
  - S08 Telemetry Failure and Continued Autonomous Operation
- Run identical baseline and closed-loop inputs, check 480 intervals, compare
  initial conditions and forcing, and enforce `1e-10 L` water-balance tolerance.
- Verify sequential actuator start/end offsets, cumulative interval duration,
  cooldown from actual end time, partial-failure timing, and daily safety
  accounting across interval/day boundaries. Rejected commands do not consume
  logical interval time.
- Verify baseline comparison checks configuration, initial storage, logical
  timestamps, interval grid, rain, and ET demand (actual plus unmet ET); inject
  mismatched records and configuration to ensure the match flag becomes false.
- Run repeated output generation and compare SHA-256 hashes.
- Run the predecessor container water-balance and virtual-device Go tests and
  static checks, plus available Python provider regressions.
- Review the complete branch diff and verify only this POC, its shared model
  extraction, and directly related architecture documentation changed.

## Stage 3 compact-telemetry integration evidence

The test-only adapter in `stage3_integration_test.go` connects the existing
simulation telemetry callback to the accepted `LocalJournal` and
`SynchronizeLocalJournal`; the standalone runner, policy, safety guard,
actuator, and model are unchanged. IN01–IN04 use the five-day 15-minute
closed-loop setup and compare each control step and water-balance state
against the checked-in closed-loop result. They exercise normal HTTP sync,
four bounded offline sync failures while the loop continues, actual journal
capacity rejection while control and safety continue, and recovery of retained
identities after connectivity returns. A separate minimal compatibility check
decodes a retained record and verifies an unsupported HTTP schema is rejected.

The tests use deterministic logical checkpoints and sequential requests.
Their evidence does not establish real-time or concurrent embedded scheduling.
Exact results are recorded in
`../compact-telemetry-poc/results/v2/stage3/`.

## Out of scope

Physical sensors or actuators, ESP32 firmware, network protocols, gateways,
central/fleet management, remote updates, additional actuators, and portfolio
website changes. The example of 1,000 nodes across 1,000 rai is illustrative,
not a performance or capacity target.

## Status

Implementation, test evidence, generated results, and remaining limitations are
recorded in `REPORT.md`.
