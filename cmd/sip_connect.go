package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/plivo/plivo-cli/internal/api"
	"github.com/plivo/plivo-cli/internal/clierr"
	"github.com/plivo/plivo-cli/internal/output"
	"github.com/spf13/cobra"
)

var sipConnectNumber, sipConnectPlatform, sipConnectDirection, sipConnectURI string

// dirBoth plans both sides of the connection; dirInbound and dirOutbound plan
// one.
const dirBoth = "both"

var sipConnectCmd = &cobra.Command{
	Use:   "connect",
	Short: "Plan how to connect a number to a voice-agent platform",
	Args:  cobra.NoArgs,
	RunE:  groupRunE,
}

var sipConnectPlanCmd = &cobra.Command{
	Use:   "plan",
	Short: "Print every step to connect a number to a SIP platform (changes nothing)",
	Long: `Print everything needed to connect a number to a voice-agent platform over SIP
Trunking: the origination URI, the credential or IP access control list, the
inbound and outbound trunks, the numbers update that routes the number, and
what to set up on the platform's side. It only reads, and changes nothing.

--direction inbound plans only what takes calls in (the URI, the inbound trunk
and the route); --direction outbound only what places them (the outbound auth
and the outbound trunk). The default, both, plans all of it.

--uri <host> puts your own SIP host in the URI step in place of the preset's
placeholder (LiveKit's <project>.sip.livekit.cloud), so that step runs as
printed; the preset still adds the port and transport. It takes the values
` + "`sip uris create --uri`" + ` does, and is refused with --direction outbound.

It checks the number first: it must be on this account, with voice enabled.
An India (+91) number must pass the compliance check ` + "`numbers update`" + ` runs,
and the platform must support Indian numbers: Vapi does not. The plan stops at
the first check that fails and exits non-zero.

Each printed command ends in --dry-run: run it to preview the request, then
again without --dry-run to create. -o json returns checks[], requests[] and
next_actions[]; when a check fails it prints only the error, with checks[]
under error.context.`,
	Example: `  plivo sip connect plan --number +14155551234 --platform livekit
  plivo sip connect plan --number +14155551234 --platform livekit --uri my-project.sip.livekit.cloud
  plivo sip connect plan --number +14155551234 --platform livekit --direction inbound
  plivo sip connect plan --number +14155551234 --platform vapi -o json`,
	Args: cobra.NoArgs,
	RunE: runSIPConnectPlan,
}

func init() {
	f := sipConnectPlanCmd.Flags()
	f.StringVar(&sipConnectNumber, "number", "", "number to connect, e.g. +14155551234 (required)")
	f.StringVar(&sipConnectPlatform, "platform", "", "livekit|elevenlabs|retell|vapi (required)")
	f.StringVar(&sipConnectDirection, "direction", dirBoth, "inbound|outbound|both: which side of the connection to plan")
	f.StringVar(&sipConnectURI, "uri", "", "your SIP host for the URI step, in place of the preset's: host, host:port or host;transport=…")
	markRequiredByHand(sipConnectPlanCmd, "number", "platform")
	sipConnectCmd.AddCommand(sipConnectPlanCmd)
	sipCmd.AddCommand(sipConnectCmd)
}

type connectCheck struct {
	Name   string `json:"name"`   // number, voice, country, routing, platform or compliance
	Status string `json:"status"` // pass, warn, fail or info
	Detail string `json:"detail"`
}

// connectRequest is one step of the plan: the command to run, and the request
// it makes.
type connectRequest struct {
	Step    int    `json:"step"`
	Purpose string `json:"purpose"`
	Command string `json:"command"`
	Method  string `json:"method"`
	Path    string `json:"path"`
	Returns string `json:"returns,omitempty"`
}

type connectPlan struct {
	Number      string           `json:"number"`
	Platform    string           `json:"platform"`
	Checks      []connectCheck   `json:"checks"`
	Requests    []connectRequest `json:"requests"`
	NextActions []string         `json:"next_actions"`

	steps connectSteps
}

// connectSteps numbers the steps a plan holds, in the order they run. A step
// the plan leaves out is 0, so every text that names a step reads it from here.
type connectSteps struct{ uri, auth, inbound, outbound, route int }

// connectStepsFor numbers the steps for a direction: inbound takes the URI, the
// inbound trunk and the route; outbound takes the auth and the outbound trunk.
func connectStepsFor(dir string) connectSteps {
	n := 0
	next := func(on bool) int {
		if !on {
			return 0
		}
		n++
		return n
	}
	in, out := dir != dirOutbound, dir != dirInbound
	return connectSteps{uri: next(in), auth: next(out), inbound: next(in), outbound: next(out), route: next(in)}
}

func (c *connectPlan) add(name, status, detail string) {
	c.Checks = append(c.Checks, connectCheck{name, status, detail})
}

func runSIPConnectPlan(cmd *cobra.Command, _ []string) error {
	digits := trimPlus(sipConnectNumber)
	if digits == "" {
		return clierr.BadFlag("number", "required: the number to connect, e.g. +14155551234")
	}
	if !isE164Digits(digits) {
		return clierr.BadFlag("number", fmt.Sprintf("%q is not an E.164 number such as +14155551234", sipConnectNumber))
	}
	if sipConnectPlatform == "" {
		return clierr.BadFlag("platform", "required: one of "+strings.Join(sipPlatformNames(), ", "))
	}
	p, err := sipPlatformFlag(sipConnectPlatform)
	if err != nil {
		return err
	}
	directions := []string{dirInbound, dirOutbound, dirBoth}
	if err := validateEnum("direction", &sipConnectDirection, directions...); err != nil {
		return err
	}
	if sipConnectDirection == "" {
		return badEnumValue("direction", "", "is empty", directions)
	}
	dir := sipConnectDirection
	widened := p.needsOutbound && dir == dirInbound
	if widened {
		dir = dirBoth
	}
	uri := ""
	if cmd.Flags().Changed("uri") {
		if dir == dirOutbound {
			return clierr.BadFlag("uri", "is for the URI step, which --direction outbound leaves out")
		}
		if _, err := checkOriginationURI(sipConnectURI); err != nil {
			return err
		}
		uri = normalizeSIPURI(sipConnectURI)
	}
	client, _, err := getClient()
	if err != nil {
		return err
	}

	plan := connectPlan{Number: "+" + digits, Platform: p.name, Requests: []connectRequest{}, NextActions: []string{},
		steps: connectStepsFor(dir)}
	if widened {
		plan.add("direction", "warn", p.label+" will not import a number without an outbound trunk, so the plan covers both directions")
	}
	if err := plan.check(client, p, digits); err != nil {
		if effectiveFormat() != output.FormatJSON {
			if rerr := renderConnectPlan(plan); rerr != nil {
				return rerr
			}
			return err
		}
		// Under -o json a failed check is the error envelope alone, never a plan
		// that reads as a success; the checks run so far go in its context.
		var ce *clierr.Error
		if !errors.As(err, &ce) {
			ce = clierr.Wrap(err)
		}
		if ce.Context == nil {
			ce.Context = map[string]any{}
		}
		ce.Context["checks"] = plan.Checks
		return ce
	}
	plan.build(p, digits, uri)
	return renderConnectPlan(plan)
}

// check runs the checks in order and stops at the first that fails, returning
// its error. Every read goes through readThrough, so --dry-run changes nothing
// here: the plan only ever reads.
func (c *connectPlan) check(client *api.Client, p *sipPlatform, digits string) error {
	var n api.Number
	if e := getForCheck(client, client.AccountURL("Number", digits), &n); e != nil {
		c.add("number", "fail", "could not read it on this account: "+e.Message)
		if e.Code == clierr.CodeResourceNotFound {
			e.Hint = "`plivo numbers list` shows the numbers on this account."
		}
		return e
	}
	c.add("number", "pass", c.Number+" is on this account")

	var voice struct {
		Enabled *bool `json:"voice_enabled"`
	}
	_ = json.Unmarshal(n.Raw(), &voice)
	switch {
	case voice.Enabled == nil:
		c.add("voice", "warn", "the number record does not say whether voice is enabled")
	case !*voice.Enabled:
		c.add("voice", "fail", "voice is not enabled, so the number cannot take calls")
		return &clierr.Error{
			Code:    clierr.CodeBadInput,
			Message: fmt.Sprintf("%s cannot be connected: voice is not enabled on it", c.Number),
			Hint:    "Connect a number with voice enabled; `plivo numbers get <number>` shows voice_enabled.",
		}
	default:
		c.add("voice", "pass", "voice is enabled")
	}

	india := strings.HasPrefix(digits, "91")
	country := n.Country
	if country == "" {
		country = "not on the number record"
	}
	if india {
		country += " (+91: India's rules apply)"
	}
	c.add("country", "info", country)

	current := "application " + n.ResolvedAppID()
	if strings.Contains(n.Application, "/Zentrunk/Trunk/") {
		current = "SIP trunk " + n.ResolvedAppID()
	}
	route := c.steps.route
	switch {
	case n.ResolvedAppID() == "" && route != 0:
		c.add("routing", "info", fmt.Sprintf("not routed; step %d routes it to the new inbound trunk", route))
	case n.ResolvedAppID() == "":
		c.add("routing", "info", "not routed")
	case route != 0:
		c.add("routing", "info", fmt.Sprintf("routed to %s; step %d takes its calls away from %s and sends them to the new inbound trunk",
			current, route, current))
	default:
		c.add("routing", "info", "routed to "+current)
	}
	if !india {
		return nil
	}

	if p.noIndia {
		c.add("platform", "fail", "Indian numbers on "+p.label+" "+p.india)
		return &clierr.Error{
			Code:    clierr.CodeBadInput,
			Message: fmt.Sprintf("%s is an Indian number, and Indian numbers on %s %s", c.Number, p.label, p.india),
			Hint:    "Plivo's India calling guide supports LiveKit (with region pinning) and ElevenLabs (with an India deployment).",
		}
	}
	c.add("platform", "warn", "Indian numbers on "+p.label+" "+p.india)

	if err := checkIndiaCompliance(client, digits); err != nil {
		msg := err.Error()
		var ce *clierr.Error
		if errors.As(err, &ce) {
			msg = ce.Message
		}
		c.add("compliance", "fail", msg)
		return err
	}
	c.add("compliance", "pass", "its compliance application is accepted")
	return nil
}

// build writes the steps in the order they must run: the URI, the outbound
// auth, both trunks, then the route, less the ones the direction leaves out.
// Each reuses the --platform preset, so the plan and the commands can never
// disagree about a value. userURI, the checked --uri, replaces the preset's
// host in the URI step.
func (c *connectPlan) build(p *sipPlatform, digits, userURI string) {
	const account = "/v1/Account/{auth_id}/"
	st := c.steps
	uri := ""
	switch {
	case userURI != "":
		uri = " --uri " + shellArg(userURI)
	case strings.HasPrefix(digits, "91") && p.indiaHost != "":
		uri = " --uri " + p.indiaHost
	case p.hostSuffix != "":
		uri = " --uri " + p.hostExample()
	}
	auth := connectRequest{
		Purpose: "credential your platform signs its outbound calls with",
		Command: "printf '%s' \"$SIP_PASSWORD\" | plivo sip credentials create --name " + p.name +
			"-out --username <username> --password-stdin --dry-run",
		Method: "POST", Path: account + "Zentrunk/Credential/", Returns: "credential_uuid",
	}
	authFlag := "--credential <credential_uuid>"
	if p.outbound == "ip-acl" {
		auth.Purpose = "IP access control list for the platform's outbound calls"
		auth.Command = "plivo sip ip-acl create --name " + p.name + "-out --platform " + p.name + " --dry-run"
		auth.Path, auth.Returns = account+"Zentrunk/IPAccessControlList/", "ipacl_uuid"
		authFlag = "--ip-acl <ipacl_uuid>"
	}
	trunk := "plivo sip trunks create --name " + p.name + "-%s --direction %s --platform " + p.name + " %s --dry-run"
	auth.Step = st.auth
	// In the order they run; a step the direction leaves out is numbered 0 and dropped.
	for _, r := range []connectRequest{
		{Step: st.uri, Purpose: "origination URI inbound calls are sent to",
			Command: "plivo sip uris create --name " + p.name + "-in --platform " + p.name + uri + " --dry-run",
			Method:  "POST", Path: account + "Zentrunk/URI/", Returns: "uri_uuid"},
		auth,
		{Step: st.inbound, Purpose: "inbound trunk",
			Command: fmt.Sprintf(trunk, "in", dirInbound, "--uri <uri_uuid>"),
			Method:  "POST", Path: account + "Zentrunk/Trunk/", Returns: "trunk_id"},
		{Step: st.outbound, Purpose: "outbound trunk; its trunk_domain is what the platform dials",
			Command: fmt.Sprintf(trunk, "out", dirOutbound, authFlag),
			Method:  "POST", Path: account + "Zentrunk/Trunk/", Returns: "trunk_id"},
		{Step: st.route, Purpose: "route the number to the inbound trunk",
			Command: "plivo numbers update " + digits + " --trunk-id <inbound_trunk_id> --dry-run",
			Method:  "POST", Path: account + "Number/" + digits + "/"},
	} {
		if r.Step != 0 {
			c.Requests = append(c.Requests, r)
		}
	}

	var fill []string
	if st.uri != 0 {
		fill = append(fill, "<uri_uuid>")
	}
	if st.auth != 0 {
		fill = append(fill, "<"+auth.Returns+">")
	}
	trunkID, source := "", fmt.Sprintf("step %d's output", st.auth)
	if st.inbound != 0 {
		fill = append(fill, "<inbound_trunk_id>")
		trunkID, source = fmt.Sprintf(" (the trunk_id from step %d)", st.inbound), "the earlier steps' output"
	}
	c.NextActions = append(c.NextActions,
		"Run the steps in order: each first as printed, to preview, then again without --dry-run. "+
			"Fill in "+joinAnd(fill)+trunkID+" from "+source+".")
	if p.hostSuffix != "" && st.uri != 0 && userURI == "" {
		c.NextActions = append(c.NextActions, "<project> is the subdomain of the SIP URI on your "+p.label+" project's settings page.")
	}
	if p.outbound == "credential" && st.auth != 0 {
		c.NextActions = append(c.NextActions, fmt.Sprintf("Step %d reads the password from $SIP_PASSWORD on stdin: "+
			"set it and pick the <username> your platform will sign in with. Plivo's rules: the username must be "+
			"5 to 20 characters, containing only alphanumeric characters; the password must be 5 to 20 characters, "+
			"containing only alphanumeric characters and the special characters `~!@#$%%^&*()_+`, with at least one special character.", st.auth))
	}
	if r := p.region; r != nil {
		var parts []string
		if st.uri != 0 && userURI == "" {
			transport := p.uris[0].transport
			if m := p.match(r.host, "", 0); m != nil {
				transport = m.transport
			}
			parts = append(parts, fmt.Sprintf("--uri %s to step %d (the preset adds ;transport=%s)", r.host, st.uri, transport))
		}
		if st.auth != 0 {
			parts = append(parts, fmt.Sprintf("--ip %s to step %d in place of the preset's addresses",
				strings.Join(r.ips, " --ip "), st.auth))
		}
		docs := ", from " + p.label + "'s docs"
		if len(parts) == 2 {
			docs = " (both from " + p.label + "'s docs)"
		}
		if len(parts) > 0 {
			c.NextActions = append(c.NextActions, fmt.Sprintf("%s %s: add %s%s.", p.label, r.name, strings.Join(parts, " and "), docs))
		}
	}
	if p.secure && st.outbound != 0 {
		c.NextActions = append(c.NextActions, fmt.Sprintf("recommended: add --secure to step %d (Plivo's %s"+
			" guide uses secure trunking for outbound calls; it is billed per minute).", st.outbound, p.label))
	}
	if strings.HasPrefix(digits, "91") {
		c.NextActions = append(c.NextActions, "India: Indian numbers on "+p.label+" "+p.india)
		if userURI != "" && st.uri != 0 && p.indiaHost != "" && !p.isIndiaHost(userURI) {
			c.NextActions = append(c.NextActions, "India: --uri "+userURI+" is not "+p.label+"'s India host; use "+p.indiaHost+" or calls fail to connect.")
		}
	}
	steps := p.steps
	if strings.HasPrefix(digits, "91") {
		steps = append(append([]sipPlatformStep(nil), p.indiaSteps...), steps...)
	}
	for _, s := range steps {
		if s.dir == "" || (s.dir == dirInbound && st.inbound != 0) || (s.dir == dirOutbound && st.outbound != 0) {
			c.NextActions = append(c.NextActions, s.text)
		}
	}
	c.NextActions = append(c.NextActions, "Plivo's "+p.label+" guide: "+p.guideURL())
}

// isIndiaHost reports whether the --uri value is the platform's India host,
// where indiaHost may name the project as <project>.
func (p *sipPlatform) isIndiaHost(uri string) bool {
	host := strings.ToLower(strings.TrimSpace(uri))
	host = strings.TrimPrefix(strings.TrimPrefix(host, "sips:"), "sip:")
	host, _, _ = strings.Cut(host, ";")
	if i := strings.LastIndexByte(host, '@'); i >= 0 {
		host = host[i+1:]
	}
	host, _, _ = strings.Cut(host, ":") // a port
	host = strings.TrimSuffix(host, ".")
	indiaHost := strings.ToLower(p.indiaHost)
	if _, suffix, ok := strings.Cut(indiaHost, "<project>"); ok {
		return strings.HasSuffix(host, suffix)
	}
	return host == indiaHost
}

// shellArg quotes a value that a shell would split or expand, such as the ;
// in host;transport=tls, so the printed command runs as written.
func shellArg(s string) string {
	if s != "" && strings.Trim(s, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789.:-_") == "" {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// joinAnd writes items as "a", "a and b" or "a, b and c".
func joinAnd(items []string) string {
	if len(items) < 2 {
		return strings.Join(items, "")
	}
	return strings.Join(items[:len(items)-1], ", ") + " and " + items[len(items)-1]
}

func renderConnectPlan(c connectPlan) error {
	if effectiveFormat() == output.FormatJSON {
		return output.JSONSuccess(os.Stdout, c, nil)
	}
	rows := [][]string{{"CHECK", "STATUS", "DETAIL"}}
	for _, ch := range c.Checks {
		rows = append(rows, []string{ch.Name, ch.Status, ch.Detail})
	}
	if err := output.Table(os.Stdout, rows); err != nil {
		return err
	}
	if len(c.Requests) == 0 {
		return nil
	}
	fmt.Fprintf(os.Stdout, "\nSteps to connect %s to %s (nothing has been changed):\n", c.Number, c.Platform)
	for _, r := range c.Requests {
		fmt.Fprintf(os.Stdout, "  %d. %s\n", r.Step, output.SafeText(r.Command))
	}
	fmt.Fprintln(os.Stdout, "\nThen:")
	for _, a := range c.NextActions {
		fmt.Fprintf(os.Stdout, "  - %s\n", output.SafeText(a))
	}
	return nil
}
