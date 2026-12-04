"""Offline synthetic soil-moisture measurements over an existing provider."""
from dataclasses import dataclass, replace
import math
from pathlib import Path
import random
import sys

sys.path.append(str(Path(__file__).resolve().parents[1] / 'aquacrop-poc'))
from consumer import Provider


@dataclass(frozen=True)
class SensorConfig:
    seed: int = 0
    noise_stddev: float = 0
    bias: float = 0
    resolution: float | None = None
    missing_probability: float = 0
    invalid_probability: float = 0
    stuck_intervals: tuple[tuple[int, int], ...] = ()

    def __post_init__(self):
        if isinstance(self.seed, bool) or not isinstance(self.seed, int):
            raise ValueError('seed must be an integer')
        for name, low, high in (
            ('noise_stddev', 0, 1), ('bias', -1, 1),
            ('missing_probability', 0, 1), ('invalid_probability', 0, 1),
        ):
            value = getattr(self, name)
            if isinstance(value, bool) or not isinstance(value, (int, float)) or not math.isfinite(value) or not low <= value <= high:
                raise ValueError(f'{name} must be finite and in [{low}, {high}]')
        if self.missing_probability + self.invalid_probability > 1:
            raise ValueError('fault probabilities must sum to at most 1')
        if self.resolution is not None and (
            isinstance(self.resolution, bool) or not isinstance(self.resolution, (int, float))
            or not math.isfinite(self.resolution) or not 1e-9 <= self.resolution <= 1
        ):
            raise ValueError('resolution must be in [1e-9, 1] or None')
        if not isinstance(self.stuck_intervals, (list, tuple)):
            raise ValueError('stuck intervals must be a sequence of integer pairs')
        previous_end = 0
        for interval in self.stuck_intervals:
            if (not isinstance(interval, (tuple, list)) or len(interval) != 2
                    or any(isinstance(i, bool) or not isinstance(i, int) for i in interval)):
                raise ValueError('stuck intervals must be integer pairs')
            start, end = interval
            if start < previous_end or end <= start:
                raise ValueError('stuck intervals must be sorted, nonoverlapping and nonempty')
            previous_end = end
        object.__setattr__(self, 'stuck_intervals', tuple(tuple(interval) for interval in self.stuck_intervals))


class VirtualSensorProvider:
    def __init__(self, upstream: Provider, config: SensorConfig = SensorConfig()):
        self.upstream = upstream
        self.config = config

    def observations(self, metric):
        records = self.upstream.observations(metric)
        if metric != 'soil_water_content':
            return records
        if any(o.metric != metric or o.source_type != 'simulation' for o in records):
            raise ValueError('virtual sensor requires simulated soil water observations')
        if any('virtual_sensor' in o.spatial_context for o in records):
            raise ValueError('virtual sensor provenance already present')

        rng = random.Random(self.config.seed)
        previous = None
        result = []
        for index, row in enumerate(records):
            value, status = row.value, row.quality_status
            if status == 'valid':
                draw = rng.random()
                if draw < self.config.missing_probability:
                    value, status = None, 'missing'
                elif draw < self.config.missing_probability + self.config.invalid_probability:
                    value, status = None, 'invalid'
                elif any(start <= index < end for start, end in self.config.stuck_intervals):
                    value = previous
                    if value is None:
                        status = 'missing'
                else:
                    value += self.config.bias
                    if self.config.noise_stddev:
                        value += rng.gauss(0, self.config.noise_stddev)
                    if self.config.resolution is not None:
                        value = math.floor(value / self.config.resolution + 0.5) * self.config.resolution
                    value = min(1.0, max(0.0, value))
                if status == 'valid':
                    previous = value
            context = dict(row.spatial_context)
            context['virtual_sensor'] = {
                'kind': 'synthetic_measurement',
                'upstream_provider_id': row.provider_id,
                'upstream_source_type': row.source_type,
            }
            result.append(replace(
                row, value=value, quality_status=status,
                provider_id='virtual-sensor-v1:' + row.provider_id,
                spatial_context=context,
            ))
        return result
