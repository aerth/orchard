#!/bin/bash
set -uo pipefail
export ORCHARD_DB="${PWD}/tmp/test${RANDOM}.db"
echo "ORCHARD_DB=$ORCHARD_DB" 1>&2
make build install || exit 1
orchard-io --check-config || exit 2
mkdir -p tmp
echo 123 >tmp/testrand.txt
echo 456 >tmp/testrand2.txt
orchard-io -thread test1 -db <<<"Read tmp/testrand.txt, tell me the number." 2> >(jq -c) || exit 3
orchard-io -thread test1 -db <<<"Now Read tmp/testrand2.txt, tell me the number." 2> >(jq -c) || exit 4
got=$(orchard-io -thread test1 -db <<<"Now add the first and second numbers together, tell me result." 2> >(jq -c) |tee /dev/tty) || exit 5
grep 579 <<<"$got" || exit 2
echo Test Pass
echo "ORCHARD_DB=$ORCHARD_DB" 1>&2

