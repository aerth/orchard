#!/bin/bash
# shellcheck disable=SC1072,SC1073

if [ $# -eq 0 ]; then
	echo "Usage: $0 <filename>"
	exit 1
fi

color=$1
case $color in
d*) # dim
	exec sed 's/.*/\x1b[90m&\x1b[0m/' 1>&2
	;;
y*)
	exec sed 's/.*/\x1b[33m&\x1b[0m/' 1>&2
	;;
r*)
	exec sed 's/.*/\x1b[31m&\x1b[0m/' 1>&2
	;;
g*)
	exec sed 's/.*/\x1b[32m&\x1b[0m/' 1>&2
	;;
b*)
	exec sed 's/.*/\x1b[34m&\x1b[0m/' 1>&2
	;;
*)
	exec sed 's/.*/\x1b[37m&\x1b[0m/' 1>&2
	;;
esac



