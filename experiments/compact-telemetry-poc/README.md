# Compact telemetry storage and synchronization POC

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
- `journal.go`: bounded, CRC-framed, per-record segmented local journal,
  persisted device/sequence state, recovery, priority retention, and data-loss
  events. A segment is one telemetry entry; this deliberately simple host
  experiment is not a production flash journal.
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
