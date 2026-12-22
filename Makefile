GO ?= go
.PHONY: all native test replay verify test-mater legacy-test legacy-verify legacy-replay legacy-runtime
all: native
runtime: native
native:
	mkdir -p build
	CGO_ENABLED=0 $(GO) build -o build/memoria ./cmd/memoria
test:
	CGO_ENABLED=0 $(GO) test ./...
replay:
	CGO_ENABLED=0 $(GO) run ./cmd/replay
verify: native test
	CGO_ENABLED=0 $(GO) vet ./...
	CGO_ENABLED=0 $(GO) run ./cmd/replay -fari > build/replay.fari
test-mater:
	GOWORK=off GOPROXY=off $(GO) -C mater test -race -count=1 ./...
	GOWORK=off GOPROXY=off CGO_ENABLED=0 $(GO) -C mater vet ./...

.PHONY: reach reach-policy conditional
reach:
	mkdir -p build
	CGO_ENABLED=0 $(GO) run ./reach/cmd/replay
	cmp reach/summary.csv build/reach/summary.csv
reach-policy:
	mkdir -p build
	"$${FARIC:-faric}" go -package policy reach/policy.fari > build/reach-policy.go.txt
	cmp reach/internal/policy/policy_gen.go build/reach-policy.go.txt
conditional: beam
	$(NODE) beam/conditional/replay.cjs

# Optional historical studies and website generation.
NODE ?= node
.PHONY: budget-fit budget curiosity shift domains trust flash beam retrieve compose handoff runtime
legacy-test:
	$(NODE) test.cjs
	$(NODE) handoff/test.cjs
	$(NODE) compose/test.cjs
	$(NODE) retrieve/test.cjs
	$(NODE) beam/test.cjs
	$(NODE) trust/test.cjs
	$(NODE) domains/test.cjs
	$(NODE) shift/test.cjs
	$(NODE) curiosity/test.cjs
	$(NODE) budget/test.cjs
	$(NODE) budget/horizon-test.cjs
	$(NODE) renewal/test.cjs
	$(NODE) intrinsic/test.cjs
	$(NODE) targeting/test.cjs
	$(NODE) local/test.cjs
	$(NODE) efficiency/test.cjs
	$(NODE) recall/test.cjs
	$(NODE) recall/veto-test.cjs
	$(NODE) links/test.cjs
	$(NODE) localtrust/test.cjs
	$(NODE) adaptive/test.cjs
legacy-verify:
	bash verify.sh
legacy-runtime:
	bash build.sh --update
legacy-replay:
	bash verify.sh --replay
handoff:
	bash handoff/verify.sh
compose:
	bash compose/verify.sh
retrieve:
	bash retrieve/verify.sh
beam:
	bash beam/verify.sh
flash: beam
	bash flash/verify.sh
trust: flash
	bash trust/verify.sh
domains:
	bash domains/verify.sh
shift:
	bash shift/verify.sh
curiosity:
	bash curiosity/verify.sh
budget-fit:
	$(NODE) budget/train.cjs
	cmp build/budget/model.json budget/results/model.json
budget: budget-fit
	bash budget/verify.sh --fitted
.PHONY: horizon horizon-audit horizon-check
horizon:
	$(NODE) budget/horizon.cjs
	$(MAKE) horizon-check
horizon-audit:
	$(NODE) budget/horizon-audit.cjs
horizon-check: horizon-audit
	CGO_ENABLED=0 $(GO) run ./budget/cmd/horizon
	cmp build/horizon/score.json budget/results/horizon.json
.PHONY: renew renew-test renew-audit renew-score
renew: renew-test
	$(NODE) renewal/run.cjs
	$(MAKE) renew-audit
	$(MAKE) renew-score
renew-test:
	$(NODE) renewal/test.cjs
renew-audit:
	$(NODE) renewal/audit.cjs
renew-score:
	CGO_ENABLED=0 $(GO) run ./renewal/cmd/score
	cmp build/renewal/score.json renewal/results/score.json
.PHONY: intrinsic intrinsic-fit intrinsic-test intrinsic-audit intrinsic-score
intrinsic: intrinsic-fit intrinsic-test
	$(NODE) intrinsic/run.cjs
	$(NODE) intrinsic/run.cjs --longer
	$(MAKE) intrinsic-audit
	$(MAKE) intrinsic-score
intrinsic-fit:
	$(NODE) intrinsic/train.cjs
	cmp build/intrinsic/model.json intrinsic/results/model.json
	$(NODE) intrinsic/train.cjs --longer
	cmp build/intrinsic/longer.json intrinsic/results/longer.json
intrinsic-test:
	$(NODE) intrinsic/test.cjs
intrinsic-audit:
	$(NODE) intrinsic/audit.cjs
	$(NODE) intrinsic/audit.cjs --longer
intrinsic-score:
	CGO_ENABLED=0 $(GO) run ./intrinsic/cmd/score
	cmp build/intrinsic/score.json intrinsic/results/score.json
	CGO_ENABLED=0 $(GO) run ./intrinsic/cmd/score --longer
	cmp build/intrinsic-long/score.json intrinsic/results/long-score.json
.PHONY: intrinsic-reference
intrinsic-reference:
	$(CXX) -O3 -std=c++17 -Wall -Wextra intrinsic/reference.cpp -o build/independent
	CGO_ENABLED=0 $(GO) run ./intrinsic/cmd/reference
.PHONY: intrinsic-proof
intrinsic-proof: intrinsic-audit intrinsic-reference

.PHONY: targeting targeting-fit targeting-development
targeting-fit:
	$(NODE) targeting/train.cjs
	cmp build/targeting/model.json targeting/results/model.json
targeting-development: targeting-fit
	$(NODE) targeting/develop.cjs >build/targeting/development.json
	cmp build/targeting/development.json targeting/results/development.json
	$(NODE) targeting/develop.cjs --gated >build/targeting/gated.json
	cmp build/targeting/gated.json targeting/results/gated.json
targeting: targeting-fit
	$(NODE) targeting/test.cjs
	$(NODE) targeting/run.cjs
	$(NODE) targeting/transfer.cjs
	CGO_ENABLED=0 $(GO) run ./targeting/cmd/score
	cmp build/targeting/score.json targeting/results/score.json

.PHONY: adaptive adaptive-fit adaptive-development
adaptive-fit:
	$(NODE) adaptive/train.cjs
	cmp build/adaptive/model.json adaptive/results/model.json
adaptive-development: adaptive-fit
	$(NODE) adaptive/develop.cjs >build/adaptive/dev.json
	cmp build/adaptive/dev.json adaptive/results/dev.json
adaptive: adaptive-fit
	$(NODE) adaptive/test.cjs
	$(NODE) adaptive/run.cjs
	CGO_ENABLED=0 $(GO) run ./adaptive/cmd/score
	cmp build/adaptive/score.json adaptive/results/score.json

.PHONY: localtrust localtrust-development
localtrust-development:
	mkdir -p build/localtrust
	$(NODE) localtrust/develop.cjs >build/localtrust/dev.json
	cmp build/localtrust/dev.json localtrust/results/dev.json
	$(NODE) localtrust/develop.cjs --reset >build/localtrust/reset.json
	cmp build/localtrust/reset.json localtrust/results/reset.json
	$(NODE) localtrust/develop.cjs --tempered >build/localtrust/tempered.json
	cmp build/localtrust/tempered.json localtrust/results/tempered.json
localtrust:
	$(NODE) localtrust/test.cjs
	$(NODE) localtrust/run.cjs
	CGO_ENABLED=0 $(GO) run ./localtrust/cmd/score
	cmp build/localtrust/score.json localtrust/results/score.json

.PHONY: links links-development
links-development:
	mkdir -p build/links
	$(NODE) links/develop.cjs >build/links/dev.json
	cmp build/links/dev.json links/results/dev.json
links:
	$(NODE) links/test.cjs
	$(NODE) links/run.cjs
	CGO_ENABLED=0 $(GO) run ./links/cmd/score
	cmp build/links/score.json links/results/score.json

.PHONY: recall recall-development
recall-development:
	mkdir -p build/recall
	$(NODE) recall/develop.cjs >build/recall/dev.json
	cmp build/recall/dev.json recall/results/dev.json
recall:
	$(NODE) recall/test.cjs
	$(NODE) recall/run.cjs
	CGO_ENABLED=0 $(GO) run ./recall/cmd/score
	cmp build/recall/score.json recall/results/score.json

.PHONY: recall-veto
recall-veto:
	$(NODE) recall/veto-test.cjs
	$(NODE) recall/run.cjs --veto
	CGO_ENABLED=0 $(GO) run ./recall/cmd/score --veto
	cmp build/recall/veto.json recall/results/veto.json

.PHONY: efficiency efficiency-development
efficiency-development:
	mkdir -p build/efficiency
	$(NODE) efficiency/develop.cjs >build/efficiency/dev.json
	cmp build/efficiency/dev.json efficiency/results/dev.json
efficiency:
	$(NODE) efficiency/test.cjs
	$(NODE) efficiency/run.cjs
	CGO_ENABLED=0 $(GO) run ./efficiency/cmd/score
	cmp build/efficiency/score.json efficiency/results/score.json

.PHONY: local local-scale local-development
local-scale:
	mkdir -p build/local
	$(NODE) local/scale.cjs >build/local/scale.json
	cmp build/local/scale.json local/results/scale.json
local-development:
	mkdir -p build/local
	$(NODE) local/develop.cjs >build/local/dev.json
	cmp build/local/dev.json local/results/dev.json
	$(NODE) local/develop.cjs --star >build/local/star.json
	cmp build/local/star.json local/results/star.json
	$(NODE) local/develop.cjs --region >build/local/region.json
	cmp build/local/region.json local/results/region.json
	$(NODE) local/develop.cjs --support >build/local/support.json
	cmp build/local/support.json local/results/support.json
	$(NODE) local/develop.cjs --pilot >build/local/pilot.json
	cmp build/local/pilot.json local/results/pilot.json
local: local-scale
	$(NODE) local/test.cjs
	$(NODE) local/run.cjs
	CGO_ENABLED=0 $(GO) run ./local/cmd/score
	cmp build/local/score.json local/results/score.json

.PHONY: local-background local-direct
local-background:
	mkdir -p build/local
	$(NODE) local/background.cjs >build/local/background.json
	cmp build/local/background.json local/results/background.json
local-direct:
	mkdir -p build/local
	$(NODE) local/direct.cjs >build/local/matched.json
	cmp build/local/matched.json local/results/matched.json

.PHONY: pulse pulse-test pulse-rules
pulse-test:
	go test ./pulse/...
	go vet ./pulse/...
	go test -race -short ./pulse/...
pulse-rules:
	mkdir -p build
	"$${FARIC:-faric}" go -package rules pulse/policy.fari >build/pulse-rules.txt
	cmp build/pulse-rules.txt pulse/rules/policy_gen.go
	"$${FARIC:-faric}" go -package receipts pulse/receipts.fari >build/pulse-receipts.txt
	cmp build/pulse-receipts.txt pulse/receipts/rules_gen.go
	"$${FARIC:-faric}" table pulse/receipts.fari >build/pulse-table.json
	cmp build/pulse-table.json pulse/receipts/table.json
pulse: pulse-test
	mkdir -p build
	go run ./pulse/cmd/replay
	go run ./pulse/cmd/replay -score build/pulse-score.json
	cmp build/pulse-score.json pulse/results/score.json

.PHONY: pulse-page
pulse-page: pulse-rules
	"$${FARIC:-faric}" css pulse/theme.fari >build/pulse.css
	go run ./pulse/cmd/report >build/Pulse.html
	mkdir -p build/site
	cp build/Pulse.html build/site/pulse.html

.PHONY: speculate speculate-test speculate-rules
speculate-test:
	go test ./pulse/... ./speculate/...
	go vet ./pulse/... ./speculate/...
	go test -race -short ./pulse/... ./speculate/...
speculate-rules:
	mkdir -p build
	"$${FARIC:-faric}" go -package rules speculate/policy.fari >build/speculation-rules.txt
	cmp build/speculation-rules.txt speculate/rules/policy_gen.go
speculate: speculate-test
	mkdir -p build/speculate
	go build -o build/speculate/lab ./speculate/cmd/lab
	build/speculate/lab train
	cmp build/speculate/memory.json speculate/results/memory.json
	build/speculate/lab forecast
	build/speculate/lab near
	cmp build/speculate/near.json speculate/results/near.json
	build/speculate/lab score
	cmp build/speculate/score.json speculate/results/score.json
	build/speculate/lab follow
	cmp build/speculate/follow.json speculate/results/follow.json
	build/speculate/lab replicate
	cmp build/speculate/replication.json speculate/results/replication.json

.PHONY: speculate-page
speculate-page: speculate-rules
	mkdir -p build/speculate build/site
	"$${FARIC:-faric}" css pulse/theme.fari >build/speculate/theme.css
	"$${FARIC:-faric}" css speculate/view.fari >>build/speculate/theme.css
	go run ./speculate/cmd/report >build/Speculate.html
	cp build/Speculate.html build/site/speculate.html

.PHONY: neighborhood neighborhood-test neighborhood-rules neighborhood-page
neighborhood-test:
	go test ./neighborhood/...
	go vet ./neighborhood/...
	go test -race ./neighborhood/...
neighborhood-rules:
	mkdir -p build/neighborhood
	"$${FARIC:-faric}" go -package policy neighborhood/policy.fari >build/neighborhood/policy.txt
	cmp build/neighborhood/policy.txt neighborhood/internal/policy/policy_gen.go
neighborhood: neighborhood-test
	mkdir -p build/neighborhood
	go build -o build/neighborhood/lab ./neighborhood/cmd/experiment
	build/neighborhood/lab train
	cmp build/neighborhood/room.json neighborhood/results/room.json
	cmp build/neighborhood/calibration.json neighborhood/results/calibration.json
	build/neighborhood/lab score
	cmp build/neighborhood/score.json neighborhood/results/score.json
	build/neighborhood/lab peers
	cmp build/neighborhood/peers.json neighborhood/results/peers.json
	build/neighborhood/lab spread
	cmp build/neighborhood/spread.json neighborhood/results/spread.json
neighborhood-page: neighborhood-rules
	mkdir -p build/site
	"$${FARIC:-faric}" css pulse/theme.fari >build/neighborhood/style.css
	"$${FARIC:-faric}" css neighborhood/view.fari >>build/neighborhood/style.css
	go run ./neighborhood/cmd/report >build/Neighborhood.html
	cp build/Neighborhood.html build/site/neighborhood.html

.PHONY: partners partners-test partners-rules partners-page
partners-test:
	go test ./neighborhood/...
	go vet ./neighborhood/...
	go test -race ./neighborhood/...
partners-rules:
	mkdir -p build/partners
	"$${FARIC:-faric}" go -package policy neighborhood/partners/policy.fari >build/partners/policy.txt
	cmp build/partners/policy.txt neighborhood/partners/internal/policy/policy_gen.go
partners: partners-test
	mkdir -p build/partners
	go build -o build/partners/lab ./neighborhood/partners/cmd/lab
	build/partners/lab train
	cmp build/partners/history.json neighborhood/partners/results/history.json
	cmp build/partners/seed0.json neighborhood/partners/results/seed0.json
	build/partners/lab score
	cmp build/partners/score.json neighborhood/partners/results/score.json
	build/partners/lab retry
	cmp build/partners/retry.json neighborhood/partners/results/retry.json
	cmp build/partners/updated0.json neighborhood/partners/results/updated0.json
partners-page: partners-rules
	mkdir -p build/site
	"$${FARIC:-faric}" css pulse/theme.fari >build/partners/style.css
	"$${FARIC:-faric}" css neighborhood/partners/view.fari >>build/partners/style.css
	go run ./neighborhood/partners/cmd/report >build/Partners.html
	cp build/Partners.html build/site/partners.html

.PHONY: balance balance-page
balance: partners
	build/partners/lab balance
	cmp build/partners/balance.json neighborhood/partners/results/balance.json
	cmp build/partners/consilium-final0.json neighborhood/partners/results/consilium-final0.json
	build/partners/lab challenge
	cmp build/partners/challenge.json neighborhood/partners/results/challenge.json
	cmp build/partners/challenge-responsive-final0.json neighborhood/partners/results/challenge-responsive-final0.json
balance-page: partners-rules
	mkdir -p build/site
	"$${FARIC:-faric}" css pulse/theme.fari >build/partners/balance.css
	"$${FARIC:-faric}" css neighborhood/partners/balance.fari >>build/partners/balance.css
	go run ./neighborhood/partners/cmd/balance >build/Balance.html
	cp build/Balance.html build/site/balance.html

.PHONY: invite
invite: balance
	build/partners/lab invite
	cmp build/partners/invite.json neighborhood/partners/results/invite.json
	cmp build/partners/invite-sustained-final0.json neighborhood/partners/results/invite-sustained-final0.json
	build/partners/lab confirmation
	cmp build/partners/confirmation.json neighborhood/partners/results/confirmation.json
	cmp build/partners/confirmation-sustained-final0.json neighborhood/partners/results/confirmation-sustained-final0.json
	cmp build/partners/confirmation-interrupted-final0.json neighborhood/partners/results/confirmation-interrupted-final0.json

.PHONY: invite-page
invite-page: partners-rules
	mkdir -p build/site
	"$${FARIC:-faric}" css pulse/theme.fari >build/partners/invite.css
	"$${FARIC:-faric}" css neighborhood/partners/invite.fari >>build/partners/invite.css
	go run ./neighborhood/partners/cmd/invite >build/Invite.html
	cp build/Invite.html build/site/invite.html
