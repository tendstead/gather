#!/usr/bin/env python3
"""Delete exactly one registered synthetic fixture from the disposable test root."""
import json
from pathlib import Path
import sys
seed = json.load(sys.stdin)
root = Path('/library/media')
assert (root / '.gather-root').is_file()
path = Path(seed['missing_path'])
assert path.is_absolute() and not path.is_symlink()
assert path.resolve().is_relative_to(root.resolve())
assert path.is_file() and path.suffix == '.mp3'
path.unlink()
