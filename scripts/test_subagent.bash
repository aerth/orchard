#!/bin/bash

# 60 seconds should be enough for the calls and replies etc
time echo 'tell subagent to sleep for 2 seconds' | orchard-io "${@}" --fd-streams 3,4,5,6 --limit-timeout 60s --log-level debug 6> >(jq) 3>/dev/tty 4>/dev/tty 5>/dev/tty
