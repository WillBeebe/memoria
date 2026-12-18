"""Render the Memoria subpage from verified snapshots and scores."""
import json
import re
import shutil
import subprocess
from urllib.parse import urljoin
from pathlib import Path

out = Path("build/site")
out.mkdir(exist_ok=True)
summary = json.loads(Path("build/precision/summary.json").read_text())
scale = json.loads(Path("build/scale/build/score.json").read_text())
root = Path("build/extended-root").read_text().strip()
template = Path("site/index.html").read_text()
widths, labels, cards, rules, rows = [], [], [], [], []
for d in range(6):
    output = subprocess.check_output(
        ["node", "share.cjs", "predict", root, "second00", "CABBAC", "--decimals", str(d)]
    )
    sample = json.loads(output)
    assert sample["counts"] == [4155, 667, 648] and sample["prediction"] == "A"
    rates = re.findall(r'([0-9.]+%)', sample["prompt"])
    assert len(rates) == 3
    widths.append(f'<input id="p{d}" name="places" type="radio"{" checked" if d==2 else ""}>')
    labels.append(f'<label for="p{d}">{d}</label>')
    rules.append(f'#p{d}:checked~.options [for=p{d}]{{color:#102824;background:#9aeaca}}'
                 f'#p{d}:checked~.readings .d{d}{{display:grid}}'
                 f'#p{d}:focus-visible~.options [for=p{d}]{{outline:3px solid #ffc577}}')
    contents = []
    for symbol, n, rate in zip('ABC', sample["counts"], rates, strict=True):
        contents.append(f'<b>{symbol}</b><span>{n:,}</span><i style="--n:{100*n/sample["evidence"]:.3f}%"></i><strong>{rate}</strong>')
    cards.append(f'<div class="rates d{d}">{"".join(contents)}</div>')
    small, large = (summary[name]["rows"][d] for name in ("8b-bf16", "14b-bf16"))
    rows.append(f'<tr><th scope="row">{d}</th><td>{small["meanTokens"]}</td>'
                f'<td>{small["correct"]}</td><td>{small["padding"]["correct"]}</td>'
                f'<td>{large["correct"]}</td><td>{large["padding"]["correct"]}</td></tr>')
for name, value in dict(inputs=widths, labels=labels, cards=cards, rules=rules, rows=rows).items():
    template = template.replace("@"+name+"@", "\n".join(value))
assert scale["fari4096"]["natural"] == 191 and scale["qwen4096"]["natural"] == 155
assert not re.search(r'@[a-z]+@',template)
base = re.search(r'<base href="([^"]+)">', template)[1]
for entry in ("https://fari.fyi/memoria", "https://fari.fyi/memoria/"):
    for asset in ("memoria.svg", "replay.html"):
        assert f'./{asset}' in template
        assert urljoin(urljoin(entry, base), "./"+asset) == "https://fari.fyi/memoria/"+asset
(out/"index.html").write_text(template)
shutil.copyfile("assets/memoria.svg", out/"memoria.svg")
shutil.copyfile("build/Memory.html", out/"replay.html")
print("Generated the Memoria site and replay.")
