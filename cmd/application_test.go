package cmd

import (
	"errors"
	"strings"
	"testing"

	"github.com/plivo/plivo-cli/internal/api"
	"github.com/plivo/plivo-cli/internal/clierr"
)

// --sip-auth-type sends the UUIDs its type takes, and every mismatch is refused
// before any request. --fallback-answer-url is sent beside the other fields.
func TestApplicationUpdate_sipAuth(t *testing.T) {
	setFakeCreds(t)
	srv, hits := startAPIServer(t, 200, "application/json", `{}`)
	clientForTest = &api.Client{BaseURL: srv.URL, AuthID: "MAFAKEFORTEST", AuthToken: "tok", HTTP: srv.Client()}
	t.Cleanup(func() { clientForTest = nil })
	for _, tc := range []struct{ flags, body, refused string }{
		{"--sip-auth-type ip_acl --ip-acl a1", `{"ip_acl_uuid":"a1","sip_auth_type":"ip_acl"}`, ""},
		{"--sip-auth-type credential --credential c1", `{"credential_uuid":"c1","sip_auth_type":"credential"}`, ""},
		{"--sip-auth-type ip_acl_and_credential --ip-acl a1 --credential c1 --app-name x",
			`{"app_name":"x","credential_uuid":"c1","ip_acl_uuid":"a1","sip_auth_type":"ip_acl_and_credential"}`, ""},
		{"--fallback-answer-url https://example.com/f --app-name x", `{"app_name":"x","fallback_answer_url":"https://example.com/f"}`, ""},
		{"--sip-auth-type token", "", `unknown value "token". Allowed values: "ip_acl", "credential", "ip_acl_and_credential", "none"`},
		{"--sip-auth-type none", `{"sip_auth_type":""}`, ""},
		{"--sip-auth-type none --ip-acl a1", "", "--ip-acl: can't be used with --sip-auth-type none"},
		{"--sip-auth-type none --credential c1", "", "--credential: can't be used with --sip-auth-type none"},
		{"--sip-auth-type ip_acl", "", "--ip-acl: is required with --sip-auth-type ip_acl"},
		{"--sip-auth-type ip_acl --ip-acl a1 --credential c1", "", "--credential: can't be used with --sip-auth-type ip_acl"},
		{"--sip-auth-type credential", "", "--credential: is required with --sip-auth-type credential"},
		{"--sip-auth-type credential --credential c1 --ip-acl a1", "", "--ip-acl: can't be used with --sip-auth-type credential"},
		{"--sip-auth-type ip_acl_and_credential --ip-acl a1", "", "--credential: is required with --sip-auth-type ip_acl_and_credential"},
		{"--sip-auth-type ip_acl_and_credential --credential c1", "", "--ip-acl: is required with --sip-auth-type ip_acl_and_credential"},
		{"--ip-acl a1", "", "--sip-auth-type: is required with --ip-acl or --credential"},
		{"--credential c1 --app-name x", "", "--sip-auth-type: is required with --ip-acl or --credential"},
	} {
		before := len(hits())
		err, _, _ := execCmd(t, append([]string{"account", "applications", "update", "1"}, strings.Fields(tc.flags)...)...)
		sent := hits()[before:]
		var ce *clierr.Error
		switch {
		case tc.refused == "" && (err != nil || len(sent) != 1 || sent[0].Header.Get("X-Test-Captured-Body") != tc.body):
			t.Errorf("%s: err %v, sent %d request(s); want one with %s", tc.flags, err, len(sent), tc.body)
		case tc.refused != "" && (!errors.As(err, &ce) || ce.Code != clierr.CodeBadFlag || !strings.Contains(ce.Message+". "+ce.Hint, tc.refused) || len(sent) != 0):
			t.Errorf("%s: err %v, sent %d request(s); want BAD_FLAG containing %q and none sent", tc.flags, err, len(sent), tc.refused)
		}
	}
}
