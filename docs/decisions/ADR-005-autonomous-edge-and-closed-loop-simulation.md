# ADR-005: Autonomous edge control and closed-loop simulation

Status: Accepted for the isolated POC and proposed future architecture
Date: 2026-12-05

## Context

The container water-balance POC steps a bucket model and the virtual-device POC
replays observations, but neither executes local policy feedback. Issue #10
approves a deterministic Go simulation to exercise that boundary. This decision
does not approve physical actuation, production control, firmware, network
protocols, or a fleet service.

The existing provider-independent observation contract remains authoritative:
`experiments/aquacrop-poc/observation.schema.json`. The virtual sensor adapter
is a separate provider and is not copied into the closed-loop POC.

## Decisions

| ID | Decision |
|---|---|
| D01 | Use a stateful, step-based environmental simulation and feed actual irrigation into the current interval. |
| D02 | Use a configurable fixed logical time step; default to 15 minutes and do not sleep or consult wall-clock time. |
| D03 | Implement a Go observation provider that preserves the normalized contract and initially maps soil water content by identity. |
| D04 | Model an autonomous node whose observation, policy, safety, actuator, state, and telemetry paths execute locally without a service or network. |
| D05 | Use a constrained declarative JSON policy with IDs, versions, finite parameters, metric conditions, explicit operators, and ordered water-pump actions. Reject unsupported policy input and keep the last valid activation. |
| D06 | Implement only a duration-based virtual `water_pump`; calculate requested and actual time and delivered water from its configured flow rate, including deterministic partial failure. |
| D07 | Execute intervals sequentially. An independent guard validates observations, maximum pump duration, daily delivered volume, cooldown, and interval duration. Isolate observation, policy-update, actuator, and telemetry faults; terminate on model errors. |
| D08 | The default run is five days (120 hours) at 15-minute intervals (480 intervals). |

Unavailable observations are null and retain distinct `missing`, `invalid`, and
`unsupported` quality values; a valid numeric zero remains valid. Policy
evaluation receives observations only, never model storage or other hidden
state. Safety checks remain active regardless of policy version. Only actual
delivered water is applied to the water balance.

The POC reuses the container water-balance equations through a small importable
Go model package. The predecessor package keeps its existing `Config`, `Flux`,
`Balance`, and `Step` API and numerical behavior.

## Future platform direction (not implemented)

### Autonomous edge nodes

Each future node should operate offline-first using a local policy interpreter,
configuration, and persistent state. Independent local safety enforcement must
remain in the actuation path. When communication is available, a node may
periodically export queued telemetry; telemetry loss must not disable local
control.

### Data plane and control plane

The data plane carries observations, local decisions, actuator results, and
periodic telemetry. The optional control plane is separate and has three update
levels:

- **L1 — configuration:** bounded parameters and identity/site configuration.
- **L2 — declarative policy/logic:** constrained rules interpreted by the
  installed runtime.
- **L3 — firmware/code:** runtime, interpreter, and hardware-driver changes.

An L2 policy update cannot repair a defect in the runtime, policy interpreter,
or hardware driver; those require a separately reviewed L3 update.

### Future fleet management

A future fleet service should track unique node identity, desired state versus
reported state, and compatible configuration/policy/firmware versions. Rollout
and activation must be per node, with explicit applied, pending, failed, and
unconfirmed states; delayed acknowledgments must not be mistaken for success.
Updates require authentication, persistent staging, validation, atomic
activation, and rollback/recovery. Local gateways and delayed/offline
communications may be appropriate where Internet access is unavailable.

The example of 1,000 nodes across 1,000 rai is illustrative only; it is not a
capacity target or engineering requirement. This ADR does not implement a
central service, fleet management, transport, remote update, firmware, or
hardware integration.

## Consequences

- The simulation is deterministic and offline, but synthetic bucket parameters
  do not establish physical accuracy or sensor equivalence.
- Declarative policy is intentionally less expressive than a general-purpose
  language; arbitrary script execution is excluded.
- Existing production architecture remains proposed and requires separate
  hardware, agronomic, security, and operational validation before deployment.
