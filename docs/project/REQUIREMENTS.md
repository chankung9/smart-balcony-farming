# Requirements

Status: Draft | Version: 0.1 | Last Updated: 2026-12-03

Priorities: **Must** = required for a useful/safe project outcome; **Should** =
valuable if feasible; **Could** = optional. Thresholds marked TBD must be
resolved with a rationale before acceptance. All requirements are currently
**Proposed** and unverified.

| ID | Description | Priority | Acceptance criteria | Status |
|---|---|---|---|---|
| FR-001 | Record selected environmental readings with timestamps. | Must | A test log demonstrates each selected input, timestamp behavior, units, and invalid-reading handling. Sensor set TBD. | Proposed |
| FR-002 | Make current readings and historical observations visible to the operator. | Should | A documented dashboard or equivalent displays selected signals and indicates stale/unavailable data. | Proposed |
| FR-003 | Allow the operator to stop or inhibit irrigation manually. | Must | A test demonstrates a manual stop that takes precedence over automatic requests. Exact control mechanism TBD. | Proposed |
| FR-004 | Control irrigation only under an explicitly enabled, bounded policy. | Must | Tests show documented enable/disable, maximum run bound, and safe response to missing/invalid inputs. Timing and threshold values TBD. | Proposed |
| FR-005 | Retain calibration and experiment observations with configuration context. | Should | Records identify device/sensor, method, date, conditions, and relevant firmware/config version. | Proposed |
| FR-006 | Surface fault and communication states to the operator. | Must | Injected or simulated sensor/network faults are visible and do not silently become valid readings. | Proposed |
| NFR-001 | Keep the design appropriate to a small balcony and provisional budget. | Must | Selected BOM includes dimensions/fit notes and verified local quotes; total cost and exclusions are reviewed before purchase. | Proposed |
| NFR-002 | Prevent water-related faults from energizing unsafe or uncontrolled equipment. | Must | Reviewed design separates water/electronics, defines actuator default state and independent stop, and passes documented fault tests before unattended use. | Proposed |
| NFR-003 | Make the system understandable and maintainable. | Should | Setup, configuration, calibration, and recovery steps are documented; secrets are excluded from version control. | Proposed |
| NFR-004 | Use local operation where practical and avoid unnecessary internet exposure. | Should | Architecture review documents network dependencies and verifies no direct public control endpoint is required. | Proposed |
| NFR-005 | Avoid unsupported performance claims. | Must | Accuracy, availability, and plant-outcome claims reference repeatable tests and stated uncertainty; unknown targets remain TBD. | Proposed |

## Open measurement targets

- Acceptable temperature/humidity and light measurement error: TBD after sensor
  selection and comparison method are defined.
- Sensor sampling interval and data retention: TBD based on plant needs and
  storage limits.
- Pump maximum runtime and daily volume: TBD after plant, container, emitter,
  and flow measurements are known.
- Network recovery and stale-data interval: TBD after the protocol is selected.
