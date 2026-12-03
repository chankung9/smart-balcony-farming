# Roadmap

Status: Draft | Version: 0.1 | Last Updated: 2026-12-03

Milestones are planning targets only; none is complete. Exit evidence should be
attached to the milestone issues before closure.

| Milestone | Focus | Entry criteria | Exit criteria |
|---|---|---|---|
| M0 — Project Foundation | Repository and documentation baseline | Repository created | Scope, requirements, safety boundaries, tracking templates, and open questions reviewed |
| M1 — Engineering Research | Growing method, plant, sensors, cost, power, and safety | M0 baseline available | Alternatives compared with sources; site assumptions checked; candidate BOM and budget risk documented |
| M2 — Architecture Design | System interfaces, control, and compatibility | M1 evidence available | ADRs reviewed; selected components shown compatible; wiring/power design independently validated; safety review complete |
| M3 — Hardware Prototype | Procurement and component tests | M2 approved; purchase plan within budget | Actual BOM and receipts/part IDs recorded; each sensor and actuator tested separately; results and failures logged |
| M4 — Integration | Firmware, monitoring, automation, dashboard | M3 component evidence available | Integration tests cover normal and failure modes; manual stop and bounded control verified |
| M5 — Evaluation | Plant and system trials | M4 tests pass; protocol and plant care plan documented | Trial observations and system data recorded; limitations and conclusions supported by evidence |

## Governance

- A milestone is not complete because its issue or documentation exists.
- Design decisions remain Proposed until the stated validation is complete.
- Purchase and build plans should be checked against current local prices and
  exact part documentation at the time of decision.
- Plant-health outcomes require an actual trial; no result is assumed here.
