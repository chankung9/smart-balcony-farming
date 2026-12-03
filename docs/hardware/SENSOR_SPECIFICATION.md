# Sensor Specification

Status: Proposed | Version: 0.1 | Last Updated: 2026-12-03

The sensors below are candidates only; no unit has been selected, purchased,
connected, or tested. Datasheets and exact breakout-board specifications must
be reviewed for the chosen part.

| Measurement | Candidate | Limitations and placement concerns | Calibration / validation |
|---|---|---|---|
| Air temperature and relative humidity | SHT31-family sensor module | Direct sun, self-heating, enclosure, airflow, condensation, and mounting can bias readings; a bare sensor IC's behavior does not establish a breakout's environmental suitability | Compare with a suitable reference under stable conditions; record offset, conditions, uncertainty, and repeatability |
| Ambient light | BH1750-family module | Lux response is human-vision weighted and does not directly measure plant-usable PAR; orientation, shading, window/transmission, and saturation affect interpretation | Compare placement/orientation and, if plant-light adequacy matters, use an appropriate PAR reference or authoritative plant guidance |
| Growing-medium moisture | Capacitive probe candidate | Output is medium-, salinity-, temperature-, placement-, and probe-dependent; inexpensive probes can drift and are not volumetric water-content instruments without calibration | Calibrate against the selected medium and a documented reference such as gravimetric water content; use multiple wet/dry points and repeat |

## Requirements and unresolved questions

- Select measurement units, useful ranges, sampling, and reporting precision
  after plant/site research.
- Check sensor operating limits and breakout-board voltage/interface from
  manufacturer documentation; do not infer module ratings from the sensor chip.
- Decide whether a moisture signal is necessary and whether it is stable enough
  to influence control.
- Define missing, stale, out-of-range, and sensor-disagreement behavior.
- Determine whether separate light and air sensors should be shaded or placed
  near the plant canopy.

## Candidate references

- Sensirion, [SHT3x-DIS datasheet](https://sensirion.com/media/documents/213E6A3B/63A5A569/Datasheet_SHT3x_DIS.pdf) — verify current revision and exact product variant.
- ROHM, [BH1750FVI product page and documents](https://www.rohm.com/products/sensors-mems/ambient-light-sensor-ics/bh1750fvi-product) — verify module implementation separately.
- Espressif, [ESP32 technical documents](https://www.espressif.com/en/support/documents/technical-documents) — select the exact controller/module before checking limits.

References identify candidate device families; they are not evidence that
specific breakout boards are compatible or weatherproof.
