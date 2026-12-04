"""Execute Go, export compact evidence and a static SVG using only the standard library."""
import csv
import io
import json
from pathlib import Path
import subprocess
from html import escape
from provider import ContainerWaterBalanceProvider

ROOT = Path(__file__).resolve().parent


def simulate():
    return subprocess.check_output(['go', 'run', '.', 'scenarios.json'], cwd=ROOT)


def artifacts(raw):
    runs = json.loads(raw)
    output = {'balances.json': raw}
    observations = {r['scenario']['name']: {m: [o.to_dict() for o in ContainerWaterBalanceProvider(r).observations(m)]
                    for m in ('soil_water_content', 'irrigation_depth', 'evapotranspiration')}
                    for r in runs[:1]}
    # One representative normalized series; all providers are verified by tests.
    output['observations.json'] = (json.dumps(observations, indent=2) + '\n').encode()
    buf = io.StringIO(newline='')
    writer = csv.writer(buf, lineterminator='\n')
    writer.writerow(['scenario', 'steps', 'final_vwc', 'irrigation_l', 'rain_l', 'et_l', 'drainage_l', 'overflow_l', 'max_step_residual_l', 'cumulative_residual_l'])
    svg = ['<svg xmlns="http://www.w3.org/2000/svg" width="900" height="510" viewBox="0 0 900 510">',
           '<rect width="900" height="510" fill="white"/>',
           '<g font-family="Arial,sans-serif" font-size="14" fill="#172b36">',
           '<text x="65" y="28" font-size="21">Container water balance — synthetic, uncalibrated</text>',
           '<text x="65" y="53">10 L substrate · initial VWC 0.40 · irrigation at 24 and 72 h</text>']
    for v in range(6):
        y = 350 - v * 56
        svg += [f'<path d="M65 {y}H850" stroke="#ddd"/>', f'<text x="25" y="{y+5}">{v/10:.1f}</text>']
    for h in range(0, 121, 24):
        x = 65 + h / 120 * 785
        svg.append(f'<text x="{x-10}" y="375">{h}</text>')
    svg += ['<text x="370" y="399">Elapsed hours (interval ends)</text>', '<text x="8" y="68">VWC (m³/m³)</text>']
    colors = ['#666666', '#0072b2', '#009e73', '#d55e00', '#cc79a7']
    for i, r in enumerate(runs):
        rows = r['records']; totals = {k: sum(b[k] for b in rows) for k in ('irrigation_l','rain_l','et_l','drainage_l','overflow_l')}
        residual = rows[0]['start_l'] + totals['irrigation_l'] + totals['rain_l'] - totals['et_l'] - totals['drainage_l'] - totals['overflow_l'] - rows[-1]['storage_l']
        writer.writerow([r['scenario']['name'], len(rows), format(rows[-1]['vwc'], '.12g'),
                         *[format(v, '.12g') for v in totals.values()],
                         format(max(abs(b['residual_l']) for b in rows), '.6g'), format(residual, '.6g')])
        points = [f"65,{350-r['config']['initial_vwc']*560}"]
        for j,b in enumerate(rows):
            x = 65 + (j+1)*r['scenario']['step_minutes']/60/120*785
            points.append(f"{x:.3f},{350-b['vwc']*560:.3f}")
        dash = ' stroke-dasharray="5 4"' if i == 4 else ''
        svg.append(f'<polyline points="{" ".join(points)}" fill="none" stroke="{colors[i]}" stroke-width="2"{dash}/>')
        x = 65 + (i % 3)*270; y = 430 + (i//3)*28
        svg.append(f'<path d="M{x} {y}h25" stroke="{colors[i]}" stroke-width="3"{dash}/><text x="{x+32}" y="{y+5}">{escape(r["scenario"]["name"])}</text>')
    svg += ['<text x="65" y="495">15-minute and hourly scheduled runs overlap at shared times.</text>', '</g></svg>']
    output['summary.csv'] = buf.getvalue().encode()
    output['comparison.svg'] = '\n'.join(svg).encode()
    return output


if __name__ == '__main__':
    output = ROOT / 'results'; output.mkdir(exist_ok=True)
    for name, data in artifacts(simulate()).items():
        (output / name).write_bytes(data)
    print((output / 'summary.csv').read_text())
