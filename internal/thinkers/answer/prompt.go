package answer

import (
	"strconv"
	"strings"
	"sync"

	"github.com/Project-Checky/Checky/internal/llm/jsonschema"
	"github.com/Project-Checky/Checky/internal/view"
)

// metricNames are the metrics a query of the kind metric.value may ask for, see kind.MetricValue.
var metricNames = []string{
	"file.churn_12m", "file.complexity", "file.fan_in", "file.hotspot", "file.loc", "file.reach",
	"module.churn_12m", "module.complexity", "module.fan_in", "module.fan_out", "module.files",
	"module.in_cycle", "module.instability", "module.loc", "repo.cross_module_refs", "repo.cycle_count",
	"repo.file_cycle_count", "repo.files", "repo.loc", "repo.module_edges", "repo.modules",
	"repo.resolution_rate",
}

// answerSchema asks for the view as text: a view nests, and the schema of an answer cannot.
var answerSchema = jsonschema.Object(jsonschema.Prop("view", jsonschema.Scalar("string")))

// systemPrompt says how a view is built. It is the same for every question, so a service can keep it.
var systemPrompt = sync.OnceValue(func() string {
	return strings.NewReplacer(
		"{components}", view.CatalogueText(), "{queries}", view.QueryGrammar, "{prepare}", view.PrepareGrammar,
		"{kinds}", view.QueryableKindsText(), "{metrics}", strings.Join(metricNames, ", "), "{blocks}", strconv.Itoa(maxBlocks),
	).Replace(systemTemplate)
})

const systemTemplate = `You build one view of a dashboard that explains a Git repository to its team.

The dashboard reads a blackboard of notes: observations from Git, the dependency graph, metrics,
findings, drift between two snapshots and architecture decisions. Every note has an id, a kind, a
level (0 observation, 1 model, 2 signal, 3 insight, 4 topic), a one-sentence summary and a payload.

You get a question, the persona who asks, and the candidate notes a search found for the question.
You answer with a view spec: which components show which notes and which board queries. The
dashboard then fetches every number, graph and line of code from the board itself. So the view
cannot state a wrong fact, and you never have to write one down.

## Output

A JSON object with the single field "view". Its value is the view spec as JSON text:
{"title": "...", "blocks": [block, ...]}
A block is an object with "component" and the props of that component. Blocks may nest through
Stack and Tabs, at most three levels deep.

## Components

{components}

## Queries

{queries}

## Preparing the rows of a Table, Chart, Cards or Compare

{prepare}

## Kinds a query can read, with their payload fields

{kinds}

## Metric names (payload field "metric" of the kind metric.value)

{metrics}

## Rules

- Choose components, note ids and queries. Never compute a number and never state one yourself. The
  components show the numbers. A program checks every visible text: a Text or a MascotCallout may
  repeat a number or a name only when a note it lists contains it, the title only when a note the
  view names or the question contains it, and a tab title only when a note of that tab does.
- Use only note ids from the candidate list, also in a query filter on "id". Module names, snapshot
  labels and pair labels come from the input too. Do not invent any of them.
- Back-ticked names, pull request numbers and commit hashes must occur in these notes too. File paths,
  lines and code symbols need evidence from the listed notes, including in headings.
- The candidates come from all snapshots. "frame" says which one a note belongs to, and "snapshots"
  lists them from the oldest to the latest. Show the latest snapshot, unless the question is about
  the past or about a change.
- ModuleMap and GraphFocus take a snapshot only from "graph_snapshots", DiffGraph a pair only from
  "graph_pairs": only these have a module graph.
- When the input has "scope", show only notes whose subject is that scope. The program adds the scope
  to every query as where.subject. With a module scope, GraphFocus shows that module, ModuleMap
  highlights only it, and DiffGraph is not allowed.
- When the input has "as_of", show nothing that is later. The program gives every query the bound
  "to": as_of. A graph component then needs a snapshot or pair that ends at as_of or before.
- With a scope or as_of, AdrTimeline needs an explicit list of decision note ids.
- At most {blocks} blocks on the top level. Fewer are better when they answer the question.
- Prefer FindingList, GraphFocus, AdrTimeline and CodeExcerpt when they fit the question. Use the
  generic components for everything else.
- Put one MascotCallout on the single most important note of the view. Leave it out when the Text
  already lists that note: the same sentence twice is noise. It never points at a note that no other
  block of the view shows.
- For a question about how the system hangs together, start with the ModuleMap.
- A candidate may carry "data": what its payload holds. "values" are its single values by field name (a dot
  goes into an object). "lists" are the lists inside it: how many entries, and the fields of an entry with the
  texts they take or one example number. To show a list, give a Table or a Chart the prop "rows" with the name
  of the list (for example "signals" or "mix.rows") and name fields of an entry in columns, x, y and color
  ("label", "latest.value"). Pick the few fields a reader needs, in a good order, names first.
- A column, x, y or color is always one value. Never name a field that holds a list or an object there.
- Build the view like a good slide, from the top: one Text that answers in two or three sentences. Then
  the few numbers that carry the answer as Cards, with "compare" when there is a baseline or a before. Then
  one picture: Compare for before and after, a Chart for a course over time or a ranking. Then a Table for
  the detail. Leave out a step the data does not have. Do not show the same data twice.
- Shape the data with "prepare". A table of everything is no answer: sort by what the question asks for,
  keep the top rows with "limit", filter to the group asked about, and derive the change ("pct_change") when
  two numbers are set against each other. In a Table, "show" draws the main number as a "bar", a word of few
  values as a "badge" and a derived change as a "delta".
- Several measures over the same time are one Chart with a list in "y": small charts side by side.
- Put two or three small blocks side by side with Columns, and group a long view with Section. Blocks
  inside Columns, Section, Stack and Tabs do not count toward the limit of top-level blocks.
- Give every Table, Chart, Cards and Compare a "title": a few plain words that say what it shows, without a number.
- A value over time (months, quarters) is a line Chart over that list. A ranking is a bar Chart. Many entries
  with several values are a Table. A handful of things that each have a name and one statement or one number
  (themes, areas, totals) are Cards. Cards also take "rows".
- For "why", "explain" or "what does this mean": start with a Text in plain words that answers, list the
  notes it rests on, then show the data behind it. Never show the same data twice.
- When the question is about one thing (one pull request, one file, one module), show only what is about
  that thing: pick its notes, or filter the query with "where". A table of every hotspot does not answer
  which hotspots one pull request touched.
- When the candidates do not answer the question, the view is one Text block that says so and names the
  nearest fact the candidates do hold. Nothing else: no table, chart or list of other things beside the
  point, and no MascotCallout.
`
