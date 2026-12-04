# Go virtual device POC

An offline Go-standard-library prototype for replaying synthetic sensor
observations through a replaceable device interface. It preserves the
Virtual Sensor Adapter observation contract and distinguishes source
observation time from logical execution time. It does **not** execute firmware
or emulate ESP32 hardware.

## Reproduce

From this directory, with Go 1.22 or later installed:

```powershell
go test -count=1 -v .
go vet .
go run .
```

No modules beyond the Go standard library are required. No network, paid
service, Python runtime, hardware, simulator or credentials are required.
`go run .` reads `fixtures/observations.json`, compares the full replay trace
with `fixtures/expected-events.json`, and writes `results/events.json`.

The fixture uses representative records from the existing
`experiments/virtual-sensor-adapter-poc/results/comparison.csv` and includes
their observation-contract provenance fields. This demonstrates compatibility
through fixtures; it does not invoke or directly integrate with the Python
adapter. Expected-event comparison validates selected fields: sequence, event
kind, logical time, error, source timestamp, quality and value. Separate tests
compare full observation metadata, including units and provenance, with input.

## Semantics

- Source timestamps must parse with an explicit RFC 3339 offset and be strictly
  increasing; invalid inputs are rejected before device calls. Equal timestamps
  and multiple observations sharing a timestamp are not supported; no
  tie-breaking behavior is defined.
- Logical time is `record index × configured interval`. Replay does not sleep,
  resample or alter source timestamps.
- Valid zero is numeric zero. Missing, invalid and unsupported values are null;
  their status labels remain distinct. Identical values remain valid.
- A send failure is recorded, recovery is attempted at the same logical time,
  and the failed observation is retried once. Recovery or retry errors are
  returned instead of being hidden.
- The generic `Device` interface can be replaced; `VirtualDevice` is only a
  deterministic host-side example.

See [PLAN.md](PLAN.md) for boundaries and [REPORT.md](REPORT.md) for completed
validation and recommendation.
