# Compact telemetry storage and synchronization POC

## Suite v2: incomplete block-store prototype

The revised experiment is **BLOCKED**, not ready for PM review. R01–R06
codecs and preliminary physical measurements are available. A Stage 1
experimental journal now adds persistent device/sequence state, protected
references, priority-isolated block lanes, a bounded loss ledger and
interrupted-retention recovery. Its physical, corruption, resource and
regression evidence is incomplete; acknowledgement/retry integration and
schema lifecycle remain deferred. The prototype must not replace the existing
journal in an autonomous node.
See [FORMAT_V2.md](./FORMAT_V2.md), [REPORT.md](./REPORT.md) and
[ACCEPTANCE.md](./ACCEPTANCE.md) for exact boundaries and remaining work.

To run the bounded Stage 1 R06 physical journal workloads (B01, B02 and a
90-day extension), verify at least 10 GiB of free space first. The test also
enforces a 512 MiB working allowance, 256 MiB sampled-heap soft target,
10-minute per-dataset limit, and configured journal/file limits:

```powershell
$env:GOMAXPROCS='2'
$env:GOMEMLIMIT='192MiB'
$env:TELEMETRY_V2_STAGE1_EVIDENCE='results\v2\stage1\local-journal-physical.json'
go test -count=1 -run '^TestLocalJournalPhysicalStage1Evidence$' -v -timeout 40m .
Remove-Item Env:\TELEMETRY_V2_STAGE1_EVIDENCE
Remove-Item Env:\GOMAXPROCS
Remove-Item Env:\GOMEMLIMIT
```

The test refuses to overwrite an existing evidence file and uses isolated
temporary directories per workload. Heap sampling and `GOMEMLIMIT` are soft
runtime controls, not hard process-memory limits; allocated-file measurement
is available only on Windows and excludes filesystem metadata.

From this directory, the six-codec, one-day physical-store experiment is:

```powershell
$env:TELEMETRY_V2_STORE_EVIDENCE='results\v2\block-store-b01.json'
go test -count=1 -run '^TestBlockStorePhysicalEvidence$' -v -timeout 5m .
Remove-Item Env:\TELEMETRY_V2_STORE_EVIDENCE
```

For either bounded B06 delta-codec run, inspect free space first; the test also
checks the 10 GiB reserve and its configured file, heap and time limits:

```powershell
$env:GOMAXPROCS='2'
$env:GOMEMLIMIT='192MiB'
$env:TELEMETRY_V2_STORE_LARGE_VARIANT='regular'
$env:TELEMETRY_V2_STORE_EVIDENCE='results\v2\block-store-b06-regular.json'
go test -count=1 -run '^TestBlockStorePhysicalEvidence$' -v -timeout 7m .
Remove-Item Env:\TELEMETRY_V2_STORE_LARGE_VARIANT
Remove-Item Env:\TELEMETRY_V2_STORE_EVIDENCE
```

Use `irregular` for the other variant and a distinct output file. B06 runs
require Windows free-space instrumentation; sampled Go heap is not a hard
process-memory limit. Tests use isolated Go-owned temporary directories.

For codec-only resource measurements:

```powershell
$env:GOMAXPROCS='2'
$env:GOMEMLIMIT='192MiB'
$env:TELEMETRY_V2_RESOURCE_EVIDENCE='results\v2\resource-evidence.json'
go test -count=1 -run '^TestV2RepresentativeResourceEvidence$' -v -timeout 10m .
Remove-Item Env:\TELEMETRY_V2_RESOURCE_EVIDENCE
```

The measured workload includes generation, verification, GC and sampling;
codec encode/decode timers are separately reported.

To reproduce the physical prototype matrix sequentially, reserve at least
10 GiB plus the 2 GiB per-candidate stored-byte ceiling. Each run also
checks the reserve periodically; it caps segments at 2,048 and sampled Go heap
at 256 MiB, with a five-minute per-candidate elapsed check:

```powershell
$env:GOMAXPROCS='2'
$env:GOMEMLIMIT='192MiB'
foreach ($manifest in (Get-ChildItem .\results\manifests -Filter '*.json' | Sort-Object Name)) {
    if ((Get-PSDrive C).Free -lt (10GB + 2GB)) { throw 'Insufficient free disk space' }
    $env:TELEMETRY_V2_STORE_DATASET=$manifest.BaseName
    $env:TELEMETRY_V2_STORE_EVIDENCE="results\v2\matrix\$($manifest.BaseName).json"
    go test -count=1 -run '^TestBlockStorePhysicalEvidence$' -timeout 35m .
    if ($LASTEXITCODE -ne 0) { throw "Matrix stopped on $($manifest.BaseName)" }
}
Remove-Item Env:\TELEMETRY_V2_STORE_DATASET
Remove-Item Env:\TELEMETRY_V2_STORE_EVIDENCE
```

The v2 protobuf code was generated using protoc 29.3 and protoc-gen-go 1.36.6:

```powershell
protoc --proto_path=. --go_out=. --go_opt=module=compact-telemetry-poc proto\columnar.proto
go test -count=1 -run '^TestColumnarProtobufGeneratedInteroperability$' -v .
```

The plugin must be on PATH for generation. The original protobuf generation
verification below remains applicable to the v1 schema.

## Historical suite v1

This isolated Go experiment compares lossless telemetry encodings for an
autonomous node that may be offline. It is not a production storage engine,
backend, firmware implementation, or format-selection decision. Local control
and safety remain independent of journal and network failures.

## Reproduce

From this directory with Go 1.22 or later:

```powershell
go test -count=1 ./...
go vet ./...
go run ./cmd/telemetry bench -out results -block-size 256
```

The benchmark command streams all 13 duration/interval cases with both regular
and deterministic irregular timestamps. It writes one manifest per dataset,
raw JSON Lines measurements, a CSV comparison, a block-size sweep, repeated
performance samples, HTTP payload/acknowledgement measurements, and
host/dependency metadata. It does not write generated multi-million-record
datasets or encoded payload dumps.

The generator seed is `20261207`, generator version is `1.0.0`, and every
candidate checks the same canonical SHA-256 stream. Record identity values are
seeded, deterministic UUID-v4-shaped identifiers for reproducible synthetic
data; the journal separately allocates random UUID v4 identities and durable
per-device sequence numbers.

## Layout

- `model.go`, `dataset.go`, and `benchmark.go`: the provider-independent
  observation contract, streaming generator, manifests, and common measurements.
- `json_codec.go`, `cbor_codec.go`, `proto_codec.go`, `custom_codec.go`: the
  independently replaceable encoders/decoders. Grouped JSON, CBOR blocks,
  protobuf blocks, and custom blocks hold shared provenance once per block.
- `proto/telemetry.proto`: versioned Protocol Buffers schema.
- `FORMAT_CUSTOM.md`: byte-level custom-format specification.
- `local_journal.go` and `block_store.go`: Stage 1 bounded, block-based journal
  foundation, protected identity/sequence state, priority lanes, retention
  recovery and a persistent loss ledger. Stage 1 remains incomplete.
- `journal.go`: historical v1 per-record journal; retained for baseline and
  regression comparison, not replaced by the Stage 1 prototype.
- `sync.go`: bounded HTTP receiver, batch codecs, record-level deduplication,
  partial acknowledgements, retry scheduling, and journal acknowledgement.
- `*_test.go`: codec, schema, recovery, corruption, HTTP, identity, retry, and
  partial-ack fault tests.
- `results/`: manifests, benchmark output, summaries, and acceptance evidence.
- The adjacent closed-loop POC's `compact_telemetry_integration_test.go`:
  direct integration proving storage and synchronization faults do not stop the
  existing policy, safety guard, or actuator.

## Comparison boundaries

The primary comparison is lossless and uncompressed. C01 reports JSON Lines
records and grouped JSON blocks. C02 and C03 each report individual records and
shared-metadata blocks. C04 reports versioned packed blocks. Block sizes 64,
256, and 1024 are swept separately; 256 is the primary full-matrix block size.
Encoded payload bytes exclude HTTP headers, TLS, and lower-layer overhead.
Journal content bytes include the JSON journal record and its eight-byte length
and CRC frame plus the small protected state file; filesystem allocation and
directory-entry overhead are excluded. The same JSON physical journal baseline
is reported beside every wire candidate and is not presented as candidate
payload bytes.

The HTTP integration measurements use an in-memory receiver with a 1 MiB body
limit, 16 KiB aggregate header limit, 1024-record batch limit, and 100,000
accepted-record limit. These are bounded experimental settings, not production
capacity targets. Its deduplication and acceptance boundary lasts only for that
receiver process. A successful response means the receiver accepted a logical
record in memory, not that it was durably persisted. The benchmark reports
payload and acknowledgement body bytes; HTTP headers, TLS, and network-layer
bytes are excluded.

## Protocol Buffers generation

The benchmark encodes the documented protobuf wire schema using the pinned
`google.golang.org/protobuf/encoding/protowire` package. The `.proto` file is the
authoritative schema; generated Go types are not required by the harness. To
regenerate types for inspection or downstream use, install `protoc` 29.3 and
the pinned plugin, then run from this directory:

```powershell
go install google.golang.org/protobuf/cmd/protoc-gen-go@v1.36.6
protoc --version
protoc --go_out=. --go_opt=module=compact-telemetry-poc proto/telemetry.proto
```

The expected compiler output is `libprotoc 29.3`. Generation is reproducible
from the checked-in schema and pinned plugin; generated files are intentionally
not committed. `proto\generate.ps1` checks the compiler version and runs these
steps. To generate into a temporary directory and test interoperability with the
existing wire codec, pass the full paths of the pinned tools:

```powershell
powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\proto\verify.ps1 -Protoc <protoc.exe> -Plugin <protoc-gen-go.exe>
```

## Resource and journal evidence

These opt-in Windows tests write their output files only after successful
assertions. The journal tests use Go-owned temporary directories; check free
disk space and file-count limits before running them.

```powershell
$env:TELEMETRY_RESOURCE_EVIDENCE = 'results\resource_evidence.json'
go test -count=1 -run '^TestRepresentativeResourceEvidence$' -v -timeout 20m .
Remove-Item Env:\TELEMETRY_RESOURCE_EVIDENCE
$env:TELEMETRY_JOURNAL_EVIDENCE = 'results\journal_evidence.json'
go test -count=1 -run '^TestPhysicalOfflineJournalEvidence$' -v -timeout 30m .
Remove-Item Env:\TELEMETRY_JOURNAL_EVIDENCE
$env:TELEMETRY_MONTH_JOURNAL_EVIDENCE = 'results\journal_month_evidence.json'
go test -count=1 -run '^TestMonthOfflineJournalEvidence$' -v -timeout 30m .
Remove-Item Env:\TELEMETRY_MONTH_JOURNAL_EVIDENCE
```

See `REPORT.md` for measurement boundaries, resource limits and limitations.

## Known limits

- The journal uses host filesystem file sync and rename behavior. This does not
  establish power-loss safety, flash endurance, or ESP32 hardware durability.
- Each journal segment contains one entry, simplifying independent corruption
  isolation at the cost of filesystem metadata and file-count overhead.
- Receiver deduplication is in-memory and is not durable across restart.
- The receiver is intentionally test-only: no authentication, TLS termination,
  production backend, or PostgreSQL persistence is provided.
- Aggregate allocated bytes, sampled heap allocation, GC-reported live heap,
  Windows process CPU and wall time are separate measurements; sampled maxima
  can miss peaks. Host Go timings are not ESP32 performance.
- Long-run codec inputs are streamed; retained journal stress at the largest
  workload is not a hardware or endurance test.
- A technical recommendation is advisory. T05, T06, T07, and T09 remain owner
  decisions; no production serialization choice is made here.

See [PLAN.md](./PLAN.md), [REPORT.md](./REPORT.md),
[FORMAT_CUSTOM.md](./FORMAT_CUSTOM.md), and [DEPENDENCIES.md](./DEPENDENCIES.md).
