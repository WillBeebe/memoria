.PHONY: test verify runtime replay
test:
	node test.cjs
verify:
	bash verify.sh
runtime:
	bash build.sh --update
replay:
	bash verify.sh --replay
