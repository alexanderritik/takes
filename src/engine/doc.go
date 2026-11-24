// Package engine is Takes' version control for video timelines: it keeps
// every version of a timeline, says what changed, and combines edits made in
// parallel. It never edits, renders or stores video.
//
// The files, by job:
//
// What a timeline is
//
//	timeline.go   Clip and Timeline: clips on tracks, their order and start times
//	key.go        fractional sort keys, a clip's place in its track
//	rate.go       the frame rate; every time is a whole number of frames
//	gain.go       a clip's volume
//	attrs.go      fields an editor sends that Takes keeps without reading
//	snapshot.go   a timeline as JSON: what checkout prints and submit reads
//
// An edited timeline coming in
//
//	receive.go    turn a submitted snapshot into a timeline: order, gaps, ranges
//	rename.go     clips the editor gave a new ID ("from", suggested renames)
//	valid.go      the rules every stored timeline keeps
//	media.go      what a clip's video is: ffprobe facts and fingerprints
//
// What changed, and combining edits
//
//	diff.go          the changes between two versions, in words
//	merge.go         three-way merge of two timelines, clip by clip
//	merge_attrs.go   merging kept fields, one field at a time
//	merge_order.go   merging the order when both sides moved clips
//	merge_split.go   merging a clip both sides cut into parts, by source range
//	merge_sync.go    keeping clips that share a sync name together
//	conflict.go      a conflict as data
//
// Keeping the record
//
//	store.go     the object store: hashed records, versions, trees, the lock
//	cuts.go      cuts and edit requests: the names that point at versions
//	graph.go     the version graph: ancestors and the merge base
//	project.go   the project file: format, rate, whole fields
//	check.go     verify every record and video
//	errors.go    error codes callers branch on
//
// The workflow: what a caller asks for
//
//	workflow.go   checkout, accept, update, close, approve
//	import.go     version 1, from a video or from an editor's timeline
//	revert.go     undo, the git-revert way
//	undone.go     edits a revert took off main that a request still holds
//	blame.go      who changed each clip, a clip's history, the version log
package engine
