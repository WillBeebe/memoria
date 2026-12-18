#!/usr/bin/env bash
set -euo pipefail
export HF_HOME=/tmp/hfcache
export HF_HUB_ENABLE_HF_TRANSFER=0
export OMP_NUM_THREADS=4
export HF_HUB_DISABLE_PROGRESS_BARS=1
python -m pip install -q --disable-pip-version-check 'transformers==4.56.1' 'accelerate==1.10.1' 'huggingface-hub>=0.34,<1' 'hf-xet>=1.1'
python -u fetch.py
for size in 8B 14B; do
    HF_HUB_OFFLINE=1 python -u run.py "$size" jobs.json "$size.jsonl"
done
echo DONE
python zeros.py jobs.json
for size in 8B 14B; do
    HF_HUB_OFFLINE=1 python -u run.py "$size" zeros.json "$size-zeros.jsonl"
done
echo CONTROLS_DONE
