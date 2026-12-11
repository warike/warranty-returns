package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func produceAnswers(match float64, pick string, pickP float64, score float64) map[string]Answer {
	return map[string]Answer{
		"match":  {Kind: KindYesNo, Yes: match},
		"cause":  {Kind: KindChoice, Pick: pick, Probs: map[string]float64{pick: pickP}},
		"reject": {Kind: KindScore, Score: score},
	}
}

func TestProducePolicy(t *testing.T) {
	cases := []struct {
		name   string
		a      map[string]Answer
		want   Action
		reason string
	}{
		{"clear grower fault credits", produceAnswers(0.95, "grower", 0.90, 0.2), Credit, "grower 0.90"},
		{"at every threshold credits", produceAnswers(0.70, "grower", 0.70, 1.0), Credit, "reject 1.0"},
		{"cold chain goes to a person", produceAnswers(0.90, "cold_chain", 0.95, 3.2), Review, "cause cold_chain"},
		{"handling goes to a person", produceAnswers(0.90, "handling", 0.80, 3.0), Review, "cause handling"},
		{"nothing found goes to a person", produceAnswers(0.10, "none", 0.85, 3.8), Review, "cause none"},
		{"grower but unsure cause", produceAnswers(0.90, "grower", 0.55, 0.5), Review, "grower only 0.55"},
		{"grower but claim not supported", produceAnswers(0.40, "grower", 0.85, 0.8), Review, "claim supported 0.40"},
		{"grower but reject score high", produceAnswers(0.90, "grower", 0.85, 2.4), Review, "reject score 2.4"},
		{"warranty answers fail closed", answers(0.95, "factory", 0.90, 0.2), Review, "incomplete"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d := ProducePolicy(tc.a)
			if d.Action != tc.want || !strings.Contains(d.Reason, tc.reason) {
				t.Fatalf("got %+v, want %s containing %q", d, tc.want, tc.reason)
			}
		})
	}
}

func TestProduceDesk_FiveRecordsOneCredit(t *testing.T) {
	d := desks["produce"]
	if len(d.Records) != 5 {
		t.Fatalf("records = %d, want 5", len(d.Records))
	}
	credits := 0
	for _, r := range d.Records {
		if r.Name == "" || r.State == "" {
			t.Fatalf("record without a name or a state: %+v", r)
		}
		if r.Expected == Credit {
			credits++
		}
	}
	if credits != 1 {
		t.Fatalf("records expected to credit = %d, want 1", credits)
	}
	var cause Question
	for _, q := range d.Questions {
		if q.ID == "cause" {
			cause = q
		}
	}
	for _, opt := range []string{"grower", "cold_chain", "handling", "none"} {
		if _, ok := cause.Criteria[opt]; !ok {
			t.Fatalf("cause options = %v, missing %q", cause.Criteria, opt)
		}
	}
}

const produceReply = `{"model":"jev-1.13.0","answers":{
  "match":{"type":"noul","noul":0.93},
  "cause":{"type":"choice","choice":"grower","probabilities":{"grower":0.91,"cold_chain":0.05,"handling":0.03,"none":0.01}},
  "reject":{"type":"score","score":0.3,"probabilities":{"0":0.75,"1":0.2,"2":0.05,"3":0,"4":0}}
},"usage":{"input_tokens":310,"output_tokens":12}}`

func TestRun_RecordsEveryCallWithItsDate(t *testing.T) {
	srv := fakeServer(t, produceReply, nil)
	defer srv.Close()
	s := Jev("secret")
	s.url = srv.URL

	var table bytes.Buffer
	before := time.Now().UTC()
	res, failed := run(context.Background(), &table, desks["produce"], []*Scorer{s}, 2)
	if failed {
		t.Fatal("run reported a failed call")
	}
	started, err := time.Parse(time.RFC3339, res.StartedAt)
	if err != nil || started.Before(before.Truncate(time.Second)) || res.MeasuredOn != started.Format("2006-01-02") {
		t.Fatalf("started_at %q measured_on %q, want both from the run's clock", res.StartedAt, res.MeasuredOn)
	}
	if res.Desk != "produce" {
		t.Fatalf("desk %q measured_on %q", res.Desk, res.MeasuredOn)
	}
	if len(res.Calls) != 5+2 {
		t.Fatalf("calls = %d, want 5 answers + 2 timing repeats", len(res.Calls))
	}
	first := res.Calls[0]
	if first.Model != "jev" || first.Record != desks["produce"].Records[0].Name || first.Round != 0 {
		t.Fatalf("first call = %+v", first)
	}
	if first.InputTokens != 310 {
		t.Fatalf("input tokens = %d, want the 310 the reply reported", first.InputTokens)
	}
	if first.Answers["cause"].Pick != "grower" || first.Action != Credit {
		t.Fatalf("first call answers %+v action %s", first.Answers, first.Action)
	}
	for _, c := range res.Calls[5:] {
		if c.Round == 0 || c.Record != desks["produce"].Records[0].Name {
			t.Fatalf("timing repeat = %+v, want a later round on the first record", c)
		}
	}
	if !strings.Contains(table.String(), "credit  grower 0.91, match 0.93, reject 0.3") {
		t.Fatalf("table has no action and reason for the avocados:\n%s", table.String())
	}

	out := filepath.Join(t.TempDir(), "run.json")
	if err = writeResults(out, res); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	var back Results
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatal(err)
	}
	got := back.Calls[0]
	if len(back.Calls) != 7 || got.Action != Credit || got.InputTokens != 310 ||
		got.Answers["cause"].Probs["grower"] != 0.91 || got.Answers["reject"].Score != 0.3 {
		t.Fatalf("round trip lost the first call: %+v", got)
	}
}

func TestRun_KeepsAFailedCallAsAnError(t *testing.T) {
	srv := fakeServer(t, `{"answers":{}}`, nil)
	defer srv.Close()
	s := Jev("secret")
	s.url = srv.URL

	res, failed := run(context.Background(), &bytes.Buffer{}, desks["produce"], []*Scorer{s}, 0)
	if !failed || len(res.Calls) != 5 || !strings.Contains(res.Calls[0].Error, "no answer") {
		t.Fatalf("failed %v calls %+v", failed, res.Calls)
	}
}
