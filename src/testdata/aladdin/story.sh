#!/usr/bin/env bash
# The Aladdin reel: an owner, and agents that edit it at the same time.
# Run from anywhere:  testdata/aladdin/story.sh
# It starts from scratch each time (the videos are kept, the history is not).
#
# The engine does no editing. fake_agent.py stands in for a real agent working
# in a real editor: it takes the timeline from `checkout`, changes it, and the
# result goes to `submit`.
set -uo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
cd "$here/../.."
[ -f "$here/aladdin.mp4" ] || python3 "$here/make_reel.py"
rm -rf "$here/.takes" "$here"/main.m3u8 "$here"/main.mp4
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
go build -o "$tmp/takes" ./cmd/takes || exit 1

v() { "$tmp/takes" -C "$here" "$@"; }
say() { printf '\n\033[1m== %s\033[0m\n' "$*"; }

# agent NAME FROM TITLE [EDIT]: check out FROM, edit, submit as cut NAME.
agent() {
  v checkout "$2" | python3 "$here/fake_agent.py" "${4:-$1}" | v submit "$1" "$3"
}
# together: run several agents at the same moment, then show what each got back.
together() {
  local n=0
  for job in "$@"; do
    n=$((n + 1))
    eval "$job" >"$tmp/out$n" 2>&1 &
  done
  wait
  for i in $(seq 1 $n); do cat "$tmp/out$i"; done
}

say "1. The owner imports the reel, cut into its six scenes (make_reel.py drew each 4 seconds at 30 fps)."
python3 -c '
import json
names = ["market", "cave", "lamp", "genie", "palace", "carpet"]
print(json.dumps({"rate": "30", "clips": [
    {"id": n, "src": "aladdin.mp4", "in": i * 120, "out": (i + 1) * 120} for i, n in enumerate(names)]}))
' | v init -timeline -

say "2. Three agents are fired at the same moment. Each checks out main, edits, and submits."
together \
  'agent priya main "tighten the opening"' \
  'agent sam   main "add the princess"' \
  'agent lee   main "open with the genie"'

say "3. A fourth agent sends a broken edit: the carpet runs past the end of the video."
agent bot main "longer ending" broken

say "4. The owner sees three edit requests waiting."
v requests

say "5. The owner reviews one, then approves all three. Different parts of the reel, no conflict."
v review sam
v approve priya
v approve sam
v approve lee

say "6. Two more agents start later, from the NEW main, at the same moment."
together \
  'agent kim  main "bring in the villain"' \
  'agent omar main "a shorter villain shot"'

say "7. Kim is approved. Now Omar's request conflicts: both put a clip after the cave."
v approve kim
v requests
v approve omar

say "8. Omar's agent revises its own cut: the clip goes after the lamp instead. Approved."
agent omar omar "a shorter villain shot, after the lamp" omar-revise
v approve omar

say "9. The history: every version, who made it, and what it came from."
v log

say "9b. Provenance: who last changed each clip, the full story of the villain shot, and of what plays 18 seconds in."
v blame
v history villain
v history $(( 18 * $(v --json show | python3 -c 'import json,sys; r=json.load(sys.stdin)["rate"].split("/"); print(int(r[0]) // int(r[1] if len(r) > 1 else 1))') ))

say "10. Watch main in the editor: the engine decides what the video is, the editor plays it."
echo "  takes -C $here serve      then open http://localhost:8787/takes/"
