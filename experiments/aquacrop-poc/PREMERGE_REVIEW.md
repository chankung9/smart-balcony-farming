# Final pre-merge review

Historical record: the readiness decision and commands below precede inclusion
in main. See [REPORT.md](REPORT.md) for verified current status and the later
timestamp correction. Original execution evidence is preserved.

Date: 2026-12-04. Decision: **ready to merge as an isolated experimental POC**.
This is not approval for heat-impact assessment, container-growing prediction or
production automation. No merge was performed.

## Reviewed revision and clean execution

Executable revision: `e0f5f1b8957a89bcf45ed5ec3dc4ed6cfc65a008` on
`feature/aquacrop-poc`, following original POC `eee1258`.
A new `git clone --no-hardlinks --branch feature/aquacrop-poc` from the local
repository had an empty porcelain status. See [HEAD](evidence/premerge/clean-head.log)
and [status](evidence/premerge/clean-status.log), with their command sidecars.
The clone used committed source, not files copied from the working tree.
Subsequent review publication changes only documentation and captured evidence.

The committed `results` and `evidence` directories were moved aside. No old virtual
environment or repeat outputs were present. A new CPython 3.12.16 virtual
environment on Windows 11 installed all 26 pinned dependencies from verified
wheels. Installation used `--no-index` against those downloaded wheels.
[pip check](evidence/premerge/pip-check.log) found no broken requirements;
[freeze](evidence/premerge/pip-freeze.log) records the actual environment.

The [README](README.md#reproduce) provides the commands. Every execution in
[evidence/premerge](evidence/premerge) has a `.command.json` with argv, cwd,
timestamps and exit code and a raw `.log`. The archived
[verification harness](evidence/premerge/verification-harness.py.txt) records the
one-off review procedure; its absolute/layout assumptions are historical, while
the README is the supported reproduction workflow.

## Actual results

| Check | Observed result | Evidence |
|---|---|---|
| Five scenarios, 90 executed days each | Both runs completed, 84 artifacts per run | [simulation](evidence/premerge/simulation.log), [repeat](evidence/premerge/repeat.log) |
| Regeneration from absent output directories | All 84 artifact hashes equal committed results and independent repeat; actual bytes verified | [clean reproduction](evidence/premerge/clean-reproduction.json) |
| Complete repository test suite | **47 passed, 1 xfailed, 0 failed; 1.61 s** | [log](evidence/premerge/tests.log), [JUnit](evidence/premerge/tests.xml) |
| Optional provider boundary | Consumer and mock execute in a `python -S` process; per-metric replacement tests pass | Same suite; [ADR-004](../../docs/decisions/ADR-004-experimental-observation-providers.md) |
| Units, water budget, invalid/missing data | All corresponding tests pass; deliberately damaged budget detected | Same suite |
| Installed source audit and heat diagnostic | Regenerated successfully; stock discrepancy remains | [audit](evidence/premerge/audit.log), [diagnostic](evidence/premerge/heat-diagnostic.json) |
| Static figure | Regenerated successfully; identical to original figure | [plot command](evidence/premerge/plot.command.json), [artifact check](evidence/premerge/derived-artifacts.json) |

Manifest SHA-256:
`9fda0f3d32749d973d3e3f846a076e217f3ac273cc75566aec8b694e54ad8c89`.
The inventory found only `tests/test_poc.py` as executable repository tests; no
other application test suite or build manifest exists outside this experiment.
The count increased from 43 to 47 passes through the dependency-isolation test and
three invalid-resolution cases. Historical test evidence remains unchanged.

The strict expected failure is
`test_upstream_documented_heat_failure_boundary`: at the documented 45 C complete
pollination failure threshold, the installed function still returns 1 instead of
0. No fork, vendor patch, dependency override or relaxed assertion masks it.
The +6 C scenario matching baseline is preserved and must not be interpreted as
evidence of heat tolerance. Future unexpected passes fail the strict xfail test.

## Corrections and architecture

- Upgraded only pytest 9.0.2 to 9.0.3 for
  [GHSA-6w46-j5rx-g56g](https://github.com/advisories/GHSA-6w46-j5rx-g56g),
  affecting predictable temporary directories on UNIX. The documented POSIX
  workflow justified correcting it even though this execution used Windows.
- Added ADR-004: independent observation contract, per-metric provider selection,
  explicit provenance and a read-only consumer. AquaCrop remains optional under
  `experiments/aquacrop-poc/requirements.txt`; no root/core dependency was added.
- Aligned schema temporal-resolution validation with the runtime's supported
  positive day/hour/minute/second forms, and added rejection tests.
- Preserved raw subprocess log bytes instead of translating Windows newlines.
- Removed the plotter's unnecessary runner/AquaCrop import and used an ignored
  local matplotlib cache. Fixed `scenarios.json` checkout line endings to LF so
  its recorded input hash remains stable with Git auto-CRLF.

## Dependency and repository hygiene

[Dependency evidence](evidence/premerge/dependency-review.json) records the exact
26 wheel filenames, source URLs and SHA-256 values verified against PyPI before
installation. None was yanked; PyPI and OSV returned no advisories for these pinned
versions at review time. The [previous pytest advisory](evidence/premerge/pytest-advisory-before.json)
is retained. Binary-only download avoided source-build hooks; installation was
offline from the verified wheel directory. No cloned upstream code was installed
or executed. These checks establish provenance and known-advisory status, not
proof that dependencies contain no malicious code. Bootstrap pip 26.2.2 came
from the existing CPython runtime and is recorded separately in the freeze log.

At the executable revision, [repository inventory](evidence/premerge/repository-hygiene.json)
records 167 tracked files, 3,329,386 bytes total (about 3.18 MiB), including
2,852,572 bytes of simulation results. Largest file: the 285,053-byte figure.
Git object storage was 983.21 KiB. Review logs add a small evidence-only increment;
the final staged inventory is recorded separately.

The requested native tables, CSV/JSON observations, bundled weather and manifest
are retained for independent review. Historical failures remain useful audit
evidence. No second results tree, wheels, virtual environment, clone, bytecode or
cache is committed. The abandoned patch-evaluation work was preserved under the
ignored local `.tmp` directory. The regenerated figure is identical, so no second
binary copy is needed.

A documented pattern scan of 151 reachable historical blobs plus new evidence
found no private-key, GitHub, AWS, Slack, Google-key or credential-URL matches.
No suspicious tracked generated/dependency paths were found. This is a scoped
pattern scan, not a comprehensive security audit. Logs contain local paths and
public package URLs, not credentials.

## Remaining limitations and merge boundary

Cross-platform runs are **not executed**; byte reproducibility is established only
for the recorded Windows/Python/dependency combination. Bangkok weather, pot
geometry, sub-daily control and experimental scientific validation remain
**unsupported/not evaluated**, as stated in [REPORT.md](REPORT.md). No harvest
completed in 90 days; daily dry yield is an intermediate model estimate.

The known heat discrepancy blocks using this provider to evaluate heat impacts.
It does not block merging an isolated POC whose purpose is to expose that limit.
No firmware, dashboard, actuator logic or production engine was added. Review and
publication stay on the existing feature branch; main is not modified.
