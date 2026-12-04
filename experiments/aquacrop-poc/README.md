# AquaCrop-OSPy POC

**Status: Complete as an isolated experimental POC.** Included in `main` at
implementation commit `a7e23b8c68deefc6bca44fa89690901c08e3b940`. The result is useful as a daily
simulation adapter; it is not approved as a balcony automation input or a
validated container model. Five scenarios actually ran for 90 days. The historical pre-merge
test suite recorded **47 passed, 1 expected failure** exposing an upstream
heat-stress discrepancy. Read [REPORT.md](REPORT.md) before using results.

All results are simulated, using the bundled Tunis example, not Bangkok weather or
physical measurements. No production files, firmware, dashboard, actuator or engine
were implemented. The original feature branch is retained as provenance; its review
and test evidence is documented below.

Current status (verified 2026-12-04): the isolated AquaCrop POC is complete and
its final implementation commit `a7e23b8c68deefc6bca44fa89690901c08e3b940` is included
in `main` (verified ancestor of `d422f29474893155d66e9f47a13b6bbd8caa0c2c`).
That implementation SHA is not a separate merge commit. This correction is on
`fix/aquacrop-timestamp-semantics`; it does not approve production adoption or
merge the corrections into `main`.

Execution dates: the original run was 2026-12-03 UTC; clean-checkout review
was 2026-12-04 UTC. These are distinct from the 1979 weather/simulation dates.
See [timestamp correction validation](REPORT.md#timestamp-correction-validation).

## Reproduce

Tested on Windows 11 x64, CPython **3.12.16**, AquaCrop **3.1.2**. All 26 resolved
runtime/test dependencies are pinned in [requirements.txt](requirements.txt).
Python >=3.10 is upstream metadata, not a claim that this POC was tested on every version.
The global `python` command on the original machine was a Windows Store stub; the
bundled CPython path used is in [bootstrap notes](evidence/BOOTSTRAP.md).

From this directory, with a working CPython 3.12 executable:

```powershell
python -m venv .venv
./.venv/Scripts/python.exe -m pip install --index-url https://pypi.org/simple --only-binary=:all: -r requirements.txt
./.venv/Scripts/python.exe record_command.py evidence/pip-check.log ./.venv/Scripts/python.exe -m pip check
./.venv/Scripts/python.exe record_command.py evidence/simulation.log ./.venv/Scripts/python.exe run.py
./.venv/Scripts/python.exe record_command.py evidence/repeat.log ./.venv/Scripts/python.exe run.py --output results-repeat
./.venv/Scripts/python.exe record_command.py evidence/audit.log ./.venv/Scripts/python.exe audit.py
./.venv/Scripts/python.exe record_command.py evidence/tests.log ./.venv/Scripts/python.exe -m pytest -q -ra -p no:cacheprovider tests --junitxml=evidence/tests.xml
./.venv/Scripts/python.exe record_command.py evidence/plot.log ./.venv/Scripts/python.exe plot_results.py
```

On POSIX use `.venv/bin/python`; that platform has not been executed here.
Installation needs network access; simulations/tests use bundled local data and need none.
Run both simulation commands before tests: the suite checks the second run's actual files.
`record_command.py` records argv, working directory, start/end timestamps, exit status
and combined stdout/stderr. Re-running these commands replaces generated evidence files.
`probe.py` preserves an intentionally uncorrected initial date-boundary probe; use
`run.py` for the corrected 90-day experiment.

For a clean-checkout review, clone `fix/aquacrop-timestamp-semantics` to a new directory, verify
`git status --porcelain` is empty, and create a fresh virtual environment there.
Before running, move the committed `results` and `evidence` directories to an
ignored `.tmp` directory. Run the commands above to regenerate all 84 result
artifacts, the manifest, installed-source audit, heat diagnostic and figure from
scratch. Compare regenerated results to the saved committed manifest as well as
the independent repeat. Byte equality is tested on the documented Windows/Python
environment; cross-platform byte equality is not claimed.

Exact preparation commands, from the repository root (use a new destination):

```powershell
git clone --no-hardlinks --branch fix/aquacrop-timestamp-semantics . experiments/aquacrop-poc/.tmp/review
cd experiments/aquacrop-poc/.tmp/review
git rev-parse HEAD
git status --porcelain
cd experiments/aquacrop-poc
New-Item -ItemType Directory .tmp
Move-Item -LiteralPath results -Destination .tmp/committed-results
Move-Item -LiteralPath evidence -Destination .tmp/committed-evidence
# Now execute the Reproduce block above using the fresh environment.
```

After running, compare manifests and verify their files with:

```powershell
./.venv/Scripts/python.exe -c "import json,pathlib; a=json.loads(pathlib.Path('results/manifest.json').read_text()); b=json.loads(pathlib.Path('.tmp/committed-results/manifest.json').read_text()); assert a == b; print(len(a), 'committed artifact hashes reproduced')"
```

The complete pytest suite above verifies the actual bytes against both run manifests.

Historical bootstrap, probe, failed-command and dependency-install logs are
records of earlier execution, not simulation inputs or reproducible outputs.
They are retained for traceability; fresh execution produces new timestamps and
absolute paths. The figure is regenerated, but its binary hash is not a numerical
reproducibility criterion. See [PREMERGE_REVIEW.md](PREMERGE_REVIEW.md) for the latest
review evidence and [ADR-004](../../docs/decisions/ADR-004-experimental-observation-providers.md)
for the optional-provider boundary. Pytest is pinned to 9.0.3 to address
[GHSA-6w46-j5rx-g56g](https://github.com/advisories/GHSA-6w46-j5rx-g56g).

## Files to review

| File | Purpose |
|---|---|
| [PLAN.md](PLAN.md) | Initial plan and completion record |
| [REPORT.md](REPORT.md) | Findings, numerical comparison, recommendation and limits |
| [scenarios.json](scenarios.json) | Five controlled configurations |
| [run.py](run.py) | Runner, budget validation inputs, CSV/JSON export |
| [observation.schema.json](observation.schema.json), [observation.py](observation.py) | Independent schema and runtime validation |
| [providers.py](providers.py), [consumer.py](consumer.py) | AquaCrop/Mock adapters and read-only metric routing |
| [tests/test_poc.py](tests/test_poc.py) | Integration, error handling, replacement, units, budget and repeatability tests |
| [results/comparison.csv](results/comparison.csv) | Scenario comparison in machine-readable form |
| [results/manifest.json](results/manifest.json) | SHA-256 for 84 deterministic artifacts |
| [evidence/timestamp-correction/verification.json](evidence/timestamp-correction/verification.json) | Current two-run comparison and unchanged numerical results |
| [evidence/reproducibility.json](evidence/reproducibility.json) | Historical two-run comparison before timestamp correction |
| [evidence/tests.log](evidence/tests.log), [evidence/tests.xml](evidence/tests.xml) | Exact test results, including known expected failure |
| [evidence/heat-diagnostic.json](evidence/heat-diagnostic.json) | Reproduced temperature discrepancy |
| [evidence/comparison.png](evidence/comparison.png) | Figure generated from executed output rows |

Each `results/<scenario>/` contains original native tables (`water_storage`, `water_flux`,
`crop_growth`, `final_stats`) in CSV and JSON, input weather, soil profile, actual initial
state, full daily water balance, standardized observations, consumer summary and metadata.

**Native daily tables contain 91 allocated rows, of which only the first 90 were executed.**
The last zero-filled padding row is retained in raw exports and excluded from all
comparisons/observations. Do not sum or average all rows blindly. `time_step_counter`
must be 0..89 for executed rows. Empty final statistics mean no completed harvest.
Raw `z_gw` NaN (no groundwater table) becomes an empty CSV cell / JSON null.

## Contract and boundaries

Fields: `metric`, `value`, `unit`, `timestamp`, `provider_id`, `source_type`,
`quality_status`, `spatial_context`, `temporal_resolution`. A missing/invalid/unsupported
value is null, never zero. Zero potential transpiration produces a missing deficit ratio.
Unknown metric names are rejected. Missing native columns are explicitly unsupported.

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
`P1D` means daily resolution. Spatial support is a 1.2 m whole soil profile or field
area, not a point probe in a pot. A physical sensor would need its own support and
resolution; structural interchangeability does not establish scientific equivalence.

The consumer imports only the independent contract. Supply a different provider in
`summarize({'soil_water_content': provider_a, 'biomass': provider_b})` to change sources
per metric without editing consumer code. Its means are descriptive, not irrigation
decisions; provenance and validity counts remain attached. Mock replay tests prove
interchangeability without relabeling synthetic records as measurements.

## Third-party attribution

AquaCrop-OSPy 3.1.2 metadata and installed license state Apache-2.0. The repository's
MIT license does not replace upstream terms. The bundled weather file and source
excerpts are attributed to AquaCrop-OSPy; the upstream license is retained in
[evidence/AQUACROP-LICENSE.txt](evidence/AQUACROP-LICENSE.txt). No additional weather-specific
license was identified in the inspected package metadata. Direct upstream dependencies
are NumPy, pandas, tqdm, matplotlib and seaborn; this version does not require numba.
See [package metadata](evidence/package-metadata.txt) and [source hashes](evidence/installed_source_hashes.json).
