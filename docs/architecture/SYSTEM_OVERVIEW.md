# System Overview

Status: Proposed | Version: 0.1 | Last Updated: 2026-12-03

## Concept

The candidate system observes conditions around a plant and its growing
medium, makes readings available to a local operator interface, and may later
operate a bounded irrigation device. The goal is to support informed care, not
to assume that a single sensor reading fully describes plant needs.

## Major subsystems

1. **Growing installation:** plant, container or growing structure, medium,
   drainage, and water reservoir; choices remain open.
2. **Sensing:** candidate air temperature/humidity, ambient light, and
   capacitive moisture sensing. Sensor placement and suitability are untested.
3. **Edge controller:** an ESP32-family board is one candidate to sample
   sensors and communicate status. Exact model and firmware are undecided.
4. **Local monitoring:** ESPHome and Home Assistant are candidates for device
   integration, history, dashboard, and possibly automation.
5. **Actuation:** a small pump or alternative watering method may be considered
   only after flow, power, isolation, leakage containment, and fail-off behavior
   are validated.
6. **Operator and safety path:** visible device/fault state and a manual way to
   disable irrigation are required design outcomes.

## Operating boundaries

- Sensor values are observations, not direct proof of plant stress.
- Unknown, stale, or implausible readings must not be treated as permission to
  water.
- Network loss must not produce uncontrolled actuator behavior; final behavior
  depends on the selected control architecture and must be tested.
- The project is planning-only. No subsystem is implemented or verified.

## Unresolved design questions

See the [ADRs](../decisions/) and the
[open research issues](https://github.com/chankung9/smart-balcony-farming/issues).
Key questions include growing method/plant, controller and protocol,
measurement strategy, safe low-voltage power, and whether automation fits the
budget and maintenance capacity.
