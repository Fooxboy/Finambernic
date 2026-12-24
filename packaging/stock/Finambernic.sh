#!/bin/sh
set -eu
umask 077
ulimit -c 0
cd "$(dirname "$0")/finambernic"
export LD_LIBRARY_PATH="/usr/lib${LD_LIBRARY_PATH:+:$LD_LIBRARY_PATH}"
exec ./finambernic
