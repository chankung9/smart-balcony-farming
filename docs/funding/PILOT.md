# Field protocol · draft for grower review

**Status:** Draft for Review | **Approval:** Pending | **Document Type:** Business Planning

Owner decision **F-D02 — Pilot Validation Criteria:** All criteria in this protocol are **Proposed Business Validation Criteria**. They are not mandatory engineering acceptance criteria and do not alter engineering scope, ADRs, safety gates, or milestone exit criteria without separate owner approval.

Owner decision **F-D03 — Evidence Classification:** Use the event classifications below. Keep actual delivery outcome, system classification, evidence sufficiency, and availability of independent ground truth as distinct recorded facts. A pump command or main-line flow alone never establishes successful water delivery at the intended pot.

Start with one site under manual watering control only after separate funding and site approval. A grower retains authority to intervene. Bench-test failure cases away from live plants. Stop equipment trials on leaks, unsafe conditions, plant distress or grower request. Return to the grower's routine and record the incident. This plan grants no autonomous watering approval.

## What counts as evidence

| Claim | Required observation | Limit |
|---|---|---|
| Command issued | Timestamped command ID and target | Does not prove execution |
| Flow at meter | Calibrated reading above validated detection limit during agreed window | Does not prove every outlet worked |
| Water at target | Independent collection at the named outlet or direct documented observation at the pot | Does not establish root uptake |
| Moisture trend | Comparable calibrated measurements with location and timestamps | Interpretation depends on medium and placement |

Before each run agree on target, time window, minimum delivery and instrument tolerance with the grower. Log these before seeing results. Keep a valid zero distinct from missing, stale, invalid or unsupported readings. Preserve simulation and field data separately. Define the independent ground-truth method and what constitutes delivery or actual delivery failure before the run. A command record and main-line flow reading may be contextual evidence but are not ground truth for delivery at an outlet or pot.

Record site alias, pot, crop stage, substrate, rain, time and timezone, command ID, meter location, reading and unit, quality, displayed claim, independent reference, grower action, inspection minutes and exceptions. Capture the displayed claim before revealing reference results.

## Event evidence classification

Classify each scheduled delivery event using both the system's explicit report and a sufficiently independent reference for the named target and agreed time window:

| Classification | System report | Independent reference |
|---|---|---|
| True Positive | Explicitly reports delivery confirmed | Delivery observed at the named target |
| True Negative | Explicitly reports no delivery | No delivery observed for the expected event |
| False Positive | Explicitly reports delivery confirmed | No delivery observed for the expected event |
| False Negative | Explicitly reports no delivery | Delivery observed at the named target |
| Unknown | No explicit delivery classification, insufficient evidence, or unavailable independent ground truth | Insufficient or unavailable to determine delivery outcome |

Record the actual delivery outcome separately from the system classification. A verified actual delivery failure is a no-delivery outcome for an expected event; it can be a True Negative if correctly reported, or a False Positive if the system claimed delivery. A False Negative means the system explicitly reported no delivery even though the independent reference showed delivery. Do not treat a missing, stale, invalid, unsupported, or ambiguous report as an explicit no-delivery report. Record the reason for every Unknown, distinguishing insufficient evidence from unavailable independent ground truth. Never infer delivery from a pump command or main-line flow alone.

## Evaluation

1. Match comparable pots by crop, stage, medium and exposure. Compare usual practice with assisted monitoring over equal periods. Record rain and changes in care. Report unmatched periods separately.
2. Report True Positive, True Negative, False Positive and False Negative counts only for events with a sufficient independent reference and explicit system classification. Report Unknown counts and reasons separately over all scheduled events. Report false confirmations as False Positives divided by all independently checked system confirmations (True Positives + False Positives); report the checked-confirmation fraction over all system confirmations. A zero denominator means unavailable.
3. Report actual delivery failures separately from incorrect system classifications. Report False Negatives separately when the reference shows delivery but the system explicitly reports no delivery. Never drop Unknown events from the event log or count them as negative.
4. Compare litres per pot-day and inspection minutes per site-day by site and period. Report raw totals, sample sizes and missing days. Report percentage change only for a positive baseline. Small uncontrolled comparisons cannot establish causality.
5. **Proposed Business Validation Criterion — expansion gate per site:** Test blocked or disconnected delivery on the bench and record it separately. Require 30 field checks, zero observed False Positives, at least 90% of system confirmations checked against an independent reference, and no unresolved safety incidents. If no confirmations occur, defer expansion. Any False Positive pauses expansion for investigation and retest. These proposed business-validation thresholds are not engineering acceptance criteria or proof of reliability.
