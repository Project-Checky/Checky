package live

import (
	"net"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Project-Checky/Checky/internal/llm"
)

func freePort(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	return listener.Addr().String()
}

func TestJevAnswers(t *testing.T) {
	t.Parallel()
	b := newBench(t, nil, handlers(jevReply(goodJev, "150")))
	result, err := b.Jev(t.Context(), triage())
	if err != nil {
		t.Fatal(err)
	}
	if string(result.Data) != goodJev || result.Model != "jev-1.14.0" || result.Provider != "typesafe" || result.InputTokens != 150 || result.OutputTokens != 9 {
		t.Errorf("got %+v", result)
	}
	wantNear(t, "cost", result.CostUSD, 150*0.042/1_000_000) // output tokens are free
	request := b.jev.all()[0]
	if request.path != "/v1/systemone" || request.header.Get("Authorization") != "Bearer "+jevKey || request.header.Get("Content-Type") != "application/json" {
		t.Errorf("sent to %s with %v", request.path, request.header)
	}
	want := `{"model":"jev-latest","state":{"finding":"a cycle, SECRET-STATE"},"questions":{` +
		`"plausible":{"type":"noul","instructions":"Is this finding plausible?"},` +
		`"area":{"type":"choice","instructions":"Which area?","criteria":{"structure":"","change":""}},` +
		`"severity":{"type":"score","instructions":"How severe?","criteria":["low","medium","high"]}}}`
	if request.body != want {
		t.Errorf("sent %s\nwant %s", request.body, want)
	}
	entry := b.entries(t)[0]
	if entry.Provider != "typesafe" || entry.Model != "jev-latest" || entry.Purpose != "triage.finding" || entry.Status != "ok" ||
		entry.InputTokens != 150 || entry.OutputTokens != 9 {
		t.Errorf("logged %+v", entry)
	}
	data, err := os.ReadFile(b.log.Path())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "SECRET-STATE") || strings.Contains(string(data), jevKey) {
		t.Error("the usage log holds the state or the key")
	}
	b.settled(t)
}

func TestJevIsTriedAgainUnderOneReservation(t *testing.T) {
	t.Parallel()
	b := newBench(t, nil, handlers(reply(429, "", "Retry-After", "3"), reply(529, ""), jevReply(goodJev, "150"),
		reply(429, "", "Retry-After", "3601"), reply(503, "", "Retry-After", "99999999999999999999"), reply(503, "down")))
	if _, err := b.Jev(t.Context(), triage()); err != nil {
		t.Fatal(err)
	}
	if len(b.jev.all()) != 3 || !slices.Equal(b.sleeps, []time.Duration{3 * time.Second, 2 * time.Second}) || len(b.entries(t)) != 1 {
		t.Errorf("%d requests, slept %v, %d lines", len(b.jev.all()), b.sleeps, len(b.entries(t)))
	}
	b.sleeps = nil
	_, err := b.Jev(t.Context(), triage())
	wantError(t, err, llm.ErrUnavailable, "typesafe answered HTTP 503: down")
	if !slices.Equal(b.sleeps, []time.Duration{maxWait, maxWait}) { // whatever the service asks
		t.Errorf("slept %v", b.sleeps)
	}
	if got := statuses(b.entries(t)); got != "ok paid, http_503" {
		t.Errorf("logged %s", got)
	}
}

func TestJevFailures(t *testing.T) {
	t.Parallel()
	const onlyNoul = `{"plausible":{"noul":0.9}}`
	for _, tt := range []struct {
		name     string
		reply    http.HandlerFunc
		kind     error
		want     string
		statuses string
		tokens   int
	}{
		{"unusable request", reply(422, `{"detail":"Field required"}`), llm.ErrRefused, `typesafe answered HTTP 422: {"detail":"Field required"}`, "http_422", 0},
		{"redirect", reply(307, "", "Location", "http://127.0.0.1:1/"), llm.ErrUnavailable, "HTTP 307", "http_307", 0},
		{"missing answer", jevReply(onlyNoul, "150"), llm.ErrRefused, "typesafe gave no usable answer: no answer for area", "ok paid", 150},
		{"no answers", jevReply("null", "150"), llm.ErrRefused, "typesafe gave no usable answer: no answers", "ok paid", 150},
		{"outside the range", jevReply(strings.Replace(goodJev, "0.91", "1.1", 1), "150"), llm.ErrRefused, "plausible.noul is 1.1, outside the range 0 to 1", "ok paid", 150},
		{"no usage", reply(200, `{"answers":`+goodJev+`}`), llm.ErrRefused, "typesafe answered without readable usage", "usage_unreadable paid", 0},
		{"no JSON", reply(200, `<html>`), llm.ErrRefused, "without readable usage", "usage_unreadable paid", 0},
		{"tokens below zero", jevReply(goodJev, "-1000"), llm.ErrRefused, "without readable usage", "usage_unreadable paid", 0},
		{"a fraction", jevReply(goodJev, "0.5"), llm.ErrRefused, "without readable usage", "usage_unreadable paid", 0},
		{"a boolean", jevReply(goodJev, "true"), llm.ErrRefused, "without readable usage", "usage_unreadable paid", 0},
		{"a text", jevReply(goodJev, `"150"`), llm.ErrRefused, "without readable usage", "usage_unreadable paid", 0},
		{"null", jevReply(goodJev, "null"), llm.ErrRefused, "without readable usage", "usage_unreadable paid", 0},
		{"lost", hangUp, llm.ErrUnavailable, "typesafe could not be reached: ", "unknown paid", 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			b := newBench(t, nil, handlers(tt.reply))
			_, err := b.Jev(t.Context(), triage())
			wantError(t, err, tt.kind, tt.want)
			entries := b.entries(t)
			if got := statuses(entries); got != tt.statuses || len(b.jev.all()) != 1 {
				t.Fatalf("logged %s after %d requests, want %s", got, len(b.jev.all()), tt.statuses)
			}
			if entries[0].CostUSD == 0 {
				if llm.PaidBy(err) != nil {
					t.Error("nothing was billed")
				}
				return
			}
			cost := paid(t, err)
			wantNear(t, "paid", cost.CostUSD, entries[0].CostUSD)
			if cost.InputTokens != tt.tokens || cost.Provider != "typesafe" {
				t.Errorf("paid %+v", cost)
			}
			b.settled(t)
		})
	}
}

func TestJevWithoutAConnectionCostsNothing(t *testing.T) {
	t.Parallel()
	b := newBench(t, nil, nil, func(s *Settings) { s.TypeSafeBaseURL = closedAddress(t) + "/" })
	_, err := b.Jev(t.Context(), triage())
	wantError(t, err, llm.ErrUnavailable, "typesafe could not be reached: ")
	if got := statuses(b.entries(t)); got != "no_connection" || llm.PaidBy(err) != nil {
		t.Errorf("logged %s, paid %v", got, llm.PaidBy(err))
	}
	b.settled(t)
}
