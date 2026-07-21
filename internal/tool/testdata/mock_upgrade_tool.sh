#!/bin/sh
# Simulates upgrade_tool: prints canned output and returns a canned exit code based on the first argument.
case "$1" in
  LD)
    echo "DevNo=1 Vid=0x2207,Pid=0x350a,LocationID=305 Maskrom"
    exit 0
    ;;
  WL)
    i=1
    while [ "$i" -le 100 ]; do
      printf 'Write LBA from file (%d%%)\r\n' "$i"
      i=$((i + 1))
    done
    exit 0
    ;;
  FAILCMD)
    echo "some error happened"
    exit 3
    ;;
  SLEEPCMD)
    sleep 5
    exit 0
    ;;
  *)
    echo "$1 ok."
    exit 0
    ;;
esac
