import copy
import csv
from dataclasses import replace
import io
import json
import socket
import unittest
from unittest.mock import patch

from adapter import SensorConfig, VirtualSensorProvider
from consumer import summarize
from observation import METRICS, Observation
from run import ROOT, ContainerWaterBalanceProvider, artifacts


class FixtureProvider:
    def __init__(self, rows):
        self.rows = rows

    def observations(self, metric):
        if metric not in METRICS:
            raise ValueError('Unsupported metric')
        return [row for row in self.rows if row.metric == metric]


def rows(values):
    return [Observation('soil_water_content', value, 'm3/m3',
                        f'2026-01-01T{i:02}:00:00+07:00', 'model:test',
                        'simulation', 'valid',
                        {'site_id': 'test', 'support': 'volume', 'time_semantics': 'end_of_interval_state'},
                        'PT60M') for i, value in enumerate(values)]


class VirtualSensorTests(unittest.TestCase):
    def test_identity_preserves_fields_and_original(self):
        run = json.loads((ROOT.parent / 'container-water-balance-poc' / 'results' / 'balances.json').read_text(encoding='utf-8'))[1]
        original = copy.deepcopy(run)
        provider = ContainerWaterBalanceProvider(run)
        truth = provider.observations('soil_water_content')
        actual = VirtualSensorProvider(provider).observations('soil_water_content')
        self.assertEqual(len(actual), len(truth))
        for before, after in zip(truth, actual):
            self.assertEqual((after.value, after.unit, after.timestamp, after.temporal_resolution,
                              after.quality_status, after.source_type),
                             (before.value, before.unit, before.timestamp, before.temporal_resolution,
                              before.quality_status, before.source_type))
            self.assertEqual({k: v for k, v in after.spatial_context.items() if k != 'virtual_sensor'}, before.spatial_context)
            self.assertEqual(after.spatial_context['virtual_sensor']['upstream_provider_id'], before.provider_id)
            self.assertEqual(after.provider_id, 'virtual-sensor-v1:' + before.provider_id)
            self.assertEqual(Observation(**after.to_dict()), after)
        self.assertEqual(run, original)
        self.assertEqual(provider.observations('soil_water_content'), truth)

    def test_seed_reproducibility_and_different_seed(self):
        source = FixtureProvider(rows([0.5] * 12))
        a = VirtualSensorProvider(source, SensorConfig(seed=7, noise_stddev=.05))
        b = VirtualSensorProvider(source, SensorConfig(seed=7, noise_stddev=.05))
        c = VirtualSensorProvider(source, SensorConfig(seed=8, noise_stddev=.05))
        self.assertEqual(a.observations('soil_water_content'), b.observations('soil_water_content'))
        self.assertEqual(a.observations('soil_water_content'), a.observations('soil_water_content'))
        self.assertNotEqual(a.observations('soil_water_content'), c.observations('soil_water_content'))
        faults = VirtualSensorProvider(source, SensorConfig(seed=5, noise_stddev=.05,
                                       missing_probability=.2, invalid_probability=.2))
        self.assertEqual(faults.observations('soil_water_content'), faults.observations('soil_water_content'))
        self.assertNotEqual(faults.observations('soil_water_content'), b.observations('soil_water_content'))

    def test_bias_quantization_and_bounds(self):
        source = FixtureProvider(rows([.123, .98, .01]))
        result = VirtualSensorProvider(source, SensorConfig(bias=.04, resolution=.05)).observations('soil_water_content')
        for actual, expected in zip(result, [.15, 1, .05]):
            self.assertAlmostEqual(actual.value, expected)
        result = VirtualSensorProvider(source, SensorConfig(bias=-.2)).observations('soil_water_content')
        self.assertEqual([o.value for o in result], [0, .78, 0])
        noisy = VirtualSensorProvider(FixtureProvider(rows([0, 1] * 6)),
                                      SensorConfig(seed=7, noise_stddev=1)).observations('soil_water_content')
        self.assertTrue(all(0 <= o.value <= 1 for o in noisy))
        self.assertTrue(any(o.value in (0, 1) for o in noisy))

    def test_missing_invalid_and_upstream_status_precedence(self):
        source_rows = rows([.2, .3, .4, .5])
        for index, status in enumerate(('missing', 'invalid', 'unsupported'), 1):
            source_rows[index] = replace(source_rows[index], value=None, quality_status=status)
        provider = FixtureProvider(source_rows)
        for probability, expected in (('missing_probability', 'missing'), ('invalid_probability', 'invalid')):
            result = VirtualSensorProvider(provider, SensorConfig(**{probability: 1})).observations('soil_water_content')
            self.assertEqual([o.quality_status for o in result], [expected, 'missing', 'invalid', 'unsupported'])
            self.assertTrue(all(o.value is None for o in result))
            for row in result:
                self.assertEqual(Observation(**row.to_dict()), row)
        stuck = VirtualSensorProvider(provider, SensorConfig(missing_probability=1,
                                                             stuck_intervals=((0, 4),)))
        self.assertEqual(stuck.observations('soil_water_content')[0].quality_status, 'missing')

    def test_stuck_intervals_hold_prior_valid_and_preserve_unavailable(self):
        source_rows = rows([.1, .2, .3, .4, .5, .6, .7])
        source_rows[3] = replace(source_rows[3], value=None, quality_status='invalid')
        provider = FixtureProvider(source_rows)
        config = SensorConfig(stuck_intervals=((0, 1), (2, 5)))
        result = VirtualSensorProvider(provider, config).observations('soil_water_content')
        self.assertEqual([o.value for o in result], [None, .2, .2, None, .2, .6, .7])
        self.assertEqual([o.quality_status for o in result],
                         ['missing', 'valid', 'valid', 'invalid', 'valid', 'valid', 'valid'])

    def test_non_simulation_rejected_and_other_metrics_pass_through(self):
        for source in ('sensor', 'mock', 'external_api'):
            provider = FixtureProvider([replace(rows([.2])[0], source_type=source)])
            with self.assertRaisesRegex(ValueError, 'simulated'):
                VirtualSensorProvider(provider).observations('soil_water_content')
        physical_missing = replace(rows([.2])[0], source_type='sensor', value=None, quality_status='missing')
        with self.assertRaisesRegex(ValueError, 'simulated'):
            VirtualSensorProvider(FixtureProvider(rows([.3]) + [physical_missing])).observations('soil_water_content')
        original = Observation('biomass', None, 't/ha', '2026-01-01T00:00:00+00:00',
                               'source', 'simulation', 'unsupported',
                               {'site_id': 'test', 'support': 'volume'}, 'P1D')
        adapter = VirtualSensorProvider(FixtureProvider([original]))
        self.assertEqual(adapter.observations('biomass'), [original])
        with self.assertRaises(ValueError):
            adapter.observations('temperature')
        wrapped = VirtualSensorProvider(FixtureProvider(rows([.2])))
        with self.assertRaisesRegex(ValueError, 'provenance'):
            VirtualSensorProvider(wrapped).observations('soil_water_content')

    def test_consumer_replacement_and_nonsoil_passthrough(self):
        run = json.loads((ROOT.parent / 'container-water-balance-poc' / 'results' / 'balances.json').read_text(encoding='utf-8'))[1]
        provider = ContainerWaterBalanceProvider(run)
        adapter = VirtualSensorProvider(provider)
        original = summarize({'soil_water_content': provider})['soil_water_content']
        replacement = summarize({'soil_water_content': adapter})['soil_water_content']
        for key in ('count', 'valid_count', 'mean', 'unit', 'quality_counts', 'source_types'):
            self.assertEqual(original[key], replacement[key])
        self.assertEqual(replacement['source_types'], ['simulation'])
        self.assertEqual(adapter.observations('irrigation_depth'), provider.observations('irrigation_depth'))
        self.assertEqual(adapter.observations('biomass'), provider.observations('biomass'))
        changed = VirtualSensorProvider(provider, SensorConfig(bias=.05))
        self.assertNotEqual(summarize({'soil_water_content': changed})['soil_water_content']['mean'], original['mean'])

    def test_configuration_rejects_bad_values(self):
        cases = [{'seed': True}, {'noise_stddev': -1}, {'bias': float('nan')},
                 {'resolution': 0}, {'resolution': 1e-10}, {'resolution': float('inf')},
                 {'missing_probability': .8, 'invalid_probability': .3},
                 {'stuck_intervals': None},
                 {'stuck_intervals': ((-1, 2),)}, {'stuck_intervals': ((1, 1),)},
                 {'stuck_intervals': ((1, 3), (2, 4))}, {'stuck_intervals': ((True, 4),)}]
        for case in cases:
            with self.subTest(case=case), self.assertRaises(ValueError):
                SensorConfig(**case)
        intervals = [[1, 3]]
        config = SensorConfig(stuck_intervals=intervals)
        intervals[0][0] = -1
        self.assertEqual(config.stuck_intervals, ((1, 3),))

    def test_artifacts_reproducible_and_network_disabled(self):
        with patch.object(socket, 'socket', side_effect=AssertionError('network socket')), \
             patch.object(socket, 'getaddrinfo', side_effect=AssertionError('network lookup')):
            first = artifacts()
            second = artifacts()
        self.assertEqual(first, second)
        for name, content in first.items():
            committed = (ROOT / 'results' / name).read_bytes().replace(b'\r\n', b'\n')
            self.assertEqual(content, committed)
        csv_rows = list(csv.DictReader(io.StringIO(first['comparison.csv'].decode('utf-8'))))
        run = json.loads((ROOT.parent / 'container-water-balance-poc' / 'results' / 'balances.json').read_text(encoding='utf-8'))[1]
        provider = ContainerWaterBalanceProvider(run)
        truth = provider.observations('soil_water_content')
        measured = VirtualSensorProvider(
            provider, SensorConfig(**json.loads((ROOT / 'config.json').read_text(encoding='utf-8')))
        ).observations('soil_water_content')
        self.assertEqual(len(csv_rows), len(truth))
        for record, original, synthetic in zip(csv_rows, truth, measured):
            self.assertEqual((record['timestamp'], record['unit'], record['temporal_resolution']),
                             (original.timestamp, original.unit, original.temporal_resolution))
            self.assertEqual(float(record['model_truth']), original.value)
            self.assertEqual(record['synthetic_reading'], '' if synthetic.value is None else str(synthetic.value))
            self.assertEqual(record['quality_status'], synthetic.quality_status)

    def test_observation_contract_and_schema_fields(self):
        run = json.loads((ROOT.parent / 'container-water-balance-poc' / 'results' / 'balances.json').read_text(encoding='utf-8'))[1]
        config = SensorConfig(**json.loads((ROOT / 'config.json').read_text(encoding='utf-8')))
        result = VirtualSensorProvider(ContainerWaterBalanceProvider(run), config).observations('soil_water_content')
        schema = json.loads((ROOT.parent / 'aquacrop-poc' / 'observation.schema.json').read_text(encoding='utf-8'))
        for observation in result:
            data = observation.to_dict()
            self.assertEqual(Observation(**data), observation)
            self.assertEqual(set(data), set(schema['required']))
            for field in ('metric', 'unit', 'source_type', 'quality_status'):
                self.assertIn(data[field], schema['properties'][field]['enum'])


if __name__ == '__main__':
    unittest.main()
