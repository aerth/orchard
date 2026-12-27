#!/usr/bin/env bash
# Description: Print each path argument, one per line, then echo the total count.
# Param: paths - The paths to print [slice/string] [required]
paths_json="${1:-[]}"
mapfile -t arr < <(jq -r '.[]' <<<"$paths_json")
for p in "${arr[@]}"; do
    echo "path: $p"
done
echo "count: ${#arr[@]}"
