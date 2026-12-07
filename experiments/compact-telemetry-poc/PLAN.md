# Compact telemetry POC plan and execution record

## Suite v2 progress and remaining work

The six revised candidate codecs share a versioned metric dictionary; their
focused round trips, schema rejections and a 36-combination re-encoding fixture
are tested. The block store now supports a Stage 1 journal foundation with
persistent device/sequence state, protected references, isolated priority
lanes, a bounded loss ledger, retention intents and recovery reconciliation.
The implementation remains experimental and Stage 1 evidence is incomplete.

Stage 1 focused tests cover restart identity and retained IDs across R01–R06,
an abruptly terminated buffered allocation, and recovery after an interrupted
retention operation. Remaining Stage 1 work includes the full corruption and
fault matrix, capacity-pressure physical evidence, bounded-memory measurements
across journal sizes, and regression suites outside this module. Targeted
R06 physical runs now cover B01, B02 and 90 days. WP08 remains
unintegrated with the block store, and WP09–WP11 remain incomplete. The
historical physical runner measures prototype segment files, not a complete
journal including synchronization acknowledgements or schema lifecycle costs.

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

The node state file is atomically replaced and file-synced before an allocated
sequence can be enqueued. A failed enqueue may therefore leave a detectable
sequence gap but cannot reuse an allocated sequence. Each telemetry entry is
written to its own segment with a length, CRC-32, payload, and file sync. A
partial or corrupt segment is isolated and reported; later segments are still
recoverable. Retention chooses lower priority first, then oldest sequence.
Device identity and sequence state live outside the evictable journal.

Receiver acceptance is in-memory. The node only persists an acknowledgement
marker after receiving an explicit record-level acknowledgement; cleanup follows
the marker write. Lost acknowledgements lead to safe retries using unchanged
record identities. Re-encoding or regrouping does not alter record identity.

## Deferred and bounded validation

The full codec workload matrix is executed by the benchmark command. Journal
fault tests exercise bounded capacity, priority eviction, restart, torn/corrupt
segments, identity persistence, and acknowledgement cleanup. Opt-in physical
filesystem tests are limited to the explicit one-day and month-long record
counts in `evidence_test.go`; the millions-of-files B06 case is not physically
written. The POC makes no claim of filesystem endurance or physical-device
capacity. See `ACCEPTANCE.md` for scenario-by-scenario execution status.
