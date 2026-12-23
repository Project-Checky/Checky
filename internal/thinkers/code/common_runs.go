package code

import (
	"cmp"
	"context"
	"runtime"
	"slices"
	"sort"

	"golang.org/x/sync/errgroup"

	"github.com/Project-Checky/Checky/internal/thinker"
)

// maxGroup is how many places of a chunk are compared one by one.
const maxGroup = 8

// commonRun is a run of tokens that two files share.
type commonRun struct {
	a, b         int // positions of the files, a < b
	tokens       int
	startA, endA int // lines
	startB, endB int
	wholeLines   bool // the run starts and ends with a line in both files
}

func (r commonRun) compare(other commonRun) int {
	return cmp.Or(
		cmp.Compare(r.a, other.a), cmp.Compare(r.b, other.b), cmp.Compare(r.tokens, other.tokens),
		cmp.Compare(r.startA, other.startA), cmp.Compare(r.endA, other.endA),
		cmp.Compare(r.startB, other.startB), cmp.Compare(r.endB, other.endB),
	)
}

// commonRuns returns the common runs of at least size tokens between two different files, sorted.
//
// Every file is cut into chunks of size/2 tokens, and the chunks go into an index. Then a window of size/2 tokens slides
// over every file, token by token, and is looked up in the index. A common run of size tokens always holds one whole
// chunk of the other file, so no such run is missed. Every hit is grown token by token in both directions to the longest
// common run, and a hit inside a run that is already known is skipped. Shorter runs are dropped. The index compares the
// tokens themselves, so two different chunks never meet. A chunk that occurs in more than maxGroup places is compared
// only with the nearest file before, so a block that is copied many times costs linear time.
func commonRuns(ctx context.Context, files []*tokenFile, size int) ([]commonRun, error) {
	index := newChunkIndex(files, max(1, size/2))
	found := make([][]commonRun, len(files))
	group, ctx := errgroup.WithContext(ctx)
	group.SetLimit(runtime.GOMAXPROCS(0))
	for b := range files {
		group.Go(func() error {
			if err := ctx.Err(); err != nil {
				return err
			}
			return thinker.Safely(func() error {
				found[b] = index.runsWith(b, size)
				return nil
			})
		})
	}
	if err := group.Wait(); err != nil {
		return nil, err
	}
	runs := slices.Concat(found...)
	slices.SortFunc(runs, commonRun.compare)
	return slices.Compact(runs), nil
}

// chunkIndex finds the places of a chunk of tokens.
type chunkIndex struct {
	files  []*tokenFile
	width  int            // of a chunk
	top    uint64         // hashBase^(width-1): what the first token of a window weighs
	heads  map[uint64]int // hash -> the first group with it
	groups []chunkGroup
}

// chunkGroup holds the places of one chunk, sorted by file and position.
type chunkGroup struct {
	places []chunkPlace
	next   int // the next group with the same hash, -1 for none
}

type chunkPlace struct{ file, at int }

const hashBase = 0x9E3779B97F4A7C15

func newChunkIndex(files []*tokenFile, width int) *chunkIndex {
	x := &chunkIndex{files: files, width: width, top: 1, heads: make(map[uint64]int)}
	for range width - 1 {
		x.top *= hashBase
	}
	for number, file := range files {
		for at := 0; at+width <= len(file.codes); at += width {
			chunk := file.codes[at : at+width]
			hash := hashOf(chunk)
			group := x.group(hash, chunk)
			if group < 0 {
				next, ok := x.heads[hash]
				if !ok {
					next = -1
				}
				group = len(x.groups)
				x.groups = append(x.groups, chunkGroup{next: next})
				x.heads[hash] = group
			}
			x.groups[group].places = append(x.groups[group].places, chunkPlace{number, at})
		}
	}
	return x
}

// hashOf hashes a window so that the hash of the next window follows from it, see slide.
func hashOf(codes []uint32) uint64 {
	var hash uint64
	for _, code := range codes {
		hash = hash*hashBase + uint64(code) + 1
	}
	return hash
}

// slide moves the hash of a window by one token.
func (x *chunkIndex) slide(hash uint64, dropped, added uint32) uint64 {
	return (hash-(uint64(dropped)+1)*x.top)*hashBase + uint64(added) + 1
}

// group returns the group of a chunk, -1 for none.
func (x *chunkIndex) group(hash uint64, chunk []uint32) int {
	group, ok := x.heads[hash]
	if !ok {
		return -1
	}
	for ; group >= 0; group = x.groups[group].next {
		place := x.groups[group].places[0]
		if slices.Equal(x.files[place.file].codes[place.at:place.at+x.width], chunk) {
			return group
		}
	}
	return -1
}

// diagonal is a file with the distance between two equal tokens. All hits in one common run have the same.
type diagonal struct{ file, offset int }

// runsWith returns the runs file b shares with the files before it. The chunk comes from the earlier file, so each pair
// of files is looked at once.
func (x *chunkIndex) runsWith(b, size int) []commonRun {
	fileB := x.files[b]
	if len(fileB.codes) < x.width {
		return nil
	}
	var runs []commonRun
	covered := make(map[diagonal]int) // where the last known run ends in the earlier file. Hits come in rising order
	hash := hashOf(fileB.codes[:x.width])
	for j := 0; ; j++ {
		if group := x.group(hash, fileB.codes[j:j+x.width]); group >= 0 {
			for _, place := range placesBefore(x.groups[group].places, b) {
				on := diagonal{place.file, place.at - j}
				if place.at < covered[on] {
					continue
				}
				fileA := x.files[place.file]
				back, length := grow(fileA.codes, place.at, fileB.codes, j)
				covered[on] = place.at - back + length
				if length >= size {
					run := runAt(fileA, place.at-back, fileB, j-back, length, size)
					run.a, run.b = place.file, b
					runs = append(runs, run)
				}
			}
		}
		if j+x.width >= len(fileB.codes) {
			return runs
		}
		hash = x.slide(hash, fileB.codes[j], fileB.codes[j+x.width])
	}
}

// placesBefore returns the places of a chunk in the files before b, of many only the nearest.
func placesBefore(places []chunkPlace, b int) []chunkPlace {
	before := sort.Search(len(places), func(i int) bool { return places[i].file >= b })
	if len(places) > maxGroup && before > 0 {
		return places[before-1 : before]
	}
	return places[:before]
}

// grow returns the longest common run through a[i] and b[j]: the tokens in front of them and its whole length.
func grow(a []uint32, i int, b []uint32, j int) (back, length int) {
	for back < i && back < j && a[i-back-1] == b[j-back-1] {
		back++
	}
	ahead := 0
	for i+ahead < len(a) && j+ahead < len(b) && a[i+ahead] == b[j+ahead] {
		ahead++
	}
	return back, back + ahead
}

// runAt names the lines of a common run, cut to whole lines when it stays long enough.
func runAt(fileA *tokenFile, i int, fileB *tokenFile, j, length, size int) commonRun {
	begin, tokens, ok := wholeLines(fileA, i, fileB, j, length)
	whole := ok && tokens >= size
	if whole {
		i, j, length = i+begin, j+begin, tokens
	}
	return commonRun{
		tokens: length, wholeLines: whole,
		startA: int(fileA.first[i]), endA: int(fileA.last[i+length-1]),
		startB: int(fileB.first[j]), endB: int(fileB.last[j+length-1]),
	}
}

// wholeLines returns the part of a run that starts at a line start and ends at a line end in both files: how many
// tokens it leaves out in front, and its length.
func wholeLines(fileA *tokenFile, i int, fileB *tokenFile, j, length int) (begin, tokens int, ok bool) {
	for begin < length && (isClosing(fileA.codes[i+begin]) || !fileA.startsLine(i+begin) || !fileB.startsLine(j+begin)) {
		begin++
	}
	for end := length; end > begin; end-- {
		if fileA.endsAt(i+end) && fileB.endsAt(j+end) {
			return begin, end - begin, true
		}
	}
	return 0, 0, false
}
