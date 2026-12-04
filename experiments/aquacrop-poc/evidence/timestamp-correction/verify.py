"""Verify corrected artifacts against the main revision before this correction."""
from datetime import datetime, timedelta, timezone
import hashlib
import json
from pathlib import Path
import subprocess

ROOT = Path(__file__).resolve().parents[2]
BASE = 'd422f29474893155d66e9f47a13b6bbd8caa0c2c'

def previous(path):
    return json.loads(subprocess.check_output([
        'git', 'show', f'{BASE}:experiments/aquacrop-poc/{path}'], cwd=ROOT))

def sha(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()

first = json.loads((ROOT / 'results/manifest.json').read_text())
repeat = json.loads((ROOT / 'results-repeat/manifest.json').read_text())
old = previous('results/manifest.json')
assert first == repeat
for name, digest in first.items():
    assert sha(ROOT / 'results' / name) == digest
    assert sha(ROOT / 'results-repeat' / name) == digest
changed = sorted(name for name in first if first[name] != old[name])
expected = sorted(f'{scenario}/observations.{ext}'
                  for scenario in previous('scenarios.json')['scenarios']
                  for ext in ('json', 'csv'))
assert changed == expected, changed
count = 0
for name in changed:
    if not name.endswith('.json'):
        continue
    before = previous('results/' + name)
    after = json.loads((ROOT / 'results' / name).read_text())
    assert len(before) == len(after) == 540
    for a, b in zip(before, after):
        assert datetime.fromisoformat(b['timestamp']) == datetime.fromisoformat(a['timestamp']) + timedelta(days=1)
        clean = dict(b)
        clean['timestamp'] = a['timestamp']
        clean['spatial_context'] = dict(b['spatial_context'])
        del clean['spatial_context']['time_semantics']
        del clean['spatial_context']['timestamp_basis']
        assert a == clean  # Exact numerical equality, including nulls and provenance.
        count += 1
result = {
    'checked_utc': datetime.now(timezone.utc).isoformat(),
    'base_main_sha': BASE,
    'poc_implementation_sha': 'a7e23b8c68deefc6bca44fa89690901c08e3b940',
    'artifacts_compared_per_run': len(first),
    'independent_runs_identical': True,
    'unchanged_artifacts_vs_main': len(first) - len(changed),
    'changed_artifacts': changed,
    'observations_with_exactly_unchanged_values': count,
    'only_observation_changes': 'timestamp +1 day; time_semantics and timestamp_basis context',
    'first_manifest_sha256': sha(ROOT / 'results/manifest.json'),
    'repeat_manifest_sha256': sha(ROOT / 'results-repeat/manifest.json'),
}
subprocess.run(['git', 'merge-base', '--is-ancestor', result['poc_implementation_sha'], BASE], cwd=ROOT, check=True)
destination = Path(__file__).with_name('verification.json')
destination.write_text(json.dumps(result, indent=2) + '\n', encoding='utf-8')
print(json.dumps(result, indent=2))
