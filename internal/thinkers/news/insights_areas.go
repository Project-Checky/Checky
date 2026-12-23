package news

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/Project-Checky/Checky/internal/isotime"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/textutil"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/changes"
)

const (
	areaRows       = 14
	recentMonths   = 4  // "recent": the last four months, the newest one may be a part of a month
	minMonthMerges = 3  // with one or two merges a share is 50% or 100% and says nothing
	busyMerges     = 20 // an area with fewer merges in the recent months has no stable top author
	minPeople      = 3  // as team.harmony: in a smaller team a team figure points at a person
	botSuffix      = "[bot]"
	loginPrefix    = "login:"
)

// areasFrom is the first month of the area chart: the year of the cutoff the repositories compare with.
var areasFrom = time.Date(2025, time.January, 1, 0, 0, 0, 0, time.UTC)

// person is the key of the person behind a merge, "" for nobody. It is read to count and never written.
type person string

// areaChart says who carries the busiest areas, over the whole history up to the newest snapshot, the same in the note of
// every comparison.
//
//   - An area is a module of the newest snapshot. A module whose name starts with the name of its group and a hyphen is folded
//     into the area without that start: on Artemis client-exam (group client) and exam (group server) are the area exam. A
//     merge counts once for every area it changed.
//   - The person behind a merge is the login of the author of its pull request when the change has one, else the first author
//     name of the change. A merge of a bot and one without a known author are not counted. A person who merges through pull
//     requests and also commits directly counts as two people, because nothing on the board joins a login to a name.
//   - The top author of an area is the one person with the most merges of the area in the recent months; with a tie there is
//     none. A cell is the same when that person has the most merges of the month, a tie in the month included.
//
// The note holds no flag per area that would tie a top author to the name in CODEOWNERS. With fewer than minPeople people in
// the months of the chart there is no chart, because in a very small team a share points at a person.
type areaChart struct {
	months []string
	merges map[string]map[string]map[person]int // area -> month -> person -> merges
	busy   int                                  // merges in the recent months from which an area is busy
}

func (in *insights) areas(ctx context.Context) (*kind.AreaChart, error) {
	if in.graph == nil {
		return nil, nil
	}
	areaOf := areasOfModules(in.graph.Payload.Modules)
	chart := in.readAreas(areaOf, busyMerges)
	if chart == nil {
		return nil, nil
	}
	shown := chart.busiest()
	owners, err := in.areaOwners(ctx, shown, areaOf)
	if err != nil {
		return nil, err
	}
	return chart.draw(shown, owners), nil
}

func areasOfModules(nodes []kind.ModuleNode) map[string]string {
	areaOf := make(map[string]string, len(nodes))
	for _, node := range nodes {
		areaOf[node.Name] = node.Name
		if node.Group != "" {
			areaOf[node.Name] = strings.TrimPrefix(node.Name, node.Group+"-")
		}
	}
	return areaOf
}

// readAreas counts the merges of people. It returns nil without a merge in the months of the chart, and with too few people.
func (in *insights) readAreas(areaOf map[string]string, busy int) *areaChart {
	chart := &areaChart{merges: make(map[string]map[string]map[person]int), busy: busy}
	people := make(map[person]bool)
	var earliest time.Time
	for _, n := range in.changes {
		who := in.person(n.Payload)
		if who == "" || n.Time.Before(areasFrom) {
			continue
		}
		var areas []string
		for _, module := range n.Payload.Modules {
			if area, known := areaOf[module]; known {
				areas = append(areas, area)
			}
		}
		month := isotime.Month(n.Time)
		for _, area := range sortedSet(areas) {
			if earliest.IsZero() {
				earliest = n.Time // the changes are sorted by time
			}
			people[who] = true
			if chart.merges[area] == nil {
				chart.merges[area] = make(map[string]map[person]int)
			}
			if chart.merges[area][month] == nil {
				chart.merges[area][month] = make(map[person]int)
			}
			chart.merges[area][month][who]++
		}
	}
	if len(people) < minPeople {
		return nil
	}
	chart.months = changes.Months(earliest, in.window.End)
	return chart
}

// person returns who is behind a merge, "" for a bot and for a merge without a known author.
func (in *insights) person(c kind.Change) person {
	isBot := func(name string) bool { return strings.HasSuffix(strings.ToLower(name), botSuffix) }
	if pull := in.pull(c); pull != nil {
		if pull.Author == "" || pull.AuthorType == kind.AuthorBot || isBot(pull.Author) {
			return ""
		}
		return person(loginPrefix + textutil.Fold(pull.Author))
	}
	if len(c.Authors) == 0 || c.Authors[0] == "" || isBot(c.Authors[0]) {
		return ""
	}
	return person("name:" + c.Authors[0])
}

func (a *areaChart) recent() []string { return a.months[max(0, len(a.months)-recentMonths):] }

func (a *areaChart) total(area string) int {
	total := 0
	for _, counted := range a.merges[area] {
		total += sum(counted)
	}
	return total
}

func sum(counted map[person]int) int {
	total := 0
	for _, n := range counted {
		total += n
	}
	return total
}

// busiest returns the areas of the rows, the one with the most merges first.
func (a *areaChart) busiest() []string {
	totals := make(map[string]int, len(a.merges))
	for area := range a.merges {
		totals[area] = a.total(area)
	}
	areas := slices.SortedFunc(maps.Keys(totals), func(x, y string) int {
		return cmp.Or(cmp.Compare(totals[y], totals[x]), cmp.Compare(x, y))
	})
	return areas[:min(areaRows, len(areas))]
}

// top returns the one person with the most merges of an area in the recent months, "" for a tie, and the merges of all.
func (a *areaChart) top(area string) (who person, total int) {
	counted := make(map[person]int)
	for _, month := range a.recent() {
		for who, n := range a.merges[area][month] {
			counted[who] += n
		}
	}
	most := 0
	for candidate, n := range counted {
		switch {
		case n > most:
			who, most = candidate, n
		case n == most:
			who = ""
		}
	}
	return who, sum(counted)
}

// draw returns the chart. owners are the owners per area, nil when the repository has no CODEOWNERS file.
func (a *areaChart) draw(shown []string, owners map[string][]string) *kind.AreaChart {
	out := &kind.AreaChart{
		Months: a.months, RecentFrom: a.recent()[0], MinMonthMerges: minMonthMerges, BusyMerges: a.busy, SameTop: a.sameTop(),
	}
	named := 0
	for _, area := range shown {
		who, _ := a.top(area)
		row := kind.AreaRow{Area: area, Merges: a.total(area), Cells: make([]kind.AreaCell, len(a.months))}
		for i, month := range a.months {
			row.Cells[i] = areaCell(a.merges[area][month], who)
		}
		if owner := owners[area]; len(owner) > 0 {
			row.Owner = new("team")
			if len(owner) == 1 && !strings.Contains(owner[0], "/") {
				row.Owner = new("one person")
			}
			// a login in CODEOWNERS is "@name"; a team or an e-mail address is no login
			if login, isLogin := strings.CutPrefix(string(who), loginPrefix); isLogin && len(owner) == 1 && owner[0] == "@"+login {
				named++
			}
		}
		out.Rows = append(out.Rows, row)
	}
	if owners != nil {
		out.OwnerIsTop = &kind.AreaShare{Areas: named, Of: len(shown)}
	}
	return out
}

func areaCell(counted map[person]int, top person) kind.AreaCell {
	cell := kind.AreaCell{Merges: sum(counted)}
	if cell.Merges < minMonthMerges {
		return cell
	}
	most := slices.Max(slices.Collect(maps.Values(counted)))
	cell.Share = new(textutil.Round(float64(most)/float64(cell.Merges), 2))
	cell.Same = top != "" && counted[top] == most
	return cell
}

// sameTop says of how many busy areas one person is the top author, nil without a busy area.
func (a *areaChart) sameTop() *kind.AreaShare {
	busy := 0
	leads := make(map[person]int)
	for area := range a.merges {
		who, total := a.top(area)
		if total < a.busy {
			continue
		}
		busy++
		if who != "" {
			leads[who]++
		}
	}
	if busy == 0 {
		return nil
	}
	same := &kind.AreaShare{Of: busy}
	for _, n := range leads {
		same.Areas = max(same.Areas, n)
	}
	return same
}

// areaOwners returns the owners of most files of each area at the newest snapshot, in lower case, none when most files have
// no owner. It returns nil when the repository has no CODEOWNERS file there.
func (in *insights) areaOwners(ctx context.Context, areas []string, areaOf map[string]string) (map[string][]string, error) {
	if in.graph.Attachment == "" {
		return nil, nil
	}
	text, found, err := in.codeowners(ctx)
	if err != nil || !found {
		return nil, err
	}
	rules, err := readOwnerRules(text)
	if err != nil {
		return nil, err
	}
	const separator = "\x00" // sorts before every character, so joined owners sort as the lists do
	votes := make(map[string]map[string]int, len(areas))
	for _, area := range areas {
		votes[area] = make(map[string]int)
	}
	for i, path := range in.table.Files {
		module := in.table.FileModule[i]
		if module < 0 {
			continue
		}
		area, known := areaOf[in.table.Modules[module]]
		if !known || votes[area] == nil {
			continue
		}
		owners := slices.Clone(ownersOf(path, rules))
		for i, owner := range owners {
			owners[i] = textutil.Fold(owner)
		}
		slices.Sort(owners)
		votes[area][strings.Join(owners, separator)]++
	}
	owners := make(map[string][]string, len(areas))
	for area, counted := range votes {
		if len(counted) == 0 {
			continue
		}
		most := slices.MinFunc(slices.Collect(maps.Keys(counted)), func(a, b string) int {
			return cmp.Or(cmp.Compare(counted[b], counted[a]), cmp.Compare(a, b))
		})
		if most != "" {
			owners[area] = strings.Split(most, separator)
		}
	}
	return owners, nil
}

func (in *insights) codeowners(ctx context.Context) (text string, found bool, err error) {
	commit := in.rc.Frame.Commit
	for _, path := range codeownersPaths {
		if found, err = in.rc.Git.Exists(ctx, commit, path); err != nil {
			return "", false, err
		}
		if found {
			text, err = in.rc.Git.FileText(ctx, commit, path)
			return text, true, err
		}
	}
	return "", false, nil
}
