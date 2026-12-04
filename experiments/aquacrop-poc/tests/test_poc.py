import json
from dataclasses import replace
from pathlib import Path
import sys
import subprocess

import numpy as np
import pandas as pd
import pytest
from jsonschema import Draft202012Validator, FormatChecker, ValidationError

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT))
from observation import Observation, METRICS
from providers import AquaCropProvider, MockProvider
from consumer import summarize
from run import balance, sha256, validate_weather

SCENARIOS = list(json.loads((ROOT / 'scenarios.json').read_text())['scenarios'])
SCHEMA = Draft202012Validator(json.loads((ROOT / 'observation.schema.json').read_text()), format_checker=FormatChecker())

def read(name, file):
    return pd.read_csv(ROOT / 'results' / name / file)

def adapter(name='baseline'):
    return AquaCropProvider(read(name, 'water_storage.csv').iloc[:90],
                            read(name, 'water_flux.csv').iloc[:90],
                            read(name, 'crop_growth.csv').iloc[:90],
                            '1979-05-01T00:00:00+00:00', [0.1]*12, name)

def mock_record(**changes):
    values = dict(metric='soil_water_content', value=0.2, unit='m3/m3',
                  timestamp='1979-05-01T00:00:00+00:00', provider_id='mock:fixture',
                  source_type='mock', quality_status='valid',
                  spatial_context={'site_id': 'fixture', 'support': 'whole_soil_profile'},
                  temporal_resolution='P1D')
    return Observation(**(values | changes))

@pytest.mark.parametrize('name', SCENARIOS)
def test_ninety_real_days_and_padding(name):
    for file in ('water_storage.csv', 'water_flux.csv', 'crop_growth.csv'):
        df = read(name, file)
        assert len(df) == 91
        assert df.time_step_counter.iloc[:90].tolist() == list(range(90))
        assert df.dap.iloc[:90].tolist() == list(range(1, 91))
        assert (df.iloc[90] == 0).all()  # native allocation, excluded from observations
    dates = pd.to_datetime(read(name, 'weather.csv').Date)
    assert dates.tolist() == list(pd.date_range('1979-05-01', periods=90))

@pytest.mark.parametrize('name', SCENARIOS)
def test_every_exported_observation_contract(name):
    observations = json.loads((ROOT / 'results' / name / 'observations.json').read_text())
    assert len(observations) == 90 * len(METRICS)
    assert {o['metric'] for o in observations} == set(METRICS)
    for record in observations:
        SCHEMA.validate(record)
        Observation(**record)
        assert record['source_type'] == 'simulation'
        assert record['quality_status'] in {'valid', 'missing'}
        assert record['temporal_resolution'] == 'P1D'

@pytest.mark.parametrize('name', SCENARIOS)
def test_physical_bounds_and_full_budget(name):
    s, f, g = [read(name, file).iloc[:90] for file in ('water_storage.csv', 'water_flux.csv', 'crop_growth.csv')]
    soil = read(name, 'soil_profile.csv')
    theta = s.filter(regex=r'^th\d+$').to_numpy()
    assert np.isfinite(theta).all()
    assert (theta >= soil.th_dry.to_numpy() - 1e-10).all()
    assert (theta <= soil.th_s.to_numpy() + 1e-10).all()
    cols = ['IrrDay', 'Infl', 'Runoff', 'DeepPerc', 'TileDrain', 'CR', 'GwIn', 'Es', 'Tr', 'TrPot']
    assert np.isfinite(f[cols].to_numpy()).all()
    assert (f[cols].to_numpy() >= -1e-10).all()
    assert (f.Tr <= f.TrPot + 1e-10).all()
    assert (g.biomass.diff().dropna() >= -1e-10).all()
    initial = json.loads((ROOT / 'results' / name / 'initial_state.json').read_text())
    budget = balance(s, f, read(name, 'weather.csv'), initial['dz_m'], initial['theta_m3_m3'], initial['surface_storage_mm'])
    assert budget.residual_mm.abs().max() < 1e-8
    assert abs(budget.residual_mm.sum()) < 1e-7
    assert budget.residual_mm.iloc[0] == pytest.approx(0, abs=1e-8)
    damaged = f.copy()
    damaged.loc[10, 'IrrDay'] += 1
    bad = balance(s, damaged, read(name, 'weather.csv'), initial['dz_m'], initial['theta_m3_m3'])
    assert abs(bad.residual_mm.iloc[10]) > 0.99  # budget detects missing 1 mm

def test_scenario_perturbations_and_observed_responses():
    base = read('baseline', 'weather.csv')
    hot = read('high_temperature', 'weather.csv')
    np.testing.assert_allclose(hot[['MinTemp','MaxTemp']] - base[['MinTemp','MaxTemp']], 6)
    np.testing.assert_array_equal(hot[['ReferenceET','Precipitation']], base[['ReferenceET','Precipitation']])
    assert hot.MaxTemp.max() == 45
    assert (hot.MaxTemp > 40).sum() == 11
    assert read('water_stress', 'weather.csv').Precipitation.sum() == 0
    for name in ('no_irrigation', 'water_stress'):
        assert read(name, 'water_flux.csv').IrrDay.sum() == 0
        assert adapter(name).observations('biomass')[-1].value < adapter().observations('biomass')[-1].value
    scheduled = read('scheduled_irrigation', 'water_flux.csv').iloc[:90].IrrDay
    expected = np.zeros(90)
    expected[::7] = 20
    np.testing.assert_allclose(scheduled, expected)
    assert scheduled.sum() == 260

def test_units_and_current_yield_not_harvest():
    a = adapter()
    growth = read('baseline', 'crop_growth.csv').iloc[:90]
    assert a.observations('biomass')[-1].value == pytest.approx(growth.biomass.iloc[-1] / 100)
    assert a.observations('dry_yield')[-1].value == pytest.approx(growth.biomass.iloc[-1] / 100 * growth.harvest_index_adj.iloc[-1])
    assert a.observations('soil_water_content')[0].value == pytest.approx((264 + 2.4 - 3.511425119231084) / 1200, abs=1e-8)
    for name in SCENARIOS:
        assert read(name, 'final_stats.csv').empty
        meta = json.loads((ROOT / 'results' / name / 'metadata.json').read_text())
        assert not meta['crop_mature'] and meta['crop_maturity_cd'] == 110

def test_provider_replacement_and_per_metric_selection():
    source = adapter()
    records = [replace(o, provider_id='mock:replay', source_type='mock')
               for metric in METRICS for o in source.observations(metric)]
    mock = MockProvider(records)
    a = summarize({m: source for m in METRICS})
    b = summarize({m: mock for m in METRICS})
    for metric in METRICS:
        assert a[metric]['mean'] == b[metric]['mean']
        assert a[metric]['quality_counts'] == b[metric]['quality_counts']
        assert b[metric]['source_types'] == ['mock']
        assert a[metric]['source_types'] == ['simulation']
    mixed = summarize({'soil_water_content': mock, 'biomass': source})
    assert mixed['soil_water_content']['provider_ids'] == ['mock:replay']
    assert mixed['biomass']['provider_ids'] == ['aquacrop-3.1.2:baseline']


@pytest.mark.parametrize('name', SCENARIOS)
def test_interval_end_timestamps_and_native_values(name):
    from datetime import datetime, timedelta
    a = adapter(name)
    exported = json.loads((ROOT / 'results' / name / 'observations.json').read_text())
    csv = read(name, 'observations.csv')
    weather_dates = pd.to_datetime(read(name, 'weather.csv').Date)
    start = datetime.fromisoformat('1979-05-01T00:00:00+00:00')
    for metric in METRICS:
        records = a.observations(metric)
        saved = [o for o in exported if o['metric'] == metric]
        assert len(records) == len(saved) == 90
        expected = ('preceding_interval_total' if metric in {'irrigation_depth', 'evapotranspiration'}
                    else 'preceding_interval_ratio' if metric == 'transpiration_deficit_fraction'
                    else 'end_of_interval_state')
        for i, (record, stored) in enumerate(zip(records, saved)):
            end = datetime.fromisoformat(record.timestamp)
            assert end == start + timedelta(days=i + 1)
            assert (end - timedelta(days=1)).date() == weather_dates.iloc[i].date()
            assert stored['timestamp'] == record.timestamp
            assert stored['spatial_context'] == pytest.approx(record.spatial_context)
            assert record.spatial_context['time_semantics'] == expected
            assert record.spatial_context['timestamp_basis'] == 'synthetic_UTC_model_calendar; weather_timezone_unverified'
            if record.value is None:
                assert stored['value'] is None
            else:
                assert stored['value'] == pytest.approx(record.value, abs=1e-12)
        assert records[-1].timestamp == '1979-07-30T00:00:00+00:00'
        assert csv.loc[csv.metric == metric, 'timestamp'].tolist() == [o.timestamp for o in records]
    # Daily totals and accumulated states retain the native row alignment.
    np.testing.assert_allclose([o.value for o in a.observations('irrigation_depth')], a.flux.IrrDay)
    np.testing.assert_allclose([o.value for o in a.observations('evapotranspiration')], a.flux.Es + a.flux.Tr)
    np.testing.assert_allclose([o.value for o in a.observations('biomass')], a.growth.biomass / 100)
    np.testing.assert_allclose([o.value for o in a.observations('dry_yield')], a.growth.DryYield)

def test_container_interval_convention_and_shared_consumer():
    import importlib.util
    folder = ROOT.parent / 'container-water-balance-poc'
    spec = importlib.util.spec_from_file_location('container_provider', folder / 'provider.py')
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    run = json.loads((folder / 'results/balances.json').read_text())[0]
    container = module.ContainerWaterBalanceProvider(run)
    aqua = adapter()
    for metric in ('soil_water_content', 'irrigation_depth', 'evapotranspiration'):
        a, c = aqua.observations(metric)[0], container.observations(metric)[0]
        assert a.spatial_context['time_semantics'] == c.spatial_context['time_semantics']
        SCHEMA.validate(c.to_dict())
        assert a.unit == c.unit
    mixed = summarize({'soil_water_content': container, 'biomass': aqua})
    assert mixed['soil_water_content']['source_types'] == ['simulation']
    assert mixed['biomass']['valid_count'] == 90


def test_mock_consumer_without_optional_dependencies():
    code = """
from consumer import summarize
from providers import MockProvider
assert summarize({'soil_water_content': MockProvider([])})['soil_water_content']['mean'] is None
import sys
assert 'aquacrop' not in sys.modules
assert 'pandas' not in sys.modules
"""
    subprocess.run([sys.executable, '-S', '-c', code], cwd=ROOT, check=True)

@pytest.mark.parametrize('changes', [
    {'value': float('nan')}, {'value': float('inf')}, {'value': -0.1}, {'value': 1.1},
    {'value': True}, {'value': '0.2'}, {'unit': '%'}, {'timestamp': '1979-05-01'},
    {'quality_status': 'missing'}, {'source_type': 'unknown'}, {'provider_id': ''},
    {'spatial_context': {}}, {'metric': 'unknown'}, {'temporal_resolution': 'invalid'},
])
def test_contract_rejects_invalid(changes):
    with pytest.raises(ValueError):
        mock_record(**changes)

@pytest.mark.parametrize('quality', ['missing', 'invalid', 'unsupported'])
def test_unavailable_is_not_zero(quality):
    o = mock_record(value=None, quality_status=quality)
    SCHEMA.validate(o.to_dict())
    result = summarize({'soil_water_content': MockProvider([o])})['soil_water_content']
    assert result['mean'] is None and result['valid_count'] == 0
    assert result['quality_counts'][quality] == 1
    assert summarize({'soil_water_content': MockProvider([])})['soil_water_content']['mean'] is None

def test_adapter_handles_corrupt_and_unsupported_outputs():
    a = adapter()
    a.flux.loc[0, 'IrrDay'] = np.nan
    a.flux.loc[1, 'IrrDay'] = -1
    assert [o.quality_status for o in a.observations('irrigation_depth')[:2]] == ['invalid', 'invalid']
    assert a.observations('transpiration_deficit_fraction')[0].value is None
    a.growth = a.growth.drop(columns=['DryYield'])
    assert {o.quality_status for o in a.observations('dry_yield')} == {'unsupported'}
    with pytest.raises(ValueError):
        a.observations('native_water_stress_coefficient')
    with pytest.raises(ValueError):
        AquaCropProvider(a.storage.iloc[:-1], a.flux, a.growth, '1979-05-01T00:00:00+00:00', [0.1]*12, 'bad')
    with pytest.raises(ValueError):
        MockProvider(adapter().observations('biomass'))

@pytest.mark.parametrize('mutation', ['missing', 'duplicate', 'nan', 'negative', 'temperature'])
def test_weather_rejection(mutation):
    w = read('baseline', 'weather.csv')
    w.Date = pd.to_datetime(w.Date)
    if mutation == 'missing': w = w.iloc[1:]
    if mutation == 'duplicate': w.loc[1, 'Date'] = w.loc[0, 'Date']
    if mutation == 'nan': w.loc[0, 'ReferenceET'] = np.nan
    if mutation == 'negative': w.loc[0, 'Precipitation'] = -999
    if mutation == 'temperature': w.loc[0, 'MinTemp'] = 100
    with pytest.raises(ValueError):
        validate_weather(w, pd.Timestamp('1979-05-01'), 90)

def test_json_schema_rejects_wrong_unit_and_missing_fields():
    bad = mock_record().to_dict()
    bad['unit'] = 'mm'
    with pytest.raises(ValidationError): SCHEMA.validate(bad)
    bad = mock_record().to_dict()
    del bad['provider_id']
    with pytest.raises(ValidationError): SCHEMA.validate(bad)

@pytest.mark.parametrize('resolution', ['Pgarbage', 'P0D', 'PT0H'])
def test_schema_and_runtime_reject_invalid_resolution(resolution):
    bad = mock_record().to_dict() | {'temporal_resolution': resolution}
    with pytest.raises(ValidationError): SCHEMA.validate(bad)
    with pytest.raises(ValueError): Observation(**bad)

def test_manifest_integrity_and_independent_rerun():
    first = json.loads((ROOT / 'results/manifest.json').read_text())
    second = json.loads((ROOT / 'results-repeat/manifest.json').read_text())
    assert len(first) >= 84
    assert first == second
    for file, expected in first.items():
        assert sha256(ROOT / 'results' / file) == expected
        assert sha256(ROOT / 'results-repeat' / file) == expected

@pytest.mark.xfail(strict=True, reason='AquaCrop 3.1.2 heat thresholds contradict installed crop.py comments; see evidence/heat-diagnostic.json')
def test_upstream_documented_heat_failure_boundary():
    from aquacrop import Crop
    from aquacrop.solution.temperature_stress import temperature_stress
    crop = Crop('Tomato', planting_date='05/01')
    heat, _ = temperature_stress(crop, crop.Tmax_lo, 20)
    assert heat == 0  # crop.py: temperature at which pollination completely fails
