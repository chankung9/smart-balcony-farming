# Go virtual device POC report

## Recommendation

**GO for technical review of the isolated offline replay abstraction. NO-GO
for closed-loop simulation, firmware, hardware emulation or actuator use at
this stage.** The current Go model remains batch-oriented; its stepping and
feedback semantics need a separate decision.

## Implementation and data flow

The committed observation fixture uses representative valid, missing and
invalid outputs from the existing Virtual Sensor Adapter's comparison CSV,
mapped into the observation contract. Compatibility is fixture-based; the Go
POC does not invoke or directly integrate with the Python adapter. Events pass
through the replaceable `Device` interface, with logical execution offsets
computed from input order. A deterministic transient fault exercises fault
reporting, recovery and retry. Source timestamps and full observation metadata
are retained.

Expected-event comparison validates selected fields only: event sequence, kind,
logical time, error message, and observation timestamp, quality status and
value. Separate tests compare the complete observation, including units,
provider/source, spatial and synthetic provenance, and temporal resolution,
against its input.

## Validation evidence

Environment: Windows amd64, Go 1.27.1. All runtime code uses only the Go
standard library.

| Command (from this directory) | Result |
|---|---|
| `go test -count=1 -v .` | Passed; 10 tests, including successful recovery followed by a failed retry. |
| `go vet .` | Passed. |
| `go run .` | Passed; 7 observations and 9 events matched the fixed trace. |

Offline settings used for all commands: `GOPROXY=off`, `GOSUMDB=off`,
`GOTOOLCHAIN=local`, and `GOVCS=*:off`. Two successive `go run .` executions
produced the same SHA-256 for `results/events.json`:
`1806e4662a8d9829041f1afeee9806978f3d76b2b2728deb7021686e9db05a74`.
The review baseline was a detached worktree at commit
`88c8811756908cb30d2963947f01980600330a9b`. The corrected commit
`2f500adf722fb6182be95b2207f6af0a7031645e` passed `go test -count=1 -v .`
(10 tests), `go vet .` and two `go run .` executions in a clean detached
worktree; its status remained clean and both runs produced the same hash. The
POC marks generated results as byte-preserved in
`.gitattributes`, so Windows checkout line endings do not alter the evidence.

## Acceptance criteria

- Adapter observation compatibility and metadata preservation: covered by
  fixture-shape validation and replay tests.
- Ordering, logical timing and deterministic output: covered by replay tests
  and the fixed expected event trace. Timestamps must be strictly increasing;
  equal timestamps and multiple observations sharing one timestamp are
  rejected, with no tie-break behavior supported.
- Valid zero, missing, invalid, unsupported and repeated-value semantics:
  covered by validation tests.
- Fault reporting, successful recovery/retry and failed retry: covered by
  fixed event trace and recovery/retry failure tests.
- Offline execution and standard-library-only dependency: the tests, vet and
  replay commands passed with module/network access disabled.
- Clean-checkout replay: passed in a detached worktree from the committed
  snapshot, with matching repeated output hashes.
- Existing POCs unchanged: confirmed; all committed files are within this POC.

## Limitations

The adapter CSV does not itself contain all fields in the observation
contract. The local fixture adds documented provider and synthetic provenance
fields; it is representative and does not establish direct Python adapter
integration.
The transient fault is injected by the host-side virtual device. This POC
validates neither hardware behavior nor firmware, sensor accuracy, real-time
scheduling, stuck-value detection, closed-loop model feedback or safety.

## Delivery

- Issue: https://github.com/chankung9/smart-balcony-farming/issues/9
- Branch: `feature/virtual-device-poc`
- Review baseline: remote branch verified at
  `88c8811756908cb30d2963947f01980600330a9b` before the requested corrections.
- Clean-checkout verification: passed at
  `2f500adf722fb6182be95b2207f6af0a7031645e`.
- Correction commit: `2f500adf722fb6182be95b2207f6af0a7031645e`.
- Push verification: corrected branch pushed successfully and verified at
  `2fbb61da49f52204c7ec0a22d2f21fad54ebd734`; no merge or issue closure was
  performed.
