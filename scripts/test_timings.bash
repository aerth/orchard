#!/bin/bash
export ORCHARD_DB=tmp/testdb.db 
exec bin/orchard-io -q -db -think medium -thread dbtestusage <<EOF
read ./tmp/testdb.db again,
tell me how many *rows* in chat_messages with:
  - non-null usage column. 
  - and how many with null.
EOF
