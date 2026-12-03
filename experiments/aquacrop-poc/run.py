"""Run five isolated, deterministic 90-day experiments and export evidence."""
import argparse
import hashlib
from importlib.metadata import version
import json
from pathlib import Path
import platform
import shutil
import sys

import numpy as np
import pandas as pd
from aquacrop import AquaCropModel, Soil, Crop, InitialWaterContent, IrrigationManagement
from aquacrop.utils import prepare_weather, get_filepath
from observation import METRICS
from providers import AquaCropProvider
from consumer import summarize

ROOT = Path(__file__).resolve().parent

def write_json(path, data):
    path.write_text(json.dumps(data, indent=2, allow_nan=False) + '\n', encoding='utf-8')

def sha256(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()

def validate_weather(weather, start, days):
    columns = ['MinTemp', 'MaxTemp', 'Precipitation', 'ReferenceET']
    if not set(columns + ['Date']).issubset(weather.columns):
        raise ValueError('Weather columns missing')
    if weather.Date.duplicated().any() or not weather.Date.is_monotonic_increasing:
        raise ValueError('Weather dates must be unique and ordered')
    selected = weather.loc[weather.Date.between(start, start + pd.Timedelta(days=days-1))].copy()
    if list(selected.Date) != list(pd.date_range(start, periods=days)):
        raise ValueError('Weather missing simulation dates')
    values = selected[columns].to_numpy(dtype=float)
    if not np.isfinite(values).all():
        raise ValueError('Weather contains missing/nonfinite values')
    if (selected.MinTemp > selected.MaxTemp).any() or (selected[['Precipitation', 'ReferenceET']] < 0).any().any():
        raise ValueError('Weather invalid temperature ordering or negative flux')
    return selected.reset_index(drop=True)

def balance(storage, flux, weather, dz, initial_th, initial_surface=0):
    """Total soil + surface water budget (mm), application efficiency fixed at 100%."""
    water = storage[[f'th{i+1}' for i in range(len(dz))]].to_numpy()
    soil_mm = (water * np.asarray(dz)).sum(axis=1) * 1000
    total = soil_mm + flux.surface_storage.to_numpy()
    initial = float(np.dot(initial_th, dz) * 1000 + initial_surface)
    delta = np.diff(np.r_[initial, total])
    net = (weather.Precipitation.to_numpy() + flux.IrrDay + flux.CR + flux.GwIn
           - flux.Runoff - flux.DeepPerc - flux.Es - flux.Tr)
    if 'TileDrain' in flux:
        net = net - flux.TileDrain
    return pd.DataFrame({'date': weather.Date, 'soil_storage_mm': soil_mm,
                         'surface_storage_mm': flux.surface_storage,
                         'delta_storage_mm': delta, 'net_inflow_mm': net,
                         'residual_mm': delta - net})

def run_scenario(name, config, settings, weather, out):
    start = pd.Timestamp(settings['start'])
    days = settings['days']
    # v3.1.2 stops when step_end_time reaches this exclusive boundary.
    end = start + pd.Timedelta(days=days)
    w = weather.copy(deep=True)
    w['Precipitation'] *= config.get('precipitation_multiplier', 1)
    for column in ('MinTemp', 'MaxTemp'):
        w[column] += config.get('temperature_offset_c', 0)
    selected_weather = validate_weather(w, start, days)
    kwargs = {'AppEff': 100, 'MaxIrr': 25, 'WetSurf': 100}
    if 'soil_moisture_targets' in config:
        kwargs['SMT'] = config['soil_moisture_targets']
    if config['irrigation_method'] == 3:
        kwargs['Schedule'] = pd.DataFrame({'Date': pd.date_range(start, end, freq=f"{config['interval_days']}D"),
                                          'Depth': config['depth_mm']})
    soil = Soil(settings['soil'])
    crop = Crop(settings['crop'], planting_date=start.strftime('%m/%d'))
    model = AquaCropModel(start.strftime('%Y/%m/%d'), end.strftime('%Y/%m/%d'), w,
                         soil, crop, InitialWaterContent(value=[settings['initial_water']]),
                         irrigation_management=IrrigationManagement(config['irrigation_method'], **kwargs),
                         off_season=True)
    # Pinned private API permits recording the actual initialized state for day-1 balance.
    model._initialize()
    initial_th = model._init_cond.th.copy()
    initial_surface = float(model._init_cond.surface_storage)
    profile = model._param_struct.Soil.profile.copy()
    dz = profile.dz.to_numpy()
    model.run_model(till_termination=True, initialize_model=False)
    tables = {'water_storage': model.get_water_storage().copy(),
              'water_flux': model.get_water_flux().copy(),
              'crop_growth': model.get_crop_growth().copy(),
              'final_stats': model.get_simulation_results().copy()}
    # Preserve native preallocated tables in raw exports. Only verified executed rows
    # enter observations/budgets. The final padding row is not a measurement of zero.
    s, f, g = (tables[key].iloc[:days].copy() for key in ('water_storage', 'water_flux', 'crop_growth'))
    for table in (s, f, g):
        if len(table) != days or list(table.time_step_counter) != list(range(days)):
            raise RuntimeError('Simulation did not execute every requested calendar day')
    out.mkdir(parents=True, exist_ok=True)
    for key in ('water_storage', 'water_flux', 'crop_growth'):
        padding = tables[key].iloc[days:]
        if len(padding) != 1 or not (padding.to_numpy() == 0).all():
            raise RuntimeError('Unexpected native padding; re-audit version-specific output handling')
    for key, table in tables.items():
        table.to_csv(out / f'{key}.csv', index=False)
        table.to_json(out / f'{key}.json', orient='records', date_format='iso', indent=2, double_precision=15)
    selected_weather.to_csv(out / 'weather.csv', index=False)
    profile.to_csv(out / 'soil_profile.csv', index=False)
    write_json(out / 'initial_state.json', {'theta_m3_m3': initial_th.tolist(),
               'surface_storage_mm': initial_surface, 'dz_m': dz.tolist()})
    budget = balance(s, f, selected_weather, dz, initial_th, initial_surface)
    budget.to_csv(out / 'water_balance.csv', index=False)
    provider = AquaCropProvider(s, f, g, start.isoformat() + '+00:00', dz, name)
    observations = [o.to_dict() for metric in METRICS for o in provider.observations(metric)]
    write_json(out / 'observations.json', observations)
    flattened = [{**o, 'spatial_context': json.dumps(o['spatial_context'], sort_keys=True)} for o in observations]
    pd.DataFrame(flattened).to_csv(out / 'observations.csv', index=False)
    summary = summarize({metric: provider for metric in METRICS})
    write_json(out / 'consumer_summary.json', summary)
    metadata = {
        'scenario': name, 'configuration': config, 'days': days,
        'native_rows': len(tables['water_storage']), 'excluded_padding_rows': 1,
        'initial_storage_mm': float(np.dot(initial_th, dz) * 1000),
        'profile_depth_m': float(sum(dz)), 'crop_calendar_type': int(crop.CalendarType),
        'crop_maturity_cd': float(crop.MaturityCD),
        'crop_mature': bool(model._init_cond.crop_mature), 'crop_dead': bool(model._init_cond.crop_dead),
        'harvest_rows': len(tables['final_stats']),
        'water_balance_max_abs_residual_mm': float(budget.residual_mm.abs().max()),
        'water_balance_cumulative_residual_mm': float(budget.residual_mm.sum()),
        'theta_min': float(s.filter(regex=r'^th\d+$').min().min()),
        'theta_max': float(s.filter(regex=r'^th\d+$').max().max()),
        'rain_mm': float(selected_weather.Precipitation.sum()),
        'irrigation_mm': float(f.IrrDay.sum()), 'et_mm': float((f.Es + f.Tr).sum()),
        'runoff_mm': float(f.Runoff.sum()), 'deep_percolation_mm': float(f.DeepPerc.sum()),
        'final_profile_theta': provider.observations('soil_water_content')[-1].value,
        'mean_transpiration_deficit_fraction': summary['transpiration_deficit_fraction']['mean'],
        'final_biomass_t_ha': float(g.biomass.iloc[-1] / 100),
        'current_dry_yield_t_ha': float(g.DryYield.iloc[-1]),
        'max_temperature_c': float(selected_weather.MaxTemp.max()),
        'days_above_pollination_heat_threshold': int((selected_weather.MaxTemp > crop.Tmax_up).sum()),
        'pollination_heat_threshold_c': float(crop.Tmax_up),
    }
    write_json(out / 'metadata.json', metadata)
    print(json.dumps(metadata, allow_nan=False))
    return metadata

def main():
    parser = argparse.ArgumentParser()
    parser.add_argument('--output', type=Path, default=ROOT / 'results')
    args = parser.parse_args()
    if version('aquacrop') != '3.1.2':
        raise RuntimeError('Adapter audited for aquacrop==3.1.2 only')
    settings = json.loads((ROOT / 'scenarios.json').read_text())
    args.output.mkdir(parents=True, exist_ok=True)
    bundled = Path(get_filepath(settings['weather_file']))
    shutil.copyfile(bundled, args.output / settings['weather_file'])
    weather = prepare_weather(str(bundled))
    metadata = [run_scenario(name, config, settings, weather, args.output / name)
                for name, config in settings['scenarios'].items()]
    write_json(args.output / 'comparison.json', metadata)
    pd.DataFrame(metadata).drop(columns='configuration').to_csv(args.output / 'comparison.csv', index=False)
    write_json(args.output / 'environment.json', {'python': sys.version, 'platform': platform.platform(),
               'aquacrop': version('aquacrop'), 'numpy': version('numpy'), 'pandas': version('pandas'),
               'weather_sha256': sha256(bundled), 'scenarios_sha256': sha256(ROOT / 'scenarios.json')})
    hashes = {p.relative_to(args.output).as_posix(): sha256(p) for p in sorted(args.output.rglob('*'))
              if p.is_file() and p.name != 'manifest.json'}
    write_json(args.output / 'manifest.json', hashes)
    print(f'Exported {len(hashes)} artifacts to {args.output}')

if __name__ == '__main__':
    main()
