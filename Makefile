NODE ?= node
.PHONY: domains trust flash beam retrieve compose handoff test verify runtime replay
test:
	$(NODE) test.cjs
	$(NODE) handoff/test.cjs
	$(NODE) compose/test.cjs
	$(NODE) retrieve/test.cjs
	$(NODE) beam/test.cjs
	$(NODE) trust/test.cjs
	$(NODE) domains/test.cjs
verify:
	bash verify.sh
runtime:
	bash build.sh --update
replay:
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
