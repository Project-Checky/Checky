package cli

import (
	"cmp"
	"context"
	"encoding/json/jsontext"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Project-Checky/Checky/internal/export"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/thinker"
)

// catalogRow is a thinker in the output of checky catalog --json.
type catalogRow struct {
	ID       string         `json:"id"`
	Type     thinker.Type   `json:"type"`
	Level    int            `json:"level"`
	Stage    int            `json:"stage"`
	Frame    note.FrameType `json:"frame"`
	Consumes []string       `json:"consumes"` // an optional kind ends with "?"
	Produces []string       `json:"produces"`
	ModelUse *string        `json:"model_use"`
}

func (a *app) catalogCommand() *cobra.Command {
	var asJSON, pipeline, features bool
	cmd := newCommand("catalog", "Print the thinkers in run order and check that the note kinds form no cycle.", nil,
		func(context.Context, []string) error {
			if features {
				return a.printFeatures()
			}
			all, err := a.thinkers()
			if err != nil {
				return err
			}
			order, err := thinker.Order(all)
			if err != nil {
				return err
			}
			switch {
			case pipeline:
				return a.out.json(export.CatalogueOf(order))
			case asJSON:
				return a.out.json(catalogRows(order), jsontext.WithIndent(" "))
			}
			return a.printCatalog(catalogRows(order))
		})
	addSwitch(cmd, &asJSON, "json", "Print a JSON list.")
	addSwitch(cmd, &features, "features", "Print the features and plugins, and whether they are switched on.")
	addSwitch(cmd, &pipeline, "pipeline", "As JSON, what the runs page draws the pipeline from: the thinkers, the names of the levels and the first inputs.")
	return cmd
}

func catalogRows(order []thinker.Registered) []catalogRow {
	rows := make([]catalogRow, len(order))
	for i, t := range order {
		m := t.Manifest
		rows[i] = catalogRow{ID: m.ID, Type: m.Type, Level: m.Level, Stage: m.Stage, Frame: m.Frame, Produces: m.Produces}
		for _, input := range m.Consumes {
			name := input.Kind
			if input.Optional {
				name += "?"
			}
			rows[i].Consumes = append(rows[i].Consumes, name)
		}
		if m.ModelUse != "" {
			rows[i].ModelUse = &m.ModelUse
		}
	}
	return rows
}

func (a *app) printCatalog(rows []catalogRow) error {
	for _, row := range rows {
		err := a.out.linef("%-22s %-14s E%d stage %d %-8s %s -> %s", row.ID, row.Type, row.Level, row.Stage, row.Frame,
			cmp.Or(strings.Join(row.Consumes, ", "), "-"), strings.Join(row.Produces, ", "))
		if err != nil {
			return err
		}
	}
	return a.out.linef("%d thinkers, %d kinds, no cycle", len(rows), len(kind.All()))
}
