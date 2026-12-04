#!/bin/bash
export DISPLAY=:99
Xvfb :99 -screen 0 1072x1448x24 >/dev/null 2>&1 &
sleep 2
export EMULATE_READER_W=1072 EMULATE_READER_H=1448 SDL_AUDIODRIVER=dummy
cd /ko/lib/koreader && ./luajit /probe.lua 2>&1 | grep -v "^\s*$" | grep -E "SELECTED|xp|not found|rror" 
