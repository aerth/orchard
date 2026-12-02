#!/bin/bash
# test that usage is stored in db
# INFO: the first generated message (call to read the db) WILL be in the database and SHOULD have a usage.
export ORCHARD_DB=tmp/testdb.db 
#export ORCHARD_DB=~/.local/state/orchard/orchard.db
exec bin/orchard-io -q -db -think medium -thread dbtestusage <<EOF
read ./tmp/testdb.db again,
tell me how many *rows* in chat_messages that have role:assistant with:
  - non-null usage column. 
  - and how many with null.
EOF
