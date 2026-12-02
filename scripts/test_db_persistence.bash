#!/bin/bash
set -uo pipefail
export ORCHARD_DB="${PWD}/testdata/test${RANDOM}.db"
echo "ORCHARD_DB=$ORCHARD_DB" 1>&2
make build install || exit 1
orchard-io --check-config || exit 2
orchard-io --thread test1 --delete-thread confirm || exit 2
#echo 123 >testdata/testrand.txt
#echo 456 >testdata/testrand2.txt
orchard-io -thread test1 -db <<<"Read testdata/testrand.txt, tell me the number." 2> >(jq -c) || exit 3
orchard-io -thread test1 -db <<<"Now Read testdata/testrand2.txt, tell me the number." 2> >(jq -c) || exit 4
got=$(orchard-io -thread test1 -db <<<"Now add the first and second numbers together, tell me result." 2> >(jq -c) |tee /dev/tty) || exit 5
grep -q 579 <<<"$got" || exit 2
echo Test Pass
echo "ORCHARD_DB=$ORCHARD_DB" 1>&2

