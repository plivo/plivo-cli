package cmd

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/plivo/plivo-cli/internal/clierr"
)

// Number records shaped like the live API's, with placeholder numbers and ids.
const (
	usNumberRecord = `{"number":"14155551234","country":"United States","voice_enabled":true,` +
		`"application":"/v1/Account/CIFAKEPLACEHOLDER001/Application/00000000000000000000/"}`
	indiaNumberRecord = `{"number":"910000000000","country":"India","voice_enabled":true,` +
		`"application":"","compliance_application_id":null}`
	indiaNumberWithApp = `{"number":"910000000000","country":"India","voice_enabled":true,` +
		`"compliance_application_id":"` + placeholderComplianceID + `"}`
)

func decodeConnectPlan(t *testing.T, stdout string) connectPlan {
	t.Helper()
	var env struct {
		Data connectPlan `json:"data"`
	}
	if err := json.Unmarshal([]byte(stdout), &env); err != nil {
		t.Fatalf("stdout is not the JSON plan: %v\n%s", err, stdout)
	}
	return env.Data
}

func checkStatus(p connectPlan, name string) string {
	for _, c := range p.Checks {
		if c.Name == name {
			return c.Status
		}
	}
	return ""
}

// checkActions fails the test unless next_actions holds every text in has and
// none in lacks.
func checkActions(t *testing.T, plan connectPlan, has, lacks []string) {
	t.Helper()
	actions := strings.Join(plan.NextActions, "\n")
	for _, s := range has {
		if !strings.Contains(actions, s) {
			t.Errorf("next_actions missing %q:\n%s", s, actions)
		}
	}
	for _, s := range lacks {
		if strings.Contains(actions, s) {
			t.Errorf("next_actions should not hold %q:\n%s", s, actions)
		}
	}
}

// readOnly fails the test when the plan sent anything but a GET.
func readOnly(t *testing.T, reqs []string) {
	t.Helper()
	for _, r := range reqs {
		if !strings.HasPrefix(r, "GET ") {
			t.Errorf("the plan must only read, but sent %s", r)
		}
	}
}

func TestSIPConnectPlan_printsEveryStepInOrder(t *testing.T) {
	setFakeCreds(t)
	reqs := complianceServer(t, complianceFixture{number: usNumberRecord})

	err, stdout, _ := execCmd(t, "sip", "connect", "plan", "--number", "+14155551234", "--platform", "livekit", "-o", "json")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	readOnly(t, reqs())
	plan := decodeConnectPlan(t, stdout)
	for name, want := range map[string]string{"number": "pass", "voice": "pass", "country": "info", "routing": "info"} {
		if got := checkStatus(plan, name); got != want {
			t.Errorf("check %s = %q, want %q (%+v)", name, got, want, plan.Checks)
		}
	}
	if checkStatus(plan, "compliance") != "" || checkStatus(plan, "platform") != "" {
		t.Errorf("India checks ran on a US number: %+v", plan.Checks)
	}
	want := []string{
		"plivo sip uris create --name livekit-in --platform livekit --uri <project>.sip.livekit.cloud --dry-run",
		`printf '%s' "$SIP_PASSWORD" | plivo sip credentials create --name livekit-out --username <username> --password-stdin --dry-run`,
		"plivo sip trunks create --name livekit-in --direction inbound --platform livekit --uri <uri_uuid> --dry-run",
		"plivo sip trunks create --name livekit-out --direction outbound --platform livekit --credential <credential_uuid> --dry-run",
		"plivo numbers update 14155551234 --trunk-id <inbound_trunk_id> --dry-run",
	}
	if len(plan.Requests) != len(want) {
		t.Fatalf("got %d steps, want %d: %+v", len(plan.Requests), len(want), plan.Requests)
	}
	for i, r := range plan.Requests {
		if r.Step != i+1 || r.Command != want[i] || r.Method != "POST" {
			t.Errorf("step %d = %+v, want command %q", i+1, r, want[i])
		}
	}
	actions := strings.Join(plan.NextActions, "\n")
	for _, s := range []string{"recommended: add --secure to step 4", "dispatch rule", "integration-guides/livekit", "<project> is the subdomain",
		"the username must be 5 to 20 characters, containing only alphanumeric characters",
		"special characters `~!@#$%^&*()_+`, with at least one special character"} {
		if !strings.Contains(actions, s) {
			t.Errorf("next_actions missing %q:\n%s", s, actions)
		}
	}
	if strings.Contains(actions, " EU: ") {
		t.Errorf("only Vapi has a second region:\n%s", actions)
	}
}

// The plan a user gets with no --direction is the five-step plan, unchanged.
func TestSIPConnectPlan_defaultOutputIsPinned(t *testing.T) {
	livekit := strings.Join([]string{
		"Steps to connect +14155551234 to livekit (nothing has been changed):",
		"  1. plivo sip uris create --name livekit-in --platform livekit --uri <project>.sip.livekit.cloud --dry-run",
		`  2. printf '%s' "$SIP_PASSWORD" | plivo sip credentials create --name livekit-out --username <username> --password-stdin --dry-run`,
		"  3. plivo sip trunks create --name livekit-in --direction inbound --platform livekit --uri <uri_uuid> --dry-run",
		"  4. plivo sip trunks create --name livekit-out --direction outbound --platform livekit --credential <credential_uuid> --dry-run",
		"  5. plivo numbers update 14155551234 --trunk-id <inbound_trunk_id> --dry-run",
		"",
		"Then:",
		"  - Run the steps in order: each first as printed, to preview, then again without --dry-run. Fill in <uri_uuid>, <credential_uuid> and <inbound_trunk_id> (the trunk_id from step 3) from the earlier steps' output.",
		"  - <project> is the subdomain of the SIP URI on your LiveKit project's settings page.",
		"  - Step 2 reads the password from $SIP_PASSWORD on stdin: set it and pick the <username> your platform will sign in with. Plivo's rules: the username must be 5 to 20 characters, containing only alphanumeric characters; the password must be 5 to 20 characters, containing only alphanumeric characters and the special characters `~!@#$%^&*()_+`, with at least one special character.",
		"  - recommended: add --secure to step 4 (Plivo's LiveKit guide uses secure trunking for outbound calls; it is billed per minute).",
		"  - In LiveKit, set up an inbound trunk and a dispatch rule that accept calls to your Plivo number.",
		"  - In LiveKit, create an outbound trunk with the Plivo outbound trunk's trunk_domain (its Termination SIP Domain) as its address, the credential's username and password, and your Plivo number as its number (the caller ID: the trunk needs one).",
		"  - If you turn on secure trunking in Plivo (--secure), turn on media encryption on the LiveKit inbound trunk too.",
		"  - If you turn on secure trunking in Plivo (--secure), turn on media encryption on the LiveKit outbound trunk too, and set its transport to TLS.",
		"  - Plivo's LiveKit guide: https://www.plivo.com/docs/voice-agents/sip-trunking/integration-guides/livekit",
		"",
	}, "\n")
	setFakeCreds(t)
	complianceServer(t, complianceFixture{number: usNumberRecord})
	err, stdout, _ := execCmd(t, "sip", "connect", "plan", "--number", "+14155551234", "--platform", "livekit", "-o", "table")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if _, got, ok := strings.Cut(stdout, "\n\n"); !ok || got != livekit {
		t.Errorf("the default plan changed:\n%s", stdout)
	}
	complianceServer(t, complianceFixture{number: usNumberRecord})
	_, both, _ := execCmd(t, "sip", "connect", "plan", "--number", "+14155551234", "--platform", "livekit", "--direction", "both", "-o", "table")
	if both != stdout {
		t.Errorf("--direction both differs from the default:\n%s", both)
	}
}

// --direction plans one side: the steps are numbered 1..N in the order they
// run, and every note names the step it means or is left out with its step.
func TestSIPConnectPlan_direction(t *testing.T) {
	const route = "plivo numbers update 14155551234 --trunk-id <inbound_trunk_id>"
	const routed = "routed to application 00000000000000000000"
	const step3 = routed + "; step 3 takes its calls away from application 00000000000000000000 and sends them to the new inbound trunk"
	for _, tc := range []struct {
		name, platform, dir string
		cmds                []string // a part of each step's command, in order
		routing             string
		has, lacks          []string // in next_actions
	}{
		{"livekit inbound", "livekit", "inbound",
			[]string{"uris create --name livekit-in", "--direction inbound", route},
			step3,
			[]string{"Fill in <uri_uuid> and <inbound_trunk_id> (the trunk_id from step 2) from the earlier steps' output.",
				"<project> is the subdomain", "set up an inbound trunk and a dispatch rule"},
			[]string{"SIP_PASSWORD", "recommended: add --secure", "<credential_uuid>", "create an outbound trunk"}},
		{"livekit outbound", "livekit", "outbound",
			[]string{"credentials create --name livekit-out", "--direction outbound --platform livekit --credential <credential_uuid>"},
			routed,
			[]string{"Fill in <credential_uuid> from step 1's output.", "Step 1 reads the password from $SIP_PASSWORD",
				"recommended: add --secure to step 2 ", "create an outbound trunk"},
			[]string{"<project>", "<uri_uuid>", "<inbound_trunk_id>", "step 3", "dispatch rule"}},
		{"elevenlabs inbound", "elevenlabs", "inbound",
			[]string{"uris create --name elevenlabs-in", "--direction inbound", route},
			step3,
			[]string{"Fill in <uri_uuid> and <inbound_trunk_id> (the trunk_id from step 2) from the earlier steps' output.",
				"import your Plivo number to accept incoming calls"},
			[]string{"SIP_PASSWORD", "recommended: add --secure", "<credential_uuid>", "set up outbound calling"}},
		{"elevenlabs outbound", "elevenlabs", "outbound",
			[]string{"credentials create --name elevenlabs-out", "--direction outbound --platform elevenlabs --credential <credential_uuid>"},
			routed,
			[]string{"Fill in <credential_uuid> from step 1's output.", "recommended: add --secure to step 2 ", "set up outbound calling"},
			[]string{"<uri_uuid>", "<inbound_trunk_id>", "import your Plivo number"}},
		{"vapi inbound", "vapi", "inbound",
			[]string{"uris create --name vapi-in", "--direction inbound", route},
			step3,
			[]string{"Fill in <uri_uuid> and <inbound_trunk_id> (the trunk_id from step 2) from the earlier steps' output.",
				"Vapi EU: add --uri sip.eu.vapi.ai to step 1 (the preset adds ;transport=udp), from Vapi's docs.",
				"register your Plivo number"},
			[]string{"--ip", "<ipacl_uuid>", "set up outbound calling"}},
		{"vapi outbound", "vapi", "outbound",
			[]string{"ip-acl create --name vapi-out", "--direction outbound --platform vapi --ip-acl <ipacl_uuid>"},
			routed,
			[]string{"Fill in <ipacl_uuid> from step 1's output.",
				"Vapi EU: add --ip 63.182.83.170/32 to step 1 in place of the preset's addresses, from Vapi's docs.",
				"set up outbound calling"},
			[]string{"--uri sip.eu", "<uri_uuid>", "<inbound_trunk_id>", "register your Plivo number"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setFakeCreds(t)
			complianceServer(t, complianceFixture{number: usNumberRecord})
			err, stdout, _ := execCmd(t, "sip", "connect", "plan", "--number", "+14155551234", "--platform", tc.platform,
				"--direction", tc.dir, "-o", "json")
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			plan := decodeConnectPlan(t, stdout)
			if len(plan.Requests) != len(tc.cmds) {
				t.Fatalf("got %d steps, want %d: %+v", len(plan.Requests), len(tc.cmds), plan.Requests)
			}
			for i, r := range plan.Requests {
				if r.Step != i+1 || !strings.Contains(r.Command, tc.cmds[i]) {
					t.Errorf("step %d = %+v, want a command with %q", i+1, r, tc.cmds[i])
				}
			}
			for _, c := range plan.Checks {
				if c.Name == "routing" && c.Detail != tc.routing {
					t.Errorf("routing = %q, want %q", c.Detail, tc.routing)
				}
			}
			checkActions(t, plan, tc.has, tc.lacks)
		})
	}

	setFakeCreds(t)
	complianceServer(t, complianceFixture{number: usNumberRecord})
	_, stdout, _ := execCmd(t, "sip", "connect", "plan", "--number", "+14155551234", "--platform", "livekit", "--direction", "inbound", "-o", "table")
	if !strings.Contains(stdout, "  3. "+route) || strings.Contains(stdout, "  4. ") {
		t.Errorf("the table should list three steps, the last the route:\n%s", stdout)
	}
}

// Retell will not import a number without an outbound trunk, so an inbound plan
// for it covers both sides and says why.
func TestSIPConnectPlan_retellInboundIsWidenedToBoth(t *testing.T) {
	setFakeCreds(t)
	complianceServer(t, complianceFixture{number: usNumberRecord})
	err, stdout, _ := execCmd(t, "sip", "connect", "plan", "--number", "+14155551234", "--platform", "retell", "--direction", "inbound", "-o", "json")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	plan := decodeConnectPlan(t, stdout)
	if len(plan.Requests) != 5 || checkStatus(plan, "direction") != "warn" {
		t.Errorf("want the five steps of both sides and a direction warning: %d steps, %+v", len(plan.Requests), plan.Checks)
	}
	checkActions(t, plan, []string{"bind an inbound agent to the number", "bind an outbound agent to the number"}, nil)
	err, stdout, _ = execCmd(t, "sip", "connect", "plan", "--number", "+14155551234", "--platform", "retell", "--direction", "outbound", "-o", "json")
	if plan = decodeConnectPlan(t, stdout); err != nil || len(plan.Requests) != 2 || checkStatus(plan, "direction") != "" {
		t.Errorf("an outbound plan stays outbound: err %v, %d steps, %+v", err, len(plan.Requests), plan.Checks)
	}
	checkActions(t, plan, []string{"bind an outbound agent to the number"}, []string{"bind an inbound agent"})
}

// --uri replaces the preset's host in the URI step, so the step runs as
// printed. A value a shell would split is quoted, and the notes that suggested
// a host are dropped with it.
func TestSIPConnectPlan_uriReplacesThePresetHost(t *testing.T) {
	const (
		euIP   = "Vapi EU: add --ip 63.182.83.170/32 to step 2 in place of the preset's addresses, from Vapi's docs."
		qtd    = "'example.sip.livekit.cloud;transport=tls'"
		uriCmd = "plivo sip uris create --name livekit-in --platform livekit --uri "
	)
	for _, tc := range []struct {
		name, platform, number, record, app, uri, step1 string
		has, lacks                                      []string
	}{
		{"livekit", "livekit", "+14155551234", usNumberRecord, "", "example.sip.livekit.cloud",
			uriCmd + "example.sip.livekit.cloud --dry-run", nil, []string{"<project>"}},
		{"vapi keeps its IP note", "vapi", "+14155551234", usNumberRecord, "", "sip.eu.vapi.ai",
			"plivo sip uris create --name vapi-in --platform vapi --uri sip.eu.vapi.ai --dry-run", []string{euIP}, []string{"--uri sip.eu"}},
		{"india keeps its notes", "livekit", "+" + indiaNumber, indiaNumberWithApp, `{"compliance":{"status":"accepted"}}`,
			"acme.india.sip.livekit.cloud", uriCmd + "acme.india.sip.livekit.cloud --dry-run",
			[]string{"India: Indian numbers on LiveKit need region pinning"}, []string{"<project> is the subdomain"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setFakeCreds(t)
			complianceServer(t, complianceFixture{number: tc.record, app: tc.app})
			err, stdout, _ := execCmd(t, "sip", "connect", "plan", "--number", tc.number, "--platform", tc.platform, "--uri", tc.uri, "-o", "json")
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			plan := decodeConnectPlan(t, stdout)
			if len(plan.Requests) != 5 || plan.Requests[0].Command != tc.step1 {
				t.Errorf("step 1 of %d = %q, want %q", len(plan.Requests), plan.Requests[0].Command, tc.step1)
			}
			checkActions(t, plan, tc.has, tc.lacks)
		})
	}

	setFakeCreds(t)
	complianceServer(t, complianceFixture{number: usNumberRecord})
	_, stdout, _ := execCmd(t, "sip", "connect", "plan", "--number", "+14155551234", "--platform", "livekit",
		"--uri", "example.sip.livekit.cloud;transport=tls", "-o", "table")
	if !strings.Contains(stdout, "  1. "+uriCmd+qtd+" --dry-run\n") {
		t.Errorf("the table should print the quoted URI:\n%s", stdout)
	}
}

func TestSIPConnectPlan_vapiAuthenticatesByIPList(t *testing.T) {
	setFakeCreds(t)
	complianceServer(t, complianceFixture{number: usNumberRecord})

	err, stdout, _ := execCmd(t, "sip", "connect", "plan", "--number", "14155551234", "--platform", "vapi", "-o", "json")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	plan := decodeConnectPlan(t, stdout)
	if got := plan.Requests[1].Command; got != "plivo sip ip-acl create --name vapi-out --platform vapi --dry-run" {
		t.Errorf("step 2 = %q", got)
	}
	if got := plan.Requests[3].Command; !strings.Contains(got, "--ip-acl <ipacl_uuid>") {
		t.Errorf("step 4 = %q", got)
	}
	actions := strings.Join(plan.NextActions, "\n")
	if strings.Contains(actions, "--secure") || strings.Contains(actions, "SIP_PASSWORD") {
		t.Errorf("Vapi's guide uses neither secure trunking nor a credential:\n%s", actions)
	}
	if want := "Vapi EU: add --uri sip.eu.vapi.ai to step 1 (the preset adds ;transport=udp) and --ip 63.182.83.170/32 to step 2 " +
		"in place of the preset's addresses (both from Vapi's docs)."; !strings.Contains(actions, want) {
		t.Errorf("next_actions should tell EU users what to change:\n%s", actions)
	}
}

// Step 5 moves the number's calls, so the plan says from where.
func TestSIPConnectPlan_routingSaysWhatStep5TakesAway(t *testing.T) {
	for _, tc := range []struct{ name, application, want string }{
		{"application", "/v1/Account/CIFAKEPLACEHOLDER001/Application/00000000000000000000/",
			"routed to application 00000000000000000000; step 5 takes its calls away from application 00000000000000000000 and sends them to the new inbound trunk"},
		{"trunk", "/v1/Account/CIFAKEPLACEHOLDER001/Zentrunk/Trunk/00000000000000000/",
			"routed to SIP trunk 00000000000000000; step 5 takes its calls away from SIP trunk 00000000000000000 and sends them to the new inbound trunk"},
		{"none", "", "not routed; step 5 routes it to the new inbound trunk"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setFakeCreds(t)
			complianceServer(t, complianceFixture{number: `{"number":"14155551234","voice_enabled":true,"application":"` + tc.application + `"}`})
			err, stdout, _ := execCmd(t, "sip", "connect", "plan", "--number", "+14155551234", "--platform", "retell", "-o", "json")
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			for _, c := range decodeConnectPlan(t, stdout).Checks {
				if c.Name == "routing" && c.Detail != tc.want {
					t.Errorf("routing = %q, want %q", c.Detail, tc.want)
				}
			}
		})
	}
}

// An India number gets C2's compliance rule and the platform's India support,
// and the URI step uses the host Indian numbers need.
func TestSIPConnectPlan_indiaNumbers(t *testing.T) {
	for _, tc := range []struct {
		platform, uriStep string
	}{
		{"livekit", "--uri <project>.india.sip.livekit.cloud --dry-run"},
		{"elevenlabs", "--uri sip.rtc.in.residency.elevenlabs.io --dry-run"},
		{"retell", "plivo sip uris create --name retell-in --platform retell --dry-run"},
	} {
		t.Run(tc.platform, func(t *testing.T) {
			setFakeCreds(t)
			reqs := complianceServer(t, complianceFixture{number: indiaNumberWithApp, app: `{"compliance":{"status":"accepted"}}`})
			err, stdout, _ := execCmd(t, "sip", "connect", "plan", "--number", "+"+indiaNumber, "--platform", tc.platform, "-o", "json")
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			readOnly(t, reqs())
			plan := decodeConnectPlan(t, stdout)
			if checkStatus(plan, "platform") != "warn" || checkStatus(plan, "compliance") != "pass" {
				t.Errorf("want a platform warning and a compliance pass: %+v", plan.Checks)
			}
			if !strings.HasSuffix(plan.Requests[0].Command, tc.uriStep) {
				t.Errorf("step 1 = %q, want it to end %q", plan.Requests[0].Command, tc.uriStep)
			}
			if !strings.Contains(strings.Join(plan.NextActions, "\n"), "India: Indian numbers on") {
				t.Errorf("next_actions should carry the India requirement: %v", plan.NextActions)
			}
		})
	}
}

// A host the user passes for an Indian number replaces the India host in the
// URI step, so the plan says when it is not the platform's India host.
func TestSIPConnectPlan_indiaNumberWithOwnURI(t *testing.T) {
	for _, tc := range []struct {
		name, platform, uri string
		warns               bool
	}{
		{"livekit global host", "livekit", "my-proj.sip.livekit.cloud", true},
		{"livekit india host", "livekit", "my-proj.india.sip.livekit.cloud", false},
		{"elevenlabs india host", "elevenlabs", "sip.rtc.in.residency.elevenlabs.io", false},
		{"elevenlabs global host", "elevenlabs", "sip.rtc.elevenlabs.io", true},
		{"elevenlabs india host as a sip uri", "elevenlabs", "sip:sip.rtc.in.residency.elevenlabs.io", false},
		{"elevenlabs india host with a port", "elevenlabs", "sip.rtc.in.residency.elevenlabs.io:5061", false},
		{"elevenlabs india host in capitals", "elevenlabs", "SIP.RTC.IN.RESIDENCY.ELEVENLABS.IO", false},
		{"livekit india host with a port", "livekit", "p1.india.sip.livekit.cloud:5061", false},
		{"elevenlabs india host with a trailing dot", "elevenlabs", "sip.rtc.in.residency.elevenlabs.io.", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setFakeCreds(t)
			complianceServer(t, complianceFixture{number: indiaNumberWithApp, app: `{"compliance":{"status":"accepted"}}`})
			err, stdout, _ := execCmd(t, "sip", "connect", "plan", "--number", "+"+indiaNumber, "--platform", tc.platform,
				"--uri", tc.uri, "-o", "json")
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			plan := decodeConnectPlan(t, stdout)
			if got := strings.Contains(strings.Join(plan.NextActions, "\n"), "is not "); got != tc.warns {
				t.Errorf("warning printed = %v, want %v:\n%v", got, tc.warns, plan.NextActions)
			}
		})
	}
}

// Combinations that cannot work stop the plan and exit non-zero. Under -o json
// the output is the error alone. The Vapi refusal needs no compliance read.
func TestSIPConnectPlan_stopsAtTheFirstFailedCheck(t *testing.T) {
	for _, tc := range []struct {
		name, platform, failed string
		fx                     complianceFixture
		code                   clierr.Code
	}{
		{"not on the account", "livekit", "number",
			complianceFixture{numberStatus: http.StatusNotFound, number: `{"error":"not found"}`}, clierr.CodeResourceNotFound},
		{"voice disabled", "livekit", "voice",
			complianceFixture{number: `{"number":"14155551234","voice_enabled":false}`}, clierr.CodeBadInput},
		{"india on vapi", "vapi", "platform",
			complianceFixture{number: indiaNumberRecord}, clierr.CodeBadInput},
		{"india with a rejected application", "livekit", "compliance",
			complianceFixture{number: indiaNumberWithApp, app: appRejected}, clierr.CodeValidation},
		{"india without an application", "livekit", "compliance",
			complianceFixture{number: indiaNumberRecord}, clierr.CodeValidation},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setFakeCreds(t)
			reqs := complianceServer(t, tc.fx)
			number := "+14155551234"
			if strings.Contains(tc.fx.number, indiaNumber) {
				number = "+" + indiaNumber
			}
			err, stdout, _ := execCmd(t, "sip", "connect", "plan", "--number", number, "--platform", tc.platform, "-o", "json")
			var ce *clierr.Error
			if !errors.As(err, &ce) || ce.Code != tc.code || ce.ExitCode() == 0 {
				t.Fatalf("want %s, got %v", tc.code, err)
			}
			// The error envelope alone: nothing on stdout that reads as a
			// success, and the checks so far in the error's context.
			if strings.TrimSpace(stdout) != "" {
				t.Errorf("a failed check printed to stdout:\n%s", stdout)
			}
			checks, _ := ce.Context["checks"].([]connectCheck)
			if len(checks) == 0 {
				t.Fatalf("the error's context should carry the checks: %+v", ce.Context)
			}
			if last := checks[len(checks)-1]; last.Name != tc.failed || last.Status != "fail" {
				t.Errorf("last check = %+v, want %s failed", last, tc.failed)
			}
			readOnly(t, reqs())
			if tc.failed == "platform" && hit(reqs(), "GET", "/PhoneNumber/Compliance/") {
				t.Error("the Vapi refusal should not need a compliance read")
			}
		})
	}
}

func TestSIPConnectPlan_badFlagsSpendNoRequest(t *testing.T) {
	for _, tc := range []struct {
		flag string
		args []string
	}{
		{"number", []string{"--platform", "livekit"}},
		{"number", []string{"--number", "+1415555abcd", "--platform", "livekit"}},
		{"number", []string{"--number", "+1234567890123456", "--platform", "livekit"}},
		{"platform", []string{"--number", "+14155551234"}},
		{"platform", []string{"--number", "+14155551234", "--platform", "xai"}},
		{"direction", []string{"--number", "+14155551234", "--platform", "livekit", "--direction", "sideways"}},
		{"direction", []string{"--number", "+14155551234", "--platform", "livekit", "--direction", ""}},
		{"uri", []string{"--number", "+14155551234", "--platform", "livekit", "--uri", "10.0.0.1"}},
		{"uri", []string{"--number", "+14155551234", "--platform", "livekit", "--uri", ""}},
		{"uri", []string{"--number", "+14155551234", "--platform", "livekit", "--uri", "host.example.com", "--direction", "outbound"}},
	} {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			setFakeCreds(t)
			reqs := complianceServer(t, complianceFixture{number: usNumberRecord})
			err, _, _ := execCmd(t, append([]string{"sip", "connect", "plan"}, tc.args...)...)
			var ce *clierr.Error
			if !errors.As(err, &ce) || ce.Code != clierr.CodeBadFlag || ce.Context["flag"] != tc.flag {
				t.Fatalf("want BAD_FLAG on --%s, got %v", tc.flag, err)
			}
			if len(reqs()) != 0 {
				t.Errorf("validation must not spend a request: %v", reqs())
			}
		})
	}
}

// --dry-run changes nothing a plan does: it only reads, and its reads still
// run. A US number keeps the compliance check, which reads on its own, out of
// the way: the voice check can only pass if the plan read the number itself.
func TestSIPConnectPlan_dryRunStillReads(t *testing.T) {
	setFakeCreds(t)
	reqs := complianceServer(t, complianceFixture{number: usNumberRecord})
	clientForTest.DryRun = true // as getClient sets it under --dry-run

	err, stdout, _ := execCmd(t, "sip", "connect", "plan", "--number", "+14155551234", "--platform", "retell", "--dry-run", "-o", "table")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !hit(reqs(), "GET", "/Number/14155551234/") {
		t.Errorf("the number was not read under --dry-run: %v", reqs())
	}
	for _, want := range []string{"voice    pass", "United States", "Steps to connect", "5. plivo numbers update 14155551234", "Then:"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("table missing %q:\n%s", want, stdout)
		}
	}
}

// An Indian number on LiveKit adds the platform steps India needs, each only
// for the direction it belongs to.
// The secure-trunking line for a direction names only that direction's trunk:
// TLS belongs to the outbound trunk, so an inbound plan never mentions it.
func TestSIPConnectPlan_livekitSecureStepPerDirection(t *testing.T) {
	for _, tc := range []struct {
		direction, has, missing string
	}{
		{"inbound", "media encryption on the LiveKit inbound trunk", "TLS"},
		{"outbound", "media encryption on the LiveKit outbound trunk too, and set its transport to TLS", "inbound trunk"},
	} {
		t.Run(tc.direction, func(t *testing.T) {
			setFakeCreds(t)
			complianceServer(t, complianceFixture{number: usNumberRecord})
			err, stdout, _ := execCmd(t, "sip", "connect", "plan", "--number", "+14155551234", "--platform", "livekit", "--direction", tc.direction, "-o", "json")
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			actions := strings.Join(decodeConnectPlan(t, stdout).NextActions, "\n")
			if !strings.Contains(actions, tc.has) || strings.Contains(actions, tc.missing) {
				t.Errorf("want %q and no %q in:\n%s", tc.has, tc.missing, actions)
			}
		})
	}
}

func TestSIPConnectPlan_livekitIndiaSteps(t *testing.T) {
	const inbound, outbound = "the inbound URI is the pinned project's <project>.india.sip.livekit.cloud", `destination_country to "in"`
	for _, tc := range []struct {
		direction    string
		has, missing string
	}{
		{"both", inbound + "|" + outbound, ""},
		{"inbound", inbound, outbound},
		{"outbound", outbound, inbound},
	} {
		t.Run(tc.direction, func(t *testing.T) {
			setFakeCreds(t)
			complianceServer(t, complianceFixture{number: indiaNumberWithApp, app: `{"compliance":{"status":"accepted"}}`})
			err, stdout, _ := execCmd(t, "sip", "connect", "plan", "--number", "+"+indiaNumber, "--platform", "livekit", "--direction", tc.direction, "-o", "json")
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			actions := strings.Join(decodeConnectPlan(t, stdout).NextActions, "\n")
			for _, want := range strings.Split(tc.has, "|") {
				if !strings.Contains(actions, want) {
					t.Errorf("next_actions missing %q:\n%s", want, actions)
				}
			}
			if tc.missing != "" && strings.Contains(actions, tc.missing) {
				t.Errorf("next_actions carries %q for the wrong direction:\n%s", tc.missing, actions)
			}
			// The India lines come after the platform's own steps.
			if tc.direction == "outbound" && strings.Index(actions, "destination_country") < strings.Index(actions, "create an outbound trunk") {
				t.Errorf("the India step comes before the outbound trunk step:\n%s", actions)
			}
		})
	}
}
