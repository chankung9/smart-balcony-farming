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
hardware power-loss safety or flash endurance. Durable synchronization, schema
lifecycle, and final benchmark stages remain deferred.

See [FORMAT_V2.md](./FORMAT_V2.md) for the formats and sync boundaries and
[ACCEPTANCE.md](./ACCEPTANCE.md) for revised scenario status. Suite v1
implementation and artifacts below are historical controls.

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
result. Receiver acceptance remains in-memory. Durable synchronization
acknowledgements, retry integration, and acknowledgement-driven cleanup are
deferred.

## Deferred and bounded validation

The full codec workload matrix is executed by the benchmark command. Journal
fault tests exercise bounded capacity, priority eviction, restart, torn/corrupt
segments, identity persistence, and acknowledgement cleanup. Opt-in physical
filesystem tests are limited to the explicit one-day and month-long record
counts in `evidence_test.go`; the millions-of-files B06 case is not physically
written. The POC makes no claim of filesystem endurance or physical-device
capacity. See `ACCEPTANCE.md` for scenario-by-scenario execution status.
