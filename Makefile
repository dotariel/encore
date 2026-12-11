BINDIR ?= $(HOME)/bin
# The Go module lives in app/; every go command runs there.
GO := cd app && go

.PHONY: build test check install dist release screenshots

build:
	$(GO) build -o ../encore ./cmd/encore

test:
	$(GO) test -race ./...

# check is everything before a release: vet here and for Windows, the tests, and a build of
# every released platform.
check:
	$(GO) vet ./...
	cd app && GOOS=windows go vet ./...
	$(GO) test -race ./...
	scripts/dist.sh check
	rm -rf dist

install: test
	mkdir -p $(BINDIR)
	$(GO) build -o $(BINDIR)/encore ./cmd/encore

# dist cross-builds every released platform into dist/; VERSION defaults to git describe.
dist:
	scripts/dist.sh $(VERSION)

# screenshots redraws the README's images from a demo library: the real player, as SVG.
screenshots:
	cd app && ENCORE_SCREENSHOTS=$(CURDIR)/docs/screenshots go test -tags screenshots -count=1 -run TestScreenshots ./internal/tui/

# release publishes VERSION, an existing tag, from this machine: tests, the dist archives,
# a GitHub release, then points the Homebrew formula at the tag and pushes that to master.
release: test
	@test -n "$(VERSION)" || (echo "make release VERSION=v0.1.0 (a tag already pushed)"; exit 1)
	@git rev-parse -q --verify "refs/tags/$(VERSION)" >/dev/null || (echo "no tag $(VERSION); git tag -a $(VERSION) -m 'encore $(VERSION)' && git push origin $(VERSION)"; exit 1)
	scripts/dist.sh $(VERSION)
	gh release create $(VERSION) dist/*.tar.gz dist/*.zip dist/checksums.txt --title "encore $(VERSION)" --generate-notes --verify-tag
	scripts/bump-formula.sh $(VERSION)
	git commit -m "Point the Homebrew formula at $(VERSION)" HomebrewFormula/encore.rb
	git push origin HEAD
