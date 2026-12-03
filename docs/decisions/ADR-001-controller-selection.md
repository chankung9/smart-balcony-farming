# ADR-001: Controller Selection

- Status: Proposed
- Date: 2026-12-03
- Context: The project needs a small controller for candidate sensors and possible local monitoring. Board size, cost, environmental exposure, firmware support, sensor interfaces, and later pump control must all be checked.
- Decision: Keep an ESP32-family board as the leading candidate for research, but do not select a model or purchase hardware yet.
- Alternatives: Other supported Wi-Fi microcontrollers; a controller without integrated Wi-Fi plus a separate gateway; no automation and manual measurement.
- Pros: ESP32-class boards commonly offer integrated wireless connectivity and peripheral options that may suit a compact prototype; ESPHome support is a candidate path.
- Cons: Board variants differ; development boards may not be suitable for outdoor exposure or pump power; Wi-Fi dependence and setup add complexity.
- Consequences: Exact module, board, voltage/interface constraints, firmware support, and lifecycle must be verified before closing this ADR.
- Open Questions: Is local Wi-Fi available? Which ESP32 variant is supported by the selected firmware? Can controller and dashboard costs fit the budget?
