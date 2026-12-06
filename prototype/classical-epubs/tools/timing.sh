#!/bin/bash
# usage (in ko-proto): timing.sh <epub> ; runs cold then warm.
export DISPLAY=:99
Xvfb :99 -screen 0 1072x1448x24 >/dev/null 2>&1 &
sleep 2
export EMULATE_READER_W=1072 EMULATE_READER_H=1448 SDL_AUDIODRIVER=dummy
cd /ko/lib/koreader
rm -rf cache/cr3cache
FILE="$1" LABEL=cold ./luajit /tools/timing.lua 2>&1 | grep "^T"
du -sh cache/cr3cache 2>/dev/null | sed 's/^/T cr3cache /'
FILE="$1" LABEL=warm ./luajit /tools/timing.lua 2>&1 | grep "^T"
