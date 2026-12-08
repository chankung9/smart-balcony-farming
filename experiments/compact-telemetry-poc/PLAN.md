# Compact telemetry POC plan and execution record

## Suite v2 progress and remaining work

The six revised candidate codecs share a versioned metric dictionary; their
focused round trips, schema rejections and a 36-combination re-encoding fixture
are tested. Stage 1 remediation replaces lifetime-sized recovery indexing
with bounded reconciliation, compacts detailed loss history into a redundant
aggregate summary, explicitly budgets retained/transient/quarantine/temporary
logical bytes, and measures protected-state write amplification. Targeted
completion closes all J01–J16 scenarios at the host-validation level through
storage-fault, corruption, and process-crash matrices. The journal remains
experimental; this Stage 1 result does not promote authoritative S01–S12 or
complete Issue #13.

The remediation suite exercises high and sparse sequence watermarks, repeated
restart, dual-slot failure, compaction interruption, unresolved retention
intents, protected-state isolation, and injected write/sync faults. Physical
retention evidence covers R06 one-day, 30-day, 90-day and mixed-priority
workloads, plus R01 30-day retention; that historical evidence was not rerun
because journal behavior did not change. Current test evidence and J01–J16
status are recorded in `REPORT.md`, `ACCEPTANCE.md`, and
`results/v2/stage1/targeted-completion/`. The evidence does not establish
hardware power-loss safety or flash endurance. Stage 2 now implements and
passes the revised minimal HTTP synchronization scenarios SY01–SY06; Stage 3
closed-loop integration and schema compatibility also pass their revised
scenarios. Evidence and exact results are under `results/v2/stage2/` and
`results/v2/stage3/`. Stage 4 has now consolidated the evidence and delivered
a provisional prototype recommendation in [`FINAL_REPORT.md`](./FINAL_REPORT.md).
Schema lifecycle and production benchmarking remain deferred; historical
S01–S12 statuses are unchanged.

## Revised Stage 2 — minimal synchronization, accepted for the Stage 3 cycle

The Stage 2 flow reuses `LocalJournal`, stable record identities, the existing
wire codecs, and the test-only in-memory HTTP receiver. It flushes and selects
sequence-ordered unacknowledged records, sends bounded sequential batches,
validates per-record results, and persists each accepted identity in a
versioned CRC-protected acknowledgement marker before reclamation. An entire
segment is removed only after every record in it is acknowledged. A partial
ACK therefore cannot reclaim an unacknowledged record; ACKed records in a
shared segment are skipped on retry and remain on disk until the segment is
fully reclaimable.

| Scenario | Test | Result |
|---|---|---|
| SY01 Normal Upload and cross-codec | `TestSyncLocalJournalSY01NormalUploadAndCrossCodec` | PASS |
| SY02 Offline Accumulation | `TestSyncLocalJournalSY02OfflineAccumulation` | PASS |
| SY03 Reconnect | `TestSyncLocalJournalSY03Reconnect` | PASS |
| SY04 Lost ACK, retry, and content conflict | `TestSyncLocalJournalSY04LostAckRetryAndContentConflict` | PASS |
| SY05 Partial ACK and reclamation | `TestSyncLocalJournalSY05PartialAcknowledgementReclamation` | PASS |
| SY06 Restart recovery | `TestSyncLocalJournalSY06RestartRecovery` | PASS |

The representative pairing is local `PackedColumnarCodec{Delta:true}` with
`grouped-json` network batches. The receiver deduplicates identity/content
within its process lifetime only. See `ACCEPTANCE.md` and the machine-readable
`results/v2/stage2/summary.json` for assertions, regression results, and
limitations. The accepted Stage 2 result neither completes Issue #13 nor
selects a production format.

See [FORMAT_V2.md](./FORMAT_V2.md) for the formats and sync boundaries and
[ACCEPTANCE.md](./ACCEPTANCE.md) for revised scenario status. Suite v1
implementation and artifacts below are historical controls.

## Revised Stage 3 — minimal closed-loop integration, ready for PM review

The adjacent `closed-loop-simulation-poc/stage3_integration_test.go` supplies
the integration boundary without changing the existing simulation, policy,
safety guard, actuator, or water-balance implementation. Its telemetry sink
maps each existing soil-water observation into the accepted observation
contract and records actual delivered irrigation as `irrigation_depth` (`mm`)
in the P2 actuator lane. It uses the R06 local journal and the existing
Stage 2 `SynchronizeLocalJournal` HTTP path with grouped JSON; batches are
bounded to 64 records and synchronization attempts occur sequentially every
120 logical intervals. A failed append or sync is returned through the
simulation's existing telemetry sink, recorded as a telemetry fault, and does
not stop subsequent control steps.

| Scenario | Test | Result |
|---|---|---|
| IN01 Normal Operation | `TestStage3IN01NormalOperation` | PASS; 480 steps match the checked-in closed-loop baseline; one watering event delivers 1.2 L; 481 telemetry records synchronize and are acknowledged. |
| IN02 Backend Offline | `TestStage3IN02BackendOffline` | PASS; four bounded sync failures occur during the run, all 480 control steps still match baseline, and 481 records remain within journal limits. |
| IN03 Storage Failure | `TestStage3IN03StorageFailure` | PASS; actual journal capacity rejects are surfaced, the 480-step watering trajectory remains baseline-identical, and an overlong command is rejected by safety during further storage failures. |
| IN04 Reconnect | `TestStage3IN04Reconnect` | PASS; two offline sync failures are followed by deterministic reconnection; all 481 original identities/content are accepted in eight successful batch requests and reclaimed, with baseline-identical control. |
| Minimal schema compatibility | `TestStage3MinimalSchemaCompatibility` | PASS; a retained packed-columnar record decodes unchanged; the HTTP receiver rejects schema version 999 with 415 and accepts no data. |

This is a sequential logical-time integration demonstration, not a real-time
scheduling guarantee. See `ACCEPTANCE.md` and `REPORT.md`, and reproduce with
the command recorded in `results/v2/stage3/execution.txt`. Detailed retry,
duplicate-ingestion, partial-ACK, and restart semantics continue to rely on
the accepted Stage 2 SY01–SY06 evidence.

## Revised Stage 4 — evaluation complete; ready for PM review

The Stage 4 evaluation reuses the historical C01–C04 results, the 26-variant
R01–R06 physical block-store matrix, accepted Stage 1 J01–J16, Stage 2
SY01–SY06, and Stage 3 IN01–IN04 evidence. A bounded additional comparison
measured equal-cohort complete `LocalJournal` storage for R01, R02, R03, and
R06 on one short and one longer regular workload. No historical matrix or
acceptance suite was rerun.

The recommendation is R06 as a local-storage prototype candidate and R03
CBOR as a binary-wire candidate, with grouped JSON retained as the tested sync
fallback. These remain recommendations, not final production selections or
approved Phase 6 decisions. See [`FINAL_REPORT.md`](./FINAL_REPORT.md) and
`results/v2/stage4/` for the report and reproducible evidence.

## Historical suite v1

## Contract and method

The benchmark treats an identity-bearing `Record` as the logical unit:
UUID-shaped record identity, persistent sequence number, and one normalized
observation. The observation preserves metric, numeric value or null, unit,
timestamp, provider, source type, quality, spatial context, and temporal
resolution. Only the five Issue #13 metrics are generated. Synthetic origin is
explicit in every manifest and the provider/source metadata.

Primary data is lossless and uncompressed. The same deterministic generator,
ordered records, identity, and metadata feed every codec. Individual JSON Lines,
CBOR, and protobuf are compared separately from grouped/shared-metadata JSON,
CBOR, protobuf, and custom blocks. The full matrix uses 256-record blocks;
block-size overhead is also measured at 64 and 1024. Dataset generation,
encoding, decoding, and checksums stream without retaining a full long-duration
dataset in memory.

Machine-readable output separates codec payload bytes, journal content bytes,
header/framing estimates, request counts, payload/ack body bytes, timing, and
aggregate allocations. HTTP headers, TLS, and network-layer costs are excluded.
Host-only measurements are not extrapolated to ESP32 performance.

## Work package record

| WP | Result |
|---|---|
| WP01 | Implemented shared record/metadata contract, validation rules, measurement boundaries, and format/schema versions. |
| WP02 | Implemented seeded streaming generator, quality/value patterns, regular and irregular timestamps, identities, incremental checksum, and manifests. |
| WP03 | Implemented JSON Lines and shared-metadata grouped JSON. |
| WP04 | Implemented individual and block CBOR with pinned canonical encoding. |
| WP05 | Implemented individual and block protobuf wire encoding, versioned schema, and pinned code-generation instructions. |
| WP06 | Implemented versioned custom packed blocks, CRC validation, dictionary, and byte-level specification. |
| WP07 | Implemented bounded CRC-framed journal, protected node/sequence state, recovery, acknowledgement cleanup, priority retention, and data-loss reports. |
| WP08 | Implemented bounded HTTP receiver, all candidate request forms, logical retry schedule, deduplication, and partial acknowledgement handling. |
| WP09 | Added functional and fault-injection tests; closed-loop POC integration exercises telemetry failures against real policy, safety, and actuator execution. |
| WP10 | The reproducible command generates the full benchmark, block sweep, repeated representative performance runs and manifests; the report summarizes those results separately. |
| WP11 | Advisory comparison and owner decision implications are in `REPORT.md`; unresolved coverage and limitations remain explicit. |

## Fault and delivery boundaries

The protected dual-slot state is file-synchronized before an allocated
identity is exposed. A failed enqueue can leave a bounded, explicitly
reconciled allocation outcome; sequence numbers are never reused. Each
telemetry block is framed and synchronized before the caller receives durable
confirmation. Retention chooses lower priority first, then oldest sequence,
and does not evict equal- or higher-priority telemetry to admit an incoming
record. Device identity, sequence state and policy/configuration references
live outside the evictable telemetry lanes.

Loss detail is bounded by the configured ledger limit. Compaction persists
exact lifetime aggregate counts by category and priority in a CRC-protected
dual-slot summary before truncating compacted detail. At most 64 sequence
ranges are retained; old exact UUID lists are unavailable after compaction.
Unresolved retention intents are never compacted and can force a fail-closed
result. Stage 2 synchronization acknowledgement markers are stored separately
from telemetry and included in logical storage accounting. They are persisted
before cleanup; only fully acknowledged segments are reclaimed. Receiver
acceptance and deduplication state remains in-memory and process-lifetime only.

## Deferred and bounded validation

The full codec workload matrix is executed by the benchmark command. Journal
fault tests exercise bounded capacity, priority eviction, restart, torn/corrupt
segments, identity persistence, and acknowledgement-driven cleanup. Opt-in physical
filesystem tests are limited to the explicit one-day and month-long record
counts in `evidence_test.go`; the millions-of-files B06 case is not physically
written. The POC makes no claim of filesystem endurance or physical-device
capacity. See `ACCEPTANCE.md` for scenario-by-scenario execution status.
