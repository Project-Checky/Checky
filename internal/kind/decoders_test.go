package kind_test

import (
	"fmt"

	"github.com/Project-Checky/Checky/internal/kind"
)

// roundTrip decodes a stored payload into the struct of its kind.
func roundTrip(name string, raw []byte) (any, error) {
	decode, ok := decoders[name]
	if !ok {
		return nil, fmt.Errorf("no decoder for the kind %s", name)
	}
	return decode(raw)
}

func decodeAs[T any](raw []byte) (any, error) {
	return kind.Decode[T](raw)
}

var decoders = map[string]func([]byte) (any, error){
	"adr":                   decodeAs[kind.ADR],
	"adr.coverage":          decodeAs[kind.ADRCoverage],
	"adr.occasion":          decodeAs[kind.ADROccasion],
	"adr.review":            decodeAs[kind.ADRReview],
	"answer":                decodeAs[kind.Answer],
	"api.spec":              decodeAs[kind.APISpec],
	"api.surface":           decodeAs[kind.APISurface],
	"briefing":              decodeAs[kind.Briefing],
	"briefing.today":        decodeAs[kind.BriefingToday],
	"change":                decodeAs[kind.Change],
	"change.ai_signal":      decodeAs[kind.AISignal],
	"change.hotspots":       decodeAs[kind.ChangeHotspots],
	"change.review":         decodeAs[kind.ChangeReview],
	"change.triage":         decodeAs[kind.ChangeTriage],
	"ci.run":                decodeAs[kind.CIRun],
	"code.dependency_graph": decodeAs[kind.DependencyGraph],
	"code.span":             decodeAs[kind.CodeSpan],
	"code.symbols":          decodeAs[kind.CodeSymbols],
	"code.test_map":         decodeAs[kind.TestMap],
	"cohort.report":         decodeAs[kind.CohortReport],
	"comment.tone":          decodeAs[kind.CommentTone],
	"deploy.event":          decodeAs[kind.DeployEvent],
	"drift.cause":           decodeAs[kind.DriftCause],
	"drift.changepoint":     decodeAs[kind.DriftChangepoint],
	"drift.item":            decodeAs[kind.DriftItem],
	"drift.verdict":         decodeAs[kind.DriftVerdict],
	"finding.candidate":     decodeAs[kind.FindingCandidate],
	"finding.ranked":        decodeAs[kind.FindingRanked],
	"finding.triage":        decodeAs[kind.FindingTriage],
	"flow.facts":            decodeAs[kind.FlowFacts],
	"git.commit":            decodeAs[kind.GitCommit],
	"github.comment":        decodeAs[kind.PullComment],
	"github.discussion":     decodeAs[kind.PullDiscussion],
	"github.issue":          decodeAs[kind.GithubItem],
	"github.pull_request":   decodeAs[kind.GithubItem],
	"github.review":         decodeAs[kind.PullReview],
	"history.churn":         decodeAs[kind.HistoryChurn],
	"history.cochange":      decodeAs[kind.HistoryCochange],
	"history.ownership":     decodeAs[kind.HistoryOwnership],
	"insights.facts":        decodeAs[kind.InsightsFacts],
	"judgment":              decodeAs[kind.Judgment],
	"metric.value":          decodeAs[kind.MetricValue],
	"module.facts":          decodeAs[kind.ModuleFacts],
	"module.map":            decodeAs[kind.ModuleMap],
	"news.facts":            decodeAs[kind.NewsFacts],
	"persona":               decodeAs[kind.Persona],
	"question":              decodeAs[kind.Question],
	"repo.snapshot":         decodeAs[kind.RepoSnapshot],
	"rule":                  decodeAs[kind.Rule],
	"rule.check":            decodeAs[kind.RuleCheck],
	"scan.finding":          decodeAs[kind.ScanFinding],
	"team.harmony":          decodeAs[kind.TeamHarmony],
	"topic":                 decodeAs[kind.Topic],
	"verdict.balance":       decodeAs[kind.VerdictBalance],
	"work.facts":            decodeAs[kind.WorkFacts],
}
