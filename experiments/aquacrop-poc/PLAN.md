# AquaCrop-OSPy proof of concept plan

Status: complete; see REPORT.md for evidence and limitations. Scope: isolated experiment, no production control.
Base: `957d9c0c4eb8602759b3ab7dce4aa272a0a30f0c`; branch `feature/aquacrop-poc`.

## Decision to investigate

Can AquaCrop supply replaceable daily simulated observations for offline experiments?
Execution success is not evidence of suitability for balcony containers or scientific validation.

## Repository review

Reviewed README, ADR-001/002/003, system architecture, data flow, automation logic,
project scope and experiment plan. All hardware/protocol/growing choices remain proposed.
Preserve missing-versus-zero semantics and explicit provenance. Do not change these documents.

## Sequence and acceptance evidence

1. Inspect upstream documentation, installed source, license, Python compatibility and outputs.
   Create a local isolated venv; pin the entire resolved dependency set and record environment.
2. Run built-in Tomato for 90 calendar days with documented soil and initial water.
   Investigate Bangkok weather; use bundled official example if an appropriate dataset cannot
   be verified. Preserve weather inputs, attribution and hashes.
3. Run baseline, no irrigation, scheduled irrigation, water stress and high temperature.
   Specify all perturbations before comparing outputs. Export unmodified native output tables
   and normalized observations as CSV/JSON; never invent unavailable stress/yield outputs.
4. Implement a small independent observation contract, AquaCrop adapter, mock, and consumer
   configured per metric. Demonstrate replacement without editing consumer code.
5. Test schema, missing/invalid values, units, soil storage balance, scenarios and deterministic
   reruns. Record exact commands, failures, test output and reproducibility hashes.
6. Write README and REPORT with results, explicit unsupported checks, container/daily limits,
   recommendation and acceptance checklist. Inspect final diff; no push or merge.

## Validation design

- Check 90 active calendar-day rows, finite values, water content bounds, nonnegative fluxes.
- Derive whole-profile storage from compartment thicknesses; reconcile storage change with
  precipitation, irrigation, runoff, drainage, capillary rise, evaporation and transpiration,
  using inspected version-specific meanings. Report tolerance and residuals, including day 1.
- Re-run all scenarios and compare deterministic artifacts, not execution timestamps.
- Distinguish potential/current yield from completed harvested yield. A 90-day horizon may
  end before tomato maturity; do not shorten phenology to manufacture a harvest.
- Treat stress proxies as proxies; native stress coefficients only if supported and verified.
- Provider consumer is read-only: no firmware, dashboard, engine or actuator.

## Initial execution notes

- Workspace initially contained only an unborn Git repository, no working files or remote.
- `git fetch ...` first failed: cannot open `.git/FETCH_HEAD`: Permission denied.
  Approved retry fetched main; approved `git switch -c feature/aquacrop-poc FETCH_HEAD` succeeded.
- PATH `python` is a Windows Store stub and `py` is absent. Bundled CPython 3.12.16 is available.
- User's shared ChatGPT example URL was inaccessible through web retrieval; no content inferred.

## Completion record

Pre-merge review completed on 2026-12-04: clean environment, 84/84 artifact hashes
reproduced, 47 passed and 1 strict expected failure. ADR-004 documents the optional
provider boundary. See [PREMERGE_REVIEW.md](PREMERGE_REVIEW.md); the following
record preserves the original evaluation.

- All five scenarios executed for 90 actual days; native padding preserved and excluded explicitly.
- All 84 deterministic artifacts match an independent rerun, checked with SHA-256.
- Final validation: 43 passed, 1 strict expected failure documenting the upstream
  heat-stress threshold discrepancy. This is not an all-tests-passed claim.
- Raw output, standardized CSV/JSON, command logs, JUnit output, source hashes,
  water-balance records and comparison figure are retained.
- Recommendation: optional offline daily experimentation only; no production adoption.
- Native exported stress coefficients, completed harvest, Bangkok applicability,
  container accuracy and sub-daily behavior are explicitly unsupported/unvalidated.
- No unrelated tracked files changed. After the local evaluation, the user authorized
  committing and pushing the review branch.
- The POC implementation is included in `main` at `a7e23b8c68deefc6bca44fa89690901c08e3b940`.
  This closes the isolated experiment only; the upstream heat discrepancy and
  unsupported use cases remain explicit limitations, and production adoption is
  not approved.
