"""Provider-independent contract. Dates label daily model periods, not sensor instants."""
from dataclasses import asdict, dataclass
from datetime import datetime
import math
import re

METRICS = {
    'soil_water_content': ('m3/m3', 0, 1),
    'irrigation_depth': ('mm', 0, None),
    'evapotranspiration': ('mm', 0, None),
    'transpiration_deficit_fraction': ('1', 0, 1),
    'biomass': ('t/ha', 0, None),
    'dry_yield': ('t/ha', 0, None),
}

@dataclass(frozen=True)
class Observation:
    metric: str
    value: float | None
    unit: str
    timestamp: str
    provider_id: str
    source_type: str
    quality_status: str
    spatial_context: dict
    temporal_resolution: str

    def __post_init__(self):
        if self.metric not in METRICS:
            raise ValueError('Unsupported metric')
        unit, low, high = METRICS[self.metric]
        if self.unit != unit:
            raise ValueError('Incorrect unit')
        if self.source_type not in {'simulation', 'mock', 'sensor', 'external_api'}:
            raise ValueError('Invalid source type')
        if self.quality_status not in {'valid', 'missing', 'invalid', 'unsupported'}:
            raise ValueError('Invalid quality status')
        if self.quality_status == 'valid':
            if isinstance(self.value, bool) or not isinstance(self.value, (float, int)):
                raise ValueError('Valid value must be numeric')
            if not math.isfinite(self.value) or self.value < low or (high is not None and self.value > high):
                raise ValueError('Value out of bounds')
        elif self.value is not None:
            raise ValueError('Unavailable values must be null, never fabricated zero')
        if not self.provider_id or not re.fullmatch(r'P(?:[1-9]\d*D|T[1-9]\d*[HMS])', self.temporal_resolution):
            raise ValueError('Missing provenance/resolution')
        if datetime.fromisoformat(self.timestamp).tzinfo is None:
            raise ValueError('Timestamp must have an explicit offset')
        if not isinstance(self.spatial_context, dict) or not self.spatial_context.get('site_id') or not self.spatial_context.get('support'):
            raise ValueError('Spatial site and support are required')

    def to_dict(self):
        return asdict(self)
