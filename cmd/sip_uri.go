package cmd

import (
	"errors"
	"fmt"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"unicode"

	"github.com/plivo/plivo-cli/internal/clierr"
)

// sipURI is a --uri value taken apart. The API receives the user's own string,
// trimmed, with only a sip: or sips: scheme rewritten (hostFirstURI): nothing
// is rebuilt from these parts.
type sipURI struct {
	Scheme    string // "sip", "sips", or "" when none was given
	User      string // the part before @, "" when there is none
	Host      string // hostname, IPv4 address, or IPv6 address without brackets
	Port      int    // 0 when none was given: the platform picks the default
	Transport string // udp, tcp or tls, lower-cased; "" when none was given
}

// sipTransports are the transports Plivo's integration guides offer an
// origination URI: UDP, TCP or TLS.
var sipTransports = []string{"udp", "tcp", "tls"}

const sipURIHint = "Accepted: host, host:port, host;transport=udp|tcp|tls, sip:host or sips:host. " +
	"The host is a name or an IPv4 address."

// badURI refuses --uri as BAD_FLAG, with the accepted shapes as the hint.
func badURI(reason string) *clierr.Error {
	e := clierr.BadFlag("uri", reason)
	e.Hint = sipURIHint
	return e
}

// parseURIFlag parses a --uri value and reports any problem as BAD_FLAG, before
// a request is spent on a URI that would never answer a call.
func parseURIFlag(v string) (sipURI, error) {
	u, err := parseSIPURI(v)
	if err != nil {
		return sipURI{}, badURI(err.Error())
	}
	return u, nil
}

// checkOriginationURI is parseURIFlag for a URI the API stores: it also refuses
// a user part (user@host), which the API refuses too, an IPv6 host, which the
// API answers "IP from Private IP range is not allowed", and an IPv4 host
// Plivo can never reach (unreachableKind). sip test keeps all of these, as it
// only probes from this machine.
func checkOriginationURI(v string) (sipURI, error) {
	u, err := parseURIFlag(v)
	if err != nil {
		return sipURI{}, err
	}
	if u.User != "" {
		return sipURI{}, badURI("has a user part before @, which Plivo refuses on an origination URI: give the host alone")
	}
	if strings.Contains(u.Host, ":") {
		return sipURI{}, badURI("has an IPv6 host, which Plivo does not accept: use a hostname or an IPv4 address")
	}
	if a, perr := netip.ParseAddr(u.Host); perr == nil {
		if kind := unreachableKind(netip.PrefixFrom(a, 32)); kind != "" {
			return sipURI{}, badURI(fmt.Sprintf("has %s address as its host (%s), which Plivo can never reach: "+
				"use a public hostname or IPv4 address", kind, u.Host))
		}
	}
	return u, nil
}

// originationURI is checkOriginationURI for a URI that is sent, and returns it
// as sent: host first (hostFirstURI), named on stderr when that rewrote it.
func originationURI(v string) (string, error) {
	u, err := checkOriginationURI(v)
	if err != nil {
		return "", err
	}
	s := normalizeSIPURI(v)
	out, err := hostFirstURI(s, 5061)
	if err == nil && out != s && !quietFlag {
		fmt.Fprintf(os.Stderr, "--uri is rewritten to %s: the API refuses the %s: scheme.\n", out, u.Scheme)
	}
	return out, err
}

// hostFirstURI returns a URI in the host-first form the API stores: it answers
// a sip: or sips: URI "URI could not be created". The scheme goes; the rest
// stays. sips: means TLS, so it becomes
// ;transport=tls, on tlsPort unless the URI gives a port (0 adds none).
func hostFirstURI(s string, tlsPort int) (string, error) {
	s = normalizeSIPURI(s)
	u, err := parseURIFlag(s)
	if err != nil || u.Scheme == "" {
		return s, err
	}
	rest := s[len(u.Scheme)+1:]
	if u.Scheme == "sip" {
		return rest, nil
	}
	port, transport := 0, ""
	if u.Port == 0 {
		port = tlsPort
	}
	if u.Transport == "" {
		transport = "tls"
	}
	return fillSIPURI(rest, port, transport), nil
}

// parseSIPURI accepts the shapes Plivo's docs and the platforms' guides use:
// host, host:port, host;transport=tcp, sip:host;transport=tls, sips:host, and
// IPv4 or [IPv6] hosts. A user part (user@host) parses, for sip test's probe;
// originationURI refuses it. It names the part that is wrong rather than
// refusing the whole value.
func parseSIPURI(raw string) (sipURI, error) {
	s := normalizeSIPURI(raw)
	if s == "" {
		return sipURI{}, errors.New("is empty")
	}
	if strings.IndexFunc(s, unicode.IsSpace) >= 0 {
		return sipURI{}, errors.New("must not contain spaces")
	}
	if strings.Contains(s, "://") {
		return sipURI{}, errors.New("is not a SIP URI: write sip:host or sips:host, without //")
	}

	var u sipURI
	rest := s
	switch lower := strings.ToLower(s); {
	case strings.HasPrefix(lower, "sips:"):
		u.Scheme, rest = "sips", s[len("sips:"):]
	case strings.HasPrefix(lower, "sip:"):
		u.Scheme, rest = "sip", s[len("sip:"):]
	}
	if user, hostPart, ok := strings.Cut(rest, "@"); ok {
		if user == "" {
			return sipURI{}, errors.New("has an empty user part before @")
		}
		// user:password@ would be stored, printed back by every read and sent
		// by sip test to the probed host. The message never repeats it.
		if strings.Contains(user, ":") {
			return sipURI{}, errors.New("has a password in its user part (user:password@): leave it out; " +
				"uris create and update read one from --password-stdin")
		}
		u.User, rest = user, hostPart
	}

	hostPort, params, hasParams := strings.Cut(rest, ";")
	if err := u.setHostPort(hostPort); err != nil {
		return sipURI{}, err
	}
	if hasParams {
		if err := u.setParams(params); err != nil {
			return sipURI{}, err
		}
	}
	if u.Scheme == "sips" && u.Transport != "" && u.Transport != "tls" {
		return sipURI{}, fmt.Errorf("uses sips:, which means TLS, with transport=%s: drop one of them", u.Transport)
	}
	return u, nil
}

func (u *sipURI) setHostPort(hp string) error {
	var host, port string
	var hasPort bool
	switch {
	case strings.HasPrefix(hp, "["):
		inner, after, closed := strings.Cut(hp[1:], "]")
		if !closed {
			return errors.New("has an unclosed [ around the host")
		}
		if a, err := netip.ParseAddr(inner); err != nil || !a.Is6() || a.Zone() != "" {
			return fmt.Errorf("[%s] is not an IPv6 address", inner)
		}
		if after != "" && !strings.HasPrefix(after, ":") {
			return fmt.Errorf("has %q after the IPv6 address; only :port can follow it", after)
		}
		host, port, hasPort = inner, strings.TrimPrefix(after, ":"), after != ""
	case strings.Count(hp, ":") > 1:
		return errors.New("looks like an IPv6 address, which Plivo does not accept (sip test takes one in brackets: [2001:db8::1]:5060)")
	default:
		host, port, hasPort = strings.Cut(hp, ":")
		if host == "" {
			return errors.New("has no host")
		}
		if err := checkSIPHost(host); err != nil {
			return err
		}
	}
	if hasPort {
		n, err := strconv.Atoi(port)
		if err != nil || strings.Trim(port, "0123456789") != "" || n < 1 || n > 65535 {
			return fmt.Errorf("port %q is not a number from 1 to 65535", port)
		}
		u.Port = n
	}
	u.Host = host
	return nil
}

// checkSIPHost accepts an IPv4 address or a hostname as RFC 3261 defines one:
// dot-separated labels of letters, digits and hyphens, the last one starting
// with a letter. That last rule is what tells 203.0.113 (a broken address)
// apart from a name.
func checkSIPHost(host string) error {
	if a, err := netip.ParseAddr(host); err == nil && a.Is4() {
		return nil
	}
	if strings.Trim(host, "0123456789.") == "" {
		return fmt.Errorf("host %q is not a valid IPv4 address", host)
	}
	for _, r := range host {
		if !isASCIILetter(r) && !(r >= '0' && r <= '9') && r != '-' && r != '.' {
			return fmt.Errorf("host %q contains %q, which a hostname cannot", host, r)
		}
	}
	name := strings.TrimSuffix(host, ".")
	labels := strings.Split(name, ".")
	for _, l := range labels {
		if l == "" || len(l) > 63 || strings.HasPrefix(l, "-") || strings.HasSuffix(l, "-") {
			return fmt.Errorf("host %q is not a valid hostname", host)
		}
	}
	if len(name) > 253 || !isASCIILetter(rune(labels[len(labels)-1][0])) {
		return fmt.Errorf("host %q is not a valid hostname", host)
	}
	return nil
}

func isASCIILetter(r rune) bool { return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') }

func (u *sipURI) setParams(params string) error {
	for _, p := range strings.Split(params, ";") {
		name, value, _ := strings.Cut(p, "=")
		if name == "" {
			return errors.New("has an empty ;parameter")
		}
		if !strings.EqualFold(name, "transport") {
			continue
		}
		if u.Transport != "" {
			return errors.New("gives transport more than once")
		}
		t := strings.ToLower(value)
		known := false
		for _, k := range sipTransports {
			known = known || t == k
		}
		if !known {
			return fmt.Errorf("transport %q is not one of %s", value, strings.Join(sipTransports, ", "))
		}
		u.Transport = t
	}
	return nil
}

// checkACLEntries checks every --ip value before a request is spent. Each is
// one IPv4 address or CIDR range. A comma-separated list is refused rather
// than split, so what is sent is exactly what was typed.
func checkACLEntries(entries []string) error {
	for _, e := range entries {
		if err := checkACLEntry(e); err != nil {
			bad := clierr.BadFlag("ip", err.Error())
			bad.Hint = "Pass one address or CIDR range per --ip, e.g. --ip <platform_ip> --ip <platform_cidr>."
			return bad
		}
	}
	return nil
}

func checkACLEntry(e string) error {
	if strings.Contains(e, ",") {
		return fmt.Errorf("%q holds more than one value: repeat --ip for each address", e)
	}
	a, err := netip.ParseAddr(e)
	p, noun := netip.PrefixFrom(a, 32), "address"
	if strings.Contains(e, "/") {
		if p, err = netip.ParsePrefix(e); err != nil {
			return fmt.Errorf("%q is not a CIDR range such as <platform_ip>/24", e)
		}
		a, noun = p.Addr(), "range"
	}
	if err != nil {
		return fmt.Errorf("%q is not an IPv4 address", e)
	}
	// The API refuses an IPv6 address ("Local IP Address - <it> is not
	// allowed"), so every IPv6 form is refused here, IPv4-mapped too.
	if a.Is6() {
		return fmt.Errorf("%q is IPv6, which Plivo does not accept: give IPv4 addresses and ranges", e)
	}
	if kind := unreachableKind(p); kind != "" {
		return fmt.Errorf("%q is %s %s, which Plivo never sees a call come from: give public IPv4 addresses", e, kind, noun)
	}
	return nil
}

// unreachableIPv4 are the IPv4 blocks Plivo can never reach or see an address
// in, each with its kind as a refusal names it. The documentation ranges
// (192.0.2.0/24, 198.51.100.0/24, 203.0.113.0/24) are left out: help and tests
// use them as examples.
var unreachableIPv4 = []struct {
	kind  string
	block netip.Prefix
}{
	{"an unspecified", netip.MustParsePrefix("0.0.0.0/32")},
	{"a reserved", netip.MustParsePrefix("0.0.0.0/8")},
	{"a private", netip.MustParsePrefix("10.0.0.0/8")},
	{"a carrier-grade NAT", netip.MustParsePrefix("100.64.0.0/10")},
	{"a loopback", netip.MustParsePrefix("127.0.0.0/8")},
	{"a link-local", netip.MustParsePrefix("169.254.0.0/16")},
	{"a private", netip.MustParsePrefix("172.16.0.0/12")},
	{"a private", netip.MustParsePrefix("192.168.0.0/16")},
	{"a benchmarking", netip.MustParsePrefix("198.18.0.0/15")},
	{"a multicast", netip.MustParsePrefix("224.0.0.0/4")},
	{"a reserved", netip.MustParsePrefix("240.0.0.0/4")}, // 255.255.255.255 too
}

// unreachableKind names the kind of block p lies in, judged by its network
// address, or returns "" when it lies in none. A range wider than the block
// its network address is in, 0.0.0.0/0 say, holds public addresses too, so
// it passes: an open range is warned about, not refused (riskyCIDR).
func unreachableKind(p netip.Prefix) string {
	for _, u := range unreachableIPv4 {
		if p.Bits() >= u.block.Bits() && u.block.Contains(p.Masked().Addr()) {
			return u.kind
		}
	}
	return ""
}
