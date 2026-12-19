#!/bin/bash
time echo 'tell subagent to sleep for 2 seconds' | orchard-io "${@}"  --limit-timeout 25s --hide-usage --hide-think --log-level debug 2> >(jq)
