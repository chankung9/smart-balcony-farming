# Virtual sensor adapter plan

Base: `origin/main` at `3510e596fade0eb2d3ff3e928d1be90442f82edd`,
including the AquaCrop timestamp correction. Issue #8 and ADR-004 define the
experimental provider boundary.

1. Wrap the container water balance provider using the existing Python
   observation contract and unchanged consumer. Transform only simulated soil
   water content; pass other metrics through, and reject physical or other
   non-simulation soil observations. Preserve upstream quality, time, unit,
   spatial support and provenance while explicitly labeling synthetic output.
2. Provide validated synthetic configuration: seeded Gaussian noise, bias,
   resolution, probabilities of missing/invalid readings, and indexed stuck
   intervals. Identity defaults introduce no measurement errors. Document exact
   order, bounds, and behavior when a stuck interval has no prior reading.
3. Use standard-library tests for identity, seeded repeatability, arithmetic,
   bounds, quality faults, stuck behavior, metadata, source rejection, and the
   existing consumer. Generate a deterministic comparison CSV and SVG using the
   committed container simulation output; verify regeneration byte-for-byte.
4. Run offline validation with site packages disabled; inspect code for network
   calls. Report commands, actual results, compatibility, security limits,
   reproducibility, and a Wokwi/ESP32 recommendation without claiming physical
   accuracy or calibration.
