# Acceptance evidence

## Revised suite v2 — Stage 4 ready for PM review; overall POC incomplete

Stage 1 is accepted at the host-level POC boundary, and revised Stage 2
scenarios SY01–SY06 pass; revised Stage 3 scenarios IN01–IN04 and minimal
schema compatibility also pass. Stage 4 has now consolidated the evidence and
recorded provisional recommendations. This does not complete Issue #13 or
promote any historical S01–S12 status. The suite remains experimental. The
v2 S01–S12 statuses below remain unchanged:

| Scenario | Status | Executed evidence and remaining gap |
|---|---|---|
| S01 | PARTIAL | All 26 historical dataset hashes match for each of six codecs, and the transition fixture reproduces. Additional schema-transition fixtures are missing. |
| S02 | PARTIAL | All 156 matrix cases and 36 cross-codec fixture combinations round-trip; the complete input and schema matrix is not executed. |
| S03 | PARTIAL | Historical 156 prototype segment measurements remain intact. Remediation adds R06 one-day/30-day/90-day/mixed-priority complete-journal accounting and R01 30-day retention. Grouped JSON control and comparable complete-journal accounting for all codecs remain missing; Stage 2 marker size is documented but no full physical benchmark was added. |
| S04 | PARTIAL | Codec performance and resource measurements plus remediation append/recovery/write/sync counters exist. Repeated journal and synchronization distributions are missing. |
| S05 | PARTIAL | Remediation physically exercises repeated byte/segment retention pressure, ledger compaction and restart for R06 and R01 in isolated bounded journals. The full B06 workload under journal retention, endurance and all-codec retention comparisons remain deferred. |
| S06 | PARTIAL | Protected identity, references, sparse high sequences, dual-slot recovery, repeated restart and subprocess termination are tested. Not every protected-state failure boundary or hardware power-loss condition is established. |
| S07 | PARTIAL | Middle-block corruption, incomplete tail, unlocatable header, bounded quarantine rejection and explicit unknown outcomes are tested. Successful quarantine recovery and every codec/schema corruption boundary are not established. |
| S08 | PARTIAL | Re-encoding/regrouping preserves records across 36 codec pairs; Stage 2 SY01–SY06 now exercise integrated HTTP retry, conflict detection, and a representative cross-codec flow. Full historical candidate-pair and workload coverage remains incomplete. |
| S09 | PARTIAL | Stage 2 now persists per-record ACK state, recovers it after restart, and safely reclaims fully acknowledged segments. The full historical interruption matrix across blocks and cleanup boundaries remains incomplete. |
| S10 | PARTIAL | Selected unknown schema, field, dictionary and version cases are tested; the complete compatibility matrix for every candidate is missing. |
| S11 | NOT RUN | The original historical S11 scope was not executed. Revised Stage 3 IN01–IN04 integration evidence is separate and does not retroactively promote S11. |
| S12 | PARTIAL | Historical fixtures and remediation physical evidence are reproducible. The full required v2 methodology and final benchmark remain incomplete. |

Evidence: codec, fixture, frame and block-store tests plus
`results/v2/`. See [FORMAT_V2.md](./FORMAT_V2.md) and [REPORT.md](./REPORT.md)
for measurement boundaries. PASS requires every authoritative Issue #13
assertion, not only prototype checks.

## Revised Stage 4 hypothesis evaluation — READY FOR PM REVIEW

The H01–H06 conclusions, candidate comparison, Phase 6 impact, and technical
recommendation are consolidated in [`FINAL_REPORT.md`](./FINAL_REPORT.md).
The focused Stage 4 experiment compares R01/R02/R03/R06 with equal B01 and
B02 cohorts through the complete `LocalJournal`, including protected-state
and loss-summary overhead. Its raw output and exact execution record are in
`results/v2/stage4/targeted-journal-comparison.json` and
`results/v2/stage4/execution.txt`. Historical S01–S12 statuses above remain
unchanged; no production format is selected.

## Revised Stage 3 minimal closed-loop integration — PASS; ready for PM review

These are the approved IN01–IN04 integration scenarios and minimal schema
check. The test-only adapter is in
`experiments/closed-loop-simulation-poc/stage3_integration_test.go`; it reuses
the existing simulation, policy, safety guard, actuator, water-balance model,
`LocalJournal`, and Stage 2 HTTP synchronizer. No simulation or journal
production code was changed. The sink records 480 normalized soil-water
observations and an actual delivered-irrigation observation in the P2 lane
when watering occurs. Sequential synchronization is bounded to 64 records
and attempted every 120 logical steps. Failures are reported through the
simulation's existing telemetry-fault path while later control steps continue.

The four scenarios share the checked-in deterministic closed-loop baseline:
120 logical hours, 480 steps at 15 minutes, same configuration, initial state,
environmental forcing, policy, and logical timestamps. Each step's control
record and the control summary are compared exactly with
`experiments/closed-loop-simulation-poc/results/closed-loop.json`, excluding
only telemetry status/fault counts. All four scenarios produce one watering
event, 1.2 L actual delivery, zero safety rejections in the regular policy
run, zero balance residual, and final VWC `0.37000000000000854`.

Command (run from `experiments/closed-loop-simulation-poc`):
`go test -count=1 -run '^TestStage3(IN0[1-4].*|MinimalSchemaCompatibility)$' -v .`

| ID / status | Test name | Executed assertions and result |
|---|---|---|
| **IN01 — PASS** | `TestStage3IN01NormalOperation` | The existing five-day control trajectory matches baseline. 481 records (480 soil-water observations and one irrigation-depth event) are transmitted in eight bounded grouped-JSON HTTP requests, reconstructed with original identity/content, acknowledged, and reclaimed. |
| **IN02 — PASS** | `TestStage3IN02BackendOffline` | The real HTTP endpoint is unavailable during four scheduled synchronization attempts (steps 119, 239, 359, 479). All 480 control steps complete and match baseline, including watering and environmental feedback. All 481 records remain locally retained within configured bounds: 169,017 / 67,108,864 logical bytes. |
| **IN03 — PASS** | `TestStage3IN03StorageFailure` | The real journal's constrained capacity rejects 475 records; each storage rejection is observable, the loss accounting reports 475 rejected and five retained, and the normal 480-step watering trajectory remains identical to baseline. A further 8-step dry probe under continuing journal failure issues overlong commands; all eight are safety-rejected and no actuator execution occurs. |
| **IN04 — PASS** | `TestStage3IN04Reconnect` | Attempts fail at steps 119 and 239. Connectivity returns before step 359; the resumed Stage 2 synchronizer transmits and acknowledges all 481 retained records in eight successful batch requests. Captured records match locally appended identities/content, acknowledged segments are reclaimed, and control remains baseline-identical. |
| **Schema compatibility — PASS** | `TestStage3MinimalSchemaCompatibility` | A retained packed-columnar record reopens and decodes with identity and observation unchanged. Valid grouped-JSON content labelled schema version 999 receives HTTP 415, creates no receiver ingestion, and leaves local data unchanged. Existing Stage 1 codec rejection tests cover unsupported stored schema decoding; no migration is claimed. |

Exact output and all regression commands/results are recorded in
`results/v2/stage3/execution.txt`; machine-readable outcomes are in
`results/v2/stage3/summary.json`. Synchronization is sequential and uses
logical simulation time only. This evidence does not establish real-time
embedded scheduling, concurrent control/network operation, hardware
power-loss durability, or a production backend. These revised Stage 3 results
do not change any historical S01–S12 status (including S11 NOT RUN), complete
Issue #13, or authorize Stage 4.

## Revised Stage 2 minimal synchronization — PASS; accepted for the Stage 3 cycle

These six scenarios are the authoritative acceptance scope for the authorized
Stage 2 cycle. Tests use the actual `LocalJournal`, local HTTP requests, the
test-only in-memory receiver, R06 packed-columnar local storage, and grouped
JSON wire encoding. The named command passed:
`go test -count=1 -run '^TestSyncLocalJournalSY0[1-6]' -v .`.

| ID / status | Test name | Executed assertions and result |
|---|---|---|
| **SY01 — PASS** | `TestSyncLocalJournalSY01NormalUploadAndCrossCodec` | Upload five records across three metadata groups in three bounded HTTP batches; grouped JSON decoding reconstructs the exact records stored with `PackedColumnarCodec{Delta:true}`. All five are acknowledged and reclaimed. |
| **SY02 — PASS** | `TestSyncLocalJournalSY02OfflineAccumulation` | Close the local test receiver and attempt upload. The request fails, no ACK is persisted, all five records remain available, and logical journal bytes stay within `MaxTotalBytes`. |
| **SY03 — PASS** | `TestSyncLocalJournalSY03Reconnect` | Accumulate four retained records while offline, then reconnect to a real local HTTP receiver. All four are accepted and reclaimed. |
| **SY04 — PASS** | `TestSyncLocalJournalSY04LostAckRetryAndContentConflict` | Receiver processes a three-record request but the first ACK is lost. Retry sends byte-identical payload; the receiver counts only three logical records. A changed record under an existing identity is explicitly returned in `conflicted_sequences` and rejected. |
| **SY05 — PASS** | `TestSyncLocalJournalSY05PartialAcknowledgementReclamation` | Receiver accepts two of three records. The two acknowledged single-record segments are reclaimed; the unacknowledged third identity remains retained and is the only pending retry. A shared-segment subtest keeps the mixed segment intact, skips ACKed records on retry, and reclaims it after the final ACK. |
| **SY06 — PASS** | `TestSyncLocalJournalSY06RestartRecovery` | Inject an interruption after a synced ACK marker and before segment removal. Restart preserves device identity, completes safe reclamation, resumes with the unacknowledged records, and deduplicates their redelivery within the receiver lifetime. |

The ACK marker is 32 bytes (`ACK1`, little-endian uint64 sequence, 16-byte
UUID, CRC-32/IEEE over the preceding 28 bytes). A temporary marker is synced
and renamed before the containing segment can be removed. Marker bytes count
in the journal's logical storage inventory. Reclamation is segment-granular:
segments containing any unacknowledged records remain; already acknowledged
records in such segments are excluded from subsequent uploads. SY05 configures
both one-record-per-segment reclamation and a shared segment to prove
acknowledged reclamation without risking unacknowledged data.

Regression results (exit status 0 for each command):

| Exact command | Directory | Result |
|---|---|---|
| `go test -count=1 ./...` | `experiments/compact-telemetry-poc` | PASS |
| `go vet ./...` | `experiments/compact-telemetry-poc` | PASS |
| `go test -count=1 ./...` | `experiments/closed-loop-simulation-poc` | PASS |
| `go vet ./...` | `experiments/closed-loop-simulation-poc` | PASS |
| `go test -count=1 ./...` | `experiments/container-water-balance-poc` | PASS |
| `go vet ./...` | `experiments/container-water-balance-poc` | PASS |
| `go test -count=1 ./...` | `experiments/virtual-device-poc` | PASS |
| `go vet ./...` | `experiments/virtual-device-poc` | PASS |

Exact reproducible output is preserved in
`results/v2/stage2/execution.txt`; the concise machine-readable result is
`results/v2/stage2/summary.json`. Python and protobuf interoperability
regressions were not run because their code/contracts were not affected.
Limitations: the receiver is in-memory and deduplicates only for its lifetime;
Windows directory synchronization is a no-op; these host tests do not prove
hardware power-loss durability. Production HTTP/authentication/TLS,
PostgreSQL, production scheduling, and Stage 3 were outside the Stage 2
assignment; revised Stage 3 evidence is reported separately above. Stage 4
was deferred at the Stage 2 boundary and is now documented in
[`FINAL_REPORT.md`](./FINAL_REPORT.md).

## Stage 1 remediation and targeted completion — J01–J16

The entries below report the named test/workload, its setup or fault, the
assertions actually run, and the remaining boundary. PASS is limited to the
listed Stage 1 scenario; it is not an authoritative S01–S12 or Issue #13 pass.
Commands run from `experiments/compact-telemetry-poc` unless stated otherwise.

| ID / status | Test name(s) | Preconditions, workload/fault, assertions and actual result | Evidence and limitations |
|---|---|---|---|
| **J01 — PASS** | `TestLocalJournalIdentityProtectedStateAndCodecRestart`; `TestLocalJournalRejectsCorruptProtectedIdentityState`; `TestLocalJournalFailsClosedWhenNewestSequenceBoundaryIsUnreadable`; `TestLocalJournalRecoversFromCorruptOlderProtectedSlot`; `TestLocalJournalProtectedStateValidationClosure`; `TestLocalJournalProtectedReferenceUpdateRecovery` | Exercise missing state in an initialized directory, unexpected empty file, both invalid slots, corrupt newest/older slots, conflicting identities, generation gap, zero sequence watermark, and interrupted policy/configuration reference writes. Assert fail-closed recovery where identity/boundary is ambiguous, no identity regeneration, coherent references after restart, and sequence continuity after recoverable older-slot corruption. | `local_journal_validation_closure_test.go`, `local_journal_test.go`, `local_journal_remediation_test.go`. Windows host tests do not establish hardware power-loss durability. |
| **J02 — PASS** | `TestLocalJournalRecoversHighSequenceWatermark`; `TestLocalJournalRecoversSparseHighWatermarkAcrossRestarts`; `TestLocalJournalRecoveryAllocationDoesNotScaleWithSequenceWatermark` | Use controlled high-watermark fixtures above the former 1 MiB bitmap limit, sparse retained sequences and explicit historical range evidence; restart twice and continue allocation. Assert exact next sequence, no reuse, one unknown-range accounting event and bounded recovery allocation relative to low watermark. | `local_journal_remediation_test.go`. Accelerated logical sequence fixtures are not multi-year physical accumulation. |
| **J03 — PASS** | `TestLocalJournalRecoversSequenceAfterAbruptProcessExit`; `TestLocalJournalCrashBoundaryHarness` (`allocation`, `block-write`); `TestLocalJournalAbruptTerminationAfterBlockSync`; `TestLocalJournalProtectedStorageFaultMatrix`; `TestLocalJournalProtectedReferenceUpdateRecovery`; `TestLocalJournalRecoveryStatePersistenceFailureIsIdempotent` | Exercise buffered allocation termination, allocation sync before return, pre-block-sync process death, post-sync/pre-protected completion, partial/full protected-state write and sync-boundary failures, interrupted references, and recovery-state persistence failure. Assert persistent identity, no sequence reuse, no false durability, one known outcome, and repeated-restart stability. | WP1, WP3, and complete targeted journal commands passed. Evidence and platform limitations: `results/v2/stage1/targeted-completion/`. Process termination is not hardware power-loss testing. |
| **J04 — PASS** | `TestLocalJournalIdentityProtectedStateAndCodecRestart`; `TestLocalJournalDoesNotConfirmBlockBeforeSynchronization`; `TestLocalJournalDoesNotConfirmBeforeProtectedCommitAfterBlockSync` | Append, flush and restart with each R01–R06 codec; inject an error between block write and sync and after block sync but before protected completion. Verify record identity and observations survive normal recovery and unconfirmed states are not reported durable. | `local_journal_test.go`, `local_journal_remediation_test.go`. Durability is limited to host OS sync semantics. |
| **J05 — PASS** | `TestLocalJournalTelemetryStorageFaultMatrix`; `TestLocalJournalSegmentCreationStorageFailureRecovers`; `TestLocalJournalSegmentRotationCreationFailure`; `TestLocalJournalProtectedStorageFaultMatrix`; `TestLocalJournalLossLedgerStorageFaultMatrix`; `TestLocalJournalRetentionPersistenceFaultMatrix`; `TestLocalJournalRecoveryStatePersistenceFailureIsIdempotent`; `TestLocalJournalRecoversAfterTemporaryStorageIsRestored`; `TestLocalJournalRejectsLowerPriorityWhenOnlyHigherPriorityDataExists`; `TestLocalJournalEnforcesSegmentCountWithoutOverEviction`; `TestLocalJournalRejectsSimultaneousByteAndSegmentPressure`; `TestLocalJournalRejectsLossWriteBeyondTransientBudget`; `TestLocalJournalRejectsRecoveryWithOverBudgetTemporaryFiles` | Exercise partial telemetry/protected/ledger writes, injected sync-boundary failures, first-segment and rotation creation failures, summary compaction interruption, temporary/transient budget rejection, and recovery when space is restored. Assert no false durability, stable identity, no reuse, explicit loss, and configured logical budget compliance. | WP1 and complete targeted journal commands passed. ENOSPC-equivalent failures are deterministic injections; the shared disk was not exhausted. Existing physical retention evidence remains preserved; opt-in physical tests were not rerun. |
| **J06 — PASS** | `TestLocalJournalPhysicalRetentionRemediationEvidence`; `TestLocalJournalRejectsLowerPriorityWhenOnlyHigherPriorityDataExists`; `TestLocalJournalRetentionCannotEvictProtectedState` | Mix retention priorities and fill under configured pressure. Assert deterministic eligible eviction, rejection when only equal/higher-priority data can be removed, and retained P1 identity. | Physical JSON and journal tests. Physical mixed-priority workload is R06; no hardware priority scheduler is involved. |
| **J07 — PASS** | `TestLocalJournalRetentionCannotEvictProtectedState` | Persist protected identity and policy/configuration references, force P4 eviction for an incoming P1 record, restart and allocate again. Assert references and UUID unchanged and sequence monotonic. | `local_journal_remediation_test.go`. Protected-state recovery failure cases are separately listed under J01/J03. |
| **J08 — PASS** | `TestLocalJournalLossLedgerContinuesPastOriginalBound`; `TestLocalJournalRecoversInterruptedLossCompaction`; `TestLocalJournalDoesNotCompactUnresolvedRetentionIntent`; `TestLocalJournalLossLedgerWriteFaultsRetainOneKnownOutcome`; `TestLocalJournalDoesNotDuplicateInterruptedRejectionLoss` | Record 100 events with a 2 KiB detail limit; interrupt each summary/ledger epoch boundary; verify exact aggregate count after restart, bounded ledger, safe retries, and refusal to compact an unresolved intent. Inject ledger write/sync faults and verify single known outcome. | `local_journal_remediation_test.go`, `local_journal_test.go`; physical compaction counts in JSON. Exact old UUID lists are bounded and unavailable after compaction; no-safe-compaction fails closed. |
| **J09 — PASS** | `TestLocalJournalRetentionPersistenceFaultMatrix`; `TestLocalJournalCrashBoundaryHarness` (`retention-intent`, `retention-remove`); `TestLocalJournalRetentionRemovalFaultRecovery`; `TestLocalJournalRecoversInterruptedRetentionAfterDurableIncomingBlock`; `TestLocalJournalRecoversInterruptedLossCompaction`; `TestLocalJournalDoesNotCompactUnresolvedRetentionIntent` | Inject faults before/during intent and completion writes, before removal, after removal, at the simulated directory-sync seam, and terminate real child processes after persisted intent and after removal. Reopen repeatedly and verify retained P1 UUID, exact 40-record eviction accounting, intent preservation, budgets, and no duplicate completion. | WP1/WP3 and targeted journal commands passed. The directory-sync fault is simulated and Windows directory sync is a no-op. Process termination is not hardware power-loss evidence. |
| **J10 — PASS** | `TestLocalJournalRecoversValidBlocksAfterIncompleteFinalFrame` | Truncate the final frame after two complete frames; reopen and assert both complete records recover and the incomplete outcome is explicitly unknown. | `local_journal_test.go`. Only the final-frame truncation boundary is covered. |
| **J11 — PASS** | `TestLocalJournalIsolatesCorruptMiddleBlock` | Corrupt a middle payload while preserving frame lengths; reopen and assert the intact earlier and later records recover and corruption is reported as an indeterminate loss. | `local_journal_test.go`. A payload CRC detects accidental corruption; CRC is not authentication. |
| **J12 — PASS** | `TestLocalJournalCorruptionMatrix` (11 cases); `TestLocalJournalEnforcesQuarantineBudgetBeforeRename`; `TestLocalJournalQuarantinesMalformedSegmentAndContinues`; `TestLocalJournalIsolatesCorruptMiddleBlock`; `TestLocalJournalRecoversValidBlocksAfterIncompleteFinalFrame`; `TestLocalJournalTruncatesUnlocatableCorruptFrameHeader` | Cover malformed segment name, invalid frame magic/length, truncated header/payload, payload and checksum corruption, unsupported codec with valid checksum, invalid schema reference and version with valid checksum, quarantine limit, and restart with quarantine. Assert exact unaffected UUIDs, indeterminate loss without invented identities/counts, quarantine/total budgets, protected state, idempotent loss, and continued append/flush. | WP2 and complete targeted journal commands passed; all 11 matrix cases passed. Quarantine capacity and continued operation tests also passed. |
| **J13 — PASS** | `TestLocalJournalProtectedStorageFaultMatrix`; `TestLocalJournalTelemetryStorageFaultMatrix`; `TestLocalJournalSegmentRotationCreationFailure`; `TestLocalJournalLossLedgerStorageFaultMatrix`; `TestLocalJournalRetentionPersistenceFaultMatrix`; `TestLocalJournalRecoveryStatePersistenceFailureIsIdempotent`; `TestLocalJournalDoesNotConfirmBlockBeforeSynchronization`; `TestLocalJournalDoesNotConfirmBeforeProtectedCommitAfterBlockSync` | Exercise protected allocation/write/sync boundaries; partial block and ledger writes; block, ledger, summary, and retention sync boundaries; segment creation/rotation; loss-summary interruption; and completion persistence. Verify failed operations are surfaced, durability states are not overstated, retained IDs/accounting remain stable, and repeated recovery is idempotent. | WP1/WP3 and complete targeted journal commands passed. Sync and ENOSPC-equivalent failures are deterministic injected boundary faults, not hardware/filesystem failures. |
| **J14 — PASS** | `TestLocalJournalCrashBoundaryHarness` (`block-write`, `retention-intent`, `retention-remove`, `loss-compaction`); `TestLocalJournalAbruptTerminationAfterBlockSync`; `TestLocalJournalRecoversSequenceAfterAbruptProcessExit` | Execute all six required termination boundaries: preserve and rerun the existing abrupt child after buffered allocation; use the bounded parent/child barrier harness for pre-sync block write, post-sync/pre-protected completion, retention intent/removal, and ledger compaction. The harness also covers post-protected-state sync before append returns. Reopen the same isolated journal twice and assert surviving data, persistent device UUID, monotonic sequences, stable retained UUIDs, loss/intent idempotence, and safe continued operation. | WP3 and complete targeted journal commands passed. The standalone worker skips outside its parent harness. Process termination is not hardware power-loss testing. |
| **J15 — PASS** | `TestLocalJournalRecoveryAllocationDoesNotScaleWithSequenceWatermark`; `TestLocalJournalRecoversSparseHighWatermarkAcrossRestarts`; `TestLocalJournalPhysicalRetentionRemediationEvidence` | Compare recovery allocations at low and >8-million sequence watermarks; retain sparse high sequences across repeated restarts; physically run through 129,600 generated observations and 36 ledger compactions. Assert bounded configured files, transient bytes, recovery allocations and continued sequence allocation. | `local_journal_remediation_test.go` and physical JSON. Sampled heap is not a hard process-memory bound; accelerated sequence fixtures are not physical lifetime testing. |
| **J16 — PASS** | `TestLocalJournalIdentityProtectedStateAndCodecRestart` | Run equivalent append/flush/restart and identity assertions with R01–R06. | `local_journal_test.go`. This is representative codec-independent journal coverage, not the complete benchmark matrix or Stage 2 synchronization. |

#### Remediation reproduction and regression commands

Run from the POC directory:

```powershell
go test -count=1 -run '^TestLocalJournal' -v .
go test -race -count=1 -run '^TestLocalJournal' .
go test -count=1 ./...
go vet ./...
```

Physical retention reproduction (output must not already exist):

```powershell
$env:TELEMETRY_V2_STAGE1_REMEDIATION_EVIDENCE='results\v2\stage1\remediation\physical-retention.json'
go test -count=1 -run '^TestLocalJournalPhysicalRetentionRemediationEvidence$' -v -timeout 15m .
Remove-Item Env:\TELEMETRY_V2_STAGE1_REMEDIATION_EVIDENCE
```

The exact run results and environment are recorded in
`results/v2/stage1/targeted-completion/execution.txt` and
`results/v2/stage1/targeted-completion/summary.json`; the assertion-level map
is `results/v2/stage1/targeted-completion/coverage-matrix.md`. All J01–J16
scenarios pass at the Stage 1 host-validation level. This does not promote
authoritative S01–S12 or complete Issue #13. This historical Stage 1 closeout
recorded Stages 2–4 as deferred at that time; revised Stage 2 and Stage 3
evidence is now recorded above, and Stage 4 is documented in
[`FINAL_REPORT.md`](./FINAL_REPORT.md). Other historical S01–S12 criteria
remain in their recorded statuses; the overall POC remains incomplete.

## Historical suite v1

## Status

**BLOCKED — acceptance evidence is incomplete.** S03 has measured encoded
bytes but journal-storage figures for most cases are estimates. S05 does not
physically exercise the largest simulated journal workload. S10 does not yet
demonstrate the complete schema-evolution matrix for every candidate. These
limitations are not inferred passes; see each scenario below.

## Reproduction and evidence inventory

Run from this directory with Go 1.22 or later:

```powershell
go test -count=1 ./...
go vet ./...
go run ./cmd/telemetry bench -out results -block-size 256
```

The benchmark warms each of seven forms on a one-hour, one-minute regular
dataset, then measures all 13 duration/interval cases with regular and
irregular timestamps. Performance repeats use B02 (30 days) with three
iterations per variant and form. Expected checked-in outputs are 26 manifests,
182 full-matrix rows, 24 block-sweep rows, 42 repeated performance samples,
and 7 HTTP format rows. `environment.json` and `manifests/*.json` contain
dataset checksums and runtime metadata.

For S01–S10, the level is Go unit/integration testing using synthetic canonical
records; S11 also runs the adjacent closed-loop integration test. Evidence is
the named tests in `codec_test.go`, `journal_test.go`, `sync_test.go`,
`evidence_test.go`, and
`../closed-loop-simulation-poc/compact_telemetry_integration_test.go`, plus the
machine-readable files under `results/`. The general test precondition is a
valid seeded dataset using the five documented metrics, all quality states,
regular/irregular timestamps, and persistent logical record identity.

## Scenario results

| ID / status | Preconditions, procedure, assertions, evidence | Dependencies and limitations |
|---|---|---|
| **S01 — PASS** | Seed `20261207`; generate each of 26 case/variant combinations, then stream it through all seven forms. Require identical canonical checksums and ordering. Evidence: `TestDeterministicDatasetAndQualityStates` in `codec_test.go`, all `results/manifests/*.json`, `results/environment.json`, `results/benchmark_raw.jsonl`. | Go unit + benchmark; WP02–WP06. Deterministic synthetic data only. |
| **S02 — PASS** | Encode/decode the same records and blocks and require logical equality, including zero vs null, provenance, timestamps, quality, and schema fields. Evidence: `codec_test.go`; all 182 rows report `round_trip_equivalent=true`. | Go unit tests; WP03–WP06. Lossy encoding is not evaluated. |
| **S03 — PARTIAL** | Measure uncompressed record and block forms with 256-record primary blocks; report payload, framing, journal estimate, per-observation bytes and JSON-relative reductions. Physically measure the one-day and 30-day JSON journal cases. Evidence: `results/benchmark_summary.csv`, `results/benchmark_raw.jsonl`, `results/block_size_sweep.jsonl`, journal evidence files. | Go benchmark + filesystem integration; WP03–WP07/WP10. The full-matrix journal numbers are calculated content bytes rather than actual filesystem allocation for every case; the journal format is shared, not candidate-specific. Compression is excluded. |
| **S04 — PASS** | Warm each form once; perform three measured runs for each regular/irregular B02 dataset. Record encode/decode throughput, aggregate allocations, sampled heap allocation/GC live heap, wall and process CPU time. Evidence: `results/performance_repeats.jsonl`, `results/resource_evidence.json`, `TestRepresentativeResourceEvidence`. | Go benchmark; WP03–WP06/WP10. Sampling captures observed maxima, not an exact continuous peak; GC live size is from the last completed collection. Windows CPU accounting is coarse and includes measurement overhead. No ESP32 claim. See `REPORT.md` for ranges and boundaries. |
| **S05 — PARTIAL** | Generate all matrix cases. Physically write 7,200 one-day records, exercise priority retention and loss reporting, and write/recover 43,200 30-day records with explicit file/capacity caps. Evidence: `TestPhysicalOfflineJournalEvidence`, `TestMonthOfflineJournalEvidence`, `results/journal_evidence.json`, `results/journal_month_evidence.json`. | Benchmark + filesystem integration; WP02/WP07. B06 would require 2,628,000 segment files and was not physically attempted in this shared environment; maximum-scale accumulation, capacity behavior and endurance remain unverified. |
| **S06 — PASS** | Enqueue records, restart the journal, and verify device identity, monotonic sequence, retained entries and acknowledgements; inject torn/corrupt segments and verify safe recovery without identity reuse. Evidence: `journal_test.go`. | Go fault-injection tests; WP07. Host filesystem tests do not establish power-loss or flash guarantees. |
| **S07 — PASS** | Corrupt a framed segment/block and decode unsupported/corrupt candidates; verify integrity errors, isolation of later segments and explicit loss reporting. Evidence: `journal_test.go`, `codec_test.go`. | Go unit/fault-injection tests; WP03–WP08. Recovery granularity follows one-record journal segments. |
| **S08 — PASS** | Send duplicate, retried and out-of-order records; verify stable record IDs and one logical acceptance per ID. Evidence: `sync_test.go`, `results/network_results.jsonl`. | HTTP integration; WP08–WP09. Receiver deduplication is in-memory and expires on receiver restart; it is not a backend idempotency proof. |
| **S09 — PASS** | Inject lost/partial acknowledgements; verify only acknowledged records are removed and retries preserve IDs/payload. Evidence: `sync_test.go`, journal tests, `results/network_results.jsonl`. | HTTP/journal integration; WP07–WP09. At-least-once applies to retained retryable records; no durable remote receiver is included. |
| **S10 — PARTIAL** | Exercise selected unknown fields/metrics, schema and dictionary changes, unsupported versions, malformed and oversized data; generated protobuf record/block types interoperate with the existing wire codec. The unknown custom dictionary test recalculates CRC and checks the dictionary-specific rejection. Evidence: `codec_test.go`, `sync_test.go`, `proto/conformance_test.go`. | Go unit + HTTP integration; WP03–WP09. Added/removed metrics and fields, metadata changes, and forward/backward compatibility are not exhaustively tested for every candidate. The test receiver is in-memory and not production hardened. |
| **S11 — PASS** | Run real closed-loop policy/safety/actuator execution while injecting capacity/write failure, corruption, offline HTTP, timeout and bounded retries. Require control execution despite telemetry faults. Evidence: `../closed-loop-simulation-poc/compact_telemetry_integration_test.go`. | Closed-loop integration; WP07–WP09. This proves simulation isolation, not physical hardware behavior. |
| **S12 — PASS** | Reuse the fixed seed/config; compare generated checksums and round-trip outputs, then preserve raw measurements and environment metadata. Timing samples are repeated, not expected to be byte-identical. Evidence: `TestDeterministicDatasetAndQualityStates` and `TestBenchmarkMeasurementsAreFiniteAndRoundTrip` in `codec_test.go`, manifests, `environment.json`, raw benchmark files. | Go tests + benchmark; WP02–WP11. The entire full-matrix command was run once; generator determinism and all candidate checksum equivalence are tested. |

## Regression commands

| Command | Result |
|---|---|
| `go test -count=1 ./...` from `experiments/compact-telemetry-poc` | PASS |
| `go vet ./...` from `experiments/compact-telemetry-poc` | PASS |
| `go test -count=1 ./...` from `experiments/closed-loop-simulation-poc` | PASS |
| `go vet ./...` from `experiments/closed-loop-simulation-poc` | PASS |
| `go test -count=1 ./...` from `experiments/container-water-balance-poc` | PASS |
| `go vet ./...` from `experiments/container-water-balance-poc` | PASS |
| `go test -count=1 ./...` from `experiments/virtual-device-poc` | PASS |
| `go vet ./...` from `experiments/virtual-device-poc` | PASS |
| `$env:TELEMETRY_RESOURCE_EVIDENCE='results\resource_evidence.json'; go test -count=1 -run '^TestRepresentativeResourceEvidence$' -v -timeout 20m .` from the POC directory | PASS — 42 resource measurements. |
| `$env:TELEMETRY_JOURNAL_EVIDENCE='results\journal_evidence.json'; go test -count=1 -run '^TestPhysicalOfflineJournalEvidence$' -v -timeout 30m .` from the POC directory | PASS — 7,200 original records, then capacity-pressure checks. |
| `$env:TELEMETRY_MONTH_JOURNAL_EVIDENCE='results\journal_month_evidence.json'; go test -count=1 -run '^TestMonthOfflineJournalEvidence$' -v -timeout 30m .` from the POC directory | PASS — 43,200 records, recovery, identity and next-sequence checks. |
| `python -B -S -m unittest -v test_adapter` from `experiments/virtual-sensor-adapter-poc` | NOT RUN with system `python`: Windows reported “Python was not found” (exit 9009). |
| `<isolated-python.exe> -B -S -c "import sys,unittest; sys.path.insert(0,'.'); unittest.main(module='test_adapter', verbosity=2)"` from `experiments/virtual-sensor-adapter-poc` | PASS — 10 tests using isolated Python 3.12.8 embeddable distribution. The explicit `sys.path` insertion compensates for that distribution's isolated path configuration; test code and assertions are unchanged. |
| `powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\proto\verify.ps1 -Protoc <protoc.exe> -Plugin <protoc-gen-go.exe>` from the POC directory | PASS — protoc 29.3 and protoc-gen-go 1.36.6; generated record and block types exchanged data with the existing codec in both directions. |

The isolated Python interpreter and protobuf tooling were downloaded to
session-owned storage, not installed into the project or system environment.
For the recorded run, `<isolated-python.exe>` was
`C:\Users\PC\.copilot\session-state\e4728ccd-aa5a-4f9d-b3b6-fef1dfc16acf\files\python312\python.exe`.
The original unmodified Python 3.12.8 Windows embeddable ZIP had SHA-256
`8d3f33be9eb810f23c102f08475af2854e50484b8e4e06275e937be61ce3d2fb`.
The protobuf executables were in the same session's `files\protobuf29\bin`
directory; `proto\verify.ps1` verifies both versions before use.

## Deferred checks

- No device, flash, power-loss, physical network, production backend, or
  PostgreSQL persistence test was performed.
