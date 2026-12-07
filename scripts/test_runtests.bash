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
bin/orchard-io "${@}" --log-level warn -think low --fd-think 3 3> >(tee -a "$logfile" 1>/dev/tty) 4>>$logfile 5>>$logfile 1> >(tee -a $logfile 1>/dev/tty) 2> >( jq -c 1>&2) <<EOF
We are testing orchard-io sub-agent system.
Begin a test routine: use a single sub-agent, start with first numbered test step, delegating 'bash testdata/step1.bash', do not ls.
Until there are no more numbered test steps, send a sub-agent to run the next numbered script.
Stop at the first sign of any issue and notify_send to notify the user.
The output of the sub-agent should not be empty.
You are doing the simple task for orchestrating the test. Some tests have multiple steps, reading files and following instructions.
Do not run the steps yourself. the subagent should run the single script it is assigned.

In this environment, each test takes around 30 seconds.
You may run 2 tests in parallel, but not more than 2.


EOF

