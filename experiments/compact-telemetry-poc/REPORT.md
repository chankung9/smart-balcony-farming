# Compact telemetry storage and synchronization report

## Suite v2 — Stage 4 ready for PM review; Issue #13 remains open

The Stage 4 evidence-backed conclusions and provisional technical
recommendations are in [`FINAL_REPORT.md`](./FINAL_REPORT.md). The report
reuses suite-v1 C01–C04 data, the R01–R06 block-store matrix, accepted
Stage 1–3 evidence, and one bounded equal-cohort complete-journal comparison.
It preserves the historical S01–S12 statuses and does not select a production
format or finalize Phase 6 decisions. Machine-readable results and exact
Stage 4 commands are under `results/v2/stage4/`.

### Stage 1 remediation — PARTIAL

The approved schema-based columnar store, block-based append-only journal and
pluggable codecs are unchanged. Stage 1 remediation addresses F01–F04 without
starting synchronization or schema-lifecycle work:

| Finding | Remediation and evidence | Remaining limitation |
|---|---|---|
| F01 — lifetime-dependent recovery index | Removed the lifetime-sized recovery bitmap and per-sequence scan. Recovery reconciles bounded pending identities, retained records and explicit loss evidence. High-watermark and sparse-range restart tests exceed the former 1 MiB index limit; a targeted allocation test compares low/high watermark recovery. | Historical outcomes whose identities were never durably recorded remain unknown; no unbounded sequence history is reconstructed. |
| F02 — loss ledger lifecycle | Added a dual-slot CRC-protected `loss-summary.bin` and epoch compaction. Exact aggregate loss counts by category/priority and unknown-outcome counts survive compaction; up to 64 sequence ranges and bounded detailed UUID references are retained. Interrupted summary/ledger boundaries recover; unresolved retention intents prevent compaction. | Exact UUID lists from compacted detail are unavailable. If safe compaction cannot proceed or metadata writes fail, the journal fails closed. |
| F03 — physical/transient capacity | Inventory includes telemetry, both protected-state slots, loss ledger, summary slots, quarantine and temporary logical bytes. Steady retention reserves ledger headroom; writes/recovery check the transient ceiling; quarantine is checked before moving. Segment-count pressure and no-safe-retention are tested. The journal currently creates no temporary copies; unexpected temporary files are inventoried and capped on recovery. | Logical bytes exclude filesystem allocation/metadata. ENOSPC and hardware/filesystem-specific failures are not simulated; Windows directory sync is a no-op. |
| F04 — protected-state write cost | Added application-level protected-state, telemetry, ledger and summary write/sync counters. Kept per-observation protected-state persistence rather than introducing sequence-range reservation; see measured R06 workload below. | Write amplification is high. No embedded suitability, physical flash wear or endurance conclusion is supported; no alternative reservation implementation was benchmarked. |

#### Physical capacity-pressure results

The deterministic remediation run uses Windows/amd64, Go 1.27.1, isolated
temporary journals and the unchanged canonical dataset configurations and
checksums. Configured limits were: 320 KiB settled `MaxTotalBytes`, 64 KiB
segments, four segments per lane, 256 KiB loss-ledger cap, 8 KiB protected
state, 64 KiB quarantine and temporary budgets, and a 640 KiB transient ceiling.
The output is
`results/v2/stage1/remediation/physical-retention.json`.

| Workload / codec | Generated | Durably persisted* | Retained | Evicted | Rejected | Known losses | Compactions | Final ledger / summary bytes | Steady / peak transient logical bytes |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| B01, 1 day, R06 | 7,200 | 1,280 | 640 | 640 | 5,920 | 6,560 | 1 | 216,048 / 8,192 | 280,684 / 329,455 |
| B02, 30 days, R06 | 43,200 | 1,280 | 640 | 640 | 41,920 | 42,560 | 12 | 37,856 / 8,192 | 102,628 / 325,938 |
| 90 days, R06 | 129,600 | 1,280 | 640 | 640 | 128,320 | 128,960 | 36 | 186,144 / 8,192 | 250,916 / 326,437 |
| B02, 30 days, mixed priority, R06 | 43,200 | 5,818 | 332 | 5,486 | 37,382 | 42,868 | 12 | 132,300 / 8,192 | 197,346 / 328,860 |
| B02, 30 days, R01 JSONL | 43,200 | 160 | 96 | 64 | 43,040 | 43,104 | 12 | 54,208 / 8,192 | 117,702 / 310,750 |

*“Durably persisted” counts records that reached a synchronized block during
the run, including records later evicted; retained + evicted + rejected equals
generated for every workload. Known losses equal evicted + rejected. There were
zero indeterminate loss events in these valid deterministic workloads.

The largest observed transient use was 329,455 logical bytes, below the
655,360-byte configured ceiling. On Windows, sampled filesystem allocated
bytes were respectively 282,624; 106,496; 253,952; 200,704; and 122,880 bytes;
these measurements exclude filesystem metadata and are not portable exact disk
guarantees. Segment/file counts, payload/framing, application writes, syncs,
throughput, recovery timings and sampled heap are in the JSON evidence. No
quarantine or temporary bytes were present in these valid runs.

For F04, the R06 30-day run wrote 80,381 telemetry bytes, versus 52,538,196
protected-state bytes over 43,878 protected-state write/sync operations.
Total application-level bytes were 55,750,184 and total application syncs
44,596. This is measured application I/O, not physical flash wear. The
conservative Stage 1 choice is to retain the current persistence-before-
identity invariant rather than add reservation gaps and another recovery
state. The evidence makes no claim that this cost is suitable for embedded
flash; reservation remains a measured follow-up, not a final decision.

The full J01–J16 results, test names, assertions and limitations are in
`ACCEPTANCE.md`. Historical S03, S05, S06 and S07 remain PARTIAL and Issue
#13 is not declared complete; Stage 2 now passes its revised acceptance scope.

### Stage 1 targeted completion — PASS; overall POC incomplete

The approved Stage 1 scope now passes all J01–J16 scenarios at the host
validation level. WP1 adds deterministic protected-state, telemetry, segment,
loss-ledger, summary, capacity, and retention failure coverage. WP2 adds an
11-case, table-driven corruption matrix that reaches semantic codec/schema
checks with valid frame checksums and verifies quarantine limits, unaffected
UUIDs, unknown-loss accounting, repeated restart, and safe continuation. WP3
uses a barrier-based subprocess harness for allocation, pre-sync block write,
post-sync/pre-protected completion, retention intent/removal, and loss-ledger
compaction termination boundaries. The existing buffered-allocation child
process test was also rerun.

The full assertion mapping, exact test names, fault conditions, outcomes, and
per-scenario status are in `ACCEPTANCE.md` and
`results/v2/stage1/targeted-completion/coverage-matrix.md`. Exact commands,
exit results, skipped tests, environment, and platform limitations are in
`results/v2/stage1/targeted-completion/execution.txt`; the machine-readable
summary is `results/v2/stage1/targeted-completion/summary.json`.

The focused WP1, WP2, and WP3 commands passed. The full targeted journal suite,
`go test -count=1 ./...`, and `go vet ./...` passed in the compact telemetry
module and all three adjacent Go modules. Two opt-in physical tests were
skipped because their evidence environment variables were unset; historical
physical outputs were preserved and not rerun because storage behavior did
not change. Python adapter/protobuf interoperability tests were not affected.

The race-detector attempt is **BLOCKED BY ENVIRONMENT**:
`go test -race -count=1 -run '^TestLocalJournal' .` reports `-race requires
cgo`; `go env CGO_ENABLED` is `0`, and GCC is unavailable. No compiler was
installed and no system or CI settings were changed. The directory-sync fault
is simulated at a control-flow seam because Windows directory synchronization
is a no-op; no shared-host disk was filled. Process termination does not
establish hardware power-loss durability.

Stage 1 completion does not promote authoritative S01–S12 or complete Issue
#13. Historical S03, S05, S06, and S07 statuses remain PARTIAL and unchanged.
At the time of this Stage 1 closeout, Stages 2–4 were deferred. Stage 2 and
Stage 3 evidence is recorded below; the Stage 4 evaluation is now recorded in
`FINAL_REPORT.md`. The overall POC and Issue #13 remain open.

### Stage 2 minimal synchronization — PASS; accepted for the Stage 3 cycle

The Stage 2 implementation validates the revised HTTP synchronization
hypothesis using the accepted `LocalJournal`, real local HTTP requests, and
the test-only in-memory receiver. The local storage codec is
`PackedColumnarCodec{Delta:true}`; grouped JSON is independently selected for
the wire. Batches are sequential and bounded. The receiver reports accepted,
rejected, and identity-conflicted sequences; the node persists each accepted
record identity before it can reclaim storage.

| Scenario | Test | Result |
|---|---|---|
| SY01 bounded upload, reconstruction, cross-codec | `TestSyncLocalJournalSY01NormalUploadAndCrossCodec` | PASS; five records across three metadata groups reconstructed exactly in three bounded HTTP requests |
| SY02 offline accumulation | `TestSyncLocalJournalSY02OfflineAccumulation` | PASS; unavailable receiver produced no acknowledgements; five records remained within journal limits |
| SY03 reconnect | `TestSyncLocalJournalSY03Reconnect` | PASS; four retained records synchronized after connectivity returned |
| SY04 lost ACK, retry, and conflict | `TestSyncLocalJournalSY04LostAckRetryAndContentConflict` | PASS; receiver saw the same three-record payload twice but counted three logical records; modified content under an existing identity was listed in `conflicted_sequences` and rejected |
| SY05 partial ACK | `TestSyncLocalJournalSY05PartialAcknowledgementReclamation` | PASS; two acknowledged one-record segments were reclaimed while the third record remained; a shared-segment subtest retained the whole mixed segment, skipped its ACKed records on retry, then reclaimed it after the final ACK |
| SY06 restart recovery | `TestSyncLocalJournalSY06RestartRecovery` | PASS; injected interruption after durable ACK persistence and before removal recovered on restart; identity was stable, unacknowledged records resumed, and receiver ingestion remained idempotent |

The persistent marker is 32 bytes: `ACK1`, little-endian uint64 sequence,
16-byte UUID, and CRC-32/IEEE over the preceding 28 bytes. It is written to a
temporary file, synchronized, renamed, and directory-synchronized before
reclamation. The journal counts marker bytes in its logical storage inventory.
Segments are reclaimed only when every record in that segment is acknowledged.
SY05 tests both one-record segments and a shared segment. Successful ACKed
one-record segments are physically reclaimed while the unacknowledged segment
remains; in the shared-segment subtest ACKed records are skipped for
retransmission but remain on disk until the entire segment is reclaimable.
ACK-driven removal is not retention eviction and does not add a loss event;
the existing Stage 1 priority/capacity eviction path and its loss ledger remain
unchanged.

The SY01–SY06 test command passed:
`go test -count=1 -run '^TestSyncLocalJournalSY0[1-6]' -v .`.
Required regressions passed in all four modules:
`go test -count=1 ./...` and `go vet ./...` in
`experiments/compact-telemetry-poc`,
`experiments/closed-loop-simulation-poc`,
`experiments/container-water-balance-poc`, and
`experiments/virtual-device-poc`. Exact per-directory results are recorded in
`results/v2/stage2/execution.txt`. Python and protobuf interoperability tests
were not run because their code and contracts were not affected.

Known limitations: receiver deduplication is process-lifetime only; host
directory-sync semantics (including the Windows no-op) do not establish
hardware power-loss durability; authentication, TLS, a production backend,
background scheduling, and fleet management remain deferred. Stage 4 was
deferred at the time of the Stage 2 close; its evaluation is now documented in
`FINAL_REPORT.md`. The experimental acknowledgement marker/reclamation
extension does not alter the Stage 1 storage format or retention policy. Issue
#13 remains open and historical S01–S12 statuses are unchanged.

### Stage 3 minimal closed-loop integration — PASS; ready for PM review

The integration harness is a test-only adapter in
`experiments/closed-loop-simulation-poc/stage3_integration_test.go`; the
existing simulation and its deterministic artifacts were not modified. It
maps the simulation's normalized soil-water observations to R06 journal
records and records actual delivered irrigation as a normalized
`irrigation_depth` observation in the actuator-priority lane. It uses the
accepted Stage 2 grouped-JSON HTTP synchronization with batches capped at 64
records. The sink attempts synchronization every 120 logical intervals and
at the final interval, sequentially on the simulation caller. Storage and
sync errors flow back through the existing `TelemetrySink`; `RunSimulation`
records them and continues the autonomous loop. There is no added goroutine,
wall-clock delay, or production worker.

All integration scenarios use the checked-in five-day closed-loop run:
120 hours, 480 15-minute steps, same start, initial soil state, forcing,
policy, and configuration as `results/closed-loop.json`. The test compares
each step's observation, policy decision/update, command, execution,
safety result, actual delivery, complete water-balance state, and final
control summary against that deterministic run. The normal control outcomes
are 480 completed steps, one 120-second watering event, 1.2 L requested and
delivered, zero safety rejections, zero water-balance residual, and final VWC
`0.37000000000000854`.

| Scenario | Test | Result |
|---|---|---|
| IN01 Normal Operation | `TestStage3IN01NormalOperation` | PASS; control is baseline-identical; 480 soil observations plus one actual-irrigation event yield 481 records, all acknowledged in 8 bounded HTTP requests. |
| IN02 Backend Offline | `TestStage3IN02BackendOffline` | PASS; HTTP attempts fail at steps 119, 239, 359, and 479. All 480 control steps still match baseline; 481 records remain retained at 169,017 logical bytes of 67,108,864 configured. |
| IN03 Storage Failure | `TestStage3IN03StorageFailure` | PASS; the configured journal capacity rejects 475 records, reports each rejection, and retains five; the control trajectory still exactly matches baseline and waters 1.2 L. A dry 8-step storage-failure probe separately confirms all eight overlong commands are rejected by the safety guard with zero actuator executions. |
| IN04 Reconnect | `TestStage3IN04Reconnect` | PASS; requests fail at steps 119 and 239, receiver availability returns before step 359, and the journal then synchronizes all 481 original identities/content in eight successful batch requests. Control remains baseline-identical. |

For schema compatibility, `TestStage3MinimalSchemaCompatibility` reopens
and decodes a stored record without changing its identity or observation,
then submits valid grouped-JSON data labelled schema version 999. The receiver
returns HTTP 415, accepts zero records, and leaves the retained identity
unchanged. Existing Stage 1 codec compatibility tests remain the authority for
unsupported on-disk schema decoding; this is not schema migration or registry
coverage.

Exact test and regression commands/results are in
`results/v2/stage3/execution.txt`; the concise results and control comparison
are in `results/v2/stage3/summary.json`. These tests establish logical
simulation independence only. They do not establish real-time embedded
scheduling, concurrent control/network operation, hardware safety, or physical
power-loss behavior. Stage 4 was deferred at this Stage 3 boundary; the
evaluation is now documented in `FINAL_REPORT.md`. Production
backend/security, durable server-side deduplication, and hardware integration
remain deferred. Historical S01–S12 statuses, including S11 NOT RUN, remain
unchanged; Issue #13 is not complete.

#### Reproduction and regression checks

Physical retention reproduction from `experiments/compact-telemetry-poc`
(requires 512 MiB free and a new output file):

```powershell
$env:TELEMETRY_V2_STAGE1_REMEDIATION_EVIDENCE='results\v2\stage1\remediation\physical-retention.json'
go test -count=1 -run '^TestLocalJournalPhysicalRetentionRemediationEvidence$' -v -timeout 15m .
```

The exact Go test and vet commands passed in all four Go modules. The targeted
journal suite also passed; its two opt-in physical tests are skipped when the
evidence environment variable is unset. The race-detector command could not
run because this Windows Go toolchain has `CGO_ENABLED=0` and no GCC compiler.
Python and protobuf adapter regressions were not affected by these Go journal
changes. The historical 156-case matrix remains intact and was not rerun.

| Exact command | Directory | Result |
|---|---|---|
| `go test -count=1 ./...` | `experiments/compact-telemetry-poc` | PASS |
| `go vet ./...` | `experiments/compact-telemetry-poc` | PASS |
| `go test -count=1 -run '^TestLocalJournal' -v .` | `experiments/compact-telemetry-poc` | PASS; both opt-in physical tests skipped without their environment variables |
| `go test -race -count=1 -run '^TestLocalJournal' .` | `experiments/compact-telemetry-poc` | BLOCKED BY ENVIRONMENT — tool reported `-race requires cgo`; `go env CGO_ENABLED` returned `0`, and GCC was unavailable |
| `go test -count=1 ./...` | `experiments/closed-loop-simulation-poc` | PASS |
| `go vet ./...` | `experiments/closed-loop-simulation-poc` | PASS |
| `go test -count=1 ./...` | `experiments/container-water-balance-poc` | PASS |
| `go vet ./...` | `experiments/container-water-balance-poc` | PASS |
| `go test -count=1 ./...` | `experiments/virtual-device-poc` | PASS |
| `go vet ./...` | `experiments/virtual-device-poc` | PASS |
| `$env:TELEMETRY_V2_STAGE1_REMEDIATION_EVIDENCE='results\v2\stage1\remediation\physical-retention.json'; go test -count=1 -run '^TestLocalJournalPhysicalRetentionRemediationEvidence$' -v -timeout 15m .` | `experiments/compact-telemetry-poc` | Previously PASS; five isolated workloads and restart/fidelity assertions in the preserved historical JSON; not rerun for this assignment |

All 26 historical datasets were physically written and scanned for all six
candidate codecs using the bounded prototype store. The 156 per-case rows are
in `results/v2/matrix/`; every row matched the original manifest checksum and
record count. The grouped JSON control and complete journal metadata and
retention-pressure comparisons are not included. One short B01 CBOR scan
reported zero elapsed time at timer resolution; do not derive throughput from
that sample.

For B06, all six codecs recovered 2,628,000 records and 10,266 blocks in each
variant. Bytes are actual prototype files; allocated bytes exclude directory
and filesystem metadata:

| Candidate | Regular logical / allocated bytes | Regular files | Irregular logical / allocated bytes | Irregular files |
|---|---:|---:|---:|---:|
| R01 | 1,052,656,120 / 1,054,461,952 | 1,027 | 1,078,646,615 / 1,081,901,056 | 1,137 |
| R02 | 243,636,722 / 244,289,536 | 237 | 269,627,217 / 270,462,976 | 261 |
| R03 | 210,776,650 / 210,944,000 | 202 | 239,395,135 / 239,734,784 | 234 |
| R04 | 218,567,023 / 219,197,440 | 211 | 244,557,518 / 245,182,464 | 235 |
| R05 | 208,443,642 / 208,592,896 | 202 | 234,434,137 / 234,536,960 | 229 |
| R06 | 153,980,375 / 154,177,536 | 149 | 154,134,834 / 154,177,536 | 149 |

The R01–R06 prototypes physically wrote and recovered the same 7,200 B01
regular observations under identical 1 MiB segment limits. Their respective
logical file bytes were 2,864,412; 648,237; 563,633; 590,385; 571,373; and
422,117. These are prototype block-store file bytes, not complete journal
costs. See `results/v2/block-store-b01.json` for payload, frame, codec ID,
allocated file bytes and timings.

The delta prototype also wrote and reopened both physical B06 variants:

| Variant | Observations recovered | Blocks / files | Logical bytes | Allocated file bytes | Append wall s | Open / scan wall s |
|---|---:|---:|---:|---:|---:|---:|
| Regular | 2,628,000 | 10,266 / 149 | 153,980,375 | 154,177,536 | 7.161 | 2.569 / 8.296 |
| Irregular | 2,628,000 | 10,266 / 149 | 154,134,834 | 154,177,536 | 7.583 | 2.762 / 8.446 |

These are one run each, not performance distributions. Append includes
generation, encoding and file synchronization; open validates stored frames;
scan decodes and compares against a regenerated dataset. Heap samples are
in the raw output, are sampled rather than absolute, and do not limit total
process memory. Runs used Windows 11 Pro 10.0.22631, NTFS with 4,096-byte
allocation units, Go 1.27.1, an Intel i5-12400 and 40,701 MiB visible RAM.
B06 used `GOMAXPROCS=2`, `GOMEMLIMIT=192MiB`, 512 MiB stored-byte cap,
512-file cap, 256 MiB sampled-heap cap, five minutes per run, and a checked
10 GiB disk reserve. Allocation excludes directory/MFT overhead.

Neither run implements priority retention, loss accounting, protected state
or acknowledgement persistence. Recovery is normal close/reopen, not
hardware power loss. They do not establish S05 PASS. The complete revised
storage and resource evidence remains incomplete. The 120-record fixture in
`results/v2/fixture_manifest.json` verifies 36 storage/wire re-encoding
combinations without HTTP or durable acknowledgements.

`TestBlockStoreCrossCodecHTTPRetryAndRegrouping` scans R06 blocks and sends
JSONL, Protocol Buffers and CBOR through the existing HTTP receiver. It
checks partial acknowledgement, repeated requests, re-encoding, conflict
rejection and unchanged retained records. This is a test adapter, not an
integrated v2 synchronization implementation: acknowledgements are not
persisted and no cleanup is performed. The receiver is in-memory only.

The data suggests that schema/columnar layout and block segmentation merit
further investigation, but does not support a final storage or network format
decision. T05 identity, T06 storage, T07 synchronization and T09 database
schema remain subject to owner review after complete reliability evidence.

### Advisory next steps

- **Logical layout:** continue comparing positional/columnar layouts with
  repeated-record and grouped controls, including varying metadata.
- **Storage encoding:** compare all lossless candidates after complete
  retention and metadata accounting; measured sizes alone do not select one.
- **Journal organization:** continue with bounded blocks and segments, adding
  crash recovery, priority retention and explicit loss accounting.
- **Schema lifecycle:** replace the fixed embedded dictionary assumption with
  versioned historical schema support and safe reclamation.
- **Network encoding:** retain independent wire codecs; integrate and measure
  real HTTP payloads, limits and retry traffic before recommending a format.
- **Identity:** retain the UUID v4 and persistent sequence reference until a
  separate T05 decision; the prototype currently accepts preassigned IDs.
- **Acknowledgements:** investigate durable per-record progress and recovery
  before reclaiming partially acknowledged blocks.
- **Offline retention and recovery:** add bounded priority eviction, protected
  state and explicit losses, and test the actual closed-loop automation path.

These are investigation priorities, not final decisions. T06 and T07 need
complete storage and synchronization evidence; T09 retains PostgreSQL
Relational + JSONB and is not finalized by node encoding measurements.

### Codec resource measurements

`results/v2/resource-evidence.json` contains 36 samples: one warm-up, then
three repetitions for each B02 timestamp variant and each codec. For the six
samples per candidate, encode/decode rates calculated from the measured codec
timers span the following ranges:

| Candidate | Encode records/s | Decode records/s | Aggregate allocated bytes |
|---|---:|---:|---:|
| R01 | 412,474–458,238 | 84,323–95,122 | 366,691,416–368,792,200 |
| R02 | 1,216,788–1,936,768 | 544,611–706,143 | 109,085,272–111,590,136 |
| R03 | 1,614,688–3,388,315 | 994,022–1,407,776 | 72,756,176–74,751,280 |
| R04 | 1,311,874–2,005,348 | 1,100,805–1,421,843 | 81,942,704–83,597,400 |
| R05 | 1,472,945–1,760,341 | 1,090,680–1,359,962 | 87,767,432–89,319,256 |
| R06 | 1,216,312–1,401,242 | 972,828–1,370,950 | 82,080,016–83,608,536 |

Across all samples, sampled peak `HeapAlloc` ranged from 3,653,360 to
6,501,632 bytes; this includes unreachable objects not yet collected and may
miss a peak. GC-live bytes are also sampled in the raw rows. Wall time was
0.164–0.746 seconds and the process CPU counter reported 0–0.188 seconds.
The Windows CPU counter is coarse and returned zero for some short runs;
those readings are not useful for fine-grained comparisons. CPU and wall
cover the entire workload, including generation, verification, GC and the
heap-sampling goroutine. Allocated bytes are cumulative, not peak memory.
Encode/decode timers cover codec calls only. These are host observations,
not ESP32, flash-endurance or network measurements.

### Regression and toolchain verification

`go test -count=1 ./...` and `go vet ./...` passed in the compact telemetry,
closed-loop, container water-balance and virtual-device modules. The virtual
sensor adapter's 10 tests passed on Python 3.12.8 using
`python -B -S -c "import sys, unittest; sys.path.insert(0, '.'); unittest.main(module='test_adapter', verbosity=2)"`.
The initial `python -B -S -m unittest -v test_adapter` failed because the
isolated embedded Python omits the current directory from `sys.path`; no
assertions were changed. AquaCrop tests were not run because its files and
provider contract were not modified.

Protoc 29.3 and protoc-gen-go 1.36.6 regenerated both schemas in a separate
temporary module. The generated v2 file matched the checked-in SHA-256
`E5A09E5E52DD2882634A11F08BA6CFD00C0686D621CC125C93E8886B170FE3E0`;
the generated v1 interoperability test and
`go test -run '^TestColumnarProtobufGeneratedInteroperability$' -count=1 -v`
passed. The documented `proto/verify.ps1` could not execute under the host
PowerShell execution policy, so the equivalent generation and conformance
commands were run directly with the offline module cache. An initial combined
generation used a different protobuf source root and did not match; using the
documented module root produced the matching file. An initial combined test
module registered the v2 descriptor twice and failed; excluding that duplicate
generated file from the v1 conformance module resolved the setup.

## Historical suite v1

## Outcome

**BLOCKED — acceptance evidence is incomplete.** The full synthetic benchmark,
resource measurements, and Go/Python regression tests ran. S03 uses calculated
journal-storage bytes for most cases; S05 does not physically journal the
largest workload; S10 does not yet demonstrate the complete schema-evolution
matrix for every candidate. These are evidence gaps, not production-readiness
claims. See [ACCEPTANCE.md](./ACCEPTANCE.md).

This experiment does not select a final format, modify T05/T06/T07/T09, change
the PostgreSQL-only Relational + JSONB direction, or implement a backend.
Logical observation, local journal, network payload, and backend persistence
remain separate boundaries.

## Method and environment

The benchmark streamed 13 requested duration/interval cases, each regular and
irregular, through C01–C04 (seven record/block forms). The fixed seed is
`20261207`, generator version `1.0.0`, and primary blocks contain 256 records.
Every candidate receives the same identity-bearing records and metadata; each
case writes a canonical SHA-256 manifest. The primary comparison is lossless
and uncompressed. The run produced 26 manifests, 182 full-matrix measurements,
24 block-size sweep rows, 42 repeated performance samples, and 7 HTTP format
measurements, covering 6,151,680 observations across the matrix.

Host: Windows 11 Pro 10.0.22631, x86-64, Intel Core i5-12400 (12 logical CPUs),
40,701 MiB visible RAM, Go 1.27.1. Direct dependencies and licenses are listed
in [DEPENDENCIES.md](./DEPENDENCIES.md). The benchmark warms all seven forms
with a one-hour dataset; performance samples are three iterations on both
regular and irregular B02 (30-day, five-minute) datasets. The 42 raw samples
are the source for the medians below. A separate instrumented run records
aggregate allocations, sampled heap, process CPU and wall time; these
measurements have distinct boundaries described below. Host timings are not
ESP32 estimates.

## Storage results

Payload bytes from the regular 365-day, one-minute B06 case (2,628,000
observations; 256-record blocks):

| Candidate form | Payload bytes | Bytes/observation |
|---|---:|---:|
| C01 JSON Lines, individual | 1,049,052,754 | 399.18 |
| C01 grouped JSON | 510,815,884 | 194.37 |
| C02 CBOR, individual | 913,538,530 | 347.62 |
| C02 CBOR, shared-metadata block | 430,130,349 | 163.67 |
| C03 Protocol Buffers, individual | 492,449,659 | 187.39 |
| C03 Protocol Buffers, shared-metadata block | 238,940,101 | 90.92 |
| C04 custom packed block | 130,031,076 | 49.48 |

C04 is 87.60% smaller than individual JSON Lines, 74.54% smaller than grouped
JSON, and 45.58% smaller than the protobuf block form for this dataset. In the
regular 365-day, 15-minute B05 case (175,200 observations), C04 is 8,669,583
bytes versus 69,899,738 bytes for JSON Lines.

The separately reported persistent local journal baseline is JSON-encoded
record content plus its length/CRC framing and protected state, identical for
all network candidates. It is an estimate, not filesystem allocation or a
custom-format journal measurement: 1,130,520,830 bytes for B06 and 75,331,013
bytes for B05. This baseline is deliberately not added to network-payload
savings or treated as a candidate wire format.

## Network and processing

The HTTP experiment batches 480 B01 observations into two initial requests and
deliberately loses one acknowledgement, then retries it once. It reports body
bytes only, excluding headers, TLS and lower layers. Including the retry
payload and retry acknowledgement, JSON Lines transfers 396,962 application
bytes and C04 transfers 53,354 bytes (86.56% fewer). The output separately
records request count, first-transfer acknowledgement bodies, retransmission
bytes and accepted logical records. All seven formats accepted the same 480
logical records. The test receiver's deduplication is process-memory only.

Median encode/decode throughput across six B02 samples per form (three
iterations for each timestamp variant):

| Form | Encode records/s | Decode records/s |
|---|---:|---:|
| C01 JSON Lines, individual | 717,809 | 112,668 |
| C01 grouped JSON | 1,032,048 | 249,647 |
| C02 CBOR, individual | 1,192,345 | 522,215 |
| C02 CBOR, block | 1,649,786 | 1,048,930 |
| C03 Protocol Buffers, individual | 1,179,846 | 1,060,982 |
| C03 Protocol Buffers, block | 1,578,518 | 1,464,835 |
| C04 custom packed block | 1,617,055 | 931,833 |

Repeated raw samples are retained in `results/performance_repeats.jsonl`.
Rates are Go-host measurements from a single host/run, not confidence
intervals. Aggregate allocated bytes are also reported there.

### Instrumented resource evidence

The opt-in test warms each form, then separately runs three iterations for each
regular/irregular B02 input (42 measurements). `results/resource_evidence.json`
contains every observation, iteration, wall time, process CPU time, aggregate
allocated bytes, observed heap peaks and sample count. Each run samples
`runtime.MemStats.HeapAlloc` and `/gc/heap/live:bytes` nominally every 1 ms,
including start/end samples. HeapAlloc includes objects not yet collected;
the GC metric is the last completed collection's live heap. Both reported
maxima are sampled observations, not exact continuous peak live memory.

CPU is the Windows `GetProcessTimes` kernel-plus-user process-time delta, not
wall time. It includes the sampler, runtime and all other goroutines, and has
coarse accounting: some short samples recorded zero, so they cannot resolve
small CPU differences. An independent PowerShell CPU-bound-loop check reported
0.250 process CPU seconds over 2.009 wall seconds on this shared host; these
numbers should not be interpreted as dedicated-host utilization. Wall time
spans the full `RunBenchmark` call and
sampler, including dataset generation and journal-size calculation, not just
codec work. Aggregate allocations come from the harness's MemStats interval
and include generation, framing and instrumentation allocations. Sampling
introduces overhead; do not compare these timings as uninstrumented codec
performance or as ESP32 measurements.

Ranges across six runs per form (MiB = 1,048,576 bytes; seconds):

| Form | Wall s | CPU s | Sampled HeapAlloc MiB | Sampled GC live MiB | Allocated MiB |
|---|---:|---:|---:|---:|---:|
| JSON Lines | 0.682–0.792 | 0.063–0.219 | 3.63–6.99 | 0.67–4.07 | 308.00–310.67 |
| Grouped JSON | 0.430–0.508 | 0.031–0.141 | 3.67–6.89 | 0.88–4.23 | 239.19–243.15 |
| CBOR record | 0.300–0.317 | 0.031–0.063 | 3.67–3.70 | 0.74–0.85 | 127.49–129.76 |
| CBOR block | 0.256–0.265 | 0.000–0.078 | 3.72–5.28 | 0.85–3.00 | 135.53–138.43 |
| Protobuf record | 0.253–0.315 | 0.000–0.078 | 3.69–6.28 | 0.68–3.47 | 125.92–133.07 |
| Protobuf block | 0.244–0.290 | 0.016–0.078 | 3.66–8.40 | 0.84–4.94 | 151.35–160.02 |
| Custom block | 0.235–0.251 | 0.016–0.063 | 3.68–3.90 | 0.72–1.11 | 113.36–115.09 |

## Fidelity, reliability, and implementation evidence

All 182 full-matrix rows, all 24 block-sweep rows, and all 42 performance
samples report lossless round-trip equivalence. The generator covers five
existing metrics, regular/irregular timestamps, valid/missing/invalid/
unsupported quality, valid zero versus null, identity, provenance and
deterministic checksums. Codec tests cover schema versions, unknown fields and
metrics, malformed/corrupt input, and unsupported dictionaries.

The per-record segmented journal persists device identity and sequence state,
uses CRC framing, isolates corrupt segments, enforces capacity/priority
retention, reports losses, and removes only acknowledged records. HTTP tests
exercise retries with stable record IDs, duplicates, partial acknowledgements,
out-of-order records, unsupported versions, malformed/oversized payloads, and
bounded headers. The adjacent closed-loop test injects capacity/write errors,
corruption, outage and timeout/retry failures while asserting local policy,
safety and actuator execution continue.

### Physical offline journal

On NTFS with 4,096-byte clusters and 36,605,743,104 bytes free at preflight,
the one-day, one-minute B01 test wrote 7,200 observations into 7,200 actual
segment files. An 8 MiB journal cap and a 7,200-record input cap bounded the
test. The files contained 3,077,506 logical bytes including state; Windows
reported 3,104,792 allocated file bytes. Allocation excludes directory/MFT
and other filesystem metadata and is not a measurement of total volume space.
Enqueue took 12.445 seconds (578.5 records/s); a restart scan took 0.292
seconds.

Reopening with a 512 KiB journal cap retained 1,227 entries and reported
5,973 capacity losses in priority/sequence order, with record IDs verified
against the originals. All 100 designated high-priority records survived.
Another 500 enqueues under pressure produced 499 additional reported losses.
The cap held, and device identity, every initially recovered record ID, and
sequence continuation through another restart were checked. Raw measurements
are in `results/journal_evidence.json`. The `journal_content_bytes_after_reduction`
value in that file is recorded after the additional pressure, while
`retained_after_reduction` is from immediately after capacity reduction.

The separate 30-day, five-minute B02 test wrote and recovered all 43,200
records in 43,200 segments under a 32 MiB journal cap. It reported no losses;
all record IDs and sequences survived restart, and the next sequence was
43,201. Files totaled 18,504,633 logical bytes and 18,650,288 allocated file
bytes under the same metadata exclusion. Enqueue took 78.388 seconds
(551.1 records/s); the restart scan took 3.276 seconds. The complete Go test
including file enumeration and temporary-directory cleanup took 297.19 seconds.
The test was capped at 43,201 segments after the continuity check, and
preflight showed 36,499,603,456 bytes free; a one-cluster-per-file planning
estimate for 43,202 files was 176,955,392 bytes. Raw measurements are in
`results/journal_month_evidence.json`.

The largest B06 case would require 2,628,000 segment files. A one-cluster-per-
file estimate alone is 10,764,288,000 bytes, excluding metadata and temporary
files; this is a conservative planning estimate, not measured allocation.
Creating that many filesystem entries on this shared host was not within the
test's explicit resource envelope. Thus B06 physical retention/recovery and
the actual upper filesystem limit remain **unverified**, not a failed
benchmark and not a passed case. The generator and journal keep memory bounded
in these experiments by the explicitly capped input/retained entries; the
journal's in-memory entries and loss list grow with retained entries and losses
and are not proven bounded for arbitrary operation.

Go checks passed in the telemetry, closed-loop, container-water-balance, and
virtual-device modules. Ten Python adapter tests passed with an isolated Python
3.12.8 interpreter. Protoc 29.3 and protoc-gen-go 1.36.6 generated types in an
isolated temporary directory; generated record and block types exchanged
payloads with the existing `protowire` codec in both directions. The generated
files were cleaned up and were not committed.

## Portability, complexity, and limitations

- JSON is easiest to inspect and evolve; it has the largest uncompressed
  payloads in this dataset.
- CBOR and Protocol Buffers use established libraries and reduce payload
  size; block forms amortize repeated metadata. Their schema/version and
  decoder behavior still require explicit governance.
- C04 has the smallest measured payload, but introduces a custom parser,
  field dictionary, versioning and corruption-compatibility burden. Its size
  result applies only to the documented fixed experimental schema.
- The formats are Go-host implementations. No firmware, ESP32 memory/CPU,
  flash endurance, power-loss, physical radio, or hardware durability
  validation was performed.
- Each journal segment contains one entry. The physical journal tests use
  explicit file and capacity limits; the B06 codec benchmark streams records
  and computes a journal-content estimate but does not write millions of
  entries.
- HTTP acknowledgements are process-memory acceptance, not durable remote
  persistence. The receiver is intentionally test-only, with bounded payload,
  header, batch and acceptance limits and no production authentication/TLS.
- The measured network byte boundary excludes protocol headers, TLS and lower
  layers; compression was not tested.

## Decision implications (advisory only)

- **T05 — Message identity:** durable node identity, per-device sequence and
  stable per-record UUIDs survive retry/regrouping in the POC. Decide final
  identity/idempotency and backend durability separately; the test receiver's
  in-memory set is not proof of durable idempotency.
- **T06 — Offline storage:** the segmented journal demonstrates bounded
  retention, restart recovery and explicit losses on host fixtures. Resolve
  storage sizing, physical format, hardware fault behavior and long-run
  accumulation before adopting it.
- **T07 — Synchronization:** the experiment demonstrates bounded HTTP batches,
  stable-identity retries and record-level partial acknowledgements. Production
  protocol, backoff policy, durable acknowledgement and hybrid scheduling
  remain owner decisions.
- **T09 — Database schema:** no backend or database changes were made. Preserve
  PostgreSQL-only Relational + JSONB; do not infer a row-model change from
  serialization byte counts.

The results justify further review of standard block formats and the custom
format as a size-bound, not a final winner. A selection would trade inspectable
schemas and ecosystem maturity against payload size and parser complexity and
requires explicit Project Owner approval. T05, T06, T07 and T09 remain
unchanged.

## Reproduction and artifacts

From this directory:

```powershell
go test -count=1 ./...
go vet ./...
go run ./cmd/telemetry bench -out results -block-size 256
```

See `results/benchmark_summary.csv` for comparison rows,
`results/benchmark_raw.jsonl` for raw measurements,
`results/manifests/` and `results/environment.json` for checksums/runtime,
`results/block_size_sweep.jsonl` for block sizes,
`results/performance_repeats.jsonl` for repeats, and
`results/network_results.jsonl` for synchronization bytes. The custom layout
is specified in [FORMAT_CUSTOM.md](./FORMAT_CUSTOM.md); protobuf schema and
code-generation instructions are in `proto/telemetry.proto` and `README.md`.
