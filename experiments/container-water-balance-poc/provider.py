"""Thin adapter of Go output to the existing ADR-004 Python contract."""
from datetime import datetime
from pathlib import Path
import math
import sys

# Reuse only standard-library contract/consumer modules; no AquaCrop installation.
sys.path.append(str(Path(__file__).resolve().parents[1] / 'aquacrop-poc'))
from observation import METRICS, Observation


class ContainerWaterBalanceProvider:
    def __init__(self, run):
        self.run = run
        self.area = run['config']['area_m2']
        self.volume = run['config']['volume_l']
        self.minutes = run['scenario']['step_minutes']
        if (not isinstance(self.minutes, int) or isinstance(self.minutes, bool)
                or self.minutes <= 0 or not math.isfinite(self.area) or self.area <= 0
                or not math.isfinite(self.volume) or self.volume <= 0):
            raise ValueError('Invalid provider geometry or resolution')
        previous = None
        for row in run['records']:
            timestamp = datetime.fromisoformat(row['timestamp'])
            if timestamp.tzinfo is None:
                raise ValueError('Offset required')
            if previous is not None and (timestamp - previous).total_seconds() != self.minutes * 60:
                raise ValueError('Nonuniform time grid')
            previous = timestamp

    def observations(self, metric):
        if metric not in METRICS:
            raise ValueError('Unsupported metric')
        fields = {'soil_water_content': ('vwc', 1),
                  'irrigation_depth': ('irrigation_l', self.area),
                  'evapotranspiration': ('et_l', self.area)}
        records = []
        for row in self.run['records']:
            value, status = None, 'unsupported'
            if metric in fields:
                key, divisor = fields[metric]
                status = 'valid'
                if key not in row or row[key] is None:
                    status = 'missing'
                else:
                    raw = row[key]
                    if isinstance(raw, bool) or not isinstance(raw, (float, int)) or not math.isfinite(raw) or raw < 0:
                        status = 'invalid'
                    else:
                        value = raw / divisor
                        if not math.isfinite(value) or (metric == 'soil_water_content' and value > self.run['config']['saturation_vwc']):
                            value, status = None, 'invalid'
            records.append(Observation(
                metric, value, METRICS[metric][0], row['timestamp'],
                'container-water-balance-v1:' + self.run['scenario']['name'],
                'simulation', status,
                {'site_id': 'synthetic-container',
                 'support': 'whole_substrate_volume' if metric == 'soil_water_content' else 'container_surface_area',
                 'volume_l': self.volume, 'area_m2': self.area,
                 'time_semantics': 'end_of_interval_state' if metric == 'soil_water_content' else 'preceding_interval_total'},
                f'PT{self.minutes}M'))
        return records
