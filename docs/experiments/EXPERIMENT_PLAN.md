# Experiment Plan

Status: Draft | Version: 0.1 | Last Updated: 2026-12-03

No experiment has been run. Begin only after the plant, growing method, and
measurement approach are selected.

## Questions

- Do candidate sensors produce useful, repeatable observations in the actual
  balcony placement?
- How do light, heat, humidity, and medium moisture vary over time?
- Does any controlled watering policy improve consistency without causing
  excess water, leaks, or unacceptable maintenance?

## Stages

1. **Site characterization:** record location, orientation, shading, rain
   exposure, and observation windows; avoid unsupported “full sun” assumptions.
2. **Bench sensor validation:** compare sensors to references and characterize
   failure/stale-data handling.
3. **Supervised water-delivery test:** measure delivery and containment with
   no plant at risk; actuator remains supervised and bounded.
4. **Plant baseline:** record plant identity, source, medium, container,
   planting date, watering method, and care conditions.
5. **Monitored trial:** collect observations without changing multiple
   variables at once. Automation remains disabled until its safety gate passes.
6. **Evaluation:** compare evidence to predefined success criteria and report
   uncertainty, missing data, and adverse events.

## Recordkeeping

Use the [plant growth log](PLANT_GROWTH_LOG.md). Include date/time, context,
sensor/config version, intervention, observation, and any missing readings.
Keep raw observations and distinguish measured facts from interpretation.

## Stop conditions

Stop an actuator trial for leak, overflow, unexpected continuous operation,
unsafe heat/electrical exposure, unreliable stop control, or unexplained
sensor/command behavior. Document the event and do not resume until reviewed.

## Analysis

Define outcome variables and comparison method before trial start. Do not infer
plant-growth improvement from a short or uncontrolled observation. Report
confounders such as weather, plant variation, and manual care.
