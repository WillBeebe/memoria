"""Formatting control. Display rounded integer percentages with fixed trailing zeroes."""
import hashlib
import json
import re
import sys
from pathlib import Path

path=Path(sys.argv[1])
data=json.loads(path.read_text())
assert len(data)==544
padded=[]
for variants in data[:256]:
    padded.append([re.sub(r'(\d+)%',lambda m:m[1]+('.'+'0'*d if d else '')+'%',variants[0]) for d in range(6)])
s=json.dumps(padded,separators=(',',':'))+'\n'
path.with_name('zeros.json').write_text(s)
print(hashlib.sha256(s.encode()).hexdigest())
