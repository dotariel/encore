BINDIR ?= $(HOME)/bin

.PHONY: build test install dist release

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

# release publishes VERSION, an existing tag, from this machine: tests, the dist archives,
# then a GitHub release. The release workflow does the same on GitHub when hosted runners
# are available.
release: test
	@test -n "$(VERSION)" || (echo "make release VERSION=v0.1.0 (a tag already pushed)"; exit 1)
	@git rev-parse -q --verify "refs/tags/$(VERSION)" >/dev/null || (echo "no tag $(VERSION); git tag -a $(VERSION) -m 'encore $(VERSION)' && git push origin $(VERSION)"; exit 1)
	scripts/dist.sh $(VERSION)
	gh release create $(VERSION) dist/*.tar.gz dist/*.zip dist/checksums.txt --title "encore $(VERSION)" --generate-notes --verify-tag
