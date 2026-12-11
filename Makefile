BINDIR ?= $(HOME)/bin

.PHONY: build test install dist

build:
	go build -o encore .

test:
	go test -race ./...

install: test
	mkdir -p $(BINDIR)
	go build -o $(BINDIR)/encore .

# dist cross-builds every released platform into dist/; VERSION defaults to git describe.
dist:
	scripts/dist.sh $(VERSION)
