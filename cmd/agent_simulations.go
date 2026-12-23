package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/plivo/plivo-cli/internal/api"
	"github.com/plivo/plivo-cli/internal/clierr"
	"github.com/plivo/plivo-cli/internal/output"
	"github.com/spf13/cobra"
)

var (
	// simPollInterval is how often a waiting command re-reads the run. A
	// variable so the tests do not sit through the real delay.
	simPollInterval = 5 * time.Second
	// simNotFoundGrace is how long a read may keep failing (404, 5xx, 429, no
	// answer) before a wait gives up. The API saves a run in the background, so
	// the first reads after a start can miss it.
	simNotFoundGrace = 15 * time.Second
	// simStreamRetry is the pause before the event stream is opened again, after
	// the run it names was not found yet.
	simStreamRetry = time.Second
)

var simTerminalStatus = map[string]bool{"completed": true, "failed": true, "cancelled": true}

var simTerminalEvent = map[string]bool{"simulation_completed": true, "simulation_error": true, "simulation_cancelled": true}

var agentSimulationsCmd = &cobra.Command{
	Use:   "simulations",
	Short: "Read an agent's simulation runs and their results",
	Args:  cobra.NoArgs,
	RunE:  groupRunE,
}

var (
	simListLimit, simListOffset int
	simStreamWaitTimeout        time.Duration
)

var agentSimulationsListCmd = &cobra.Command{
	Use:   "list <agent_id>",
	Short: "List an agent's simulation runs",
	Args:  cobra.ExactArgs(1),
	RunE:  runAgentSimulationsList,
}

var agentSimulationsGetCmd = &cobra.Command{
	Use:   "get <agent_id> <run_id>",
	Short: "Show a simulation run: status, pass/fail counts and each scenario's outcome",
	Args:  cobra.ExactArgs(2),
	RunE:  runAgentSimulationsGet,
}

var agentSimulationsTranscriptCmd = &cobra.Command{
	Use:   "transcript <agent_id> <run_id> <scenario_run_id>",
	Short: "Print one scenario's conversation from a run (JSON)",
	Long: `Print the conversation a scenario had in a run. <scenario_run_id> is the ID
column of 'simulations get': the scenario's row in that run, not the scenario's
own uuid from 'scenarios list'.`,
	Args: cobra.ExactArgs(3),
	RunE: func(cmd *cobra.Command, args []string) error {
		return printSimulationDoc(args[0], "Simulation", args[1], "Scenario", args[2])
	},
}

var agentSimulationsExportCmd = &cobra.Command{
	Use:   "export <agent_id> <run_id>",
	Short: "Export a whole run: every scenario, transcript and evaluation (JSON)",
	Args:  cobra.ExactArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		return printSimulationDoc(args[0], "Simulation", args[1], "Export")
	},
}

var agentSimulationsStreamCmd = &cobra.Command{
	Use:   "stream <agent_id> <run_id>",
	Short: "Follow a running simulation turn by turn",
	Long: `Tail a run's events: scenario started, each turn, scenario finished, run
finished, then print the result. The stream carries only what happens after you
connect, so a run that has already finished prints its result and exits.

-o json prints one JSON object per event. Ctrl-C stops the tail and leaves the
run going. The exit status says nothing about the result.`,
	Args: cobra.ExactArgs(2),
	PreRunE: func(cmd *cobra.Command, args []string) error {
		return validateWaitTimeout(simStreamWaitTimeout)
	},
	RunE: runAgentSimulationsStream,
}

func init() {
	registerListFlags(agentSimulationsListCmd, &simListLimit, &simListOffset)
	agentSimulationsStreamCmd.Flags().DurationVar(&simStreamWaitTimeout, "wait-timeout", 30*time.Minute, "longest to follow the run (e.g. 10m)")

	agentSimulationsCmd.AddCommand(agentSimulationsListCmd, agentSimulationsGetCmd,
		agentSimulationsTranscriptCmd, agentSimulationsExportCmd, agentSimulationsStreamCmd)
	agentCmd.AddCommand(agentSimulationsCmd)
}

// ─── reads ───────────────────────────────────────────────────────────────────

func getSimulationRun(client *api.Client, agentID, runID string) (*api.AgentSimulationRun, error) {
	var run api.AgentSimulationRun
	if err := agentDo(client, "GET", client.AccountURL("AgentFlow", agentID, "Simulation", runID), nil, nil, &run); err != nil {
		return nil, err
	}
	return &run, nil
}

// transientRead says a failed read may pass on a retry: the run is not saved
// yet (404), the service hiccuped (5xx), the read budget is spent (429) or
// nothing answered.
func transientRead(err error) bool {
	var ce *clierr.Error
	if !errors.As(err, &ce) {
		return true
	}
	return ce.StatusCode == http.StatusNotFound || ce.StatusCode >= 500 ||
		ce.Code == clierr.CodeNetworkError || ce.Code == clierr.CodeUpstreamTimeout || ce.Code == clierr.CodeRateLimited
}

// readGrace lets reads keep failing for simNotFoundGrace in a row before a
// wait gives up on them.
type readGrace struct{ since time.Time }

func (g *readGrace) reset() { g.since = time.Time{} }

// expired records a failed read and reports whether the grace is used up.
func (g *readGrace) expired() bool {
	if g.since.IsZero() {
		g.since = time.Now()
	}
	return time.Since(g.since) > simNotFoundGrace
}

// pollRun reads the run until it reaches a final status or the deadline passes,
// tolerating failed reads for simNotFoundGrace in a row, and says when the
// number of finished scenarios changes.
func pollRun(client *api.Client, agentID, runID string, deadline time.Time) (*api.AgentSimulationRun, error) {
	var grace readGrace
	lastDone := -1
	for {
		run, err := getSimulationRun(client, agentID, runID)
		if err == nil {
			grace.reset()
			if d := run.Data; d.CompletedCount != lastDone {
				notef("run %s: %s, %d of %d scenarios finished", runID, output.SafeText(d.Status), d.CompletedCount, d.ScenarioCount)
				lastDone = d.CompletedCount
			}
			if simTerminalStatus[run.Data.Status] {
				return run, nil
			}
		} else if !transientRead(err) {
			return nil, err
		} else if grace.expired() {
			return nil, &clierr.Error{
				Code:      clierr.CodeUpstreamError,
				Message:   fmt.Sprintf("Could not read simulation run %s: %v", runID, err),
				Hint:      fmt.Sprintf("The run may still be going. Retry 'plivo agents simulations get %s %s', or open the agent's Simulations tab in the console.", agentID, runID),
				Retryable: true,
			}
		}
		left := time.Until(deadline)
		if left <= 0 {
			return nil, &clierr.Error{
				Code:      clierr.CodeUpstreamTimeout,
				Message:   "Gave up waiting for the simulation before the wait time ran out",
				Hint:      fmt.Sprintf("The run keeps going on Plivo's side: plivo agents simulations get %s %s", agentID, runID),
				Retryable: true,
			}
		}
		time.Sleep(min(retryPause(simPollInterval, err), left))
	}
}

// retryPause is the wait before the next read: the poll interval, or longer
// when the API said to hold off (Retry-After on a 429).
func retryPause(interval time.Duration, err error) time.Duration {
	var ce *clierr.Error
	if errors.As(err, &ce) {
		return max(interval, ce.RetryAfter)
	}
	return interval
}

// notef prints a progress or advisory line to stderr, unless -q.
func notef(format string, a ...any) {
	if !quietFlag {
		fmt.Fprintf(os.Stderr, format+"\n", a...)
	}
}

func validateWaitTimeout(d time.Duration) error {
	if d < time.Second {
		return clierr.BadFlag("wait-timeout", "must be at least 1s")
	}
	return nil
}

func printSimulationDoc(agentID string, parts ...string) error {
	client, _, err := getClient()
	if err != nil {
		return err
	}
	var doc api.RawBody
	if err := agentDo(client, "GET", client.AccountURL(append([]string{"AgentFlow", agentID}, parts...)...), nil, nil, &doc); err != nil {
		return err
	}
	if dryRunFlag {
		return nil
	}
	return output.JSONRaw(os.Stdout, doc.Raw())
}

func runAgentSimulationsList(cmd *cobra.Command, args []string) error {
	client, _, err := getClient()
	if err != nil {
		return err
	}
	rows, done, err := readList(client, client.AccountURL("AgentFlow", args[0], "Simulation"), "runs", "runs", simListLimit, simListOffset)
	if done {
		return err
	}
	table := [][]string{{"RUN_ID", "NAME", "STATUS", "SCENARIOS", "PASSED", "FAILED", "CREATED_AT"}}
	for _, r := range decodeRows[api.AgentSimulationRunData](rows) {
		table = append(table, []string{r.UUID, clipRunes(r.Name, 40), r.Status, strconv.Itoa(r.ScenarioCount),
			strconv.Itoa(r.ScenariosPassed), strconv.Itoa(r.ScenariosFailed), r.CreatedAt})
	}
	return output.Table(os.Stdout, table)
}

func runAgentSimulationsGet(cmd *cobra.Command, args []string) error {
	client, _, err := getClient()
	if err != nil {
		return err
	}
	run, err := getSimulationRun(client, args[0], args[1])
	if err != nil {
		return err
	}
	if dryRunFlag {
		return nil
	}
	return printRun(run)
}

// ─── result ──────────────────────────────────────────────────────────────────

// goalResult reads a scenario's goal verdict: "pass" when any goal was met,
// "fail" when goals were judged and none was, "error" when the scenario broke,
// and "-" when the judge gave no verdict.
func goalResult(s api.AgentSimulationScenario) string {
	if s.Status == "error" || present(s.Error) {
		return "error"
	}
	var e struct {
		GoalEvaluation struct {
			Goals []struct {
				Achieved bool `json:"achieved"`
			} `json:"goals"`
		} `json:"goal_evaluation"`
	}
	if present(s.EvalError) || json.Unmarshal(s.Evaluation, &e) != nil || len(e.GoalEvaluation.Goals) == 0 {
		return "-"
	}
	for _, g := range e.GoalEvaluation.Goals {
		if g.Achieved {
			return "pass"
		}
	}
	return "fail"
}

// present says a JSON field carries something: not absent, null, "", {}, [] or false.
func present(r json.RawMessage) bool {
	var b bytes.Buffer
	if json.Compact(&b, r) != nil {
		return false
	}
	switch b.String() {
	case "", "null", `""`, "{}", "[]", "false":
		return false
	}
	return true
}

func printRun(run *api.AgentSimulationRun) error {
	if effectiveFormat() == output.FormatJSON {
		return output.JSONRaw(os.Stdout, run.Raw())
	}
	d := run.Data
	kv := [][2]string{
		{"run_id", d.UUID},
		{"name", d.Name},
		{"status", d.Status},
		{"scenarios", fmt.Sprintf("%d of %d finished", d.CompletedCount, d.ScenarioCount)},
		{"passed", strconv.Itoa(d.ScenariosPassed)},
		{"failed", strconv.Itoa(d.ScenariosFailed)},
		{"max_turns", strconv.Itoa(d.MaxTurns)},
		{"created_at", d.CreatedAt},
		{"completed_at", d.CompletedAt},
	}
	if d.ErrorMessage != "" {
		kv = append(kv, [2]string{"error", d.ErrorMessage})
	}
	if err := output.KV(os.Stdout, kv); err != nil {
		return err
	}
	if len(d.Scenarios) == 0 {
		return nil
	}
	fmt.Fprintln(os.Stdout)
	rows := [][]string{{"ID", "NAME", "STATUS", "TURNS", "RESULT", "STOP_REASON"}}
	for _, s := range d.Scenarios {
		rows = append(rows, []string{s.UUID, clipRunes(s.Name, 40), s.Status, strconv.Itoa(s.TurnCount), goalResult(s), s.StopReason})
	}
	return output.Table(os.Stdout, rows)
}

// ─── stream ──────────────────────────────────────────────────────────────────

func runAgentSimulationsStream(cmd *cobra.Command, args []string) error {
	agentID, runID := args[0], args[1]
	client, _, err := getClient()
	if err != nil {
		return err
	}
	run, err := getSimulationRun(client, agentID, runID)
	if err != nil {
		return err
	}
	if dryRunFlag {
		return nil
	}
	if simTerminalStatus[run.Data.Status] {
		notef("Run %s already %s: nothing to follow, showing its result.", runID, run.Data.Status)
		return printRun(run)
	}
	deadline := time.Now().Add(simStreamWaitTimeout)
	tailRunEvents(client, agentID, runID, simStreamWaitTimeout)
	run, err = pollRun(client, agentID, runID, deadline)
	if err != nil || effectiveFormat() == output.FormatJSON { // the events were the JSON output
		return err
	}
	return printRun(run)
}

// tailRunEvents prints the run's events until one ends it, the wait runs out,
// or the user interrupts. The stream is a bonus on top of polling, so a stream
// that cannot open is noted and the caller polls on.
func tailRunEvents(client *api.Client, agentID, runID string, timeout time.Duration) {
	sigCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(sigCtx, timeout)
	defer cancel()

	// A run that finished before the stream connected never sends its last
	// event, so while no event has come for a poll interval, read the run and
	// end the tail once it is final.
	var lastEvent atomic.Int64
	interval := simPollInterval
	go func() {
		t := time.NewTicker(interval)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if ctx.Err() != nil || time.Since(time.Unix(0, lastEvent.Load())) < interval {
					continue
				}
				if run, err := getSimulationRun(client, agentID, runID); err == nil && simTerminalStatus[run.Data.Status] {
					cancel()
					return
				}
			}
		}
	}()

	// The run can be missing for a moment after it starts; open the stream again
	// until it is there, but never after an event was read, which would repeat them.
	jsonOut := effectiveFormat() == output.FormatJSON
	streamURL := client.AccountURL("AgentFlow", agentID, "Simulation", runID, "Stream")
	var sawEvent, sawTerminal bool
	var grace readGrace
	var err error
	var ce *clierr.Error
	for {
		err = client.StreamSSE(ctx, "GET", streamURL, nil, func(ev api.SSEEvent) bool {
			sawEvent = true
			lastEvent.Store(time.Now().UnixNano())
			sawTerminal = printSimEvent(ev, jsonOut)
			return !sawTerminal
		})
		ce = api.SSEFailure(err)
		if err == nil || ctx.Err() != nil || sawEvent || ce == nil ||
			(ce.StatusCode != http.StatusNotFound && ce.StatusCode < 500) || grace.expired() {
			break
		}
		time.Sleep(simStreamRetry)
	}
	if sigCtx.Err() != nil {
		fmt.Fprintln(os.Stderr, "(stopped; the run keeps going)")
		os.Exit(130)
	}
	switch {
	case ctx.Err() != nil || sawTerminal:
	case err != nil:
		reason := err.Error()
		if ce != nil {
			reason = ce.Message
		}
		notef("note: could not follow the event stream (%s); waiting for the result instead", output.SafeText(reason))
	default:
		notef("note: the event stream ended before the run did; waiting for the result instead")
	}
}

// printSimEvent writes one event and reports whether it ends the run.
func printSimEvent(ev api.SSEEvent, jsonOut bool) bool {
	name, data := decodeSimEvent(ev)
	terminal := simTerminalEvent[name]
	if jsonOut {
		b, _ := output.Marshal(map[string]any{"event": name, "data": data})
		fmt.Fprintln(os.Stdout, string(b))
		return terminal
	}
	var f struct {
		ScenarioID json.RawMessage `json:"scenario_id"`
		Turn       int             `json:"turn"`
		Turns      int             `json:"turns"`
		User       string          `json:"user"`
		Agent      string          `json:"agent"`
		StopReason string          `json:"stop_reason"`
		Error      json.RawMessage `json:"error"`
		Message    string          `json:"message"`
	}
	_ = json.Unmarshal(data, &f)
	id, safe := jsonText(f.ScenarioID), output.SafeText // text from the API and the AI models goes to a terminal
	switch name {
	case "scenario_started":
		fmt.Printf("scenario %s: started\n", safe(id))
	case "turn_completed":
		fmt.Printf("scenario %s, turn %d\n  caller: %s\n  agent:  %s\n", safe(id), f.Turn, safe(clipRunes(f.User, 300)), safe(clipRunes(f.Agent, 300)))
	case "scenario_completed":
		line := fmt.Sprintf("scenario %s: finished after %d turns (%s)", safe(id), f.Turns, safe(f.StopReason))
		if present(f.Error) {
			line += ", error: " + safe(jsonText(f.Error))
		}
		fmt.Println(line)
	case "simulation_completed":
		fmt.Println("run completed")
	case "simulation_error":
		fmt.Printf("run failed: %s\n", safe(f.Message))
	case "simulation_cancelled":
		fmt.Println("run cancelled")
	default:
		fmt.Printf("%s %s\n", safe(name), safe(string(data)))
	}
	return terminal
}

// decodeSimEvent reads an event's name and payload. The payload is the data
// itself, or sits under event_data next to an event_type, depending on the hop
// that framed it.
func decodeSimEvent(ev api.SSEEvent) (string, json.RawMessage) {
	name, data := ev.Event, json.RawMessage(ev.Data)
	var wrapper struct {
		EventType string          `json:"event_type"`
		EventData json.RawMessage `json:"event_data"`
	}
	if json.Unmarshal(data, &wrapper) == nil && len(wrapper.EventData) > 0 {
		data = wrapper.EventData
		if name == "" {
			name = wrapper.EventType
		}
	}
	if !json.Valid(data) {
		data, _ = json.Marshal(string(data))
	}
	return name, data
}
