# Virtual sensor adapter POC

An offline, standard-library wrapper around the existing observation/provider
interface. It converts **simulated** soil water content to synthetic readings,
not physical measurements. The example uses the committed Go Container Water
Balance simulation output. The Go model, existing observation contract and
consumer are unchanged. See [REPORT.md](REPORT.md) for results and limitations.

## Reproduce

From this directory, with Python 3.10+:

```powershell
python -B -S run.py
python -B -S -m unittest -v test_adapter
```

`run.py` reads the sibling container POC's committed `results/balances.json` and
this directory's [config.json](config.json), and writes
[comparison.csv](results/comparison.csv) and [comparison.svg](results/comparison.svg).
It does not run Go, fetch data, or require AquaCrop, third-party packages or a
network connection. Tests generate the output twice, compare the generated
bytes, and compare the files after normalizing checkout CRLF to LF. Cross-version
or cross-platform byte identity is not claimed.

Example in Python, with the sibling POC directories on the import path:

```python
from adapter import SensorConfig, VirtualSensorProvider
from consumer import summarize
from provider import ContainerWaterBalanceProvider

model = ContainerWaterBalanceProvider(run)  # one run from balances.json
sensor = VirtualSensorProvider(model, SensorConfig(seed=7, noise_stddev=0.01))
summary = summarize({'soil_water_content': sensor})  # existing consumer
```

`SensorConfig()` is identity mode: values and quality are unchanged, but
provenance still identifies the synthetic adapter. Calls replay from the beginning
with a fresh seeded generator; identical ordered input, configuration and Python
runtime yield identical output. This is a batch simulation, not a live stream.

## Measurement and fault semantics

All magnitudes are absolute volumetric water content (`m3/m3`). Configuration:

| Field | Meaning and allowed range |
|---|---|
| `seed` | Integer seed; default 0. |
| `noise_stddev` | Gaussian standard deviation, 0 to 1; default 0. |
| `bias` | Additive systematic offset, -1 to 1; default 0. |
| `resolution` | Quantization step, 1e-9 to 1, or null to disable. |
| `missing_probability`, `invalid_probability` | Each 0 to 1; their sum must not exceed 1. |
| `stuck_intervals` | Sorted, nonoverlapping zero-based `[start, end)` input-index pairs. |

For each upstream record, preserve upstream missing, invalid or unsupported
status and null value without drawing a fault. For each valid record draw one
uniform random number: missing occupies `[0, missing_probability)`; invalid
occupies the next interval. These faults take precedence over a stuck interval.
Within a stuck interval, retain the most recent **emitted valid synthetic**
value; if none exists, emit missing. An unavailable record never clears this
held value. Outside stuck intervals, add bias, add independent seeded Gaussian
noise if enabled, quantize using `floor(value / resolution + 0.5) * resolution`
if enabled (ties toward positive infinity), then clip to the contract's
physical VWC range `[0, 1]`. Clipping can place a result off the quantization
grid. Bounds are contract bounds, not a sensor calibration or the model's
container saturation limit.

No observations are interpolated, invented or resampled. Time labels, offsets,
temporal resolution, units, spatial support and existing context are retained.
The adapter prefixes `provider_id` with `virtual-sensor-v1:` and adds
`spatial_context.virtual_sensor` with synthetic kind and upstream provider/source;
the reserved key prevents accidental double-wrapping. Synthetic readings retain
`source_type: simulation`, never `sensor`. Non-simulation soil observations are
rejected before transformation, even when missing or mixed with simulated data.
Other metrics pass through unchanged, including their original provenance;
unknown metrics remain the upstream provider's responsibility. The CSV places
model truth beside the synthetic value, with empty readings for unavailable
quality states.

The model represents whole-container substrate and interval-end state, not a
point probe or instantaneous measurement. Its synthetic inputs and error
parameters are illustrative only; they do not establish accuracy, calibration,
or safe irrigation decisions.

![Model truth and synthetic readings](results/comparison.svg)
