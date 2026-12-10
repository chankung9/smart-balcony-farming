# Stage 5 Integrated Acceptance

## Scope and execution

Stage 5 runs the real Go backend and autonomous virtual node over HTTP against
an isolated PostgreSQL instance started with Docker Compose. The runtime
acceptance uses one node process for exactly 480 ordered 15-minute steps (five
logical days). It changes valid policy revisions during that process, restarts
the backend and PostgreSQL, and creates a bounded backend outage while the node
continues locally and buffers telemetry.

Run from the repository root with Go, Docker Compose, and PowerShell 7
(`pwsh`) available:

```powershell
go test -count=1 ./...
go vet ./...
pwsh -NoProfile -File .\scripts\verify-stage2-3.ps1
```

The assigned-branch workflow
[`stage5-acceptance.yml`](../../.github/workflows/stage5-acceptance.yml) runs
the same Go commands and invokes the integration script with PowerShell 7. The
script creates a unique Compose project and database credentials, applies
migrations explicitly, and removes its containers and volumes on exit. Its
temporary database trigger is dropped after the single transaction-rollback
check.

The node's one-second wall-clock delay only accelerates verification. Model
time advances by 15 minutes per step. The node trace and observations are
synthetic simulation data: requested actions are not physical commands,
`actual_delivered_water_l` is a simulated model outcome, and reported state is
the node's last report. No result confirms that a physical pump ran or water
was delivered. Offline or stale data does not imply that a real actuator is
stopped.

## Scenario-to-evidence map

The runtime script prints each `PASS Sxx` marker only after its corresponding
assertions succeed. The associated GitHub Actions run log is the execution
record; this table maps the checks to those markers and other focused evidence.

| Scenario | Integrated evidence |
|---|---|
| S01 Registration and identity | Registration, device identity lookup, separate device bearer authentication (`PASS S01`). |
| S02 Telemetry ingestion and persistence | 480 distinct logical-step messages and 480 observations in PostgreSQL (`PASS S02`, `PASS S16`). |
| S03 Duplicate handling | Two concurrent real HTTP requests for one new message yield one accepted and one duplicate acknowledgement and one database row (`PASS S03`). |
| S04 Out-of-order observations | Delayed observation is retained without moving the latest observation backward (`PASS S04`). |
| S05 Invalid-message rejection | Mixed valid/invalid batch acknowledges each independently and persists no part of the rejected message (`PASS S05`). |
| S06 Desired/reported convergence | Published policy revisions are activated and final reconciliation matches the node's report (`PASS S06`, `PASS S11`). |
| S07 Invalid-policy retention | Invalid policy is rejected; only four valid immutable revisions appear in history (`PASS S07`). |
| S08 Offline operation | Node logical steps continue while the backend is unavailable (`PASS S08`). |
| S09 Reconnect/backlog synchronization | All 480 node messages are present after reconnect (`PASS S09`). |
| S10 Restart persistence | Backend and PostgreSQL restarts preserve committed telemetry and desired/reported state (`PASS S10`). |
| S11 Dashboard integration | Embedded dashboard is served and its management APIs return PostgreSQL-backed device, observation, event, policy, and reconciliation data (`PASS S11`). |
| S12 Independent safety | Node rejects a valid policy's pump duration that exceeds its local safety limit; rejection is persisted (`PASS S12`). |
| S13 Policy behavior change | At the same continuing node state, the policy change measurably changes requested actuator behavior (`PASS S13`). |
| S14 Environmental feedback | Simulated soil-water observations show both drying and later irrigation feedback (`PASS S14`). |
| S15 Offline continuity | The continuous node process advances and retains local telemetry throughout the bounded outage (`PASS S15`). |
| S16 Traceable integration | Exactly 480 ordered trace entries and 480 unique persisted node messages/observations (`PASS S16`). |

The real-PostgreSQL transaction check temporarily injects an observation insert
failure after the idempotency insert, then verifies that neither row commits
and that the API returns a retryable acknowledgement (`PASS T14`). The Go test
suite also covers local-state restart, partial acknowledgement handling, and
stable message identity.
