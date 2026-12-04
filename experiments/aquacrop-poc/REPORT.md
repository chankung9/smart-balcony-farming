# AquaCrop-OSPy evaluation report

Historical pre-merge update (2026-12-04): a clean checkout reproduced all 84 artifacts and
passed 47 tests with the same 1 strict expected failure. See
[PREMERGE_REVIEW.md](PREMERGE_REVIEW.md) for historical evidence and accepted
experimental-provider ADR-004. Counts below describe the original evaluation;
ADRs 001-003 remain proposed.

Current status (verified 2026-12-04): the isolated AquaCrop POC is complete and
its final implementation commit `a7e23b8c68deefc6bca44fa89690901c08e3b940` is included
in `main` (verified ancestor of `d422f29474893155d66e9f47a13b6bbd8caa0c2c`).
That implementation SHA is not a separate merge commit. This correction is on
`fix/aquacrop-timestamp-semantics`; it does not approve production adoption or
merge the corrections into `main`.

## Decision

**Conditional GO for offline, daily, field-style simulation experiments behind an
adapter. NO-GO for production balcony irrigation decisions or claims of accurate
container growth/yield prediction.** The architecture experiment succeeded, but
the model's fit to this project is unproven and the installed heat-stress function
has a reproducible discrepancy. Retain AquaCrop as optional; do not make core logic
depend on it. No physical experiment or scientific validation was performed.

The original work was isolated under `experiments/aquacrop-poc/` on local branch
`feature/aquacrop-poc`, based on `957d9c0c4eb8602759b3ab7dce4aa272a0a30f0c`.
ADRs 001-003 remain proposed; ADR-004 is accepted for the experiment only.
The initial evaluation preceded publication and inclusion in main; the historical
pre-merge record below is not the current merge status.

## Executed experiment

| Item | Actual configuration |
|---|---|
| Runtime | Windows 11 x64; CPython 3.12.16 |
| Package | AquaCrop-OSPy 3.1.2; Apache-2.0 metadata/license |
| Dependencies | All 26 resolved dependencies pinned; NumPy 2.5.5, pandas 3.1.2; `pip check` clean |
| Crop | Built-in `Tomato`, planted May 1; calendar-day phenology, maturity 110 days; no crop parameter tuning |
| Historical simulation dates | 1979-05-01 through 1979-07-29 inclusive, 90 daily timesteps |
| Model end boundary | 1979-07-30, exclusive in installed termination routine |
| Soil | Built-in SandyLoam; 12 compartments × 0.1 m = 1.2 m profile |
| Initial conditions | Field capacity throughout, theta 0.22 m³/m³; total soil storage 264 mm; no initial surface storage |
| Soil parameters | Dry 0.05; wilting 0.10; field capacity 0.22; saturation 0.41 m³/m³; Ksat 1200 mm/day |
| Groundwater/field | Default absent groundwater, no bunding/mulches or tile drainage |
| Irrigation | 100% application efficiency; 100% wet surface; maximum 25 mm/day |
| Weather | Bundled `tunis_climate.txt`; selected period has 7.1 mm rain; no Bangkok/site calibration |
| CO₂ | Installed default year-dependent behavior; no override; package pinned |

The original simulation command ran on **2026-12-03 UTC** and the clean-checkout
review ran on **2026-12-04 UTC**, as recorded in their command sidecars. These
execution dates are distinct from the historical 1979 weather/simulation dates.

Daily timestamps are **synthetic UTC labels at the end of the model interval**,
not a verified Tunis weather timezone or an instantaneous sensor measurement.
The simulated days remain 1979-05-01 through 1979-07-29 inclusive (90 days).
Their observation labels run from `1979-05-02T00:00:00+00:00` through
`1979-07-30T00:00:00+00:00`; each label closes the preceding `P1D` interval.
`spatial_context.time_semantics` distinguishes `end_of_interval_state` (soil
water content, accumulated biomass and current dry-yield estimate),
`preceding_interval_total` (irrigation and ET), and `preceding_interval_ratio`
(the derived transpiration deficit, `1 - Tr/TrPot`, missing when TrPot is zero).
`timestamp_basis` explicitly identifies the synthetic calendar and unverified
weather timezone. This follows the Container Water Balance Provider's interval-end
convention using existing extensible context fields; the nine-field contract,
consumer and ADR-004 boundary are unchanged. Matching structure does not establish
equivalent resolution, spatial support or scientific validity.
Raw weather and water-budget `date` columns remain model-day labels; native row
counter 0 represents May 1 and maps to the May 2 observation boundary.

The default Tomato rooting maximum is 1 m; the simulated soil is **not a pot**.
Full initialized compartment properties and state are exported for every scenario.
The example weather is identified as Tunis by the upstream package; exact station
provenance/timezone and measurement quality were not independently validated.
Weather SHA-256: `5da8ee184e107ba1e37a842ec024987c042fb715463dcbcb5d591c3e2b701ccd`.

Bangkok data investigation found the [NASA POWER daily API](https://power.larc.nasa.gov/docs/services/api/temporal/daily/),
which offers gridded meteorology. A complete Bangkok dataset with verified reference
ET and site suitability was not established in this POC. No Bangkok API retrieval
or ET derivation was performed. Therefore the authorized official-example fallback
was used. This does **not** establish that reliable Bangkok weather is unavailable.
The [upstream quickstart](https://aquacropos.github.io/aquacrop/) uses this Tunis file.

### Scenarios fixed before comparison

1. **Baseline:** soil-moisture-target irrigation, 70% target in all four growth stages.
   The 70% refers to the model's available-water target, not theta = 70%.
2. **No irrigation:** rainfed, original weather and initial water.
3. **Scheduled:** 20 mm on day 1 and every 7 days thereafter: 13 events, total 260 mm.
4. **Water stress:** rainfed plus all precipitation set to zero; initial water unchanged.
   This adds a dry-weather perturbation to scenario 2, rather than changing soil/crop.
5. **High temperature:** baseline irrigation plus 6°C added to both daily minima/maxima.
   Rain and reference ET deliberately unchanged. This is a temperature sensitivity
   experiment, **not** physically complete future-climate weather; ET demand does not
   automatically increase because reference ET is an independent input.

## Numerical results

Values below are computed from the 90 executed rows. All are simulated.
Full precision is in [comparison.csv](results/comparison.csv) and
[comparison.json](results/comparison.json).

| Scenario | Final theta m³/m³ | Irrigation mm | ET mm | Mean transpiration deficit¹ | Biomass t/ha | Current dry yield² t/ha |
|---|---:|---:|---:|---:|---:|---:|
| Baseline | 0.205787 | 448.38 | 469.813 | ~0 | 8.770603 | 5.178863 |
| No irrigation | 0.128150 | 0 | 117.320 | 0.332776 | 2.441902 | 1.254226 |
| Scheduled irrigation | 0.124573 | 260.00 | 356.801 | 0.196169 | 5.989606 | 3.205174 |
| Water stress | 0.128484 | 0 | 109.820 | 0.327715 | 2.437278 | 1.257477 |
| High temperature | 0.205787 | 448.38 | 469.813 | ~0 | 8.770603 | 5.178863 |

¹ `1 - Tr/TrPot`, dimensionless, averaged over 87 defined days; the first three
days have zero potential transpiration and a **null/missing** ratio. This is an
explicitly derived transpiration-deficit proxy, **not** the native canopy expansion,
stomatal, senescence or pollination stress coefficient. Native daily output tables
do not export those coefficients. The denominator is potential transpiration with
the model's current canopy, so the ratio does not capture all cumulative water-stress
damage and should not be interpreted as a universal stress score.

² Daily `DryYield` is a current simulated estimate. All five `final_stats` tables
are empty and crops are neither mature nor dead at day 90. **Completed harvested
yield is unavailable within this horizon.** Built-in maturity was not changed to
manufacture a harvest. `FreshYield` and `YieldPot` remain in raw outputs but are not
presented as harvested product. Area-normalized irrigation depth is supported;
actual pot irrigation **volume in litres is unavailable** without a defined wetted
area. The conversion would be depth_mm × area_m² in litres, not an inferred pump dose.

![Simulation comparison](evidence/comparison.png)

The rainfed and zero-rain runs have similar outcomes because original rain is only
7.1 mm. The zero-rain run does not monotonically worsen every endpoint: its final
theta and current dry yield are slightly higher while biomass and ET are lower.
This is the observed result, not overwritten to fit an expectation. Coupled canopy,
water use and harvest-index responses are a possible explanation, not a validated
causal finding. Scheduled irrigation ends with lower whole-profile theta than
rainfed because it sustains more ET and incurs drainage; last-day theta alone is
not an irrigation strategy score. No strategy is recommended for real plants.

## Findings that change the recommendation

### 1. Date boundary and native padding require explicit adaptation

The initial inclusive-looking end date allocated 90 rows but executed only 89.
The final row was all zeros. The first runner rejected it rather than reporting it
as a real day: [initial-run.log](evidence/initial-run.log), [probe.log](evidence/probe.log).
Installed `check_model_is_finished` compares the next step's time with the end
boundary. Using July 30 executes May 1–July 29 and leaves one extra allocated row.

Native 91-row outputs are preserved exactly in raw exports (apart from format
serialization); only verified counters 0..89 enter normalized records. The padding
row is checked to be all zero, not generically dropped by value: real zero-valued
observations remain valid. An early termination or changed layout causes a hard
failure. This is a pinned adapter workaround, not a change to upstream source.
Private initialization/state access is needed to capture the true starting water
state; final data uses public getters. Version upgrades need an adapter re-audit.

### 2. Heat-stress boundary contradicts installed crop parameter comments

Installed `entities/crop.py` documents `Tmax_up=40` as the onset of pollination
failure and `Tmax_lo=45` as complete failure. However, the installed
`solution/temperature_stress.py` first returns a heat coefficient of 1 when
`temp_max <= Tmax_lo`, then returns 0 when `temp_max >= Tmax_up`.
For this ordering the intermediate logistic branch cannot be reached.

Direct calls with Tomato and Tmin=20°C produced:

| Tmax °C | Native heat coefficient |
|---:|---:|
| 39 | 1 |
| 40 | 1 |
| 42.5 | 1 |
| 45 | 1 |
| 45.1 | 0 |
| 46 | 0 |

Evidence: [heat-diagnostic.json](evidence/heat-diagnostic.json),
[installed line excerpts](evidence/source-excerpts.txt) and
[source hashes](evidence/installed_source_hashes.json). These calls are diagnostics,
not exported daily observations. The high-temperature scenario reaches 45°C;
11 days exceed 40°C, including six in DAP 36–77 (the nominal pollination window).
Its biomass, ET, irrigation and current yield match baseline exactly, while its
weather and growing-degree-day outputs differ.

Unchanged reference ET, calendar-day phenology and disabled transpiration cold
stress also limit temperature responses. Thus equality is **not** evidence of heat
tolerance. The threshold inconsistency alone is sufficient to withhold confidence
in this version's heat-response evaluation. No monkey patch, parameter swap, or
stronger perturbation was used to force a desired result. The discrepancy is
recorded as **one strict expected failure**, not a passing scientific test.
An upstream issue was not posted because sending it was not requested.

## Historical validation and evidence

Final command: `./.venv/Scripts/python.exe -m pytest -q -ra -p no:cacheprovider tests --junitxml=evidence/tests.xml`.
Actual outcome: **43 passed, 1 xfailed**, 1.37 seconds in the recorded run.
See [tests.log](evidence/tests.log), [JUnit XML](evidence/tests.xml) and
[exact command metadata](evidence/tests.command.json).

| Check | Evidence / outcome |
|---|---|
| Five scenarios execute | PASS; each has 90 sequential actual model timesteps |
| Observations conform | PASS; 2,700 observations, schema and runtime validation; source always simulation |
| Provider replacement | PASS; all six metrics through MockProvider with unchanged consumer, plus mixed per-metric selection |
| Missing/invalid data | PASS; null vs zero, NaN/infinity, negative/out-of-range/bool/string values, absent native columns, wrong units, missing dates/duplicate weather tested |
| Physical bounds | PASS for these runs; theta between dry and saturation limits, finite nonnegative supported fluxes, actual transpiration ≤ potential |
| Unit conversion | PASS; native biomass g/m² divided by 100 to t/ha; native dry yield already t/ha; irrigation/ET mm per daily period |
| Full soil water budget | PASS; all 450 daily residuals include day 1 and actual initial storage |
| Repeatability | PASS; independent second process run, all 84 artifact hashes identical; both sets rehashed in tests |
| Package dependencies | PASS; pinned requirements, `pip check` clean; only this runtime/platform executed |
| Documented heat failure boundary | **XFAIL / unresolved upstream discrepancy**, actual coefficient 1 vs expected 0 at documented complete-failure temperature |
| Native daily stress coefficients | **UNSUPPORTED by exported tables**; derived proxy explicitly named instead |
| Completed 90-day harvested yield | **UNAVAILABLE**; no completed harvest, maturity is 110 days |
| Bangkok weather applicability | **NOT ESTABLISHED**; Tunis example fallback |
| Pot / substrate / sensor agreement | **NOT TESTED**; no container calibration or experimental observations |
| Sub-daily control or pump safety | **OUT OF SCOPE / NOT TESTED**; no actuator or automation engine |
| Cross-platform reproducibility | **NOT TESTED**; identical hashes only demonstrated in the recorded environment |

Water-budget equation (mm):

`Δ(1000 × Σ(theta_i × dz_i) + surface_storage) = rain + IrrDay + CR + GwIn - Runoff - DeepPerc - TileDrain - Es - Tr`.

Application efficiency is fixed at 100%; no net-irrigation method 4/pre-irrigation,
groundwater or tile drainage is active. This equation is audited for these configurations,
not asserted for every AquaCrop management option. `Infl` is not added again because
that would double-count incoming water. `Wr` is root-zone storage over a changing
root depth and is deliberately not used as total profile storage.

Maximum absolute daily residual across all runs: **1.1368683772161603e-13 mm**.
Maximum absolute cumulative residual: **6.637190796965342e-13 mm**.
Acceptance tolerances: 1e-8 mm daily, 1e-7 mm cumulative. Tests also inject an
unbalanced extra 1 mm irrigation and confirm the check detects it. These near-zero
residuals establish numerical accounting, not real-world accuracy.

Both historical manifest hashes (before the timestamp correction):
`9fda0f3d32749d973d3e3f846a076e217f3ac273cc75566aec8b694e54ad8c89`.
See [reproducibility.json](evidence/reproducibility.json) for the preserved historical run.
Current manifests and validation are recorded below. Logs/timestamps and PNG
are outside this comparison; raw/normalized data, inputs and environment are included.
No random seed is needed: no stochastic components are used in these runs.

Bootstrap permission errors, the original date-boundary failure, initial pytest
cache warning and actual command outcomes are retained in [BOOTSTRAP.md](evidence/BOOTSTRAP.md).
The optional plot completed and was visually inspected; [plot.log](evidence/plot.log)
also records sandbox warnings/errors for matplotlib's user/temp cache and cleanup.
The image was produced despite those cache errors; no scientific result depends on it.

## Timestamp correction validation

Executed 2026-12-04 UTC on the existing Windows/Python environment. Two independent
`run.py` processes regenerated all five scenarios; **84/84 artifact hashes match**.
Compared with verified main `d422f29474893155d66e9f47a13b6bbd8caa0c2c`, **74/84
artifacts are byte-identical**, including all native outputs, inputs, budgets,
metadata and numerical summaries. Only the ten observation CSV/JSON files change,
plus their manifest entries. All **2,700 observation values are exactly unchanged**;
timestamps advance one day and the two context annotations are added.
See the [verification script](evidence/timestamp-correction/verify.py) and
[results](evidence/timestamp-correction/verification.json). Both current manifests
have SHA-256 `9f8963b8da356fc21d59de70300a1a464b7397a45850b63eaecd1ad62abfda8c`.

Automated result: **53 passed, 1 xfailed, 0 failed in 1.91 s**. The six added cases
cover all five scenarios' interval endpoints, native row/value alignment, JSON/CSV
timestamp consistency and mixed use with the Container Water Balance Provider
through the unchanged consumer/schema. The strict expected failure still exposes
the stock heat-stress discrepancy. No new dependencies or model changes were made.
See [test output](evidence/timestamp-correction/tests.log),
[JUnit](evidence/timestamp-correction/tests.xml) and
[exact command](evidence/timestamp-correction/tests.command.json).
The first run's five failures were in the new test's exact comparison of profile
depth (`1.2` versus `1.2000000000000002`); a tolerance-aware comparison fixed the
test without changing simulation data. That run is retained in
[tests-first.log](evidence/timestamp-correction/tests-first.log).

Original execution evidence and pre-merge manifest hashes remain historical records.
The weather timezone remains unverified; container validity, physical accuracy,
completed harvest and cross-platform reproducibility remain unestablished.

## Architecture assessment

The observation contract has the nine requested fields. `source_type` distinguishes
simulation, mock, sensor and external API; only simulation/mock providers are implemented.
The independent consumer selects providers per metric and imports no AquaCrop code.
Mock replay tests preserve values and quality counts but explicitly change provenance.
This demonstrates replaceability of the software interface, not equivalence between
a field average and a point sensor, daily and minute data, or simulated and measured water.

Keep simulation data read-only and separately identified. A future sensor/API adapter
would need its own calibration, timestamps, units, temporal aggregation, freshness and
spatial-support checks before use in automation. This POC does not implement those
production policies or an actuation pathway. The generic consumer is intentionally
small; no backend, provider registry, framework or full automation engine was added.

## Container and temporal limitations

- Built-in field soil/plant parameters do not establish peat/coir/potting-mix hydraulics,
  restricted root geometry, drainage holes, perched water, wall evaporation or heat,
  wick watering, small reservoir effects, or nutrient/salinity responses in containers.
  Shrinking the soil profile alone would not calibrate these processes.
- Balcony shade, walls, wind, reflected heat, partial rainfall interception and pot
  surface area differ from a field weather record. The project has no confirmed
  crop/medium or observed microclimate; the Tomato choice is only the requested test case.
- Daily output cannot resolve minute-scale moisture thresholds, short irrigation pulses,
  overflow, sensor faults, midday stress or pump timing. Interpolating daily values does
  not create sub-daily evidence. Internal numerical substeps do not change the daily
  observation resolution.
- Biomass/yield per hectare and 1.2 m mean theta cannot be directly substituted for a
  single-pot harvest or an uncalibrated capacitive probe. No pot-scale conversion was
  invented. Numerical precision in the exports is not physical certainty.

Recommended next decision: keep this POC as evidence, obtain clarification/correction
of the heat-boundary behavior upstream, and only consider further AquaCrop work if
daily field-style scenario analysis is a real project need. For balcony control,
first characterize the chosen container/medium and collect calibrated physical data.
Compare AquaCrop with a simpler calibrated container water-balance provider before
any adoption. No automatic integration is justified by this experiment.

## Sources reviewed

- Repository README, ADR-001/002/003, system architecture, data flow, automation logic,
  project scope, requirements, sensor specification and experiment plan at the base commit.
- [AquaCrop-OSPy documentation / quickstart](https://aquacropos.github.io/aquacrop/).
- [PyPI package information](https://pypi.org/project/aquacrop/3.1.2/): version,
  Python requirement, license and dependencies verified against installed metadata.
- [Upstream core](https://github.com/aquacropos/aquacrop/blob/master/aquacrop/core.py),
  [daily output definitions](https://github.com/aquacropos/aquacrop/blob/master/aquacrop/timestep/outputs_when_model_is_finished.py),
  [timestep source](https://github.com/aquacropos/aquacrop/blob/master/aquacrop/timestep/run_single_timestep.py).
  Upstream master is mutable; installed 3.1.2 source hashes/excerpts are authoritative
  evidence for this report's version-specific findings.
- [NASA POWER daily API](https://power.larc.nasa.gov/docs/services/api/temporal/daily/)
  reviewed as a possible future weather source; no Bangkok data imported.

The shared ChatGPT example link was inaccessible through retrieval; none of its
contents is assumed. All numbers in this report come from local executed artifacts.
