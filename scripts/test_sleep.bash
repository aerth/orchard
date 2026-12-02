#!/bin/bash
export ORCHARD_TOOLS="${PWD}/testdata/testtools"
orchard-io --no-bash -think low <<<"sleep for 2 seconds using the tool" 3>&2 2> >(jq -c)
