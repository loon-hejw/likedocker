.PHONY: build workload test vet linux-release linux-e2e macos-release macos-e2e

build:
	$(MAKE) -C .. build-linux LINUX_BIN=sandbox/bin

workload:
	$(MAKE) -C .. workload LINUX_BIN=sandbox/bin

linux-e2e:
	$(MAKE) -C .. linux-e2e $(if $(S3RVER),S3RVER="$(abspath $(S3RVER))")

test vet linux-release macos-release macos-e2e:
	$(MAKE) -C .. $@
