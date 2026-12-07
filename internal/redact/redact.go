// Package redact removes credentials from request and response bodies before
// they are shown to a human or written to a log.
//
// SA-05: --log-level debug and --dry-run printed the request body verbatim,
// so `plivo voice endpoints create --password ...` put the SIP password into
// the terminal, and from there into terminal recordings, CI logs, support
// attachments and agent transcripts. A single shared redactor is used by every
// path that prints a body, so a new printer cannot reintroduce the leak by
// forgetting to redact.
package redact

import (
	"bytes"
	"encoding/json"
	"io"
	"net/url"
	"regexp"
	"strings"

	"github.com/plivo/plivo-cli/internal/output"
)

// Placeholder replaces a redacted value.
const Placeholder = "[REDACTED]"

// sensitiveKey reports whether a JSON/form field name names a credential.
// Substring matching on a lowercased key, so password / Password /
// sip_password / new_password are all covered without enumerating them.
func sensitiveKey(k string) bool {
	// Decode first: a urlencoded body can spell the key as pass%77ord, which
	// would otherwise slip past a literal match. Undecodable keys fall back to
	// the raw text rather than being skipped.
	if dec, err := url.QueryUnescape(k); err == nil {
		k = dec
	}
	k = strings.ReplaceAll(strings.ToLower(strings.TrimSpace(k)), "-", "_") // X-Auth-Token
	// The ID of a credential is not the credential: it is how an application
	// names the one it uses, and a preview that hides it cannot be checked.
	if k == "credential_uuid" || k == "credential_id" {
		return false
	}
	for _, needle := range []string{
		"password", "passwd", "pwd",
		"auth_token", "authtoken",
		"secret", "api_key", "apikey",
		"credential", "private_key", "privatekey",
		"access_token", "accesstoken", "refresh_token",
		"sip_pass",
	} {
		if strings.Contains(k, needle) {
			return true
		}
	}
	// token and authorization match anywhere in a key (tokens, token_value,
	// authorization_header), less the names that count or locate something.
	if strings.HasSuffix(k, "_tokens") || strings.HasPrefix(k, "token_count") || strings.HasPrefix(k, "tokens_") ||
		strings.HasPrefix(k, "tokenization") || k == "authorization_url" {
		return false
	}
	// auth and pass are too short to match inside a name: auth_id is an ID.
	return k == "auth" || k == "pass" || strings.Contains(k, "token") || strings.Contains(k, "authorization")
}

// walk redacts sensitive values in place, at any depth.
func walk(v any) any {
	switch t := v.(type) {
	case map[string]any:
		for k, val := range t {
			if sensitiveKey(k) {
				t[k] = Placeholder
				continue
			}
			t[k] = walk(val)
		}
		return t
	case []any:
		for i, val := range t {
			t[i] = walk(val)
		}
		return t
	default:
		return v
	}
}

// formValue matches key=value pairs in a urlencoded body.
var formValue = regexp.MustCompile(`([A-Za-z0-9_%\-.]+)=([^&\s]*)`)

// Body returns body with credential values replaced.
//
// JSON is redacted structurally at any nesting depth, with numbers kept as
// written. A body that starts like JSON but does not parse is hidden whole:
// without a structure there is no telling a password from the text around it
// (an unescaped quote in a password breaks the JSON and leaves it in the clear).
// Anything else is treated as a urlencoded form, and a body that is neither is
// returned unchanged rather than guessed at, since mangling it would make
// debugging worse without making it safer.
func Body(body []byte) []byte {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 {
		return body
	}
	var parsed any
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.UseNumber()
	if err := dec.Decode(&parsed); err == nil && !dec.More() {
		out, err := output.Marshal(walk(parsed))
		if err == nil {
			return out
		}
		return body
	}
	if trimmed[0] == '{' || trimmed[0] == '[' {
		return []byte(Placeholder + " (not valid JSON, so not shown)")
	}
	if !bytes.Contains(body, []byte("=")) {
		return body
	}
	return maskForm(body)
}

// maskForm replaces the value of every credential-named key=value pair.
func maskForm(form []byte) []byte {
	return formValue.ReplaceAllFunc(form, func(m []byte) []byte {
		i := bytes.IndexByte(m, '=')
		if i < 0 || !sensitiveKey(string(m[:i])) {
			return m
		}
		return append(m[:i+1:i+1], []byte(Placeholder)...)
	})
}

// userinfoPassword matches the password of a URL's user:password@host.
var userinfoPassword = regexp.MustCompile(`(://[^/?#@:]*:)[^/?#@]*@`)

// URL returns rawURL with the value of every credential-named query parameter
// replaced, and the password of its user:password@ part. A URL is printed by
// --dry-run, --explain and debug output and by error messages, which end up in
// tickets, CI logs and transcripts like a body does.
func URL(rawURL string) string {
	base, query, hasQuery := strings.Cut(rawURL, "?")
	base = userinfoPassword.ReplaceAllString(base, "${1}"+Placeholder+"@")
	if !hasQuery {
		return base
	}
	fragment := ""
	if i := strings.IndexByte(query, '#'); i >= 0 {
		query, fragment = query[:i], query[i:]
	}
	return base + "?" + string(maskForm([]byte(query))) + fragment
}

// String is Body for callers holding a string.
func String(s string) string { return string(Body([]byte(s))) }

// Secrets returns a JSON response body with the value of every field named
// *password or *auth_token replaced by Placeholder, and the rest, key order
// included, byte for byte as it was. Subaccount reads carry auth_token and
// new_auth_token, and endpoint reads a password hash.
//
// Narrower than Body on purpose: responses name IDs after credentials
// (credential_uuid). A null or empty value hides nothing and is left alone;
// any other, an object or a number too, is replaced whole. A body that is not
// JSON comes back unchanged.
func Secrets(body []byte) []byte {
	dec := json.NewDecoder(bytes.NewReader(body))
	var out []byte
	done := 0 // body[:done] is in out already
	// One frame per open object or array; keyNext while an object waits for a key.
	type frame struct{ object, keyNext bool }
	var stack []frame
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return body
		}
		top := len(stack) - 1
		switch t := tok.(type) {
		case json.Delim:
			if t == '{' || t == '[' {
				stack = append(stack, frame{object: t == '{', keyNext: t == '{'})
				continue
			}
			stack, top = stack[:top], top-1
		case string:
			if top >= 0 && stack[top].keyNext {
				stack[top].keyNext = false
				if !secretField(t) {
					continue // the next token is this key's value
				}
				var v json.RawMessage
				if dec.Decode(&v) != nil {
					return body
				}
				if s := string(v); s != "null" && s != `""` && s != `"`+Placeholder+`"` {
					end := int(dec.InputOffset())
					out = append(append(out, body[done:end-len(v)]...), `"`+Placeholder+`"`...)
					done = end
				}
			}
		}
		// A value ended, so an object waits for its next key.
		if top >= 0 && stack[top].object {
			stack[top].keyNext = true
		}
	}
	if out == nil {
		return body
	}
	return append(out, body[done:]...)
}

// secretField reports whether a response field holds a credential.
func secretField(k string) bool {
	k = strings.ToLower(k)
	return strings.HasSuffix(k, "password") || strings.HasSuffix(k, "auth_token")
}
