"""Build the local books study input. Native replay has no Python dependency."""

import argparse
import hashlib
import json
from pathlib import Path
import subprocess

import pyarrow.parquet as parquet

REVISION = "217f9837c7bc0f95e57984ffbfead40939abc451"
BASE = f"https://huggingface.co/datasets/fla-hub/pg19/resolve/{REVISION}/data"
SHARDS = (
    "5a1c6de7ffa99c9176bfa31c723327184f2e1a244cf9cc590b490e64757e1670",
    "7bd8867cb2f20f3815603cc6091dd8a4ec91226f908b9157567e1f9ade71cb2e",
    "e45e89a9e509cb44588545929ac89f998f64b9fa0772e2784df47d2080c83245",
    "1c23018b3f7fbb47cf14743c37061f3d441b8cd1fabb6757b41acebce32a8df5",
    "eb61ab17d2b988bbe02811accced376def57cff2b64ead9120b9bd35d165950e",
    "9ca7d83a0bd560bf457b98200d5c69361880200e98dfb264cb08133675d886ea",
    "0e1eb5b403c62cbcecd852ac64c8c5bde30c03b7fd8d88ee7d0e7f447a1f855b",
    "32df9aa0a5f9a8e63b6b81a8dbde490674f9974268c6491445ce39366cff029c",
    "c487eb5d21d65ae1fb57388747ce00e7f7706a9f663008323728200454a380c2",
)
CATALOG_PIN = "0ca4519ce508d6a414cee16e47f002238be4bafd117024e939fc7e23516c9785"
TEXTS_PIN = "93ad025e56d216a5fc54362a25aa1e91856887a4a38bc26e5fbea6861476aaf4"

# Fixed Gutenberg IDs across these shards for which the catalog did not
# report both Type=Text and Language=en, including missing entries.
EXCLUDED = {
    114, 2322, 2887, 3100, 10814, 12949, 20829, 23484, 27545, 28520,
    29124, 30156, 30360, 33128, 33197, 33311, 33786,
}


def fetch(directory):
    paths = []
    for index, expected in enumerate(SHARDS):
        path = directory / f"train-{index:05}-of-00023.parquet"
        source = path
        if not path.exists():
            source = path.with_suffix(".part")
            subprocess.run(
                ["curl", "-fsSL", "--retry", "3", "-o", source, f"{BASE}/{path.name}"],
                check=True,
            )
        with source.open("rb") as src:
            if hashlib.file_digest(src, "sha256").hexdigest() != expected:
                raise ValueError(f"unexpected SHA-256 for {source}")
        if source != path:
            source.replace(path)
        paths.append(path)
    return paths


def records(paths):
    for path in paths:
        with parquet.ParquetFile(path) as shard:
            for batch in shard.iter_batches(batch_size=8):
                yield from batch.to_pylist()


def acquire(directory):
    texts = directory / "texts"
    catalog = directory / "catalog.jsonl"
    texts.mkdir(parents=True, exist_ok=True)
    if any(texts.iterdir()) or catalog.exists():
        raise ValueError(f"expected no existing texts or catalog in {directory}")

    paths = fetch(directory)
    titles, urls, hashes = set(), set(), set()
    combined = hashlib.sha256()
    with catalog.open("xb") as index:
        for book in records(paths):
            title, url = book["short_book_title"], book["url"]
            key = " ".join(title.casefold().split())
            if int(url.rsplit("/", 1)[1]) in EXCLUDED or not key:
                continue
            if key in titles or url in urls or book["publication_date"] >= 1919:
                continue
            raw = book["text"].encode("utf-8")
            digest = hashlib.sha256(raw).digest()
            if len(raw) < 16384 or digest in hashes:
                continue
            titles.add(key)
            urls.add(url)
            hashes.add(digest)
            combined.update(digest)
            number = len(hashes)
            with (texts / f"{number:05}.txt").open("xb") as out:
                out.write(raw)
            row = {"id": number, "title": title, "url": url}
            index.write(json.dumps(row, ensure_ascii=False).encode("utf-8") + b"\n")
            if number % 1000 == 0:
                print(f"{number} texts", flush=True)
            if number == 10000:
                break
        else:
            raise ValueError("insufficient eligible texts")
    if combined.hexdigest() != TEXTS_PIN or hashlib.sha256(catalog.read_bytes()).hexdigest() != CATALOG_PIN:
        raise ValueError("selected texts or catalog differ from the study")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("directory", type=Path, help="local directory outside the repository")
    acquire(parser.parse_args().directory)
