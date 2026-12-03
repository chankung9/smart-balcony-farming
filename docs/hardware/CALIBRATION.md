# Calibration and Sensor Validation Plan

Status: Proposed | Version: 0.1 | Last Updated: 2026-12-03

No calibration has been performed. Select a sensor and reference method first;
calibration cannot correct poor placement, unsuitable environmental exposure,
or an unstable sensor.

## General procedure

1. Record sensor/module manufacturer, part number, serial/lot if available,
   interface, firmware/config version, and date.
2. Select a reference instrument or method with known limitations and record
   its identification and stated uncertainty.
3. Stabilize the setup, document location and conditions, and take repeated
   paired readings across the intended operating range.
4. Keep raw readings. Derive correction only when supported by data; document
   method, fit, residuals, uncertainty, and range where correction is valid.
5. Repeat after repositioning or a meaningful configuration/hardware change.
6. Define inspection/recheck frequency after drift is observed; do not assume
   permanent calibration.

## Measurement-specific notes

- **Temperature/RH:** avoid direct solar exposure and compare after both
  instruments stabilize. A reference comparison is not a traceable calibration
  unless the reference itself supports that claim.
- **Light:** fix orientation and distance. A lux comparison does not establish
  PAR or plant-light adequacy.
- **Medium moisture:** use the final medium, container, and probe placement.
  Record a defined dry-to-wet series and an independent mass/water reference
  where practical. Do not transfer a calibration curve between media.

## Calibration record fields

```text
Record ID:
Sensor/module and identifier:
Reference instrument/method:
Date and operator:
Firmware/configuration version:
Environment and setup:
Raw readings and reference readings:
Correction method (if any):
Residuals / uncertainty / valid range:
Known limitations:
Next review trigger:
```
