SHELL := /bin/bash
PREFIX ?= ${HOME}
PKGS=./cmd/orchard-io ./cmd/orchard-lite ./pkg/bashtooler \
	 ./pkg/bgjobs ./pkg/builtintools ./pkg/compactor ./pkg/orchardenv \
	 ./pkg/orchardyml ./pkg/orderedmap ./pkg/rege ./pkg/systemprompts \
	 ./pkg/toolboxes ./pkg/visions ./pkg/yoke
build:
	@echo GOWORK=${GOWORK}
	go build -v -o bin/ ./cmd/...
	mv bin/liborchard{,.tester}
	go build -v -buildmode c-shared -o bin/ ./cmd/liborchard
	mv bin/liborchard{,.so}
	go test -c -v -o bin/ . ./pkg/... ./cmd/...
all: clean build testc
clean:
	rm -rf bin
install:
	install bin/orchard-io ${PREFIX}/bin/orchard-io
run: build
	bin/orchard-io --log-level info -think medium <<<"Read and understand the main module ./*.go and tell me some things that are missing from README.md that would be helpful" 2> >(jq -c)
test:
	go test -v -failfast -parallel 10 -race -timeout 2m -short . || exit $$?
	for dir in ${PKGS}; do go test -v -failfast -parallel 10 -race -timeout 2m -short ./$$dir/... || exit $$?; done
docker:
	test ! -d tmp/otools || git -C tmp/otools pull origin master
	test -d tmp/otools/.git || git clone https://github.com/aerth/orchard-tools tmp/otools
	docker build --network=host -t orchard .
	@echo built container
	@test -f ~/.config/orchard/env || echo create ~/.config/orchard/env file to run quick docker test
	@test ! -f ~/.config/orchard/env || docker run --network=host \
		-v /etc/ssl/certs/ca-certificates.crt:/etc/ssl/certs/ca-certificates.crt:ro \
		--hostname "orchard-os" \
		--env-file ~/.config/orchard/env \
		-i \
		orchard <<<"Tell me about this machine, environment. What programs are installed, etc"
lint:
	@! golangci-lint run . ./cmd/... ./pkg/... | grep -v '^0 issues.$$'
lintfix:
	@! golangci-lint run --fix . ./cmd/... ./pkg/...| grep -v '^0 issues.$$'
testc:
	rm -f bin/testc
	gcc -Ibin -o bin/testc testdata/main.c bin/liborchard.so
compile_commands.json: testdata/*.c
	bear -- make testc
