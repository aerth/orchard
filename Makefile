SHELL := /bin/bash
PREFIX ?= ${HOME}
# doc generation runs read-only so the doc agent can read files but never
# edit them (perm:write tools are skipped in read-only mode). fixup-docs
# stays writable so it can use edit_replace. ORCHARD_PERM is read by
# orchardenv at tool-parse time, not a shell export.
genhelpenv := ORCHARD_PERM=read ORCHARD_TOOLS=../otools

# PKGS for test suite, (occasionally needs to be updated) echo $(go list ./... | sed 's@github.com\/aerth\/orchard@\.@g' | grep -v liborchard)
PKGS=./cmd/orchard-io ./cmd/orchard-lite ./pkg/bashtooler ./pkg/bgjobs ./pkg/builtintools ./pkg/compression ./pkg/orchardenv ./pkg/orchardyml ./pkg/orderedmap ./pkg/rege ./pkg/socommon ./pkg/systemprompts ./pkg/toolboxes ./pkg/visions ./pkg/yoke ./prompts
version := $(shell git describe --tags --always --dirty)
commit := $(shell git rev-parse --short HEAD)
LDBUILDFLAGS := -ldflags "-X main.version=${version} -X main.buildtime=$(shell date -u +%Y-%m-%dT%H:%M:%SZ) -X main.commit=${commit}"
build:
	@echo GOWORK=${GOWORK}
	go build ${LDBUILDFLAGS} -v -o bin/ ./cmd/...
	mv bin/liborchard{,.tester}
	go build -v -buildmode c-shared -o bin/ ./cmd/liborchard
	mv bin/liborchard{,.so}
	go test -c -v -o bin/ . ./pkg/... ./cmd/...
all: clean build testc
clean:
	rm -rf bin
install:
	install bin/orchard-io ${PREFIX}/bin/orchard-io
	install scripts/orchard ${PREFIX}/bin/orchard
run: build
	bin/orchard-io --log-level info -think medium <<<"Read and understand the main module ./*.go and tell me some things that are missing from README.md that would be helpful" 2> >(jq -c)
test:
	go test -v -failfast -parallel 10 -race -timeout 2m -short . || exit $$?
	for dir in ${PKGS}; do go test -v -failfast -parallel 10 -race -timeout 2m -short ./$$dir/... || exit $$?; done
docker:
	test ! -d tmp/otools || git -C tmp/otools pull origin master
	test -d tmp/otools/.git || git clone https://github.com/aerth/orchard-tools tmp/otools
	docker build --network=host -t orchard .
	@echo built container, run 'make dockertest' to try it out
dockertest:
	@test -f ~/.config/orchard/env || echo create ~/.config/orchard/env file to run quick docker test
	@test ! -f ~/.config/orchard/env || docker run --network=host \
		-v /etc/ssl/certs/ca-certificates.crt:/etc/ssl/certs/ca-certificates.crt:ro \
		--hostname "orchard-os" \
		--env-file ~/.config/orchard/env \
		-e ORCHARD_TOOLS=/home/username/src/otools \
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
genhelp: checkenv docs/TOOLMAKER.md docs/TOOLMAKER_FEATURES.md docs/ORCHARD_YML.md docs/COMPILING.md docs/ENVIRON.md fixup-docs
# fixup pass: strip LLM meta-discussion ("Here is your doc...", trailing
# chatter) from generated help docs. Uses --with-bash so the model can
# read and small-patch the files itself (same approach as orchard-tui).
fixup-docs:
	bin/orchard-io --with-bash <contrib/fixup_docs.md
# verify a generated doc: fail if the FIRST non-empty line starts with ERROR:
# (the prompts' error convention; avoids false positives from later mentions
# of ERROR in code examples). Also require a minimum length (50 lines).
define genhelp-verify
$(eval p=docs/$(@F).tmp)
if head -20 $(p) | grep -q '^ERROR:'; then echo "genhelp: $(@F) failed:"; head -3 $(p); exit 1; fi
[ $$(wc -l < $(p)) -ge 50 ] || { echo "genhelp: $(@F) too short ($$(wc -l < $(p)) lines)"; exit 1; }
endef
checkenv:
	@mkdir -p docs
	# test environment works at least before removing files
	bin/orchard-io --think none --dumb --system "In this environment, you are not an AI agent but a welcome-message generator for a CI script." --tool none <<<"LFG!!!"
docs/TOOLMAKER.md:	# toolmaker
	$(genhelpenv) bin/orchard-io <contrib/prompts/genhelp-toolmaker.md | tee docs/TOOLMAKER.md.tmp
	$(genhelp-verify)
	mv docs/TOOLMAKER.md.tmp $@
	# features
docs/TOOLMAKER_FEATURES.md:
	$(genhelpenv) bin/orchard-io <contrib/prompts/genhelp-features.md | tee docs/TOOLMAKER_FEATURES.md.tmp
	$(genhelp-verify)
	mv docs/TOOLMAKER_FEATURES.md.tmp $@
docs/ORCHARD_YML.md:
	# orchardyml
	$(genhelpenv) bin/orchard-io <contrib/prompts/genhelp-orchardyml.md | tee docs/ORCHARD_YML.md.tmp
	$(genhelp-verify)
	mv docs/ORCHARD_YML.md.tmp $@
docs/COMPILING.md:
	# compiling
	$(genhelpenv) bin/orchard-io <contrib/prompts/genhelp-compiling.md | tee docs/COMPILING.md.tmp
	$(genhelp-verify)
	mv docs/COMPILING.md.tmp $@
docs/ENVIRON.md:
	# environmental variables used by the library and command
	$(genhelpenv) bin/orchard-io <contrib/prompts/genhelp-environ.md | tee docs/ENVIRON.md.tmp
	$(genhelp-verify)
	mv docs/ENVIRON.md.tmp $@
.PHONY: docs/TOOLMAKER_FEATURES.md docs/ORCHARD_YML.md docs/COMPILING.md docs/ENVIRON.md
runtest:
	bash ./scripts/test_runtests.bash
