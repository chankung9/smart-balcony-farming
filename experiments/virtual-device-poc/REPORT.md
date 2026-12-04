# Go virtual device POC report

## Recommendation

**GO for technical review of the isolated offline replay abstraction. NO-GO
for closed-loop simulation, firmware, hardware emulation or actuator use at
this stage.** The current Go model remains batch-oriented; its stepping and
feedback semantics need a separate decision.

## Implementation and data flow

The committed observation fixture is based on selected valid, missing and
invalid outputs of the existing Virtual Sensor Adapter. Its events pass through
the replaceable `Device` interface, with logical execution offsets computed
from input order. A deterministic transient fault exercises fault reporting,
recovery and retry. Source timestamps and full observation metadata are
retained, and the actual event trace is compared with a fixed expected trace.

## Validation evidence

Environment: Windows amd64, Go 1.27.1. All runtime code uses only the Go
standard library.

| Command (from this directory) | Result |
|---|---|
| `go test -count=1 -v .` | Passed; 9 tests. |
| `go vet .` | Passed. |
| `go run .` | Passed; 7 observations and 9 events matched the fixed trace. |

Offline settings used for all commands: `GOPROXY=off`, `GOSUMDB=off`,
`GOTOOLCHAIN=local`, and `GOVCS=*:off`. Two successive `go run .` executions
produced the same SHA-256 for `results/events.json`:
`1806e4662a8d9829041f1afeee9806978f3d76b2b2728deb7021686e9db05a74`.
A detached worktree at the committed snapshot passed `go test -count=1 .`,
`go vet .` and two `go run .` executions with the same hash. The POC marks
generated results as byte-preserved in `.gitattributes`, so Windows checkout
line endings do not alter the evidence.

## Acceptance criteria

- Adapter observation compatibility and metadata preservation: covered by
  fixture-shape validation and replay tests.
- Ordering, logical timing and deterministic output: covered by replay tests
  and the fixed expected event trace.
- Valid zero, missing, invalid, unsupported and repeated-value semantics:
  covered by validation tests.
- Fault reporting, recovery and retry: covered by fixed event trace and
  recovery-error test.
- Offline execution and standard-library-only dependency: the tests, vet and
  replay commands passed with module/network access disabled.
- Clean-checkout replay: passed in a detached worktree from the committed
  snapshot, with matching repeated output hashes.
- Existing POCs unchanged: confirmed; all committed files are within this POC.

## Limitations

The adapter CSV does not itself contain all fields in the observation
contract. The local fixture adds documented provider and synthetic provenance
fields; it is representative, not generated dynamically by the Python adapter.
The transient fault is injected by the host-side virtual device. This POC
validates neither hardware behavior nor firmware, sensor accuracy, real-time
scheduling, stuck-value detection, closed-loop model feedback or safety.

## Delivery

- Issue: https://github.com/chankung9/smart-balcony-farming/issues/9
- Branch: `feature/virtual-device-poc`
- Commit: committed locally; see `git log` for the implementation and
  verification commits.
- Push verification: not pushed. `git push --set-upstream origin
  feature/virtual-device-poc` failed because Git has no usable credential and
  prompting is disabled. `git ls-remote` confirmed no remote branch exists.
  Authenticate Git in this environment, then push this branch; no merge or
  issue closure was performed.
