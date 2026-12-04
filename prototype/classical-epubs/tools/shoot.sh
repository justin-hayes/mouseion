#!/bin/bash
# PROTOTYPE: render pages of an EPUB in the KOReader emulator under Xvfb.
# usage: shoot.sh <epub> <outprefix> <pages-to-skip-list...>
set -e
export DISPLAY=:99
Xvfb :99 -screen 0 1072x1448x24 >/dev/null 2>&1 &
sleep 2
export EMULATE_READER_W=1072 EMULATE_READER_H=1448 SDL_AUDIODRIVER=dummy
cd /ko/lib/koreader
./reader.lua "$1" >/tmp/ko.log 2>&1 &
sleep ${WAIT:-12}
shift; prefix=$1; shift
n=0
xdotool key Escape || true
sleep 1
import -window root "${prefix}-$(printf %02d $n).png"
for k in "$@"; do
  xdotool key --repeat "$k" --delay 400 Right
  sleep 3
  n=$((n+1))
  import -window root "${prefix}-$(printf %02d $n).png"
done
tail -20 /tmp/ko.log
