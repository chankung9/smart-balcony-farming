import copy
import json
import unittest
import subprocess
import tempfile
from dataclasses import replace
from provider import ContainerWaterBalanceProvider, METRICS, Observation
from consumer import summarize
from providers import MockProvider
from run import ROOT, artifacts, simulate


class IntegrationTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.raw = simulate()
        cls.runs = json.loads(cls.raw)

    def test_contract_and_unchanged_consumer(self):
        for run in self.runs:
            provider = ContainerWaterBalanceProvider(run)
            for metric in METRICS:
                rows = provider.observations(metric)
                for row in rows:
                    self.assertEqual(Observation(**row.to_dict()), row)
                    self.assertEqual(row.source_type, 'simulation')
                mock = MockProvider([replace(o, source_type='mock', provider_id='mock-replay') for o in rows])
                a, b = summarize({metric: provider})[metric], summarize({metric: mock})[metric]
                for key in ('count', 'valid_count', 'mean', 'unit', 'quality_counts'):
                    self.assertEqual(a[key], b[key])
                self.assertEqual(b['source_types'], ['mock'])
                if metric in ('biomass', 'dry_yield', 'transpiration_deficit_fraction'):
                    self.assertTrue(all(o.value is None and o.quality_status == 'unsupported' for o in rows))

    def test_units_and_end_timestamps(self):
        run = self.runs[1]; p = ContainerWaterBalanceProvider(run)
        self.assertAlmostEqual(sum(o.value for o in p.observations('irrigation_depth')), 20)
        self.assertAlmostEqual(sum(o.value for o in p.observations('evapotranspiration')), 30)
        self.assertEqual(p.observations('soil_water_content')[0].timestamp, '2026-01-01T01:00:00+07:00')
        self.assertEqual(p.observations('soil_water_content')[0].temporal_resolution, 'PT60M')

    def test_unavailable_values_and_bad_grid(self):
        for bad in (-1, float('nan'), float('inf'), True, 'bad', .9):
            run = copy.deepcopy(self.runs[0]);run['records'][0]['vwc'] = bad
            o = ContainerWaterBalanceProvider(run).observations('soil_water_content')[0]
            self.assertIsNone(o.value);self.assertEqual(o.quality_status, 'invalid')
        run = copy.deepcopy(self.runs[0]);del run['records'][0]['vwc']
        self.assertEqual(ContainerWaterBalanceProvider(run).observations('soil_water_content')[0].quality_status, 'missing')
        with self.assertRaises(ValueError): ContainerWaterBalanceProvider(run).observations('temperature')
        run['records'][1]['timestamp'] = run['records'][0]['timestamp']
        with self.assertRaises(ValueError): ContainerWaterBalanceProvider(run)

    def test_reproducibility_and_committed_artifacts(self):
        self.assertEqual(self.raw, simulate())
        for name, content in artifacts(self.raw).items():
            self.assertEqual(content, (ROOT / 'results' / name).read_bytes(), name)

    def test_cli_rejects_invalid_configuration(self):
        base = json.loads((ROOT / 'scenarios.json').read_text())
        cases = []
        bad = copy.deepcopy(base); bad['config']['area_m2'] = 0; cases.append(json.dumps(bad))
        bad = copy.deepcopy(base); bad['typo'] = 1; cases.append(json.dumps(bad))
        bad = copy.deepcopy(base); bad['scenarios'][0]['et_mm_day'] = -1; cases.append(json.dumps(bad))
        bad = copy.deepcopy(base); bad['scenarios'][1]['name'] = bad['scenarios'][0]['name']; cases.append(json.dumps(bad))
        cases += ['{}', json.dumps(base) + '{}']
        (ROOT / 'build').mkdir(exist_ok=True)
        with tempfile.NamedTemporaryFile(dir=ROOT / 'build', suffix='.json', delete=False) as temp:
            path = __import__('pathlib').Path(temp.name)
        try:
            for text in cases:
                path.write_text(text)
                result = subprocess.run(['go', 'run', '.', str(path)], cwd=ROOT, capture_output=True)
                self.assertNotEqual(result.returncode, 0)
                self.assertEqual(result.stdout, b'')
        finally:
            path.unlink()


if __name__ == '__main__':
    unittest.main()
