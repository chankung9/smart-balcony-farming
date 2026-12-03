"""Run a command and save exact argv, cwd, timestamps, exit status and merged output."""
import datetime
import json
from pathlib import Path
import subprocess
import sys

if __name__ == '__main__':
    destination = Path(sys.argv[1])
    command = sys.argv[2:]
    destination.parent.mkdir(parents=True, exist_ok=True)
    started = datetime.datetime.now(datetime.timezone.utc).isoformat()
    result = subprocess.run(command, stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
    output = result.stdout.decode('utf-8', errors='replace')
    destination.write_text(output, encoding='utf-8')
    destination.with_suffix('.command.json').write_text(json.dumps({
        'argv': command, 'cwd': str(Path.cwd()), 'started_utc': started,
        'finished_utc': datetime.datetime.now(datetime.timezone.utc).isoformat(),
        'exit_code': result.returncode,
    }, indent=2), encoding='utf-8')
    print(output)
    sys.exit(result.returncode)
