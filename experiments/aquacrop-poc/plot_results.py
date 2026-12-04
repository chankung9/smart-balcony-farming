"""Create a static review figure from saved executed rows; never reruns the model."""
import os
from pathlib import Path
ROOT = Path(__file__).resolve().parent
os.environ.setdefault('MPLCONFIGDIR', str(ROOT / '.tmp' / 'matplotlib'))
import matplotlib
matplotlib.use('Agg')
import matplotlib.pyplot as plt
import pandas as pd

names = ['baseline', 'no_irrigation', 'scheduled_irrigation', 'water_stress', 'high_temperature']
fig, axes = plt.subplots(2, 2, figsize=(12, 7.5), constrained_layout=True)
for name in names:
    folder = ROOT / 'results' / name
    water = pd.read_csv(folder / 'water_storage.csv').iloc[:90]
    flux = pd.read_csv(folder / 'water_flux.csv').iloc[:90]
    growth = pd.read_csv(folder / 'crop_growth.csv').iloc[:90]
    dates = pd.to_datetime(pd.read_csv(folder / 'weather.csv').Date)
    style = '--' if name == 'high_temperature' else '-'
    values = [water.filter(regex=r'^th\d+$').mean(axis=1), flux.IrrDay.cumsum(),
              (flux.Es + flux.Tr).cumsum(), growth.biomass / 100]
    for ax, value in zip(axes.flat, values):
        ax.plot(dates, value, style, label=name.replace('_', ' '), linewidth=1.7)
for ax, title, unit in zip(axes.flat,
        ['Whole-profile soil water content', 'Cumulative irrigation depth', 'Cumulative evapotranspiration', 'Accumulated biomass'],
        ['m³/m³', 'mm', 'mm', 't/ha']):
    ax.set_title(title)
    ax.set_ylabel(unit)
    ax.grid(alpha=.2)
    ax.tick_params(axis='x', rotation=20)
axes[0, 0].legend(fontsize=8)
fig.suptitle('AquaCrop 3.1.2 • simulated Tomato • Tunis example • 90 days\nHigh temperature overlaps baseline; these are not balcony measurements.', fontsize=13)
destination = ROOT / 'evidence/comparison.png'
fig.savefig(destination, dpi=160)
print(destination)
