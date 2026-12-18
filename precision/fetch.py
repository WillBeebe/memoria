"""Fetch model data only, pinned by repository revision."""
from run import REVS
from huggingface_hub import snapshot_download
for size, revision in REVS.items():
    print("Fetching",size,flush=True)
    snapshot_download("Qwen/Qwen3-"+size, revision=revision, max_workers=5,
                      allow_patterns=["model*.safetensors","*.json","*.jinja","merges.txt"])
    print("Ready",size,flush=True)
