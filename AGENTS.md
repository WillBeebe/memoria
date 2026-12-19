# Working on Memoria

Memoria is the source of truth for the predictive bank, the local CLI, the replay and the experiments. Start with [the README](README.md) and [the operating guide](docs/usage.md).

- Use Node 22+ and run `make test` for a local smoke test. No account, cloud compute, model, or package install is needed.
- Edit learning semantics in `shared.fari` and display precision in `precision/policy.fari`. Generated files under `runtime/` are checked in for offline readers. Run `make runtime` with the pinned compiler after editing Fari, then `make verify`. Review schema changes before mixing old and new snapshots.
- Keep rooms and sources separate. Preserve exact counters. Reserve full test histories before generating observations. The [numeric handoff](docs/handoff.md) uses a separate Fari bank in `handoff/votes.fari`. Run `make handoff` for its replay. A teacher vote is a forecast. It must never enter the observed event stream.
- Use `make compose` to replay the [separate-memory experiment](docs/composition.md). Keep the teacher blind to adjacent edges and the student blind to targets. Report single answers, model-predicted states and controller results separately.
- Run `make retrieve` for the [autonomous search study](docs/retrieval.md). Keep intended addresses local, seal search choices before preparing oracle maps and score exact paths separately from endpoints.
- Use `make beam` for [associative retrieval](beam/README.md). Keep search blind to the intended route. Compare missing and shifted receipts and preserve the rank-13 recovery test.
- Run `make flash` for the [paired reader test](docs/flash.md). Keep the ordinal rankings separate from likelihood scores. Never run the paid collector in offline checks.
- Run `make trust` for the [contributor study](trust/README.md). Keep contributor calibration separate from evaluation. Only verified outcomes may update `trust/trust.fari`. Preserve the frozen policy and separate peer advice from independent reports.
- Run `make domains` to audit [domain routing](domains/README.md). Keep topic prediction blind, store only historically resolved counts and score choices separately from forecasts. Never send the held events or hidden roles to the inference host.
- Run `make shift` for [dynamic expertise](shift/README.md). Choose before resolving the current round. Preserve cold starts, matched branches and unresolved latencies. Keep current forecasts off the inference host.
- Run `make curiosity` for [selective feedback](curiosity/README.md). Only resolve the active ticket. Keep hidden capabilities and counterfactual grades outside the reader. Preserve both panels and the first-contact equality check.
- Run `make budget` for [exploration budgets](budget/README.md). Seal all eight choices before any feedback. Keep the randomized fit separate from both held-out panels and preserve the independent replay.
- Use `make horizon` to rerun all [10,000 rounds](budget/long-run.md) locally. Preserve all 96-round prefixes and keep the full binary traces in ignored build output. Ordinary tests run one complete network and check the saved results.
- Use `make renew` for [repeated changes](renewal/README.md). Keep the controller blind to change dates and retain the matched calendar as a retrospective diagnostic. Verify per-topic budgets and all selected grades. Ordinary tests exercise one network.
- Run verification from the repository root. Ordinary tests replay recorded logits. New inference is optional and documented in [the study](docs/precision.md). Keep model files, live registries, user data and credentials out of Git.
- The public page is hosted under [fari.fyi/memoria/](https://fari.fyi/memoria/). Run `make verify`, then copy `build/site/` into the Fari checkout’s `site/memoria/` and run `python3 site/build.py --check` and `python3 site/build.py` there. Keep the Fari and Nectere entry points short. Link here for operating instructions.
