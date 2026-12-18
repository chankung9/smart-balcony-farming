# Smart Balcony Farming

**Status:** Backend, virtual-node, and management dashboard implementation | **Documentation version:** 0.3 | **Last updated:** 2026-12-10

A personal IoT engineering project exploring safe, measurable monitoring and
eventual automation for a small balcony growing area. The repository includes a
Go backend, an autonomous virtual node, and isolated simulation experiments.
No hardware has been purchased and no firmware has been implemented. Simulation
results are not physical measurements or approval for production automation.

The [AquaCrop POC](experiments/aquacrop-poc/README.md) is complete and its
implementation commit `a7e23b8c68deefc6bca44fa89690901c08e3b940` is included in
`main` (verified against `d422f29474893155d66e9f47a13b6bbd8caa0c2c` on 2026-12-04).
See its [report](experiments/aquacrop-poc/REPORT.md) for current validation,
historical execution records and the unresolved heat-stress discrepancy.

## Objectives

- Observe environmental and growing-medium conditions with documented limits.
- Evaluate whether modest automation is useful and safe in a balcony setting.
- Collect traceable measurements and present them in a maintainable dashboard.
- Validate the design through staged tests before describing anything as built.

## Planned capabilities

These are goals, not implemented features:

- Candidate sensing of air temperature/humidity, ambient light, and growing
  medium moisture.
- A possible low-voltage irrigation actuator with interlocks and manual control.
- Local monitoring and history, potentially using ESPHome and Home Assistant.
- Calibration records, experiment logs, and explicit failure-state reporting.

The controller, growing method, plant, sensors, communication protocol, and
automation thresholds remain open decisions.

## Proposed high-level architecture

```mermaid
flowchart LR
  Plant["Plant and growing medium"] --> Sensors["Candidate sensors"]
  Sensors --> Controller["Candidate ESP32 controller"]
  Controller --> Local["Local network / protocol TBD"]
  Local --> HA["Candidate Home Assistant"]
  HA --> History["History and dashboard"]
  HA --> Control["Proposed irrigation control"]
  Control --> Pump["Pump and water system (not selected)"]
  Pump --> Plant
```

This is conceptual only. Electrical interfaces, placement, power, and
compatibility require engineering validation before wiring or purchasing.

## Initial constraints

| Item | Initial context |
|---|---|
| Location / area | Balcony; approximately 60 × 40 cm |
| Sunlight | Near full-day sunlight (observation to be confirmed) |
| Budget | THB 1,000–3,000 initial planning range |
| Growing method / plant | Not decided |
| Automation / dashboard | Desired |
| Hardware / implementation | None purchased; planning only |

## Roadmap

1. **M0 — Project Foundation:** baseline documentation, scope, and tracking.
2. **M1 — Engineering Research:** compare growing methods, candidate plants,
   sensing options, costs, power, and safety.
3. **M2 — Architecture Design:** resolve interfaces and control design with
   reviewed ADRs and a compatible BOM.
4. **M3 — Hardware Prototype:** procure approved parts and test components
   independently, recording evidence.
5. **M4 — Integration:** implement and test firmware, automation, dashboard,
   and failure handling.
6. **M5 — Evaluation:** run documented trials and record results and limits.

Milestones remain open until their recorded exit criteria are met. See
[the detailed roadmap](docs/project/ROADMAP.md).

## Repository navigation

- [Partner recruitment landing page](web/landing-page/README.md) (standalone,
  simulated dashboard; [development preview (develop)](https://develop.smart-balcony-farming.pages.dev/)
  and [production (main)](https://smart-balcony-farming.pages.dev/), both on Cloudflare Pages.
  The former GitHub Pages host was retired. Production Formspree inbox receipt was
  verified; email notification delivery remains unconfirmed).
- [Stage 1 backend foundation](docs/architecture/STAGE1_BACKEND.md)
- [Stage 2–3 backend data and virtual node](docs/architecture/STAGE2_3_BACKEND_NODE.md)
- [Stage 4 management API and dashboard](docs/architecture/STAGE4_MANAGEMENT_DASHBOARD.md)

- [Project brief](docs/project/PROJECT_BRIEF.md), [scope](docs/project/PROJECT_SCOPE.md),
  [requirements](docs/project/REQUIREMENTS.md), and [roadmap](docs/project/ROADMAP.md)
- [System overview](docs/architecture/SYSTEM_OVERVIEW.md),
  [architecture](docs/architecture/SYSTEM_ARCHITECTURE.md),
  [data flow](docs/architecture/DATA_FLOW.md), and
  [safety and security](docs/architecture/SECURITY_AND_SAFETY.md)
- [Candidate BOM](docs/hardware/HARDWARE_BOM.md), [sensor specification](docs/hardware/SENSOR_SPECIFICATION.md),
  [conceptual interfaces](docs/hardware/WIRING_DIAGRAM.md), and
  [calibration plan](docs/hardware/CALIBRATION.md)
- [Firmware design](docs/software/FIRMWARE_DESIGN.md),
  [automation logic](docs/software/AUTOMATION_LOGIC.md), and
  [dashboard design](docs/software/DASHBOARD_DESIGN.md)
- [Experiment plan](docs/experiments/EXPERIMENT_PLAN.md) and
  [plant growth log](docs/experiments/PLANT_GROWTH_LOG.md)
- [Architecture decision records](docs/decisions/)
- [Open engineering research issues](https://github.com/chankung9/smart-balcony-farming/issues)

### Funding & Partnerships

These are draft business plans, pending approval; they do not change project scope
or authorize purchases, field deployments, funding applications, or commitments.

- [Funding Strategy](docs/funding/README.md)
- [Funding Opportunities](docs/funding/SOURCES.md)
- [Grant Proposal](docs/funding/PROPOSAL.th.md)
- [Pilot Validation](docs/funding/PILOT.md)
- [Budget Planning](docs/funding/budget.csv)
- [Partnership Development](docs/funding/PARTNERS.th.md)

## Safety notice

This repository is not an installation or wiring guide. Keep water physically
separated from mains electricity and exposed electronics. Do not connect a
pump, choose a power supply, or publish pin-level wiring based on these
proposals. Validate voltage/current, isolation, enclosure suitability, and
fail-safe behavior against authoritative component documentation before
building. Provide a safe manual way to stop irrigation.

## Evidence policy

Design proposals are labeled **Proposed**; confirmed project context is
identified as initial context; unknowns are listed as open questions.
Implementation and verification claims require repository evidence, such as
firmware, test records, photographs, or measured experiment logs. Offline simulation
evidence is present under `experiments/`; physical
implementation and measurement evidence is not present yet.
