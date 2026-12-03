# Candidate Hardware Bill of Materials

Status: Proposed | Version: 0.1 | Last Updated: 2026-12-03

No item below is purchased or compatibility-validated. THB ranges are broad
planning allowances, not current quotations, supplier endorsements, or sourced
market prices. Verify local availability, exact module variants, shipping,
taxes, and specifications before approval. Totals may exceed the THB 1,000–3,000
initial budget, especially after enclosures, tools, shipping, and replacements.

| Component | Purpose | Candidate / alternatives | Indicative estimate (THB) | Compatibility considerations | Validation |
|---|---|---|---:|---|---|
| Controller board | Read sensors and communicate | ESP32 development board; alternatives include a smaller ESP32 variant or other supported MCU | 150–450 | Exact chip/board, logic levels, regulator, pin availability, radio behavior, and firmware support differ | Not selected |
| Air temperature/RH sensor | Observe ambient conditions | SHT31 module; alternatives include SHTC3 or another documented digital sensor | 250–700 | Module voltage/interface, placement, condensation, radiation/heat bias, accuracy over expected conditions | Candidate only |
| Ambient light sensor | Relative/light-level observation | BH1750 module; alternatives include a calibrated lux sensor or PAR-focused instrument if plant-light claims require it | 50–250 | Spectral response is not a direct measure of photosynthetically active radiation; module and bus compatibility TBD | Candidate only |
| Growing-medium moisture sensing | Relative moisture trend | Capacitive probe; alternative: weighing/gravimetric observation or a more robust commercial probe | 80–350 | Media-specific calibration, corrosion/encapsulation, probe geometry, analog interface, long-term drift | Candidate only |
| Pump / water delivery | Candidate irrigation actuator | Small low-voltage pump; alternatives include gravity-fed delivery or manual watering | 100–400 | Actual head, flow, startup current, dry-run limits, tubing, and plant/container need are unknown | Not selected |
| Control/protection stage | Switch pump safely | Rated driver module and suitable protective elements; alternatives depend on pump type | 100–500 | Must match pump voltage/current and switching characteristics; isolation and inductive-load protection require review | Not designed |
| Power supply | Provide system power | Certified supply matched to the final loads | 200–600 | Voltage/current and transient capacity TBD; avoid powering pump from an unverified controller rail | Not selected |
| Reservoir, tray, tubing, fittings | Contain and route water | Sized container, secondary tray, suitable tubing | 100–400 | Fit the area; prevent tipping/leakage; material suitability and drainage TBD | Not selected |
| Weather/strain-relief enclosure and wiring | Protect/secure prototype | Suitable enclosure, glands, connectors, wiring | 150–600 | Environmental rating, heat dissipation, condensation, cable entry, and actual installation exposure | Not selected |

The line-item allowances are intentionally approximate, independent planning
bands; do not treat their sum as a quote or assume all candidates are required.
Determine whether basic tools, plant/container, growing medium, backup
protection, shipping, and replacement parts fit the budget before purchasing.

## Purchase gate

Before any purchase, record exact manufacturer/part number, datasheet,
dimensions, voltage/current, environmental limits, local quote and date,
shipping/tax, alternatives, and compatibility review. Do not buy an actuator
until its electrical and hydraulic requirements and failure strategy are
understood.
