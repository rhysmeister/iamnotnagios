VERSION ?= 1.0.0
LDFLAGS := -s -w -X main.version=$(VERSION)

.PHONY: build test e2e e2e-down ansible-test ansible-modules ansible-build lab lab-vm lab-all lab-down demo dist clean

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

# The iann.iann Ansible collection (ansible/ansible_collections/iann/iann).
# ansible-test: sanity checks, then a playbook run against a real IANN.
# ansible-modules: regenerate the per-kind modules from IANN's config types.
ANSIBLE_COLLECTION := ansible/ansible_collections/iann/iann
ansible-test:
	cd $(ANSIBLE_COLLECTION) && ansible-test sanity --local
	test/ansible/run.sh

ansible-modules:
	IANN_UPDATE_ANSIBLE=1 go test ./internal/objects -run Ansible

ansible-build:
	cd $(ANSIBLE_COLLECTION) && ansible-galaxy collection build --force --output-path $(CURDIR)/dist

# Host wizard lab (test/lab/README.md): 30 Docker containers / 10 Vagrant VMs
# with an "iann" user, registered through the wizard's API and verified.
# IANN_LAB_KEEP=1 keeps the lab running; `make lab-down` removes it.
lab:
	test/lab/lab.sh test docker

lab-vm:
	test/lab/lab.sh test vm

lab-all:
	test/lab/lab.sh test all

lab-down:
	test/lab/lab.sh down all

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
