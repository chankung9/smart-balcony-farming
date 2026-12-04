"""Version-specific translation lives here, outside the consumer."""
from datetime import datetime, timedelta
import math
from observation import METRICS, Observation

class AquaCropProvider:
    def __init__(self, storage, flux, growth, start, dz, scenario):
        self.storage, self.flux, self.growth = storage, flux, growth
        self.start = datetime.fromisoformat(start)
        self.dz = list(dz)
        self.provider_id = f'aquacrop-3.1.2:{scenario}'
        if not (len(storage) == len(flux) == len(growth)):
            raise ValueError('Output tables have unequal lengths')
        for table in (storage, flux, growth):
            if list(table.time_step_counter) != list(range(len(table))):
                raise ValueError('Output time indices are not aligned')
        if not self.dz or any(d <= 0 for d in self.dz):
            raise ValueError('Invalid soil compartment thickness')

    def observations(self, metric):
        if metric not in METRICS:
            raise ValueError('Unsupported metric')
        records = []
        for i in range(len(self.flux)):
            status = 'valid'
            try:
                f, g, w = self.flux.iloc[i], self.growth.iloc[i], self.storage.iloc[i]
                if metric == 'soil_water_content':
                    value = sum(float(w[f'th{j+1}']) * d for j, d in enumerate(self.dz)) / sum(self.dz)
                elif metric == 'irrigation_depth':
                    value = float(f.IrrDay)
                elif metric == 'evapotranspiration':
                    value = float(f.Es + f.Tr)
                elif metric == 'transpiration_deficit_fraction':
                    potential, actual = float(f.TrPot), float(f.Tr)
                    if not math.isfinite(potential) or not math.isfinite(actual) or potential < 0 or actual < 0:
                        value, status = None, 'invalid'
                    elif potential == 0:
                        value, status = None, 'missing'
                    else:
                        value = 1 - actual / potential
                        # Permit only floating-point noise, not substantive range violations.
                        if -1e-12 <= value < 0:
                            value = 0.0
                elif metric == 'biomass':
                    value = float(g.biomass) / 100  # native g/m2 -> t/ha
                else:
                    value = float(g.DryYield)  # native t/ha; current estimate, not harvest
                if value is not None and not math.isfinite(value):
                    value, status = None, 'invalid'
            except KeyError:
                value, status = None, 'unsupported'
            except AttributeError:
                value, status = None, 'unsupported'
            except (TypeError, ValueError):
                value, status = None, 'invalid'
            low, high = METRICS[metric][1:]
            if value is not None and (value < low or (high is not None and value > high)):
                value, status = None, 'invalid'
            records.append(Observation(
                metric, value, METRICS[metric][0],
                # Native row i contains results after that day's model step.
                (self.start + timedelta(days=i + 1)).isoformat(), self.provider_id,
                'simulation', status,
                {'site_id': 'tunis-example-field',
                 'support': 'whole_soil_profile' if metric == 'soil_water_content' else 'field_area',
                 'profile_depth_m': sum(self.dz),
                 'time_semantics': ('preceding_interval_total' if metric in
                                    {'irrigation_depth', 'evapotranspiration'} else
                                    'preceding_interval_ratio' if metric == 'transpiration_deficit_fraction'
                                    else 'end_of_interval_state'),
                 'timestamp_basis': 'synthetic_UTC_model_calendar; weather_timezone_unverified'}, 'P1D'))
        return records

class MockProvider:
    """Explicit synthetic fixtures; no conversion of mock values into sensor readings."""
    def __init__(self, records):
        self.records = list(records)
        if any(o.source_type != 'mock' for o in self.records):
            raise ValueError('Mock records must declare mock provenance')

    def observations(self, metric):
        if metric not in METRICS:
            raise ValueError('Unsupported metric')
        return [o for o in self.records if o.metric == metric]
