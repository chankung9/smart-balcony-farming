"""Print installed package metadata and actual baseline output structure."""
from importlib.metadata import metadata, version
import inspect
import platform
import sys
from aquacrop import AquaCropModel, Soil, Crop, InitialWaterContent, IrrigationManagement
from aquacrop.utils import prepare_weather, get_filepath

print('Python:', sys.version, 'Platform:', platform.platform())
print('AquaCrop:', version('aquacrop'))
m = metadata('aquacrop')
for key in ('Requires-Python', 'License', 'License-Expression', 'Requires-Dist'):
    print(key, m.get_all(key))
print('run_model:', inspect.signature(AquaCropModel.run_model))
print('public getters:', [n for n in dir(AquaCropModel) if n.startswith('get_')])
soil = Soil('SandyLoam')
crop = Crop('Tomato', planting_date='05/01')
print('soil profile:', soil.profile.to_string())
print('crop:', vars(crop))
model = AquaCropModel('1979/05/01', '1979/07/29', prepare_weather(get_filepath('tunis_climate.txt')),
                     soil, crop, InitialWaterContent(value=['FC']),
                     irrigation_management=IrrigationManagement(1, SMT=[70]*4, AppEff=100),
                     off_season=True)
model.run_model(till_termination=True)
for name in ('water_storage', 'water_flux', 'crop_growth', 'final_stats'):
    table = getattr(model._outputs, name)
    print('\n', name, table.shape, list(table.columns))
    print(table.head(2).to_string(index=False))
    print(table.tail(2).to_string(index=False))
print('final crop_mature/dead:', model._init_cond.crop_mature, model._init_cond.crop_dead)
