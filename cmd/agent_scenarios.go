package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"

	"github.com/plivo/plivo-cli/internal/api"
	"github.com/plivo/plivo-cli/internal/clierr"
	"github.com/plivo/plivo-cli/internal/output"
	"github.com/spf13/cobra"
)

const (
	scenarioBatchSize  = 20 // the API deletes at most 20 per batch call, silently
	scenarioGoalMaxLen = 70
)

// agentScenariosCmd groups the commands over an agent's test scenarios: the
// conversations 'agents simulations' plays against the flow.
var agentScenariosCmd = &cobra.Command{
	Use:   "scenarios",
	Short: "List and delete an agent's test scenarios",
	Args:  cobra.NoArgs,
	RunE:  groupRunE,
}

var (
	scenListLimit, scenListOffset int
	scenDeleteAll                 bool
)

var agentScenariosListCmd = &cobra.Command{
	Use:   "list <agent_id>",
	Short: "List an agent's test scenarios",
	Args:  cobra.ExactArgs(1),
	RunE:  runAgentScenariosList,
}

var agentScenariosDeleteCmd = &cobra.Command{
	Use:   "delete <agent_id> [scenario_uuid...]",
	Short: "Delete test scenarios (named ones, or every one with --all)",
	Long: `Delete scenarios by uuid, or all of an agent's scenarios with --all. Several
uuids are sent in batches of 20, the most the API deletes per call.

Needs --yes. --all counts against the trigger budget (5 requests every 10
minutes, shared with generating scenarios and starting runs).`,
	Args: cobra.MinimumNArgs(1),
	RunE: runAgentScenariosDelete,
}

func init() {
	registerListFlags(agentScenariosListCmd, &scenListLimit, &scenListOffset)
	agentScenariosDeleteCmd.Flags().BoolVar(&scenDeleteAll, "all", false, "delete every scenario of the agent")

	agentScenariosCmd.AddCommand(agentScenariosListCmd, agentScenariosDeleteCmd)
	agentCmd.AddCommand(agentScenariosCmd)
}

// ─── reads ───────────────────────────────────────────────────────────────────

// agentDo sends one request of the agents API and returns an API refusal as the
// error, so a caller has one check, not two.
func agentDo(client *api.Client, method, endpoint string, body any, q url.Values, out any) error {
	apiErr, err := client.Do(method, endpoint, body, q, out)
	if err != nil {
		return err
	}
	if apiErr != nil {
		return apiErr
	}
	return nil
}

// readNumberedPages reads a list that pages by page number and page_size, as
// the scenario and run lists do. It returns the rows as the API sent them, the
// list's total, and the body -o json prints. limit is the page size and offset
// must fall on a page boundary; all reads every page. Under --dry-run it sends
// the first request for preview and returns nothing.
func readNumberedPages(client *api.Client, endpoint, key string, limit, offset int, all bool) (rows []json.RawMessage, total int, body json.RawMessage, err error) {
	if offset%limit != 0 {
		return nil, 0, nil, clierr.BadFlag("offset", fmt.Sprintf("must be a multiple of --limit (%d): this list pages by page number", limit))
	}
	for n := 0; ; n++ {
		q := url.Values{}
		q.Set("page", strconv.Itoa(offset/limit+n+1))
		q.Set("page_size", strconv.Itoa(limit))
		var doc api.RawBody
		if err := agentDo(client, "GET", endpoint, nil, q, &doc); err != nil {
			return nil, 0, nil, err
		}
		if client.DryRun {
			return nil, 0, nil, nil
		}
		var env struct {
			Data map[string]json.RawMessage `json:"data"`
		}
		if json.Unmarshal(doc.Raw(), &env) != nil || env.Data == nil {
			return nil, 0, nil, clierr.Upstream("a page of the list was not the expected JSON")
		}
		var pageRows []json.RawMessage
		_ = json.Unmarshal(env.Data[key], &pageRows)
		_ = json.Unmarshal(env.Data["total"], &total)
		if !all {
			return pageRows, total, doc.Raw(), nil
		}
		rows = append(rows, pageRows...)
		// The total says where the list ends; without one, a short page does.
		end := len(pageRows) == 0 || (total > 0 && len(rows) >= total) || (total == 0 && len(pageRows) < limit)
		if end || n+1 == maxListPages {
			if !end {
				notef("Warning: --all stopped after %d pages (%d of %d rows).", n+1, len(rows), total)
			}
			if rows == nil {
				rows = []json.RawMessage{}
			}
			return rows, total, mustJSON(map[string]any{"data": map[string]any{key: rows, "total": total}}), nil
		}
	}
}

// readList is the start of a page-numbered list command: it reads the page the
// flags ask for (every page with --all) and handles what is not a table, the
// --dry-run preview and -o json, jsonl and csv. done says the command has
// nothing left to print; err is then what to return.
func readList(client *api.Client, endpoint, key, noun string, limit, offset int) (rows []json.RawMessage, done bool, err error) {
	rows, total, body, err := readNumberedPages(client, endpoint, key, limit, offset, allFlag)
	switch {
	case err != nil || dryRunFlag:
		return nil, true, err
	case effectiveFormat() == output.FormatJSON:
		return nil, true, listJSON(os.Stdout, body, "data."+key)
	}
	if next := offset + len(rows); !allFlag && next < total {
		notef("Showing %d of %d %s; --offset %d has the next ones.", len(rows), total, noun, next)
	}
	return rows, false, nil
}

// decodeRows reads rows into T, skipping any that are not the expected shape.
func decodeRows[T any](rows []json.RawMessage) []T {
	out := make([]T, 0, len(rows))
	for _, r := range rows {
		var v T
		if json.Unmarshal(r, &v) == nil {
			out = append(out, v)
		}
	}
	return out
}

// afterStart adds to err what already went out, so a failure after part of a
// write is not answered by repeating it.
func afterStart(err error, started string) error {
	var ce *clierr.Error
	if errors.As(err, &ce) {
		ce.Hint = strings.TrimSpace(ce.Hint + " " + started)
	}
	return err
}

// ─── list ────────────────────────────────────────────────────────────────────

func runAgentScenariosList(cmd *cobra.Command, args []string) error {
	client, _, err := getClient()
	if err != nil {
		return err
	}
	rows, done, err := readList(client, client.AccountURL("AgentFlow", args[0], "Scenario"), "scenarios", "scenarios", scenListLimit, scenListOffset)
	if done {
		return err
	}
	table := [][]string{{"UUID", "NAME", "GOAL"}}
	for _, s := range decodeRows[api.AgentScenario](rows) {
		table = append(table, []string{s.UUID, clipRunes(s.Scenario.Name, 40), clipRunes(s.Scenario.Goal, scenarioGoalMaxLen)})
	}
	return output.Table(os.Stdout, table)
}

// clipRunes cuts s to n runes, ending in "..." when it was longer.
func clipRunes(s string, n int) string {
	r := []rune(strings.Join(strings.Fields(s), " "))
	if len(r) <= n {
		return string(r)
	}
	return string(r[:n-3]) + "..."
}

// ─── delete ──────────────────────────────────────────────────────────────────

func runAgentScenariosDelete(cmd *cobra.Command, args []string) error {
	agentID, uuids := args[0], args[1:]
	switch {
	case scenDeleteAll && len(uuids) > 0:
		return clierr.BadFlag("all", "cannot be combined with scenario uuids")
	case !scenDeleteAll && len(uuids) == 0:
		return clierr.BadInput("name the scenario uuids to delete, or pass --all for every scenario")
	}
	action := "delete scenarios " + strings.Join(uuids, ", ")
	if scenDeleteAll {
		action = "delete all scenarios of agent " + agentID
	}
	if err := confirmDestructive(action); err != nil {
		return err
	}
	client, _, err := getClient()
	if err != nil {
		return err
	}
	del := func(method string, body any, parts ...string) error {
		return agentDo(client, method, client.AccountURL(append([]string{"AgentFlow", agentID, "Scenario"}, parts...)...), body, nil, nil)
	}
	switch {
	case scenDeleteAll:
		if err := del("DELETE", nil); err != nil {
			return err
		}
	case len(uuids) == 1:
		if err := del("DELETE", nil, uuids[0]); err != nil {
			return err
		}
	default:
		for start := 0; start < len(uuids); start += scenarioBatchSize {
			chunk := uuids[start:min(start+scenarioBatchSize, len(uuids))]
			if err := del("POST", map[string]any{"uuids": chunk}, "BatchDelete"); err != nil {
				return afterStart(err, fmt.Sprintf("%d of %d scenarios were deleted before this failed; 'plivo agents scenarios list %s' shows what is left.", start, len(uuids), agentID))
			}
		}
	}
	if dryRunFlag {
		return nil
	}
	if scenDeleteAll {
		return emitWrite(fmt.Sprintf("Deleted all scenarios of agent %s", agentID), map[string]any{"agent_id": agentID, "deleted": "all"})
	}
	return emitWrite(fmt.Sprintf("Deleted %d scenario(s) of agent %s", len(uuids), agentID), map[string]any{"agent_id": agentID, "deleted": uuids})
}
