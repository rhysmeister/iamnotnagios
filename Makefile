VERSION ?= 1.0.0
LDFLAGS := -s -w -X main.version=$(VERSION)

.PHONY: build test e2e e2e-down demo dist clean

build:
	CGO_ENABLED=0 go build -ldflags "$(LDFLAGS)" -o iann ./cmd/iann

test:
	go vet ./... && go test ./...

# End-to-end tests against real Linux VMs (needs Vagrant + VirtualBox, or
# IANN_E2E_PROVIDER=parallels|qemu|libvirt). IANN_E2E_HOSTS=ubuntu,rocky to
# run a subset; IANN_E2E_KEEP=1 to keep the VMs. See test/e2e/README.md.
e2e:
	test/e2e/run.sh

e2e-down:
	cd test/e2e && vagrant destroy -f

# Create a demo configuration (first time) and run it.
demo: build
	@test -d demo || ./iann init demo
	cd demo && ../iann serve

dist:
	@mkdir -p dist
	for t in linux/amd64 linux/arm64 darwin/amd64 darwin/arm64; do \
	  GOOS=$${t%/*} GOARCH=$${t#*/} CGO_ENABLED=0 go build -ldflags "$(LDFLAGS)" -o dist/iann-$${t%/*}-$${t#*/} ./cmd/iann; \
	done

clean:
	rm -f iann
	rm -f dist/iann-*
