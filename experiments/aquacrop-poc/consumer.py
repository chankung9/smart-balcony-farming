"""Read-only consumer depends only on the observation contract, never AquaCrop."""
from typing import Protocol
from observation import Observation

class Provider(Protocol):
    def observations(self, metric: str) -> list[Observation]: ...

def summarize(selection: dict[str, Provider]) -> dict:
    """Select a provider per metric and preserve provenance/quality, without actuation."""
    result = {}
    for metric, provider in selection.items():
        records = provider.observations(metric)
        if any(o.metric != metric for o in records):
            raise ValueError('Provider returned a different metric')
        valid = [o for o in records if o.quality_status == 'valid']
        result[metric] = {
            'count': len(records), 'valid_count': len(valid),
            'mean': sum(o.value for o in valid) / len(valid) if valid else None,
            'unit': records[0].unit if records else None,
            'provider_ids': sorted({o.provider_id for o in records}),
            'source_types': sorted({o.source_type for o in records}),
            'quality_counts': {q: sum(o.quality_status == q for o in records)
                               for q in ('valid', 'missing', 'invalid', 'unsupported')},
        }
    return result
