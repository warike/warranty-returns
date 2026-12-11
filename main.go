package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"
	"time"
)

// Each return is the customer's form plus the technician's note, as the
// warranty desk would see it.
var returns = []string{
	`Customer: dishwasher stopped heating after 3 months, dishes come out cold.
Technician: heating element open circuit, solder joint on the element failed. No scale, no damage, no signs of misuse. Replaced under warranty.`,

	`Customer: washing machine makes a loud noise and the drum does not spin.
Technician: drum bearing destroyed. Found two bricks and a soaked rug inside the drum; load well above the rated 8 kg. Housing cracked from the inside.`,

	`Customer: fridge is not cooling, food spoiled.
Technician: compressor and thermostat fine, cabinet reaches 4 C in 40 minutes. Door seal has a straight cut about 15 cm long, looks made with a blade. Unit cools as designed with the seal replaced.`,

	`Customer: oven arrived with the glass door cracked.
Technician: crack starts at the lower corner, consistent with an impact. Outer box crushed on the same corner, delivery photos attached. Oven itself works.`,

	`Customer: laptop screen flickers now and then, mostly in the evening.
Technician: two hours on the bench, could not reproduce. No error logs, no physical damage, cable seated. Returned to customer.`,
}

// Record is one input as the desk sees it, with the action a person would
// take on it.
type Record struct {
	Name     string `json:"name"`
	State    string `json:"state"`
	Expected Action `json:"expected"`
}

// Desk is one use case: its records, its three questions and its policy.
type Desk struct {
	Name      string
	Records   []Record
	Questions []Question
	Policy    func(map[string]Answer) Decision
}

var desks = map[string]Desk{
	"warranty": {
		Name: "warranty", Questions: questions, Policy: Policy,
		Records: []Record{
			{Name: "Dishwasher", State: returns[0], Expected: Pay},
			{Name: "Washing machine", State: returns[1], Expected: Review},
			{Name: "Fridge", State: returns[2], Expected: Review},
			{Name: "Oven", State: returns[3], Expected: Review},
			{Name: "Laptop", State: returns[4], Expected: Review},
		},
	},
	"produce": {Name: "produce", Records: produceRecords, Questions: produceQuestions, Policy: ProducePolicy},
}

// Call is one HTTP call to one model: what came back, what the policy did
// with it, and the stopwatch around the call. Round 0 is the answer pass;
// later rounds repeat the first record for timing.
type Call struct {
	Record string  `json:"record"`
	Model  string  `json:"model"`
	Round  int     `json:"round"`
	Ms     float64 `json:"ms"`
	// InputTokens is what the API billed for the call, when it says.
	InputTokens int               `json:"input_tokens,omitempty"`
	Answers     map[string]Answer `json:"answers,omitempty"`
	Action      Action            `json:"action,omitempty"`
	Reason      string            `json:"reason,omitempty"`
	Error       string            `json:"error,omitempty"`
}

// Results is everything one run measured, dated, with its inputs.
type Results struct {
	Desk       string     `json:"desk"`
	MeasuredOn string     `json:"measured_on"`
	StartedAt  string     `json:"started_at"`
	Models     []string   `json:"models"`
	Records    []Record   `json:"records"`
	Questions  []Question `json:"questions"`
	Calls      []Call     `json:"calls"`
}

func main() {
	deskName := flag.String("desk", "warranty", "which records and questions: warranty or produce")
	repeat := flag.Int("repeat", 0, "extra timed calls per model on the first record")
	out := flag.String("out", "", "write every call as JSON to this file")
	flag.Parse()
	d, ok := desks[*deskName]
	if !ok {
		fmt.Fprintf(os.Stderr, "unknown desk %q: warranty or produce\n", *deskName)
		os.Exit(64)
	}

	loadDotEnv()
	scorers := scorersFromEnv()
	if len(scorers) == 0 {
		fmt.Fprintln(os.Stderr, "no backend configured; see README")
		os.Exit(2)
	}

	res, failed := run(context.Background(), os.Stdout, d, scorers, *repeat)
	if *out != "" {
		if err := writeResults(*out, res); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
	if failed {
		os.Exit(1)
	}
}

// run asks every model about every record, prints one table per record and
// returns every call. failed is true when any call errored.
func run(ctx context.Context, w io.Writer, d Desk, scorers []*Scorer, repeat int) (Results, bool) {
	now := time.Now().UTC()
	res := Results{
		Desk:       d.Name,
		MeasuredOn: now.Format("2006-01-02"),
		StartedAt:  now.Format(time.RFC3339),
		Records:    d.Records,
		Questions:  d.Questions,
	}
	for _, s := range scorers {
		res.Models = append(res.Models, s.Name)
	}
	failed := false
	call := func(s *Scorer, r Record, round int) Call {
		start := time.Now()
		a, err := s.Score(ctx, r.State, d.Questions)
		c := Call{Record: r.Name, Model: s.Name, Round: round, Ms: float64(time.Since(start).Microseconds()) / 1000}
		if err != nil {
			failed = true
			c.Error = err.Error()
			return c
		}
		dec := d.Policy(a)
		c.Answers, c.Action, c.Reason, c.InputTokens = a, dec.Action, dec.Reason, s.LastInputTokens
		return c
	}

	ids := make([]string, len(d.Questions))
	for i, q := range d.Questions {
		ids[i] = q.ID
	}
	for _, r := range d.Records {
		fmt.Fprintf(w, "%s  %s\n", strings.ToUpper(r.Name), r.State)
		tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
		fmt.Fprintf(tw, "  \t\t%s\taction\treason\n", strings.Join(ids, "\t"))
		for _, s := range scorers {
			c := call(s, r, 0)
			res.Calls = append(res.Calls, c)
			if c.Error != "" {
				fmt.Fprintf(tw, "  %s\t%.0fms\t%s\terror: %s\n", s.Name, c.Ms, strings.Repeat("\t", len(ids)), c.Error)
				continue
			}
			cells := make([]string, len(d.Questions))
			for i, q := range d.Questions {
				cells[i] = answerCell(q, c.Answers[q.ID])
			}
			fmt.Fprintf(tw, "  %s\t%.0fms\t%s\t%s\t%s\n", s.Name, c.Ms, strings.Join(cells, "\t"), c.Action, c.Reason)
		}
		tw.Flush()
		fmt.Fprintln(w)
	}

	if repeat > 0 && len(d.Records) > 0 {
		first := d.Records[0]
		fmt.Fprintf(w, "TIMING  %d more calls per model on %s\n", repeat, first.Name)
		for _, s := range scorers {
			var ms []string
			for round := 1; round <= repeat; round++ {
				c := call(s, first, round)
				res.Calls = append(res.Calls, c)
				if c.Error != "" {
					ms = append(ms, "error")
					continue
				}
				ms = append(ms, fmt.Sprintf("%.0f", c.Ms))
			}
			fmt.Fprintf(w, "  %s  %s ms\n", s.Name, strings.Join(ms, " "))
		}
	}
	return res, failed
}

// answerCell is one answer as the table shows it.
func answerCell(q Question, a Answer) string {
	switch q.Kind {
	case KindYesNo:
		return fmt.Sprintf("yes %.2f", a.Yes)
	case KindChoice:
		return fmt.Sprintf("%s %.2f", a.Pick, a.Probs[a.Pick])
	default:
		return fmt.Sprintf("%.1f %s", a.Score, levelIn(q.Levels, a))
	}
}

// writeResults writes the run as indented JSON, creating the folder.
func writeResults(path string, res Results) error {
	raw, err := json.MarshalIndent(res, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, append(raw, '\n'), 0o644)
}

// levelIn is the short name of the level nearest the score, the part before
// the colon.
func levelIn(levels []string, a Answer) string {
	i := int(a.Score + 0.5)
	if i < 0 || i >= len(levels) {
		return "?"
	}
	name, _, _ := strings.Cut(levels[i], ":")
	return name
}
