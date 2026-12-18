"""Hold each lane fixed and replace all of its batch companions."""
import sys
from pathlib import Path
rows=Path(sys.argv[1]).read_text().splitlines()
for i in range(8):
    for j in range(8):
        print(rows[j if i==j else 8+j])
