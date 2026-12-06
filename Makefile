PHASE ?= 1
export GOTOOLCHAIN := go1.27.1

.PHONY: build generate check-generated

build:
	mkdir -p bin
	go build -mod=readonly -trimpath -o bin/ ./cmd/mailwebhook

generate:
	bash scripts/generate.sh $(PHASE) write

check-generated:
	bash scripts/generate.sh $(PHASE) check
