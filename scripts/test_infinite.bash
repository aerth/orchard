#!/bin/bash
echo "This script should not stop on its own, and must be cancelled (ctrl+c)"
echo "To proceed, hit ENTER"
read -r  || exit 1
prompt='Using the tool, get the next item, and check its status. continue until you find one that is ready.'
export ORCHARD_TOOLS=$PWD/testdata/testtools2/toolbox1
orchard-io -v --no-bash <<<"$prompt"
