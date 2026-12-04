# Makefile for m68k
TINYGO:=go1.25.8
CMD:=GOTOOLCHAIN=${TINYGO} tinygo build
FLAGS:=-no-debug -panic=trap -scheduler=none
DEBUG:=-panic=print -scheduler=none

.PHONY: all build debug clean test fmt vet

BINS := bin/asm68 bin/dis68 bin/run68
BINS-debug := bin/asm68-debug bin/dis68-debug bin/run68-debug
SRC := $(shell find . -name '*.go' -not -path './bin/*')

build: $(BINS)
debug: $(BINS-debug)

all: build debug

bin/asm68: $(SRC)
	@mkdir -p bin
	@echo "Building asm68..."
	@${CMD} ${FLAGS} -o $@ ./cmd/asm68
	@strip $@

bin/asm68-debug: $(SRC)
	@mkdir -p bin
	@echo "Building asm68 (debug)..."
	@${CMD} ${DEBUG} -o $@ ./cmd/asm68

bin/dis68: $(SRC)
	@mkdir -p bin
	@echo "Building dis68..."
	@${CMD} ${FLAGS} -o $@ ./cmd/dis68
	@strip $@

bin/dis68-debug: $(SRC)
	@mkdir -p bin
	@echo "Building dis68 (debug)..."
	@${CMD} ${DEBUG} -o $@ ./cmd/dis68

bin/run68: $(SRC)
	@mkdir -p bin
	@echo "Building run68..."
	@${CMD} ${FLAGS} -o $@ ./cmd/run68
	@strip $@

bin/run68-debug: $(SRC)
	@mkdir -p bin
	@echo "Building run68 (debug)..."
	@${CMD} ${DEBUG} -o $@ ./cmd/run68

test:
	go test ./...

fmt:
	gofmt -w .

vet:
	go vet ./...

clean:
	rm -f $(BINS) $(BINS-debug)
