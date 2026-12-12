# Field protocol · draft for grower review

**Status:** Draft for Review | **Approval:** Pending | **Document Type:** Business Planning

Start with one site under manual watering control. A grower retains authority to intervene. Bench-test failure cases away from live plants. Stop equipment trials on leaks, unsafe conditions, plant distress or grower request. Return to the grower's routine and record the incident. This plan grants no autonomous watering approval.

## What counts as evidence

| Claim | Required observation | Limit |
|---|---|---|
| Command issued | Timestamped command ID and target | Does not prove execution |
| Flow at meter | Calibrated reading above validated detection limit during agreed window | Does not prove every outlet worked |
| Water at target | Independent collection at the named outlet or direct documented observation at the pot | Does not establish root uptake |
| Moisture trend | Comparable calibrated measurements with location and timestamps | Interpretation depends on medium and placement |

Before each run agree on target, time window, minimum delivery and instrument tolerance with the grower. Log these before seeing results. Keep a valid zero distinct from missing, stale, invalid or unsupported readings. Preserve simulation and field data separately.

Record site alias, pot, crop stage, substrate, rain, time and timezone, command ID, meter location, reading and unit, quality, displayed claim, independent reference, grower action, inspection minutes and exceptions. Capture the displayed claim before revealing reference results.

## Evaluation

1. Match comparable pots by crop, stage, medium and exposure. Compare usual practice with assisted monitoring over equal periods. Record rain and changes in care. Report unmatched periods separately.
2. Count false confirmations as confirmed deliveries contradicted by independent checks divided by all independently checked confirmations. Also report checked confirmations over all confirmations. A zero denominator means unavailable.
3. Report unknown outcomes over all scheduled events. Count missed deliveries separately when the reference shows delivery but the system reports no delivery. Never drop unknowns from the event log.
4. Compare litres per pot-day and inspection minutes per site-day by site and period. Report raw totals, sample sizes and missing days. Report percentage change only for a positive baseline. Small uncontrolled comparisons cannot establish causality.
5. Proposed expansion gate per site — test blocked or disconnected delivery on the bench and record it separately. Require 30 field checks, zero observed false confirmations, at least 90% of field confirmations checked and no unresolved safety incidents. If no confirmations occur, defer expansion. Any false confirmation pauses expansion for investigation and retest. These are proposed thresholds, not proof of reliability.
