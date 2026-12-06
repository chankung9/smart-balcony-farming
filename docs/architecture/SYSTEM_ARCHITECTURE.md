# System Architecture

Status: Proposed for production | Version: 0.2 | Last Updated: 2026-12-05

The architecture below describes the future autonomous edge direction. The
offline Go experiment is a host-side simulation only; it does not implement
firmware, physical actuation, network communication, or fleet services. The
approved experiment and longer-term boundaries are recorded in
[ADR-005](../decisions/ADR-005-autonomous-edge-and-closed-loop-simulation.md).

```mermaid
flowchart TB
  subgraph Edge["Autonomous edge node — future, offline-first"]
    Sensors["Candidate sensors / observations"]
    Validate["Local validity and freshness checks"]
    State["Local configuration and persistent state"]
    Policy["Local declarative policy interpreter"]
    Safety["Independent local safety guard"]
    Driver["Hardware driver / actuator boundary"]
    Pump["Candidate water pump"]
    Telemetry["Local telemetry queue"]
    Clock["Logical / sampling clock"]
    Sensors --> Validate --> Policy
    State --> Policy
    Clock --> Policy
    Policy --> Safety --> Driver --> Pump
    Validate --> Telemetry
    Policy --> Telemetry
    Safety --> Telemetry
  end
  Pump --> Plant["Plant, container, medium<br/>method and plant TBD"]
  Plant --> Sensors
  Operator["Operator"] --> Manual["Physical manual stop / inhibit<br/>design TBD"]
  Manual -. "must override actuation" .-> Driver
  Telemetry -. "periodic export when available" .-> Gateway["Optional local gateway"]
  Gateway --> DataPlane["Data plane: history / monitoring"]
  subgraph Control["Optional future control plane — not implemented"]
    L1["L1: configuration"]
    L2["L2: declarative policy"]
    L3["L3: firmware / code"]
  end
  Control -. "authenticated, staged updates" .-> Gateway
  Gateway -. "delayed / offline delivery" .-> State
```

## Architecture boundaries

- Local policy and safety must continue to operate without a central service or
  network. Telemetry export is optional and must not be a control dependency.
- Keep data-plane telemetry separate from control-plane updates. L1
  configuration, L2 declarative policy, and L3 firmware/code have distinct
  validation and activation risks. L2 cannot fix defects in the runtime,
  interpreter, or hardware drivers.
- Future fleet management needs unique node identity, desired and reported
  state, version compatibility, per-node rollout, and confirmed activation.
  Report applied, pending, failed, and unconfirmed states; account for delayed
  acknowledgments.
- Authenticate updates, persistently stage and validate them, activate
  atomically, and provide rollback/recovery. Local gateways and offline
  communications are possible future options, not current implementations.
- The illustrative example of 1,000 nodes across 1,000 rai is not a capacity
  target or engineering requirement.
- Hardware defaults, physical manual stop, leak containment, and actuator
  failure behavior require separate hardware validation; software simulation
  is not a safety guarantee.

## Validation required before implementation

- Confirm sensor electrical compatibility with exact board/module variants and
  define local data-freshness behavior.
- Confirm enclosure and placement for sun, rain, condensation, and heat.
- Validate the power budget including startup/current behavior of the pump.
- Select a driver with suitable ratings and protective/isolation measures based
  on manufacturer documentation and competent review.
- Test boot, brownout, disconnect, stale data, actuator faults, and network loss.
- Validate update authentication, compatibility, persistent staging, atomic
  activation, rollback, and delayed acknowledgment behavior before any fleet
  update system is considered.
