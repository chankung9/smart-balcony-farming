# Project Scope

Status: Draft | Version: 0.1 | Last Updated: 2026-12-03

## Initial scope

- Research plant and growing-method options that fit the balcony area.
- Define requirements and make evidence-based component and architecture
  decisions.
- Prototype environmental sensing; evaluate sensor accuracy, placement, and
  calibration.
- Assess a safe irrigation actuator path; implement only after design review.
- Add local visualization and an experiment record if the selected stack
  supports them with reasonable effort.

All hardware and software described before evidence is labeled **Proposed**.

## Future possibilities

- Environmental alerts, bounded irrigation scheduling, or moisture-informed
  watering after plant-specific thresholds are measured.
- Local history export and simple comparisons across trials.
- Weather-aware operation, only if local reliable data and a clear benefit are
  established.

## Explicit exclusions

- Automatic fertilizer dosing, pesticide application, or chemical handling.
- Unattended operation without a tested manual stop, overflow control, and
  power/network failure plan.
- Exposing Home Assistant or device control directly to the public internet.
- Custom backend/database, cloud dependency, or multi-device fleet management
  absent a justified requirement.
- Any modification to the separate portfolio repository.

## Dependencies

- Measured site conditions and confirmation of usable area, sun exposure,
  drainage, and access to a safe power source.
- Plant-specific growing guidance from authoritative horticultural sources.
- Manufacturer data for selected electronics and environmental ratings.
- Local procurement research and compatibility verification.
- Later access to a suitable test setup and a way to observe actual water flow.

## Constraints and assumptions

- The initial area is approximately 60 × 40 cm; usable volume and mounting are
  not yet measured.
- “Near full-day sunlight” is unquantified and may include high heat or rain.
- THB 1,000–3,000 is a planning budget, not a confirmed total-cost ceiling.
- No components are currently purchased; all candidate costs need current local
  verification.
- Growing method, plant, controller, protocol, and automation thresholds are
  undecided.
