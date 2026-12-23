package news

import (
	"slices"

	"github.com/Project-Checky/Checky/internal/kind"
)

// teamWhy is the reason on the tile about the team when no theme asks a question: all of them are going well.
const teamWhy = "This is how the team works together, and it is worth saying so."

// measuredWhy is the reason on a tile the program builds, per candidate type that can have tier 1.
func measuredWhy(candidateType string) string {
	switch candidateType {
	case kind.NewsRuleBreak:
		return "A written rule is broken."
	case kind.NewsStructure:
		return "The structure of the modules got worse."
	default:
		return "A written target is broken."
	}
}

// measuredTile builds a tile from a candidate alone: its title, and its facts as rows.
func measuredTile(c kind.NewsCandidate) kind.BriefingTile {
	return kind.BriefingTile{
		Candidates: []string{c.Type}, Title: c.Title, Rows: factRows(c.Facts, c.Title, tagWatch), Why: measuredWhy(c.Type), Measured: true,
	}
}

// teamTile builds the tile about the team: one row per flagged theme in the fixed words of team.harmony, and as the reason the
// question of the first theme that needs a look. No model words a sentence about how people work together, so none can blame
// or name anyone (docs/adr/0314, 0329).
func teamTile(c kind.NewsCandidate) kind.BriefingTile {
	tile := kind.BriefingTile{Candidates: []string{kind.NewsTeam}, Title: c.Title, Why: teamWhy, Measured: true}
	for _, theme := range c.Entries[:min(maxRows, len(c.Entries))] {
		tag := tagBetter
		if theme.Flag == kind.FlagLook {
			tag = tagWatch
		}
		tile.Rows = append(tile.Rows, kind.TileRow{Text: theme.Detail, Tag: tag})
	}
	for _, theme := range c.Entries {
		if question := textOf(theme.Question); theme.Flag == kind.FlagLook && question != "" {
			tile.Why = question
			break
		}
	}
	return tile
}

// tilesOf returns the tiles of an answer. A tile that names the team is replaced by the one the program builds. Another
// candidate type the model put beside it leaves the tiles, and is sorted with the types that have none.
func tilesOf(answer todayAnswer, candidates []kind.NewsCandidate) []kind.BriefingTile {
	team := slices.IndexFunc(candidates, func(c kind.NewsCandidate) bool { return c.Type == kind.NewsTeam })
	tiles := make([]kind.BriefingTile, len(answer.Tiles))
	for i, tile := range answer.Tiles {
		if team >= 0 && slices.Contains(tile.Candidates, kind.NewsTeam) {
			tiles[i] = teamTile(candidates[team])
			continue
		}
		tiles[i] = kind.BriefingTile{
			Candidates: tile.Candidates, Title: tile.Title, Statement: tile.Statement, Rows: tile.Rows, Why: tile.Why,
		}
	}
	return tiles
}

// holds reports whether a tile covers one of the types.
func holds(tile kind.BriefingTile, types ...string) bool {
	return slices.ContainsFunc(types, func(name string) bool { return slices.Contains(tile.Candidates, name) })
}

// leadFirst returns the tiles with every candidate that must have a tile, the first of them in front. One that no tile holds
// gets a measured tile. The tile of the first one moves to the front, and its type becomes the first type of that tile. When
// there are then too many tiles, the last one that holds none of these candidates goes.
func leadFirst(tiles []kind.BriefingTile, leads []kind.NewsCandidate) []kind.BriefingTile {
	if len(leads) == 0 {
		return tiles
	}
	tiles = slices.Clone(tiles)
	must := candidateTypes(leads)
	for _, lead := range slices.Backward(leads) { // so a tile added for the first one stands before one added for the second
		if !slices.ContainsFunc(tiles, func(tile kind.BriefingTile) bool { return holds(tile, lead.Type) }) {
			tiles = slices.Insert(tiles, 0, measuredTile(lead))
		}
	}
	at := slices.IndexFunc(tiles, func(tile kind.BriefingTile) bool { return holds(tile, must[0]) })
	head := tiles[at]
	head.Candidates = append([]string{must[0]}, slices.DeleteFunc(slices.Clone(head.Candidates), func(name string) bool { return name == must[0] })...)
	tiles = slices.Insert(slices.Delete(tiles, at, at+1), 0, head)
	for i := len(tiles) - 1; i >= 0 && len(tiles) > maxTiles; i-- {
		if !holds(tiles[i], must...) {
			tiles = slices.Delete(tiles, i, i+1)
		}
	}
	return tiles
}

// moodOf returns the mood and its reason, by rule, from the candidate that leads the first tile. The model never sets it.
func moodOf(tiles []kind.BriefingTile, candidates []kind.NewsCandidate) (mood, reason string) {
	if len(tiles) == 0 {
		return kind.MoodCalm, "No tile leads this briefing."
	}
	at := slices.IndexFunc(candidates, func(c kind.NewsCandidate) bool { return c.Type == tiles[0].Candidates[0] })
	lead := candidates[at] // the schema allows the types of the candidates only
	switch {
	case lead.Type == kind.NewsRuleBreak && lead.Direction == kind.Worse:
		mood = kind.MoodAlarmed
	case lead.Direction == kind.Better:
		mood = kind.MoodHappy
	case lead.Tier >= 1 && lead.Tier <= 3 && lead.Unusual:
		mood = kind.MoodAttentive
	default:
		mood = kind.MoodCalm
	}
	return mood, lead.Title
}
