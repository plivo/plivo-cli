package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/plivo/plivo-cli/internal/api"
	"github.com/plivo/plivo-cli/internal/clierr"
)

// simStub stands in for the agents API's scenario and simulation routes. It
// records every request and answers from the fields a test sets up front.
type simStub struct {
	mu          sync.Mutex
	reqs        []simReq
	scenarios   []string // uuids the scenario list holds
	runBodies   []string // GET run answers in turn; the last repeats
	runStatus   []int    // HTTP status of those answers in turn (0: 200); the last repeats
	runCalls    int
	sse         string // body of the event stream; "" answers 404
	failBatchAt int    // the nth batch delete answers 500 (0: none)
	batches     int
}

type simReq struct {
	Method, Path, Query string
	Body                map[string]any
}

func (s *simStub) count(method, pathSuffix string) (n int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range s.reqs {
		if r.Method == method && strings.HasSuffix(r.Path, pathSuffix) {
			n++
		}
	}
	return n
}

// last is the most recent request with that method and path suffix.
func (s *simStub) last(t *testing.T, method, pathSuffix string) simReq {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := len(s.reqs) - 1; i >= 0; i-- {
		if r := s.reqs[i]; r.Method == method && strings.HasSuffix(r.Path, pathSuffix) {
			return r
		}
	}
	t.Fatalf("no %s request ending in %s; saw %v", method, pathSuffix, s.reqs)
	return simReq{}
}

func (s *simStub) handle(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(r.Body)
	req := simReq{Method: r.Method, Path: r.URL.Path, Query: r.URL.RawQuery}
	_ = json.Unmarshal(raw, &req.Body)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reqs = append(s.reqs, req)
	reply := func(code int, body string) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		_, _ = w.Write([]byte(body))
	}
	p := strings.TrimPrefix(r.URL.Path, "/v1/Account/CIFAKEPLACEHOLDER001/AgentFlow/")
	parts := strings.Split(strings.Trim(p, "/"), "/")
	switch {
	case len(parts) == 2 && parts[1] == "Scenario" && r.Method == "GET":
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		size, _ := strconv.Atoi(r.URL.Query().Get("page_size"))
		rows := []string{}
		for i := (page - 1) * size; i < min(page*size, len(s.scenarios)); i++ {
			rows = append(rows, fmt.Sprintf(`{"uuid":%q,"scenario":{"name":"n-%s","goal":"goal of %s"}}`, s.scenarios[i], s.scenarios[i], s.scenarios[i]))
		}
		reply(200, fmt.Sprintf(`{"api_id":"x","data":{"scenarios":[%s],"total":%d,"page":%d,"page_size":%d}}`,
			strings.Join(rows, ","), len(s.scenarios), page, size))
	case parts[1] == "Scenario":
		if len(parts) == 3 && parts[2] == "BatchDelete" {
			s.batches++
			if s.batches == s.failBatchAt {
				reply(500, `{"error":"boom"}`)
				return
			}
		}
		reply(200, `{"api_id":"x"}`)
	case len(parts) == 2 && parts[1] == "Simulation":
		reply(200, `{"api_id":"x","data":{"runs":[{"uuid":"run-1","name":"Run one","status":"completed","scenario_count":2,"scenarios_passed":2}],"total":1,"page":1,"page_size":20}}`)
	case len(parts) == 3 && parts[1] == "Simulation":
		i := min(s.runCalls, len(s.runBodies)-1)
		code := 0
		if len(s.runStatus) > 0 {
			code = s.runStatus[min(s.runCalls, len(s.runStatus)-1)]
		}
		s.runCalls++
		if code != 0 {
			reply(code, `{"error":"not found"}`)
			return
		}
		reply(200, s.runBodies[i])
	case len(parts) == 4 && parts[3] == "Stream":
		if s.sse == "" {
			reply(404, `{"error":"no stream"}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte(s.sse))
	default:
		reply(200, `{"api_id":"x","data":{"echo":"`+r.URL.Path+`"}}`)
	}
}

// newSimStub starts the stub, points the commands at it and makes every wait
// in the commands quick.
func newSimStub(t *testing.T) *simStub {
	t.Helper()
	s := &simStub{runBodies: []string{simRun("completed", "pass")}}
	srv := httptest.NewServer(http.HandlerFunc(s.handle))
	t.Cleanup(srv.Close)
	clientForTest = &api.Client{BaseURL: srv.URL, AuthID: "CIFAKEPLACEHOLDER001", AuthToken: "tok", HTTP: &http.Client{}}
	t.Cleanup(func() { clientForTest = nil })
	oldSim, oldGrace, oldRetry := simPollInterval, simNotFoundGrace, simStreamRetry
	simPollInterval, simNotFoundGrace, simStreamRetry = 5*time.Millisecond, 150*time.Millisecond, 5*time.Millisecond
	t.Cleanup(func() { simPollInterval, simNotFoundGrace, simStreamRetry = oldSim, oldGrace, oldRetry })
	return s
}

// simRun is a run body whose scenarios have the given results: "pass", "fail"
// (a goal missed), "error" (the scenario itself broke) or "unjudged". Each
// scenario's row in the run is rs-N and the scenario itself sc-N.
func simRun(status string, results ...string) string {
	scen := []string{}
	passed, failed := 0, 0
	for i, res := range results {
		n := i + 1
		sc := fmt.Sprintf(`{"uuid":"rs-%d","scenario_uuid":"sc-%d","scenario_name":"s%d","status":"completed","turn_count":3,"stop_reason":"goal_reached",`+
			`"evaluation":{"goal_evaluation":{"goals":[{"achieved":%t}]}}}`, n, n, n, res == "pass")
		switch res {
		case "pass":
			passed++
		case "fail":
			failed++
		case "error":
			sc = fmt.Sprintf(`{"uuid":"rs-%d","scenario_uuid":"sc-%d","scenario_name":"s%d","status":"error","error":"boom"}`, n, n, n)
		case "unjudged": // the judge gave no verdict, and the server counts it as neither passed nor failed
			sc = fmt.Sprintf(`{"uuid":"rs-%d","scenario_uuid":"sc-%d","scenario_name":"s%d","status":"completed","evaluation":null,"eval_error":true}`, n, n, n)
		}
		scen = append(scen, sc)
	}
	return fmt.Sprintf(`{"api_id":"x","data":{"uuid":"run-1","name":"Run one","status":%q,"scenario_count":%d,"completed_count":%d,`+
		`"scenarios_passed":%d,"scenarios_failed":%d,"max_turns":25,"scenarios":[%s]}}`,
		status, len(results), len(results), passed, failed, strings.Join(scen, ","))
}

func clierrCode(t *testing.T, err error) clierr.Code {
	t.Helper()
	var ce *clierr.Error
	if !errors.As(err, &ce) {
		t.Fatalf("want a clierr error, got %v", err)
	}
	return ce.Code
}

func numbered(prefix string, n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = fmt.Sprintf("%s%d", prefix, i+1)
	}
	return out
}

func TestAgentScenarios_listPagesByOffsetAndAll(t *testing.T) {
	setFakeCreds(t)
	s := newSimStub(t)
	s.scenarios = numbered("u", 5)
	if err, _, _ := execCmd(t, "agents", "scenarios", "list", "AG", "--limit", "2", "--offset", "2", "-o", "json"); err != nil {
		t.Fatalf("list: %v", err)
	}
	if q := s.last(t, "GET", "/Scenario/").Query; q != "page=2&page_size=2" {
		t.Errorf("query = %q, want offset 2 at limit 2 to be page 2", q)
	}
	err, _, _ := execCmd(t, "agents", "scenarios", "list", "AG", "--limit", "2", "--offset", "3")
	if got := clierrCode(t, err); got != clierr.CodeBadFlag {
		t.Errorf("an offset off a page boundary gave %s, want BAD_FLAG", got)
	}
	err, out, _ := execCmd(t, "agents", "scenarios", "list", "AG", "--limit", "2", "--all", "-o", "json")
	if err != nil {
		t.Fatalf("list --all: %v", err)
	}
	var env struct {
		Data struct {
			Data struct {
				Scenarios []json.RawMessage `json:"scenarios"`
				Total     int               `json:"total"`
			} `json:"data"`
		} `json:"data"`
	}
	if json.Unmarshal([]byte(out), &env) != nil || len(env.Data.Data.Scenarios) != 5 || env.Data.Data.Total != 5 {
		t.Errorf("--all should merge the three pages into 5 rows:\n%s", out)
	}
	err, out, _ = execCmd(t, "agents", "scenarios", "list", "AG", "-o", "table")
	if err != nil || !strings.Contains(out, "goal of u1") {
		t.Errorf("table: err %v\n%s", err, out)
	}
}

func TestAgentScenarios_delete(t *testing.T) {
	setFakeCreds(t)
	s := newSimStub(t)
	if err, _, _ := execCmd(t, "agents", "scenarios", "delete", "AG", "u1"); clierrCode(t, err) != clierr.CodeDestructiveRefused {
		t.Fatalf("without --yes: %v", err)
	}
	if n := len(s.reqs); n != 0 {
		t.Fatalf("%d request(s) went out before the confirmation", n)
	}
	if err, _, _ := execCmd(t, "agents", "scenarios", "delete", "AG", "u1", "--yes"); err != nil {
		t.Fatalf("delete one: %v", err)
	}
	if s.count("DELETE", "/Scenario/u1/") != 1 {
		t.Errorf("one uuid should be a plain DELETE: %v", s.reqs)
	}

	s = newSimStub(t)
	if err, _, _ := execCmd(t, append(append([]string{"agents", "scenarios", "delete", "AG"}, numbered("b", 45)...), "--yes")...); err != nil {
		t.Fatalf("delete 45: %v", err)
	}
	var sizes []int
	for _, r := range s.reqs {
		if strings.HasSuffix(r.Path, "/BatchDelete/") {
			sizes = append(sizes, len(r.Body["uuids"].([]any)))
		}
	}
	if fmt.Sprint(sizes) != "[20 20 5]" {
		t.Errorf("batch sizes = %v, want [20 20 5]: the API clamps a batch to 20 without saying so", sizes)
	}

	if err, _, _ := execCmd(t, "agents", "scenarios", "delete", "AG", "--all", "--yes"); err != nil {
		t.Fatalf("delete --all: %v", err)
	}
	if s.count("DELETE", "/Scenario/") != 1 {
		t.Errorf("--all should DELETE the collection: %v", s.reqs)
	}
	if err, _, _ := execCmd(t, "agents", "scenarios", "delete", "AG", "u1", "--all", "--yes"); clierrCode(t, err) != clierr.CodeBadFlag {
		t.Errorf("--all with a uuid: %v", err)
	}
	if err, _, _ := execCmd(t, "agents", "scenarios", "delete", "AG", "--yes"); clierrCode(t, err) != clierr.CodeBadInput {
		t.Errorf("nothing to delete: %v", err)
	}
}

func TestAgentScenarios_deleteSaysHowFarItGotWhenABatchFails(t *testing.T) {
	setFakeCreds(t)
	s := newSimStub(t)
	s.failBatchAt = 2
	err, _, _ := execCmd(t, append(append([]string{"agents", "scenarios", "delete", "AG"}, numbered("b", 25)...), "--yes")...)
	var ce *clierr.Error
	if !errors.As(err, &ce) || !strings.Contains(ce.Hint, "20 of 25 scenarios were deleted") {
		t.Errorf("err %v", err)
	}
}

func TestAgentSimulations_getShowsEachScenarioResultAndItsRunRowID(t *testing.T) {
	setFakeCreds(t)
	s := newSimStub(t)
	s.runBodies = []string{simRun("completed", "pass", "fail", "error", "unjudged")}
	err, out, _ := execCmd(t, "agents", "simulations", "get", "AG", "run-1", "-o", "table")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	for id, want := range map[string]string{"rs-1": "pass", "rs-2": "fail", "rs-3": "error", "rs-4": "-"} {
		var row string
		for _, l := range strings.Split(out, "\n") {
			if strings.HasPrefix(l, id) {
				row = l
			}
		}
		if f := strings.Fields(row); len(f) < 5 || f[4] != want {
			t.Errorf("row %s = %q, want result %q", id, row, want)
		}
	}
	if !strings.Contains(out, "2 of 4") && !strings.Contains(out, "4 of 4") {
		t.Errorf("the progress line is missing:\n%s", out)
	}
}

func TestAgentSimulations_readsHitTheirRoutes(t *testing.T) {
	setFakeCreds(t)
	s := newSimStub(t)
	for _, c := range []struct {
		args []string
		path string
	}{
		// The transcript is addressed by the scenario's row in the run, not the scenario's own uuid.
		{[]string{"agents", "simulations", "transcript", "AG", "run-1", "rs-1"}, "/Simulation/run-1/Scenario/rs-1/"},
		{[]string{"agents", "simulations", "export", "AG", "run-1"}, "/Simulation/run-1/Export/"},
	} {
		if err, out, _ := execCmd(t, c.args...); err != nil || !strings.Contains(out, c.path) {
			t.Errorf("%v: err %v, stdout %s", c.args, err, out)
		}
	}
	err, out, _ := execCmd(t, "agents", "simulations", "list", "AG", "-o", "table")
	if err != nil || !strings.Contains(out, "run-1") || s.last(t, "GET", "/Simulation/").Query != "page=1&page_size=20" {
		t.Errorf("list: err %v, query %q\n%s", err, s.last(t, "GET", "/Simulation/").Query, out)
	}
}

func TestPollRun(t *testing.T) {
	setFakeCreds(t)
	soon := func() time.Time { return time.Now().Add(5 * time.Second) }
	var ce *clierr.Error

	// A run that appears after a 404 and a 429 is read once it is there.
	s := newSimStub(t)
	s.runStatus, s.runBodies = []int{404, 429, 0}, []string{simRun("cancelled", "pass")}
	run, err := pollRun(clientForTest, "AG", "run-1", soon())
	if err != nil || run.Data.Status != "cancelled" {
		t.Fatalf("a run that shows up late, and ends cancelled: %v", err)
	}

	// A refusal is not retried and is not renamed.
	s = newSimStub(t)
	s.runStatus = []int{403}
	if _, err = pollRun(clientForTest, "AG", "run-1", soon()); !errors.As(err, &ce) || ce.StatusCode != 403 || s.runCalls != 1 {
		t.Errorf("a refused read: %v after %d reads", err, s.runCalls)
	}

	// A run that never shows up is an upstream error that says where to look.
	s = newSimStub(t)
	s.runStatus = []int{500}
	if _, err = pollRun(clientForTest, "AG", "run-1", soon()); !errors.As(err, &ce) || ce.Code != clierr.CodeUpstreamError || !strings.Contains(ce.Hint, "Simulations tab") {
		t.Errorf("a run that never shows up: %v", err)
	}

	// A run that keeps running outlasts the wait.
	s = newSimStub(t)
	s.runBodies = []string{simRun("running", "pass")}
	if _, err = pollRun(clientForTest, "AG", "run-1", time.Now().Add(60*time.Millisecond)); clierrCode(t, err) != clierr.CodeUpstreamTimeout {
		t.Errorf("err = %v, want UPSTREAM_TIMEOUT", err)
	}
}

func TestAgentSimulations_streamPrintsEventsThenTheResult(t *testing.T) {
	setFakeCreds(t)
	s := newSimStub(t)
	s.runBodies = []string{simRun("running"), simRun("completed", "pass")}
	s.sse = "id: 1\nevent: scenario_started\ndata: {\"scenario_id\":\"sc-1\"}\n\n" +
		"id: 2\nevent: turn_completed\ndata: {\"event_type\":\"turn_completed\",\"event_data\":{\"scenario_id\":\"sc-1\",\"turn\":1,\"user\":\"hello there\",\"agent\":\"hi, how can I help\"}}\n\n" +
		"id: 3\nevent: scenario_completed\ndata: {\"scenario_id\":\"sc-1\",\"turns\":1,\"stop_reason\":\"goal_reached\"}\n\n" +
		"id: 4\nevent: simulation_completed\ndata: {}\n\n"
	simPollInterval = time.Minute // the stream, not the poller, must end the tail

	err, out, _ := execCmd(t, "agents", "simulations", "stream", "AG", "run-1", "-o", "table")
	if err != nil {
		t.Fatalf("stream: %v", err)
	}
	for _, want := range []string{"scenario sc-1: started", "caller: hello there", "agent:  hi, how can I help", "finished after 1 turns (goal_reached)", "run completed", "rs-1"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}

	// -o json: one object per event and no summary after them.
	s.mu.Lock()
	s.runCalls = 0
	s.mu.Unlock()
	err, out, _ = execCmd(t, "agents", "simulations", "stream", "AG", "run-1", "-o", "json")
	if err != nil {
		t.Fatalf("stream -o json: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	var turn struct {
		Event string
		Data  struct{ Turn int }
	}
	if len(lines) != 4 || json.Unmarshal([]byte(lines[1]), &turn) != nil || turn.Event != "turn_completed" || turn.Data.Turn != 1 {
		t.Errorf("want 4 event lines, the second a turn_completed:\n%s", out)
	}
}

func TestAgentSimulations_streamThatCannotOpenOrEndsEarlyFallsBackToPolling(t *testing.T) {
	for _, tc := range []struct{ name, sse, note string }{
		{"cannot open", "", "could not follow the event stream"},
		{"ends before the run", "id: 1\nevent: scenario_started\ndata: {\"scenario_id\":\"sc-1\"}\n\n", "stream ended before the run did"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setFakeCreds(t)
			s := newSimStub(t)
			s.runBodies, s.sse = []string{simRun("running"), simRun("completed", "pass")}, tc.sse
			simPollInterval = time.Minute // the poller must not end the tail first
			err, out, stderr := execCmd(t, "agents", "simulations", "stream", "AG", "run-1", "-o", "table")
			if err != nil || !strings.Contains(stderr, tc.note) || !strings.Contains(out, "completed") {
				t.Errorf("err %v\nstderr %q\nstdout:\n%s", err, stderr, out)
			}
		})
	}
}

func TestAgentSimulations_streamOfAFinishedRunShowsItsResult(t *testing.T) {
	for _, status := range []string{"completed", "failed", "cancelled"} {
		t.Run(status, func(t *testing.T) {
			setFakeCreds(t)
			s := newSimStub(t)
			s.runBodies = []string{simRun(status, "pass")}
			err, out, stderr := execCmd(t, "agents", "simulations", "stream", "AG", "run-1", "-o", "table")
			if err != nil || !strings.Contains(stderr, "already "+status) || !strings.Contains(out, "run-1") {
				t.Errorf("err %v, stderr %q, stdout %q", err, stderr, out)
			}
			if s.count("GET", "/Stream/") != 0 {
				t.Error("a finished run was streamed")
			}
		})
	}
}

func TestAgentSimulations_dryRunSendsNoWrite(t *testing.T) {
	for _, args := range [][]string{
		{"agents", "scenarios", "delete", "AG", "--all"},
		{"agents", "scenarios", "delete", "AG", "u1", "u2"},
	} {
		t.Run(strings.Join(args[1:], "_"), func(t *testing.T) {
			setFakeCreds(t)
			s := newSimStub(t)
			clientForTest.DryRun = true // as getClient sets it under --dry-run
			if err, out, _ := execCmd(t, append(args, "--dry-run")...); err != nil || strings.Contains(out, "Deleted") {
				t.Fatalf("dry-run: %v\n%s", err, out)
			}
			for _, r := range s.reqs {
				t.Errorf("dry-run sent %s %s", r.Method, r.Path)
			}
		})
	}
}

func TestAgentSimulations_streamFlagBounds(t *testing.T) {
	setFakeCreds(t)
	newSimStub(t)
	if err, _, _ := execCmd(t, "agents", "simulations", "stream", "AG", "run-1", "--wait-timeout", "0s"); clierrCode(t, err) != clierr.CodeBadFlag {
		t.Errorf("--wait-timeout 0s: %v, want BAD_FLAG", err)
	}
}

func TestDecodeSimEventAndGoalResult(t *testing.T) {
	name, data := decodeSimEvent(api.SSEEvent{Data: `{"event_type":"turn_completed","event_data":{"turn":2}}`})
	if name != "turn_completed" || string(data) != `{"turn":2}` {
		t.Errorf("wrapped: %q %s", name, data)
	}
	name, data = decodeSimEvent(api.SSEEvent{Event: "scenario_started", Data: `{"scenario_id":"s"}`})
	if name != "scenario_started" || string(data) != `{"scenario_id":"s"}` {
		t.Errorf("plain: %q %s", name, data)
	}
	if _, data = decodeSimEvent(api.SSEEvent{Event: "x", Data: "not json"}); string(data) != `"not json"` {
		t.Errorf("non-JSON data should become a JSON string, got %s", data)
	}

	for _, tc := range []struct {
		sc   api.AgentSimulationScenario
		want string
	}{
		{api.AgentSimulationScenario{Evaluation: json.RawMessage(`{"goal_evaluation":{"goals":[{"achieved":false},{"achieved":true}]}}`)}, "pass"},
		{api.AgentSimulationScenario{Evaluation: json.RawMessage(`{"goal_evaluation":{"goals":[{"achieved":false}]}}`)}, "fail"},
		{api.AgentSimulationScenario{Status: "error"}, "error"},
		{api.AgentSimulationScenario{Error: json.RawMessage(`"boom"`)}, "error"},
		{api.AgentSimulationScenario{Error: json.RawMessage(`{}`), Evaluation: json.RawMessage(`{"goal_evaluation":{"goals":[{"achieved":true}]}}`)}, "pass"},
		{api.AgentSimulationScenario{EvalError: json.RawMessage(`true`), Evaluation: json.RawMessage(`{"goal_evaluation":{"goals":[{"achieved":true}]}}`)}, "-"},
		{api.AgentSimulationScenario{}, "-"},
	} {
		if got := goalResult(tc.sc); got != tc.want {
			t.Errorf("goalResult(%+v) = %q, want %q", tc.sc, got, tc.want)
		}
	}
}
