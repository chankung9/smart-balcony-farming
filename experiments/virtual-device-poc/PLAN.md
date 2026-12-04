# Go virtual device POC plan

## Goal and scope

Implement an isolated, offline Go model of deterministic device observation
replay, using the existing Virtual Sensor Adapter output format and observation
contract. The device abstraction is replaceable; this POC does not execute
ESP32 firmware or emulate hardware.

Included: schema-level observation validation, strict source-time ordering,
logical scheduling without sleeps, preservation of observation metadata,
explicit quality states, transient send-fault handling and recovery, expected
versus actual event comparison, fixed fixtures and standard-library tests.

Excluded: Wokwi/QEMU, firmware, peripherals, networking, actuators, closed-loop
simulation, APIs, dashboards, databases and changes to existing POCs.

## Design

`Observation` implements the provider-independent contract from
`experiments/aquacrop-poc/observation.schema.json`. The fixture selects valid,
missing and invalid records from the committed
`experiments/virtual-sensor-adapter-poc/results/comparison.csv`; it carries the
adapter's provider, synthetic provenance, support and resolution metadata in
the full observation shape.

`Device` exposes only `Send` and `Recover`. `Replay` validates the complete
input before calling the device, assigns each record a logical execution time
from its input index and configured interval, and leaves each source timestamp
untouched. On send failure it records the fault, calls recovery at that logical
time, retries the same observation once, then either continues or returns the
error. `VirtualDevice` supplies a deterministic one-shot fault for the fixture.

Quality is carried as-is: valid numeric zero remains a measurement, and
missing, invalid and unsupported observations require null values. Repeated
values stay valid; no stuck-value detector is implied. Source timestamps must
be strictly increasing. Logical times are replay offsets, not wall-clock times.

## Acceptance criteria

- [x] Reuse the adapter's output records and the existing observation field
  contract without editing other POCs.
- [x] Use Go standard library only and a minimal replaceable device interface.
- [x] Preserve source timestamp, value, units, quality, provider, source type,
  spatial/synthetic provenance and temporal resolution.
- [x] Validate chronological ordering before device calls.
- [x] Replay deterministically using logical time without real-time delays.
- [x] Demonstrate valid zero, unavailable quality states, repeated values,
  transient failure, recovery and retry.
- [x] Compare fixed expected events with actual replay output.
- [x] Run focused tests, vet and replay; verify repeated artifact hashes.
- [ ] Run tests, vet and replay from a clean checkout; record results in
  `REPORT.md`.
- [ ] Commit and push this feature branch for technical review.

## Assumptions and limitations

The adapter CSV omits some observation-contract metadata. The committed fixture
adds those fields based on the adapter's documented provenance and existing
observation contract; it is not an exporter from the Python implementation.
Logical time is deliberately independent of the source interval. A simulated
send fault is not a hardware fault model. There is no concurrent device input,
real-time scheduler, persistence guarantee, physical behavior, firmware
validation or feedback into the batch model.
