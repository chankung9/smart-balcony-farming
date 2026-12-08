# Compact telemetry storage and synchronization POC

## Revised suite v2: Stage 4 ready for PM review

Stages 1–3 are accepted at the host-level POC boundary. Stage 4 consolidates
the evidence and gives a provisional next-prototype recommendation; it does
not complete Issue #13, finalize a production format, or authorize Phase 6.
Historical S01–S12 statuses and artifacts remain unchanged.

See [FINAL_REPORT.md](./FINAL_REPORT.md) for H01–H06 conclusions, all-candidate
comparison, the targeted equal-cohort journal evidence, Phase 6 implications,
and limitations. Machine-readable Stage 4 conclusions and execution details
are in [results/v2/stage4/](./results/v2/stage4/).

See [FORMAT_V2.md](./FORMAT_V2.md) for format and sync boundaries,
[ACCEPTANCE.md](./ACCEPTANCE.md) for Stage 1–4 and historical S01–S12 status,
and [REPORT.md](./REPORT.md) for results. Stage 2 and Stage 3 evidence is under
[results/v2/](./results/v2/); Stage 1 evidence remains under
[results/v2/stage1/targeted-completion/](./results/v2/stage1/targeted-completion/).

Reproduce the six Stage 2 scenarios from this directory with:

```powershell
go test -count=1 -run '^TestSyncLocalJournalSY0[1-6]' -v .
```

Reproduce the Stage 3 integration and schema checks from
`experiments/closed-loop-simulation-poc` with:

```powershell
go test -count=1 -run '^TestStage3(IN0[1-4].*|MinimalSchemaCompatibility)$' -v .
```

The executed Stage 2 and Stage 3 command results and four-module regressions
remain in their respective `execution.txt` files. Stage 4's targeted command
and compact-module regressions are in `results/v2/stage4/execution.txt`.

Reproduce the targeted Stage 4 complete-journal comparison from this directory
with:

```powershell
$env:TELEMETRY_V2_STAGE4_EVIDENCE='results\v2\stage4\targeted-journal-comparison.json'
go test -count=1 -run '^TestStage4TargetedJournalComparison$' -v .
Remove-Item Env:\TELEMETRY_V2_STAGE4_EVIDENCE
```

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

To reproduce the Stage 1 remediation capacity-pressure suite (R06 one-day,
30-day, 90-day and mixed-priority workloads plus R01 30-day), use an isolated
output path that does not already exist. The test requires 512 MiB free and
uses bounded temporary journals:

```powershell
$env:TELEMETRY_V2_STAGE1_REMEDIATION_EVIDENCE='results\v2\stage1\remediation\physical-retention.json'
go test -count=1 -run '^TestLocalJournalPhysicalRetentionRemediationEvidence$' -v -timeout 15m .
Remove-Item Env:\TELEMETRY_V2_STAGE1_REMEDIATION_EVIDENCE
```

The J01–J16 unit and fault-injection matrix can be reproduced with:

```powershell
go test -count=1 -run '^TestLocalJournal' -v .
go test -race -count=1 -run '^TestLocalJournal' .
```

The physical JSON reports logical-byte peak observations separately from
filesystem allocated bytes. The latter exclude filesystem metadata; neither
measurement establishes hardware power-loss durability or flash endurance.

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
- `local_journal.go`, `block_store.go`, and `loss_summary.go`: Stage 1
  block-based journal foundation, protected identity/sequence state, priority
  lanes, bounded loss-history compaction, resource budgets and recovery. Stage
  1 acceptance remains partial; see `ACCEPTANCE.md`.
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
- Loss-summary compaction preserves exact aggregate counts by loss category
  and priority, but detailed UUID references and sequence ranges are bounded;
  old exact UUID lists are not retained indefinitely. Unresolved retention
  intents prevent compaction and may fail closed if no safe space remains.
- The journal reports logical file bytes and a configured transient ceiling.
  Filesystem allocation and metadata overhead are separate; exact physical
  disk consumption is not guaranteed. Temporary and quarantine budgets are
  included in the logical inventory.
- Per-observation protected-state persistence remains intentionally enabled.
  The measured application-level write amplification is substantial; these
  host measurements do not establish flash-wear suitability.
- A segment may contain multiple independently framed blocks. Reclamation
  deletes a segment only when every record in it is acknowledged; acknowledged
  records sharing a segment with unacknowledged records remain physically
  present but are not retransmitted. SY05 checks both one-record segments for
  actual partial reclamation and a shared segment that remains until all its
  records are acknowledged.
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
