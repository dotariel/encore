BINDIR ?= $(HOME)/bin

.PHONY: build test install

build:
	go build -o encore .

test:
	go test -race ./...

install: test
	mkdir -p $(BINDIR)
	go build -o $(BINDIR)/encore .
