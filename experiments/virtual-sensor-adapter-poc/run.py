"""Generate deterministic, offline comparison artifacts from committed model output."""
import csv
import io
import json
from pathlib import Path
import sys

from adapter import SensorConfig, VirtualSensorProvider

ROOT = Path(__file__).resolve().parent
sys.path.append(str(ROOT.parent / 'container-water-balance-poc'))
from provider import ContainerWaterBalanceProvider


def artifacts():
    runs = json.loads((ROOT.parent / 'container-water-balance-poc' / 'results' / 'balances.json').read_text(encoding='utf-8'))
    run = next(run for run in runs if run['scenario']['name'] == 'scheduled_irrigation')
    config = SensorConfig(**json.loads((ROOT / 'config.json').read_text(encoding='utf-8')))
    provider = ContainerWaterBalanceProvider(run)
    truth = provider.observations('soil_water_content')
    measured = VirtualSensorProvider(provider, config).observations('soil_water_content')
    output = io.StringIO(newline='')
    writer = csv.writer(output, lineterminator='\n')
    writer.writerow(['timestamp', 'temporal_resolution', 'unit', 'model_truth', 'synthetic_reading', 'quality_status'])
    for a, b in zip(truth, measured):
        writer.writerow([a.timestamp, a.temporal_resolution, a.unit, a.value, b.value, b.quality_status])

    svg = [
        '<svg xmlns="http://www.w3.org/2000/svg" width="900" height="440" viewBox="0 0 900 440">',
        '<rect width="900" height="440" fill="white"/>',
        '<g font-family="Arial,sans-serif" font-size="14" fill="#172b36">',
        '<text x="65" y="25" font-size="20">Synthetic soil moisture, uncalibrated</text>',
        '<text x="65" y="46">Scheduled irrigation; interval-end model output and virtual readings</text>',
    ]
    for tick in range(6):
        y = 345 - tick * 54
        svg.extend([f'<path d="M65 {y}H850" stroke="#ddd"/>',
                    f'<text x="25" y="{y+5}">{tick/10:.1f}</text>'])
    for hour in range(0, 121, 24):
        x = 65 + hour / 120 * 785
        svg.append(f'<text x="{x-8:.1f}" y="367">{hour}</text>')
    svg.extend(['<text x="370" y="390">Elapsed hours (interval ends)</text>',
                '<text x="5" y="65">VWC (m3/m3)</text>'])
    points = []
    for index, row in enumerate(truth):
        x = 65 + (index + 1) / len(truth) * 785
        points.append(f'{x:.2f},{345 - row.value * 540:.2f}')
    svg.append(f'<polyline points="{" ".join(points)}" fill="none" stroke="#0072b2" stroke-width="2"/>')
    for index, row in enumerate(measured):
        if row.quality_status == 'valid':
            x = 65 + (index + 1) / len(measured) * 785
            y = 345 - row.value * 540
            svg.append(f'<circle cx="{x:.2f}" cy="{y:.2f}" r="2" fill="#d55e00"/>')
    svg.extend(['<path d="M65 415h25" stroke="#0072b2" stroke-width="2"/>',
                '<text x="97" y="420">Model truth</text>',
                '<circle cx="250" cy="415" r="3" fill="#d55e00"/>',
                '<text x="260" y="420">Synthetic reading (missing/invalid omitted)</text>',
                '</g></svg>'])
    return {'comparison.csv': output.getvalue().encode('utf-8'),
            'comparison.svg': ('\n'.join(svg) + '\n').encode('utf-8')}


if __name__ == '__main__':
    output = ROOT / 'results'
    output.mkdir(exist_ok=True)
    for name, content in artifacts().items():
        (output / name).write_bytes(content)
        print(f'Wrote {name}')
