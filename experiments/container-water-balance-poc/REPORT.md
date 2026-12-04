# Container water balance evaluation

## Recommendation

**Conditional GO for offline Virtual Sensor experiments through the ADR-004
interface. NO-GO for a calibrated physical sensor substitute or irrigation control.**
The arithmetic and replaceable interface work at sub-daily intervals. Actual
container capacity, drainage behavior, ET and sensor relationships remain unmeasured.
No physical accuracy or scientific validation is claimed.

## Selected method and references

A single homogeneous substrate bucket is sufficient for this bounded accounting
experiment. Richards-equation flow or a crop growth model would require hydraulic
and plant parameters unavailable here. Go's standard library is sufficient.

- [Allen et al., FAO Irrigation and Drainage Paper 56, chapter 8](https://www.fao.org/4/X0490E/x0490e0e.htm)
  provides root-zone water accounting, VWC-based storage, drainage and the distinction
  between stored and plant-available water. This POC borrows the accounting principle,
  not FAO field-soil parameters or its physiological stress model.
- [NC State Extension, Substrates](https://nurserycrops.ces.ncsu.edu/substrates/)
  distinguishes container capacity, porosity and air space, and describes measuring
  substrate drainage. It supports measuring the actual container/media combination;
  the numeric parameters below are deliberately synthetic.
- [FAO 56, chapter 1](https://www.fao.org/4/X0490E/x0490e04.htm)
  treats evaporation and transpiration as combined ET and describes water-balance
  measurement. Here ET is a supplied demand; the model cannot separate its components.
- [FAO 56, chapter 2](https://www.fao.org/4/X0490E/x0490e06.htm)
  discusses reference ET and the risks of applying estimation methods outside their
  intended time scales. This POC does not calculate reference ET or infer sub-daily
  weather from daily observations.

References reviewed 2026-12-04. The discrete algorithm and 15/60-minute choices
below are engineering assumptions, not a published validated container model.

## Equations, units and assumptions

Let V be substrate volume in L and A the exposed container area in m². V excludes
headspace. VWC theta is water volume / substrate volume, numerically m³/m³ = L/L.
Storage S = V theta. Container capacity C = V theta_capacity and saturation
Smax = V theta_saturation. Require 0 < theta_capacity <= theta_saturation <= 1;
initial theta lies in [0, theta_saturation].

The model takes interval totals. The runner converts constant rates using
dt_days = step_minutes / 1440. Since 1 mm over 1 m² is 1 L:

```text
R = rain_mm_day * dt_days * A           [L]
ETd = et_mm_day * dt_days * A           [L]
I = scheduled irrigation pulse         [L]
W = S + I + R
Overflow = max(0, W - Smax)
W = W - Overflow
Drainage = max(0, W - C)
W = W - Drainage
ETactual = min(W, ETd)
S_next = W - ETactual
UnmetET = ETd - ETactual
Residual = S + I + R - ETactual - Drainage - Overflow - S_next
```

Input is applied first, overflow next, free drainage next, and ET last. There is no
surface pond storage, capillary return or re-use of drained water. Irrigation has
100% delivery efficiency; rainfall is effective rain reaching the entire surface.
ET depth is defined over that same area, not automatically equal to grass-reference
ET or canopy-area demand. Evaporation and transpiration must not also be subtracted
separately. ET is clipped only at zero water; this is a bookkeeping bound, not a
wilting point or realistic plant stress response. UnmetET is not transpiration deficit.

Drainage is instantaneous to capacity, with no conductivity/time constant. Overflow
is saturation excess from the interval input pulse, not a prediction of rim spilling
or infiltration-excess runoff. Constant rainfall is lumped at interval starts.
Shorter time steps can change its overflow/drainage partition. The dedicated test
demonstrates this for a 100 mm input split four ways; total water remains conserved.

The runner supports positive whole-minute steps up to one day, durations up to one
year, exact duration divisibility and grid-aligned hour-indexed irrigation pulses.
It rejects unaligned events rather than silently moving them. The experiment uses
60 and 15 minutes, resolving two known pulses. These are computational resolutions,
not validated sensor sampling intervals or accurate within-pulse hydraulics.

## Executed comparison

All five runs cover 120 hours starting 2026-01-01 00:00 +07:00. Synthetic 10 L
substrate, area 0.05 m², initial theta 0.40, capacity 0.45 and saturation 0.65.
Thus initial water is 4 L, capacity 4.5 L, saturation 6.5 L. No rain is used in
these isolating comparisons; rainfall conversion and time scaling are tested separately.
Irrigation pulses occur at 24 and 72 hours. Baseline ET demand is 6 mm/day = 0.3 L/day.

| Scenario | Step | Irrigation L | ET L | Drainage L | Overflow L | Final VWC |
|---|---:|---:|---:|---:|---:|---:|
| Normal drying | 60 min | 0 | 1.5 | 0 | 0 | 0.25 |
| Scheduled irrigation | 60 min | 1 | 1.5 | 0 | 0 | 0.35 |
| Excessive irrigation | 60 min | 10 | 1.5 | 4 | 4.6 | 0.39 |
| Increased ET (12 mm/day) | 60 min | 0 | 3 | 0 | 0 | 0.10 |
| Equivalent scheduled | 15 min | 1 | 1.5 | 0 | 0 | 0.35 |

The drying runs decrease monotonically; scheduled watering raises storage; excessive
watering discards excess; doubling ET doubles water loss here. Shared hourly VWC in
the scheduled 15-minute run agrees with the hourly run within 1e-10. This equivalence
is restricted to aligned events and these unsaturated inputs, not every forcing.

Actual outputs: [summary CSV](results/summary.csv), [interval balances](results/balances.json),
[representative normalized observations](results/observations.json),
[soil moisture chart](results/comparison.svg). Lines connect interval-end samples;
they do not resolve the instantaneous input/drainage sequence.

## Verification and architecture

Executed on Windows amd64, Go 1.27.1, Python 3.12.16:

- `go test -count=1 -v .`: **7 tests passed**, including 180 combinations of
  storage, irrigation, rain and ET; analytical units, empty/saturated bounds,
  negative/nonfinite/overflow inputs, invalid event grids and all five scenarios.
- `go vet .`: **passed**.
- `python -B -S -m unittest -v test_provider`: **5 tests passed**. Runs the Go CLI,
  tests invalid configuration rejection, validates observations with the existing
  contract, replaces this provider with MockProvider in the unchanged consumer,
  and verifies repeat execution and all four committed artifacts byte-for-byte.
- Maximum scenario step residual: **8.88178e-16 L**. Maximum absolute cumulative
  residual: **8.52651e-14 L**. Numerical acceptance tolerance: **1e-10 L**.

The first Python suite failed because prepending the sibling experiment path
shadowed this experiment's runner; appending it fixed the collision. The subsequent
suite runs passed. A later temporary-directory test hit a Windows sandbox permission
error; changing it to a temporary input file allowed the full suite to run without
elevation. An inaccessible leftover ignored temporary directory made recursive
`./...` discovery fail; final checks target `.` (the experiment's only Go package).
No such directory is committed. Initial Go telemetry warnings were eliminated in
the final offline verification described below.

The Python adapter exposes the existing structural `observations(metric)` interface
and constructs the original nine-field Observation type. Supported metrics are
soil_water_content (m3/m3), irrigation_depth (mm) and actual evapotranspiration (mm).
Other known metrics return null/unsupported, unknown metrics raise an error, missing
values remain null/missing, and malformed values become null/invalid.
`source_type=simulation` is preserved. Timestamps label interval ends; VWC is a state
and water depths are totals over the preceding interval. Spatial support is explicitly
whole substrate volume or container area; resolution is PT60M/PT15M.

No AquaCrop files changed. Only its independent standard-library observation,
consumer and mock modules are reused. There is no provider registry, automation,
weather service, hardware, dashboard or new production dependency. Replacement
tests demonstrate software compatibility, not scientific interchangeability.

## Limits and next evidence

No root-zone stratification, perched water, retention curves, hysteresis, preferential
flow, variable drainage, canopy interception, wall evaporation, salinity, temperature
response, growth or yield. The constant ET includes night-time demand by construction.
VWC can fall below physiological extraction limits, and whole-pot VWC is not a local
capacitive-probe reading. Small time steps cannot repair these assumptions.

Before any physical Virtual Sensor use, measure actual volume/area, drained capacity,
saturation and drainage timing; record known irrigation/rain and gravimetric water
loss through multiple wet/dry cycles; calibrate probes against VWC; evaluate prediction
errors on held-out cycles and define acceptable error/time resolution. Add measured
ET/stress or drainage behavior only if these observations justify it. Production
freshness rules, interlocks and actuation safety remain separate unimplemented work.

## Concise offline security review (2026-12-04)

- Go has no required external modules: `go list -m all` returned only this module.
  `go list -deps` reported no non-standard dependency except this package, and no
  net, net/* or crypto/tls package in the application dependency graph.
- Python uses only standard libraries and the three local ADR-004 modules
  (observation, consumer, providers). Tests ran with `-S`, excluding site-packages.
  The runner starts only the local `go run` command; there are no fetch/install calls.
- `go telemetry off` could not change the protected user profile. It succeeded
  with process-local APPDATA pointing to `build/offline-config`; `go env GOTELEMETRY`
  then printed **off**. User-wide telemetry remains unchanged. Merely setting an
  environment variable named GOTELEMETRY is insufficient; it is a read-only Go setting.
- Final run used the network-restricted execution sandbox, GOPROXY=off,
  GOSUMDB=off, GOTOOLCHAIN=local and GOVCS=*:off. Seven Go tests, vet and five Python
  tests passed. A Python audit hook rejected socket connect, DNS lookup, bind and
  sendto operations and recorded **zero attempts**. All scenario artifacts reproduced.
- No application endpoints found. Documentation links and the SVG XML namespace
  are inert strings. Go's installed toolchain contains the telemetry endpoint
  `https://telemetry.go.dev/upload`; telemetry was off for the final run. Earlier
  token-file warnings are not evidence that an upload occurred.
- This establishes offline execution under these restrictions, not a packet-capture
  audit or a system-wide firewall change. No unexpected activity appeared in the
  inspected code or audit output. No dependencies were installed or elevation used
  for this review.
