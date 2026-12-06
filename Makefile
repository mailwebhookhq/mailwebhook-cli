PHASE ?= $(shell cat generation/active-phase)
export PHASE
export GOTOOLCHAIN := go1.27.1

.PHONY: build generate check-generated test test-candidate verify

build:
	mkdir -p bin
	go build -mod=readonly -trimpath -o bin/ ./cmd/mailwebhook

generate:
	bash scripts/generate.sh "$$PHASE" write

check-generated:
	bash scripts/generate.sh "$$PHASE" check

test: build
	bash scripts/test.sh active

test-candidate:
	bash scripts/test.sh candidate "$$PHASE"

verify:
	bash scripts/test.sh verify "$$PHASE"
