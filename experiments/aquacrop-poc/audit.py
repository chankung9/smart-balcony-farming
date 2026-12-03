"""Capture installed source identity and reproduce a heat-response discrepancy."""
from importlib.metadata import distribution
import json
from pathlib import Path
import shutil
import aquacrop
from aquacrop import Crop
from aquacrop.solution.temperature_stress import temperature_stress
import pandas as pd
from run import ROOT, sha256, write_json

def main():
    folder = ROOT / 'evidence'
    folder.mkdir(exist_ok=True)
    package = Path(aquacrop.__file__).parent
    files = ['core.py', 'entities/crop.py', 'entities/soil.py', 'entities/output.py',
             'entities/irrigationManagement.py', 'entities/crops/crop_params.py',
             'timestep/check_if_model_is_finished.py', 'timestep/outputs_when_model_is_finished.py',
             'timestep/run_single_timestep.py', 'solution/temperature_stress.py',
             'solution/biomass_accumulation.py', 'solution/transpiration.py',
             'solution/harvest_index.py', 'solution/infiltration.py']
    write_json(folder / 'installed_source_hashes.json', {f: sha256(package / f) for f in files})
    dist = distribution('aquacrop')
    license_file = next(p for p in dist.files if str(p).endswith('/licenses/LICENSE'))
    shutil.copyfile(dist.locate_file(license_file), folder / 'AQUACROP-LICENSE.txt')
    (folder / 'package-metadata.txt').write_text(dist.read_text('METADATA'), encoding='utf-8')
    # Small self-contained source excerpts, with installed-package line numbers.
    excerpts = []
    for file, start, end in [('entities/crop.py', 105, 120), ('solution/temperature_stress.py', 46, 76),
                             ('timestep/check_if_model_is_finished.py', 30, 53),
                             ('timestep/run_single_timestep.py', 390, 407)]:
        lines = (package / file).read_text().splitlines()
        excerpts.append(f'\n### {file}\n' + '\n'.join(f'{i+1}: {lines[i]}' for i in range(start-1, min(end, len(lines)))))
    (folder / 'source-excerpts.txt').write_text('\n'.join(excerpts), encoding='utf-8')
    crop = Crop('Tomato', planting_date='05/01')
    tests = [{'maximum_temperature_c': t, 'minimum_temperature_c': 20,
              'native_pollination_heat_coefficient': float(temperature_stress(crop, t, 20)[0])}
             for t in [39, 40, 42.5, 45, 45.1, 46]]
    weather = pd.read_csv(ROOT / 'results/high_temperature/weather.csv')
    flowering = weather.iloc[35:77]
    diagnostic = {
        'note': 'Direct function diagnostic, not a daily exported observation or physical measurement.',
        'documented_onset_c': crop.Tmax_up, 'documented_complete_failure_c': crop.Tmax_lo,
        'tests': tests,
        'high_scenario_heat_days_dap_36_to_77': int((flowering.MaxTemp > crop.Tmax_up).sum()),
        'finding': 'At 42.5 C and 45 C the function returns 1 (no heat stress), contrary to crop parameter comments. No vendor patch applied.'}
    write_json(folder / 'heat-diagnostic.json', diagnostic)
    print(json.dumps(diagnostic, indent=2))
    first = json.loads((ROOT / 'results/manifest.json').read_text())
    second = json.loads((ROOT / 'results-repeat/manifest.json').read_text())
    comparison = {'artifacts_compared': len(first), 'all_equal': first == second,
                  'mismatches': sorted(k for k in first.keys() | second.keys() if first.get(k) != second.get(k)),
                  'first_manifest_sha256': sha256(ROOT / 'results/manifest.json'),
                  'repeat_manifest_sha256': sha256(ROOT / 'results-repeat/manifest.json')}
    write_json(folder / 'reproducibility.json', comparison)
    print(json.dumps(comparison, indent=2))

if __name__ == '__main__':
    main()
