# Firmware Design

Status: Proposed | Version: 0.1 | Last Updated: 2026-12-03

No firmware exists yet. ESPHome on a supported ESP32-family board is a
candidate, not a commitment.

## Proposed responsibilities

- Read selected sensors at a documented interval.
- Attach units, timestamps or sequence/freshness information, and validity
  state to observations.
- Report sensor and connectivity faults explicitly.
- Keep actuator output in a safe state on boot, reset, invalid configuration,
  or required sensor failure.
- Accept only bounded control requests if actuation is later approved.

## Configuration strategy

- Keep reusable firmware configuration under `firmware/esp32/` and
  Home Assistant ESPHome integration under `home-assistant/esphome/`.
- Use placeholders/examples for device names and network settings.
- Keep credentials in ignored secret files; never commit real credentials.
- Record board/module revision and firmware version with test results.
- Avoid pin assignments until exact board and module are selected and checked.

## Error handling and recovery

Distinguish unavailable, stale, invalid, and plausible readings. Do not replace
faults with zeros or stale last-known values without an explicit stale marker.
On reboot, verify output state before enabling anything. Define timeout,
reconnection, and update behavior after the controller and protocol are
selected. Test sensor disconnection, malformed values, brownout, network loss,
and interrupted update before any unattended operation.

## Implementation gate

An implementation claim requires committed configuration/source and evidence
that it builds for the selected target. A verification claim additionally
requires test conditions and results.
