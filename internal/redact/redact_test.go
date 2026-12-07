package redact

import (
	"strings"
	"testing"
)

// TestBodyRedactsCredentials is SA-05: --log-level debug and --dry-run printed
// the request body verbatim, so a SIP endpoint password went to the terminal
// and from there into recordings, CI logs and support attachments.
func TestBodyRedactsCredentials(t *testing.T) {
	cases := []struct{ name, in string }{
		{"sip endpoint create", `{"username":"bob","password":"SuperSecret123","alias":"t"}`},
		{"capitalised key", `{"Password":"SuperSecret123"}`},
		{"prefixed key", `{"sip_password":"SuperSecret123"}`},
		{"auth token", `{"auth_token":"SuperSecret123"}`},
		{"api key", `{"api_key":"SuperSecret123"}`},
		{"nested object", `{"outer":{"inner":{"password":"SuperSecret123"}}}`},
		{"inside an array", `{"items":[{"password":"SuperSecret123"}]}`},
		{"urlencoded form", `username=bob&password=SuperSecret123&alias=t`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := String(c.in)
			if strings.Contains(got, "SuperSecret123") {
				t.Errorf("secret survived: %s", got)
			}
			if !strings.Contains(got, Placeholder) {
				t.Errorf("no placeholder written: %s", got)
			}
		})
	}
}

// Redaction must not destroy the debugging value of the output, or people
// will stop using --dry-run to check what a command will send. That includes
// showing <, > and & as typed rather than HTML-escaped.
func TestBodyKeepsNonSecrets(t *testing.T) {
	got := String(`{"username":"bob","password":"s3cret","alias":"desk-phone","to":"+14155551234","text":"Tom & Jerry <3"}`)
	for _, keep := range []string{"bob", "desk-phone", "+14155551234", "Tom & Jerry <3"} {
		if !strings.Contains(got, keep) {
			t.Errorf("redacted a non-secret %q: %s", keep, got)
		}
	}
}

// A body that is neither JSON nor a form must pass through untouched rather
// than be mangled into something misleading.
func TestBodyLeavesUnknownShapesAlone(t *testing.T) {
	for _, in := range []string{"", "   ", "plain text with no structure", "<xml>hi</xml>"} {
		if got := String(in); got != in {
			t.Errorf("altered an unparseable body: %q -> %q", in, got)
		}
	}
}

// TestBodyRedactsEncodedKeys closes a gap found by attacking this redactor: a
// urlencoded form can spell the key as pass%77ord, which a literal match
// missed. Low practical reach, since the CLI builds its own bodies, but
// `plivo api` forwards whatever the caller supplies.
func TestBodyRedactsEncodedKeys(t *testing.T) {
	for _, in := range []string{
		`pass%77ord=SuperSecret123`,
		`auth%5Ftoken=SuperSecret123`,
	} {
		if got := String(in); strings.Contains(got, "SuperSecret123") {
			t.Errorf("secret survived an encoded key: %s", got)
		}
	}
}

// Secrets keeps a response as sent, key order and spacing included, except the
// credential values; an ID, an empty or null value and a server's mask stay.
func TestSecrets(t *testing.T) {
	in := `{"z":1,"auth_token":"tok1", "objects":[{"New_Auth_Token":"tok2","credential_uuid":"c1"},{"password":"5f4dcc3b"}],` +
		`"a":{"password":"MY_REDACTED_PW","sip_password":"","auth_token":null,"api_key":"k1","password_hint":"pet","old_password": [ "p" ] ,"pin_password":1234,"new_auth_token":{"v":"t"}}}`
	want := `{"z":1,"auth_token":"[REDACTED]", "objects":[{"New_Auth_Token":"[REDACTED]","credential_uuid":"c1"},{"password":"[REDACTED]"}],` +
		`"a":{"password":"[REDACTED]","sip_password":"","auth_token":null,"api_key":"k1","password_hint":"pet","old_password": "[REDACTED]" ,"pin_password":"[REDACTED]","new_auth_token":"[REDACTED]"}}`
	if got := string(Secrets([]byte(in))); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	for _, in := range []string{"", "<xml>auth_token</xml>", "password=x"} {
		if got := string(Secrets([]byte(in))); got != in {
			t.Errorf("altered a body that is not JSON: %q -> %q", in, got)
		}
	}
}

// A password with an unescaped quote breaks the JSON around it. With no
// structure to go by, the whole body is hidden: the password must not survive.
func TestBodyHidesJSONThatDoesNotParse(t *testing.T) {
	for _, in := range []string{
		`{"username":"x","password":"Ab"cdef1XYZ"}`,
		`{"username":"x","password":"Ab\cdef1XYZ"}`,
		`[{"password":"Ab"cdef1XYZ"}`,
		`{"password":"SuperSecret123"} trailing`,
	} {
		got := String(in)
		if strings.Contains(got, "cdef1XYZ") || strings.Contains(got, "SuperSecret123") {
			t.Errorf("secret survived a body that is not valid JSON: %q -> %q", in, got)
		}
		if !strings.HasPrefix(got, Placeholder) {
			t.Errorf("a body that is not valid JSON must be hidden: %q -> %q", in, got)
		}
	}
}

// The printed copy keeps numbers as written, and shows the ID of a credential:
// only the credential itself is a secret.
func TestBodyKeepsNumbersAndCredentialIDs(t *testing.T) {
	got := String(`{"big":12345678901234567890,"one":1.0,"credential_uuid":"c1","credential_id":"c2","credentials":"s","password":"p"}`)
	for _, want := range []string{`12345678901234567890`, `1.0`, `"c1"`, `"c2"`, `"credentials":"[REDACTED]"`, `"password":"[REDACTED]"`} {
		if !strings.Contains(strings.ReplaceAll(got, " ", ""), want) {
			t.Errorf("missing %s in %s", want, got)
		}
	}
	if form := String(`credential_uuid=c1&password=p`); !strings.Contains(form, "credential_uuid=c1") || strings.Contains(form, "password=p") {
		t.Errorf("form body: %s", form)
	}
}

// Keys that name a secret by a short or plain word are masked, and an ID that
// only starts like one is not.
func TestBodyMasksTokenAuthorizationAndShortKeys(t *testing.T) {
	for _, in := range []string{
		`{"token":"s3cret-a"}`, `{"id_token":"s3cret-a"}`, `{"Authorization":"s3cret-a"}`,
		`{"sip_pass":"s3cret-a"}`, `{"auth":"s3cret-a"}`, `{"pass":"s3cret-a"}`,
		`token=s3cret-a&x=1`, `authorization=s3cret-a`,
	} {
		if got := String(in); strings.Contains(got, "s3cret-a") {
			t.Errorf("secret survived: %q -> %q", in, got)
		}
	}
	if got := String(`{"auth_id":"MAXXXX","author":"sam","pass_through":"y","max_tokens":256,"token_count":3,"authorization_url":"https://x"}`); !strings.Contains(got, "MAXXXX") ||
		!strings.Contains(got, "sam") || !strings.Contains(got, `"pass_through":"y"`) || !strings.Contains(got, `"max_tokens":256`) ||
		!strings.Contains(got, `"token_count":3`) || !strings.Contains(got, `"authorization_url":"https://x"`) {
		t.Errorf("an ID, a plain word or a count was masked: %s", got)
	}
	if got := String(`{"X-Auth-Token":"s3cret-a","bearer_token":"s3cret-b","api-key":"s3cret-c","sip-pass":"s3cret-d","private-key":"s3cret-e"}`); strings.Contains(got, "s3cret") {
		t.Errorf("a hyphenated or compound credential key survived: %s", got)
	}
	// Any key that holds token or authorization is a credential, whatever its other words.
	for _, in := range []string{
		`{"authorization_header":"Bearer s3cret-a"}`, `{"authorizationHeader":"s3cret-a"}`, `{"authorization_code":"s3cret-a"}`,
		`{"tokens":{"access":"s3cret-a","refresh":"s3cret-b"}}`, `{"token_value":"s3cret-a"}`, `{"tokenValue":"s3cret-a"}`,
		`{"id_token_hint":"s3cret-a"}`, `{"token_string":"s3cret-a"}`, `tokens=s3cret-a&x=1`,
	} {
		if got := String(in); strings.Contains(got, "s3cret") {
			t.Errorf("secret survived: %q -> %q", in, got)
		}
	}
	// Names that count or locate something are not credentials.
	if got := String(`{"input_tokens":3,"total_tokens":9,"tokens_remaining":1,"tokenization":"x","authorization_url":"https://x"}`); strings.Count(got, "[REDACTED]") != 0 {
		t.Errorf("a count or a URL was masked: %s", got)
	}
}

func TestURL(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"https://api.plivo.com/v1/Account/MA1/Number/", "https://api.plivo.com/v1/Account/MA1/Number/"},
		{"https://h/p?limit=5&token=abc&auth_token=def", "https://h/p?limit=5&token=[REDACTED]&auth_token=[REDACTED]"},
		{"https://h/p?api_key=k1#frag", "https://h/p?api_key=[REDACTED]#frag"},
		{"https://user:hunter2@h/p?x=1", "https://user:[REDACTED]@h/p?x=1"},
		{"https://user@h/p", "https://user@h/p"},
		{"not a url", "not a url"},
	} {
		if got := URL(tc.in); got != tc.want {
			t.Errorf("URL(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
