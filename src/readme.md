# Takes

Git-style version control for video. Several people and AI agents work on the
same project in parallel, then review and combine their changes.

Code has git. Video has `final_v3_actual (1).mp4`.

## Core idea

Version the edit instructions (the timeline), not the video bytes.

| Layer | What it is | How it is handled |
|---|---|---|
| Source media | Camera files, audio, images | The tool's: a clip refers to its video by the tool's name, nothing is copied |
| Timeline | Clips, order, trims | Small structured data, versioned like code |
| Output | The exported video | Never versioned; the editor renders it from the timeline |

Same idea as source code and a compiled binary: commit the source, not the build.

## What the engine is

A headless service that is the single source of truth for what the video is,
across every version. It hands out timelines and takes edited ones back; the
editor turns a timeline into pixels. Editors, review screens, and AI agents are
all clients of the same API.

```
AI agent / editor / CLI
        |  tool calls only
        v
Tool layer (MCP server)      thin wrapper, no logic
        |
        v
ENGINE
  Version core:  timeline model, version store, diff, merge, checks
  Media:         referred to by the tool's name for them; never opened for pixels
        |
        v
Small web UI                 history, compare, approve
```

Rendering is deliberately not here. The engine decides what the video is across
versions and merges edits; turning a timeline into a finished video is the
editor's job (or ffmpeg's). The browser can play a version straight from the
sources without the engine rendering anything.

## Version core (pure data, no video)

### Timeline model

- Every clip and track has a permanent ID. Diff and merge match by ID, so a
  moved or trimmed clip is still the same clip.
- Each clip has separate properties: source hash, in point, out point, order.
- Positions are relative ("B follows A"), not absolute ("B starts at 4.0 s").
  An insert early in the video must not conflict with later edits.
- Linked items (audio synced to video) are explicit links and move together.

### Version store

- Immutable timeline snapshots, each pointing to its parent.
- Named alternate cuts (branches). Creating one copies no media.
- Each version records who or which agent made it, when, the operation, and
  the stated reason.

### Operations (v1)

| Operation | Effect |
|---|---|
| `split` | Cut one clip into two at a time point |
| `trim` | Change a clip's in or out point |
| `delete` | Remove a clip |
| `move` | Change a clip's place in the order |

Every operation is validated and atomic: it fully applies and returns a new
version, or it is rejected and nothing changes.

### Diff

Two versions in, a list of object changes out, in editor language:
clip added, removed, trimmed ("shortened by 2 s"), moved.

### Merge (three-way: base, mine, theirs)

| Situation | Result |
|---|---|
| Different clips changed | Merges automatically |
| Same clip, different properties | Merges automatically |
| Same clip, same property | Conflict |
| One side deletes a clip, the other edits it | Conflict |
| Both put different clips in the same slot | Conflict |

The engine reports conflicts. A person or agent resolves them.

### Checks

Run on any version: total length within limit, no gaps, no missing media,
linked audio and video still in sync, no edits inside locked regions.

## Rendering is the editor's job

The engine does not turn a timeline into a finished video, and does not keep a
render cache. That was tried and removed: it is the undifferentiated, expensive
half, and it couples the engine to codecs and resolutions. The split is the
same as source code and a compiler — the engine versions the source (the
timeline), something else builds it.

- An agentic editor renders the timeline itself.
- A GUI editor renders it.
- The browser can play a version live, seeking the sources on a master clock,
  with nothing pre-rendered.

The engine never looks at pixels. It asks ffprobe for a video's length and
frame rate, and everything else is structured data. Finding the shots in a
raw video is the editor's job too: `import` makes the whole video one clip,
and the editor cuts it.

## API surface

```
import(media file)            -> version id        (the whole video as one clip)
import_timeline(timeline)     -> version id        (version 1 from an editor's timeline)
get_timeline(version)         -> timeline
create_cut(from_version)      -> cut id
submit(cut, timeline)         -> new version id | validation error
diff(version A, version B)    -> changes
merge(base, mine, theirs)     -> merged version, conflicts
revert(cut, version)          -> new version id     (undo, keeps history)
check(version)                -> check results
```

The engine receives whole edited timelines (`submit`), not operation-by-operation
commands; it diffs and merges them. The editor is where clips are trimmed, split
and moved.

## Guarantees

- Nothing is ever lost: every version stays restorable.
- Same version, same output.
- Invalid states are rejected.
- Edits are atomic.
- Concurrent writers get a conflict, never silent data loss.

## Not the engine's job

- Rendering or exporting the finished video. The editor, or ffmpeg, does that.
- Deciding what to edit (the human or the agent does that).
- Understanding content: finding shots, transcripts, silence. The editor's or
  agent's tools do that; their results can ride along as clip fields.
- Resolving conflicts.
- Any UI.
- Approval workflow. Edit Requests sit in a layer above.

## Review layer: Edit Requests

The pull request equivalent.

| GitHub | Here |
|---|---|
| Pull request | Edit Request |
| main | Main cut |
| Branch | Alternate cut |
| Review comment | Note pinned to a clip or time range |
| Request changes | Send notes |
| Approve and merge | Approve and combine |
| CI checks | Automatic checks |
| Rebase | Update to latest cut |

An Edit Request holds a plain-language summary, one entry per operation with
playable before and after, the agent's reason per change, the length impact,
and check results. The owner can accept some changes and reject others.

States: Draft -> Ready for review -> Notes sent -> Revised -> Approved -> Combined

## The demo

The AI agent is the demo driver, not the product. The demo makes the engine's
guarantees visible while an agent does real edits through it.

The engine is exposed as an MCP server, so an existing agent can drive it
without a custom agent loop. The agent cannot see pixels; it edits from the
transcript and silence data.

Agent tools: `get_timeline`, `get_transcript`, `create_cut`, `submit`,
`open_edit_request`.

| Step | What happens | Engine property shown |
|---|---|---|
| 1 | Import a raw 60-second talking clip | Media stored once, v1 created |
| 2 | Agent A removes silences and filler words | Real edits as atomic operations |
| 3 | Agent B, in parallel, moves the strongest line to the start | Isolated alternate cuts |
| 4 | An agent tries to trim past the end of a clip | Validation rejects it, project untouched |
| 5 | Both open Edit Requests; owner plays before and after | Plain-language diff with reasons |
| 6 | Approve A, then B combines cleanly | Relative positions survive earlier cuts |
| 7 | Agent C edits the same sentence as A | Conflict reported, owner picks |
| 8 | Play the final version | The editor renders it from the timeline; the engine kept only data |
| 9 | Revert to v1 | Instant, nothing lost |

Use footage where transcript-based cutting works well: one speaker, clear
pauses. Keep agent briefs narrow.

## Scope

| Build for v1 | Not here |
|---|---|
| Version core: timeline, store, diff, three-way merge | Rendering and export (the editor's job) |
| Import: a video as one clip, or take a timeline | A render / segment cache |
| Blame, history, revert | Effects, titles, color, audio mixing |
| Multi-track versioning (video, audio, overlay) | Multi-user accounts and permissions |
| MCP wrapper | Remote / push / pull (v2) |
| Small web UI: history, review | Real-time co-editing |
| | Adapters for particular editors |

Editors integrate through the command line: they send and receive the
timeline as JSON (`checkout`, `submit`), with `--json` output and fixed exit
codes on every command. [CLI.md](../CLI.md) is that contract. The engine knows
no editor. When an
editor renames a clip while trimming its start, the engine gives the clip its
ID back on submit (docs/ALGORITHMS.md 11).

## Known risks

| Risk | Mitigation |
|---|---|
| A merge is structurally clean but wrong when watched | Watch the version in the editor before approving |
| Bad agent edits make the engine look bad | Suitable footage, narrow briefs |
| Criss-cross histories pick one merge base and can merge wrong | Single merge-base today; recursive merge is v2 |
| Fractional order keys run out after many inserts into one gap | Rare at demo scale; string keys are the real fix |

## Build order

1. Timeline model and version store.
2. Submit/receive with validation (the engine takes whole edited timelines).
3. Diff and three-way merge, with tests for every row of the merge table and
   for the time-shift case. No video needed up to here.
4. Import: a raw video as one clip, or an editor's timeline as version 1.
5. Blame, history, revert.
6. MCP wrapper and import-time transcript and silence detection.
7. Edit Requests and the small web UI (history, review).
8. The command line as a contract for editors: JSON in and out, fixed exit
   codes (CLI.md).

## Tech

- Go for the engine.
- ffprobe for metadata; no rendering, no shot finding.
- Storage for v1: local filesystem for media and for objects (clips, trees,
  versions) as JSON, addressed by content hash.

## Layout

```
cmd/takes/        the entry point (go build ./cmd/takes makes takes)
internal/cli/    the command line: takes [-C dir] <command>, one function
                 per command; internal, so nothing outside can import it
engine/          the engine, and nothing else: timeline, store, compare,
                 merge, provenance. Runs ffprobe for metadata; never decodes
                 or renders video. Knows no editor.
server/          the engine over HTTP, and the web pages (server/web/)
testdata/        projects; testdata/aladdin/story.sh is the demo
docs/            design notes: ALGORITHMS.md (every algorithm in use, and
                 why), BENCHMARKS.md, COMPARISON.md, ROADMAP.md
../CLI.md        the command line's contract: JSON shapes, exit codes
```

The engine is a Go package (`takes/engine`). Everything the command
line and the server do goes through its exported methods on `Store`:
`Import`, `ImportTimeline`, `Checkout`, `Accept`, `Approve`, `Revert`,
`TryMerge`, `Changes`, `History`, `ClipHistory`, `Blame`.

## Open questions

- Exact timeline schema, and how relative order is encoded (linked list,
  ordered list of IDs, or fractional index).
- Operation log versus snapshots as the stored form.
- Time unit: frames, or rational seconds, to avoid float drift.
- Whether `split` creates two new IDs or keeps the original for one half
  (this affects merge behavior).
- How the agent refers to time: transcript word indexes or timestamps.