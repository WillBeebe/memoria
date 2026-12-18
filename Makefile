NODE ?= node
.PHONY: compose handoff test verify runtime replay
test:
	$(NODE) test.cjs
	$(NODE) handoff/test.cjs
	$(NODE) compose/test.cjs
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
