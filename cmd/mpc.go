package cmd

import (
	"fmt"
	"maps"
	"net/url"
	"os"
	"strconv"
	"strings"

	"github.com/plivo/plivo-cli/internal/api"
	"github.com/plivo/plivo-cli/internal/clierr"
	"github.com/plivo/plivo-cli/internal/output"
	"github.com/spf13/cobra"
)

var mpcCmd = &cobra.Command{
	Use:     "multiparty",
	Aliases: []string{"mpc"},
	Short:   "Multi-Party Calls (MPC) — group voice rooms with dynamic participants",
	Args:    cobra.NoArgs,
	RunE:    groupRunE,
}

var (
	mpcListLimit  int
	mpcListOffset int
	mpcListStatus string
)

var mpcListCmd = &cobra.Command{
	Use:   "list",
	Short: "List multi-party calls",
	Args:  cobra.NoArgs,
	RunE:  runMPCList,
}

var mpcGetCmd = &cobra.Command{
	Use:   "get <mpc_uuid_or_name>",
	Short: "Get an MPC by uuid or friendly_name",
	Args:  cobra.ExactArgs(1),
	RunE:  runMPCGet,
}

// mpcCreateCmd is retired. Plivo has no create-MPC endpoint (the collection is
// GET-only, so the old POST always got a 405): an MPC starts when its first
// participant is added, which `participant add <name>` does by posting to
// name_<name>/Participant/. Hidden, but still registered with its old flags,
// none required, so existing scripts and agents get that guidance instead of
// an "unknown command", "unknown flag" or "required flag" error.
var mpcCreateCmd = &cobra.Command{
	Use:    "create",
	Short:  "Retired: `plivo voice multiparty participant add` starts an MPC",
	Hidden: true,
	Args:   cobra.NoArgs,
	RunE:   runMPCCreate,
}

var mpcEndCmd = &cobra.Command{
	Use:   "end <mpc_uuid_or_name>",
	Short: "End the MPC and hang up all participants (requires --yes)",
	Args:  cobra.ExactArgs(1),
	RunE:  runMPCEnd,
}

// participant sub-group
var mpcParticipantCmd = &cobra.Command{
	Use:     "participant",
	Aliases: []string{"part"},
	Short:   "Per-participant actions inside an MPC",
	Args:    cobra.NoArgs,
	RunE:    groupRunE,
}

// mpcPartListCmd reads every participant at once: an MPC holds at most 10,
// and the API takes no limit or offset.
var mpcPartListCmd = &cobra.Command{
	Use:   "list <mpc_uuid_or_name>",
	Short: "List participants in an MPC",
	Args:  cobra.ExactArgs(1),
	RunE:  runMPCPartList,
}

var (
	mpcPartAddFrom string
	mpcPartAddTo   string
	mpcPartAddRole string

	mpcPartAddAIURL       string
	mpcPartAddAIType      string
	mpcPartAddAICallback  string
	mpcPartAddAIMethod    string
	mpcPartAddAIExtraHdrs []string
)

// mpcRoleAIAgent is the role whose audio goes over a WebSocket, set up by the
// --ai-agent-* flags.
const mpcRoleAIAgent = "ai-agent"

var mpcPartAddCmd = &cobra.Command{
	Use:   "add <mpc_uuid_or_name>",
	Short: "Add a participant by dialing out (spends money — requires --yes)",
	Args:  cobra.ExactArgs(1),
	RunE:  runMPCPartAdd,
}

var mpcPartKickCmd = &cobra.Command{
	Use:   "kick <mpc_uuid_or_name> <participant_id>",
	Short: "Remove a participant (requires --yes)",
	Args:  cobra.ExactArgs(2),
	RunE:  runMPCPartKick,
}

var mpcPartMuteCmd = &cobra.Command{
	Use:   "mute <mpc_uuid_or_name> <participant_id>",
	Short: "Mute a participant",
	Args:  cobra.ExactArgs(2),
	RunE:  runMPCPartMute,
}

var mpcPartUnmuteCmd = &cobra.Command{
	Use:   "unmute <mpc_uuid_or_name> <participant_id>",
	Short: "Unmute a participant",
	Args:  cobra.ExactArgs(2),
	RunE:  runMPCPartUnmute,
}

var mpcPartHoldCmd = &cobra.Command{
	Use:   "hold <mpc_uuid_or_name> <participant_id>",
	Short: "Put a participant on hold",
	Args:  cobra.ExactArgs(2),
	RunE:  runMPCPartHold,
}

var mpcPartUnholdCmd = &cobra.Command{
	Use:   "unhold <mpc_uuid_or_name> <participant_id>",
	Short: "Take a participant off hold",
	Args:  cobra.ExactArgs(2),
	RunE:  runMPCPartUnhold,
}

func init() {
	registerListFlags(mpcListCmd, &mpcListLimit, &mpcListOffset)
	mpcListCmd.Flags().StringVar(&mpcListStatus, "status", "", "filter by status: "+oneOf(mpcStatusValues))

	mpcCreateCmd.Flags().String("name", "", "ignored")
	mpcCreateCmd.Flags().Int("max-participants", 0, "ignored")
	mpcCreateCmd.Flags().Bool("record", false, "ignored")

	for _, f := range []string{"limit", "offset", "all"} {
		ignoredFlag(mpcPartListCmd, f, f == "all", "the API returns every participant at once; drop it")
	}

	af := mpcPartAddCmd.Flags()
	af.StringVar(&mpcPartAddFrom, "from", "", "source number for the dial-out (required for every role)")
	_ = mpcPartAddCmd.MarkFlagRequired("from")
	af.StringVar(&mpcPartAddTo, "to", "", "destination number to add (required for every role; for ai-agent Plivo does not dial it, any Plivo number on the account works)")
	_ = mpcPartAddCmd.MarkFlagRequired("to")
	af.StringVar(&mpcPartAddRole, "role", "agent", "participant role: agent|supervisor|customer|ai-agent")
	af.StringVar(&mpcPartAddAIURL, "ai-agent-stream-service-url", "", "ai-agent only: WebSocket URL (ws:// or wss://) the agent's audio streams to (required for ai-agent)")
	af.StringVar(&mpcPartAddAIType, "ai-agent-stream-content-type", "", "ai-agent only: audio content type (API default audio/x-l16;rate=8000)")
	af.StringVar(&mpcPartAddAICallback, "ai-agent-stream-status-callback-url", "", "ai-agent only: URL that receives the stream's status events")
	af.StringVar(&mpcPartAddAIMethod, "ai-agent-stream-status-callback-method", "", "ai-agent only: GET|POST (API default POST)")
	af.StringArrayVar(&mpcPartAddAIExtraHdrs, "ai-agent-stream-extra-headers", nil, "ai-agent only: custom header for the agent's WebSocket as key=value (repeatable); not masked in --dry-run output, so no secrets in it")

	mpcParticipantCmd.AddCommand(mpcPartListCmd, mpcPartAddCmd, mpcPartKickCmd,
		mpcPartMuteCmd, mpcPartUnmuteCmd, mpcPartHoldCmd, mpcPartUnholdCmd)
	mpcCmd.AddCommand(mpcListCmd, mpcGetCmd, mpcCreateCmd, mpcEndCmd, mpcParticipantCmd)
	voiceCmd.AddCommand(mpcCmd)
}

func runMPCList(cmd *cobra.Command, args []string) error {
	if err := validateEnum("status", &mpcListStatus, mpcStatusValues...); err != nil {
		return err
	}
	client, _, err := getClient()
	if err != nil {
		return err
	}
	q := url.Values{}
	q.Set("limit", strconv.Itoa(mpcListLimit))
	q.Set("offset", strconv.Itoa(mpcListOffset))
	if mpcListStatus != "" {
		q.Set("status", mpcListStatus)
	}
	var resp api.MPCList
	if err := fetchList(client, client.AccountURL("MultiPartyCall"), q, "objects", &resp); err != nil {
		return err
	}
	if dryRunFlag {
		return nil
	}
	if effectiveFormat() == output.FormatJSON {
		return listJSON(os.Stdout, resp.Raw(), "objects")
	}
	rows := [][]string{{"MPC_UUID", "NAME", "STATUS", "CREATED", "ENDED"}}
	for _, m := range resp.Objects {
		rows = append(rows, []string{m.MPCUUID, m.FriendlyName, m.Status, m.CreationTime, m.EndTime})
	}
	return output.Table(os.Stdout, rows)
}

func runMPCGet(cmd *cobra.Command, args []string) error {
	id := args[0]
	client, _, err := getClient()
	if err != nil {
		return err
	}
	var m api.MPC
	apiErr, err := client.Do("GET", mpcResourceURL(client, id), nil, nil, &m)
	if err != nil {
		return err
	}
	if apiErr != nil {
		return apiErr
	}
	if dryRunFlag {
		return nil
	}
	if effectiveFormat() == output.FormatJSON {
		return output.JSONRaw(os.Stdout, m.Raw())
	}
	return output.KV(os.Stdout, [][2]string{
		{"mpc_uuid", m.MPCUUID},
		{"friendly_name", m.FriendlyName},
		{"status", m.Status},
		{"creation_time", m.CreationTime},
		{"start_time", m.StartTime},
		{"end_time", m.EndTime},
		{"termination_cause", m.TerminationCause},
	})
}

func runMPCCreate(cmd *cobra.Command, args []string) error {
	return &clierr.Error{
		Code:    clierr.CodeBadInput,
		Message: "Plivo has no API to create an MPC; it starts when its first participant is added",
		Hint:    "Run `plivo voice multiparty participant add <name> --from <number> --to <number> --role agent --yes`.",
	}
}

func runMPCEnd(cmd *cobra.Command, args []string) error {
	id := args[0]
	if err := confirmDestructive("end MPC " + id); err != nil {
		return err
	}
	client, _, err := getClient()
	if err != nil {
		return err
	}
	apiErr, err := client.Do("DELETE", mpcResourceURL(client, id), nil, nil, nil)
	if err != nil {
		return err
	}
	if apiErr != nil {
		return apiErr
	}
	if dryRunFlag {
		return nil
	}
	return emitWrite(fmt.Sprintf("Ended MPC %s", id), map[string]any{"mpc": id, "ended": true})
}

func runMPCPartList(cmd *cobra.Command, args []string) error {
	id := args[0]
	client, _, err := getClient()
	if err != nil {
		return err
	}
	var resp api.MPCParticipantList
	apiErr, err := client.Do("GET", mpcResourceURL(client, id, "Participant"), nil, nil, &resp)
	if err != nil {
		return err
	}
	if apiErr != nil {
		return apiErr
	}
	if dryRunFlag {
		return nil
	}
	if effectiveFormat() == output.FormatJSON {
		return listJSON(os.Stdout, resp.Raw(), "objects")
	}
	rows := [][]string{{"PARTICIPANT_ID", "ADDRESS", "CALL_UUID", "MUTED", "HOLD", "ROLE"}}
	for _, p := range resp.Objects {
		rows = append(rows, []string{p.ParticipantID, p.MemberAddress, p.CallUUID, fmt.Sprintf("%v", p.Muted), fmt.Sprintf("%v", p.OnHold), p.Role})
	}
	return output.Table(os.Stdout, rows)
}

// mpcPartAddAIFields returns the ai_agent_* fields of a participant add, only
// those whose flag is set, and refuses a mismatch with the role before any
// request: an ai-agent needs its WebSocket URL, and the flags mean nothing to
// another role.
func mpcPartAddAIFields() (map[string]any, error) {
	fields := map[string]any{}
	var given []string
	for _, f := range []struct{ flag, field, value string }{
		{"ai-agent-stream-service-url", "ai_agent_stream_service_url", strings.TrimSpace(mpcPartAddAIURL)},
		{"ai-agent-stream-content-type", "ai_agent_stream_content_type", strings.TrimSpace(mpcPartAddAIType)},
		{"ai-agent-stream-status-callback-url", "ai_agent_stream_status_callback_url", strings.TrimSpace(mpcPartAddAICallback)},
		{"ai-agent-stream-status-callback-method", "ai_agent_stream_status_callback_method", strings.ToUpper(strings.TrimSpace(mpcPartAddAIMethod))},
	} {
		if f.value != "" {
			fields[f.field] = f.value
			given = append(given, "--"+f.flag)
		}
	}
	if len(mpcPartAddAIExtraHdrs) > 0 {
		for _, kv := range mpcPartAddAIExtraHdrs {
			if k, _, ok := strings.Cut(kv, "="); !ok || strings.TrimSpace(k) == "" {
				return nil, clierr.BadFlag("ai-agent-stream-extra-headers", "expected key=value, got "+kv)
			}
		}
		// One comma-separated string, as the call Stream API takes extra_headers.
		fields["ai_agent_stream_extra_headers"] = strings.Join(mpcPartAddAIExtraHdrs, ",")
		given = append(given, "--ai-agent-stream-extra-headers")
	}

	if !strings.EqualFold(strings.TrimSpace(mpcPartAddRole), mpcRoleAIAgent) {
		if len(given) > 0 {
			return nil, clierr.BadFlag("role", fmt.Sprintf("is %q, and %s is only for --role %s", mpcPartAddRole, strings.Join(given, ", "), mpcRoleAIAgent))
		}
		return nil, nil
	}
	u, _ := fields["ai_agent_stream_service_url"].(string)
	if u == "" {
		return nil, clierr.BadFlag("ai-agent-stream-service-url", "is required with --role ai-agent")
	}
	if lu := strings.ToLower(u); !strings.HasPrefix(lu, "ws://") && !strings.HasPrefix(lu, "wss://") {
		return nil, clierr.BadFlag("ai-agent-stream-service-url", fmt.Sprintf("must be a ws:// or wss:// URL, got %q", u))
	}
	if m, ok := fields["ai_agent_stream_status_callback_method"].(string); ok && m != "GET" && m != "POST" {
		return nil, clierr.BadFlag("ai-agent-stream-status-callback-method", fmt.Sprintf("must be GET or POST, got %q", mpcPartAddAIMethod))
	}
	return fields, nil
}

func runMPCPartAdd(cmd *cobra.Command, args []string) error {
	id := args[0]
	aiFields, err := mpcPartAddAIFields()
	if err != nil {
		return err
	}
	client, _, err := getClient()
	if err != nil {
		return err
	}
	body := map[string]any{
		"from": mpcPartAddFrom,
		"to":   mpcPartAddTo,
		"role": mpcPartAddRole,
	}
	if aiFields != nil {
		body["role"] = mpcRoleAIAgent
		maps.Copy(body, aiFields)
	}

	proceed, dryRun, gerr := guardSpend(fmt.Sprintf("add participant %s→%s to MPC %s", mpcPartAddFrom, mpcPartAddTo, id))
	if !proceed {
		return gerr
	}
	applyDryRun(client, dryRun)

	var resp api.GenericResponse
	apiErr, err := client.Do("POST", mpcResourceURL(client, id)+"Participant/", body, nil, &resp)
	if err != nil {
		return err
	}
	if apiErr != nil {
		return apiErr
	}
	if dryRun {
		return nil
	}
	return emitResponse(fmt.Sprintf("Added participant to %s: %s", id, resp.Message), resp.Raw())
}

func runMPCPartKick(cmd *cobra.Command, args []string) error {
	id, part := args[0], args[1]
	if err := confirmDestructive("kick participant " + part + " from MPC " + id); err != nil {
		return err
	}
	return mpcParticipantKick(id, part)
}

func runMPCPartMute(cmd *cobra.Command, args []string) error {
	return mpcParticipantUpdate(args[0], args[1], "mute", true)
}

func runMPCPartUnmute(cmd *cobra.Command, args []string) error {
	return mpcParticipantUpdate(args[0], args[1], "mute", false)
}

func runMPCPartHold(cmd *cobra.Command, args []string) error {
	return mpcParticipantUpdate(args[0], args[1], "hold", true)
}

func runMPCPartUnhold(cmd *cobra.Command, args []string) error {
	return mpcParticipantUpdate(args[0], args[1], "hold", false)
}

// mpcResourceURL returns the full URL for an MPC, choosing the path segment
// (`/MultiPartyCall/uuid_<uuid>/` vs `/MultiPartyCall/name_<n>/`) based on
// whether `id` looks like a UUID or a friendly name. parts follow it, escaped
// by AccountURL as the rest is.
func mpcResourceURL(c *api.Client, id string, parts ...string) string {
	// Plivo accepts both. We use the `uuid_<id>/` form when the id has dashes
	// (UUID-shaped), otherwise treat it as a friendly_name.
	seg := "name_" + id
	switch {
	case strings.TrimSpace(id) == "":
		seg = id // AccountURL refuses it, where name_ would be sent
	case looksLikeUUID(id):
		seg = "uuid_" + id
	}
	return c.AccountURL(append([]string{"MultiPartyCall", seg}, parts...)...)
}

func looksLikeUUID(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i, r := range s {
		if i == 8 || i == 13 || i == 18 || i == 23 {
			if r != '-' {
				return false
			}
			continue
		}
		if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f') || (r >= 'A' && r <= 'F')) {
			return false
		}
	}
	return true
}

// mpcParticipantUpdate sets a participant's mute or hold to on. The API has no
// Mute or Hold resource: both are fields of POST .../Participant/{id}/, and
// the reply has a line per field set, not a message.
func mpcParticipantUpdate(id, part, field string, on bool) error {
	client, _, err := getClient()
	if err != nil {
		return err
	}
	var resp api.RawBody
	apiErr, err := client.Do("POST", mpcResourceURL(client, id, "Participant", part), map[string]any{field: on}, nil, &resp)
	if err != nil {
		return err
	}
	if apiErr != nil {
		return apiErr
	}
	if dryRunFlag {
		return nil
	}
	return emitResponse(fmt.Sprintf("Set %s=%t on participant %s in MPC %s", field, on, part, id), resp.Raw())
}

func mpcParticipantKick(id, part string) error {
	client, _, err := getClient()
	if err != nil {
		return err
	}
	apiErr, err := client.Do("DELETE", mpcResourceURL(client, id, "Participant", part), nil, nil, nil)
	if err != nil {
		return err
	}
	if apiErr != nil {
		return apiErr
	}
	if dryRunFlag {
		return nil
	}
	return emitWrite(fmt.Sprintf("Kicked participant %s from MPC %s", part, id),
		map[string]any{"mpc": id, "participant_id": part, "kicked": true})
}
