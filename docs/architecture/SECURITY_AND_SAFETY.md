# Security and Safety

Status: Proposed | Version: 0.1 | Last Updated: 2026-12-03

This is a planning checklist, not an electrical design or installation
instruction. Exact component specifications and local requirements must be
reviewed before construction.

## Electrical and water safety

- Prefer a correctly rated, reputable isolated low-voltage supply for any
  prototype; exact supply and system voltage are TBD.
- Keep mains equipment outside the wet area and use qualified review for any
  mains work. Do not improvise exposed mains connections.
- Separate electronics from reservoirs, irrigation paths, and drainage.
  Evaluate splash, condensation, sun, heat, and enclosure ingress protection.
- Provide drip loops, strain relief, stable mounting, and secondary leak
  containment only after the physical arrangement is designed.
- Do not select wire, connector, driver, fuse, or enclosure ratings without the
  actual pump and power-supply specifications.

## Pump and control safety

- Pump output must be off by default at boot, reset, invalid input, and
  unapproved configuration; verify this at the hardware boundary.
- Use a bounded run time and conservative frequency limit only after flow and
  plant needs have been measured. Values are TBD.
- Include an independent, readily accessible manual stop/inhibit.
- Prevent repeated or duplicate commands from causing unbounded pumping.
- Consider reservoir-low detection, overflow prevention, leak observation, and
  a physical maximum-volume strategy. Feasibility is unresolved.
- Do not leave an unvalidated pump operating unattended.

## Failure handling

Define and test behavior for sensor disconnect/implausible readings, stale data,
controller reset, brownout, network loss, host failure, pump stall, empty
reservoir, blocked line, and detected leak. Until tests show otherwise, the
safe operational assumption is manual watering with the actuator disabled.

## Network security

- Prefer a trusted local network and local-only access.
- Do not expose device control or Home Assistant directly to the public
  internet; use a separately reviewed secure access method if remote access
  later becomes necessary.
- Use unique credentials and supported update mechanisms; review access
  controls and backups.
- Document any protocol security limitations before acceptance.

## Credential management

- Store secrets only in local ignored files or an appropriate secret manager.
- Never commit Wi-Fi passwords, API tokens, private keys, or Home Assistant
  credentials.
- Rotate credentials if accidentally exposed and remove them from history using
  the repository's incident process.
- Use example placeholders that cannot be mistaken for real credentials.

## Operational risks

| Risk | Initial mitigation / evidence needed |
|---|---|
| Direct sun overheats or damages equipment | Shade/placement review; check operating temperature and enclosure ratings |
| Rain or water reaches electronics | Site inspection, separation, enclosure and leak tests |
| Pump runs continuously | Fail-off output, bounded control, independent stop, fault-injection test |
| Water leaks or overflows | Stable reservoir, containment, flow/volume characterization, supervised prototype |
| Moisture probe drifts or corrodes | Sensor comparison, calibration, periodic inspection; assess alternative methods |
| Network or host unavailable | Define local behavior and test outage recovery |
| Plant choice mismatches light/heat | Research species and observe actual site conditions before purchase |
