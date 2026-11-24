package engine

import (
	"os"
	"strconv"
	"testing"
)

// These benchmarks measure the metadata layer: the work the engine adds on top
// of (not instead of) touching pixels. Every edit, compare and merge below is
// pure timeline arithmetic, so the question is whether versioning a video the
// git way is cheap enough to do on every keystroke. None of these touch ffmpeg.

// benchStore is a store on an empty temp folder with a stubbed video length,
// so receive/merge never shell out to ffprobe.
func benchStore(b *testing.B) Store {
	b.Helper()
	probe = func(string) (facts, error) { return facts{seconds: 1e6, picture: true, rate: Rate{1, 1}}, nil }
	s := Open(b.TempDir())
	for _, d := range []string{"objects", "media", "cuts", "requests"} {
		if err := os.MkdirAll(s.Dir+d, 0o755); err != nil {
			b.Fatal(err)
		}
	}
	return s
}

// bigTimeline builds n one-second clips (25 frames) of one source on the main
// track: the shape of a long reel that scene detection cut into many shots.
func bigTimeline(n int) Timeline {
	tl := Timeline{}
	for i := range n {
		id := "c" + strconv.Itoa(i)
		tl[id] = Clip{ID: id, Track: "main", Kind: "video", Src: "v", In: int64(i * 25), Out: int64(i*25 + 25), Pos: pk(i + 1)}
	}
	return tl
}

var sizes = []int{10, 100, 1000}

// BenchmarkReceive: an editor sends back a timeline with one clip trimmed. The
// engine re-derives sort keys (LIS, rule 7) and checks only the changed clip.
func BenchmarkReceive(b *testing.B) {
	for _, n := range sizes {
		b.Run(strconv.Itoa(n), func(b *testing.B) {
			s := benchStore(b)
			base := bigTimeline(n)
			edit := editClip(base, "c0", 0, 12) // trim the first clip's tail
			b.ReportAllocs()
			b.ResetTimer()
			for b.Loop() {
				if _, err := s.receive(base, edit); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// BenchmarkMerge: two agents each trim a different clip of the same reel; the
// engine three-way merges them property by property (rules 1, 2, 9).
func BenchmarkMerge(b *testing.B) {
	for _, n := range sizes {
		b.Run(strconv.Itoa(n), func(b *testing.B) {
			s := benchStore(b)
			base := bigTimeline(n)
			mine, err := s.receive(base, editClip(base, "c0", 0, 12))
			if err != nil {
				b.Fatal(err)
			}
			theirs, err := s.receive(base, editClip(base, "c"+strconv.Itoa(n-1), int64(n-1)*25, int64(n-1)*25+12))
			if err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for b.Loop() {
				_, conflicts := s.merge(base, mine, theirs)
				if len(conflicts) > 0 {
					b.Fatalf("unexpected conflicts: %v", conflicts)
				}
			}
		})
	}
}

// BenchmarkChanged: the Merkle compare (rule 3). Two versions of an n-clip reel
// differ by one clip; Changed finds which without opening any clip.
func BenchmarkChanged(b *testing.B) {
	for _, n := range sizes {
		b.Run(strconv.Itoa(n), func(b *testing.B) {
			s := benchStore(b)
			base := bigTimeline(n)
			edited, err := s.receive(base, editClip(base, "c0", 0, 12))
			if err != nil {
				b.Fatal(err)
			}
			a := s.Tree(s.save(base, nil, "me", "base"))
			c := s.Tree(s.save(edited, nil, "me", "edit"))
			b.ReportAllocs()
			b.ResetTimer()
			for b.Loop() {
				if ids := Changed(a, c); len(ids) != 1 {
					b.Fatalf("Changed found %d, want 1", len(ids))
				}
			}
		})
	}
}

// BenchmarkSave: hashing a whole n-clip timeline and writing the new objects
// (one changed clip, one tree, one version). This is a version's entire
// on-disk cost — no pixels. It measures a cold save: the known-clip cache is
// cleared each time, as it would be in a fresh command.
func BenchmarkSave(b *testing.B) {
	for _, n := range sizes {
		b.Run(strconv.Itoa(n), func(b *testing.B) {
			s := benchStore(b)
			base := bigTimeline(n)
			parent := s.save(base, nil, "me", "base")
			_ = parent
			b.ReportAllocs()
			b.ResetTimer()
			for b.Loop() {
				b.StopTimer()
				edited, err := s.receive(base, editClip(base, "c0", 0, 12))
				if err != nil {
					b.Fatal(err)
				}
				clear(s.known)
				b.StartTimer()
				s.save(edited, []string{parent}, "me", "edit")
			}
		})
	}
}
