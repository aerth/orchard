#!/bin/bash

# json to stderr

make build install 2>&1 || exit 2
testrun=$(uuidgen)
echo "testrun=${testrun}" 
logfile=/tmp/orchard-test.${testrun}.log
echo "logfile=${logfile}" 
sleep 1
export ORCHARD_DB=$PWD/tmp/testdb.sqlite3
export DISABLE_TOOL_NAMES=python
bin/orchard-io "${@}" --log-level warn -think low --fd-think 3 3> >(tee -a "$logfile" 1>/dev/tty) 4>>$logfile 5>>$logfile 1> >(tee -a $logfile 1>/dev/tty) 2> >( jq -c 1>&2 || cat 1>&2) <<EOF

We are testing 'subagent' delegation.
No files should be created/modified.
Tell the sub-agent to summarize the go.mod file.
If output is empty, that is an error. Do not synthesize work.
Important: do not read the go.mod file yourself.
EOF

