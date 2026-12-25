#!/bin/sh
sh "$(dirname -- "$0")/setup.sh" "$@"
status=$?
if [ -t 0 ]; then
  printf '\nPress Return to close...'
  read -r answer
fi
exit "$status"
