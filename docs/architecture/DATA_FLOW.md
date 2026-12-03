# Data Flow

Status: Proposed | Version: 0.1 | Last Updated: 2026-12-03

No data pipeline is implemented. The following is the intended flow for
evaluation; protocol, sampling interval, units, retention, and host remain TBD.

```mermaid
flowchart LR
  Physical["Physical conditions"] --> Sensors["Sensors"]
  Sensors --> Sample["Edge sampling"]
  Sample --> Validate["Range / freshness / plausibility checks"]
  Validate -->|valid| Publish["Local publish or API (TBD)"]
  Validate -->|invalid| Fault["Fault state; no watering authorization"]
  Publish --> HA["Optional Home Assistant"]
  HA --> Store["History storage (TBD)"]
  HA --> Dashboard["Dashboard and alerts"]
  HA --> Policy["Proposed bounded policy"]
  Policy --> Gate["Enable, interlocks, manual inhibit"]
  Gate --> Actuator["Pump output (not implemented)"]
  Actuator --> Physical
  Operator["Operator"] --> Gate
```

## Data handling expectations

- Record timestamps, units, sensor identity, and validity state with each
  observation or associated diagnostic.
- Preserve the difference between unavailable data and a measured zero.
- Make stale readings visibly stale; exact stale interval is TBD.
- Keep credentials out of source files and logs.
- Record configuration and firmware versions with later test/experiment data.
- Limit retention to what the evaluation needs; the storage policy is TBD.

## Failure behavior to validate

Sensor fault or stale data: report the fault and do not authorize watering.
Network/host loss: use a verified fail-off strategy; do not assume automation
will continue locally until tested. Power reset or brownout: verify the physical
output state and recovery. Storage failure: surface loss of history without
misrepresenting it as a valid observation.
