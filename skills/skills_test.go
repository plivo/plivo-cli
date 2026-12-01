package skills

import (
	"strings"
	"testing"
)

// A broken //go:embed can yield an empty string rather than a build failure, so
// assert each skill's content is actually there, opens with the YAML frontmatter
// that names it, and that the name matches its folder (the name an agent matches
// the skill by is also the folder `plivo skill install` writes).
func TestSkillsEmbedded(t *testing.T) {
	for dir, md := range map[string]string{
		"plivo-cx-agents":       CXAgents,
		"plivo-cli":             CLI,
		"plivo-audio-streaming": AudioStreaming,
		"plivo-sip-trunking":    SIPTrunking,
		"plivo-tts":             TTS,
		"plivo-voice-xml":       VoiceXML,
		"plivo-call-forwarding": CallForwarding,
	} {
		if md == "" {
			t.Errorf("%s: the embedded skill is empty; //go:embed likely failed silently", dir)
			continue
		}
		if want := "---\nname: " + dir + "\n"; !strings.HasPrefix(md, want) {
			t.Errorf("%s: skill must open with %q, got %.40q", dir, want, md)
		}
	}
}

// The CX agents skill leans on a few parts an agent depends on: the discovery
// endpoint the whole skill is built around, where source handles come from, the
// preflight check, and the resource key.
func TestCXAgentsSkillKeepsItsKeyParts(t *testing.T) {
	if len(CXAgents) < 2000 {
		t.Fatalf("the CX agents skill is empty or truncated: %d bytes", len(CXAgents))
	}
	for _, must := range []string{
		"/AgentFlowNode/", // the discovery endpoint the skill is built around
		"output_states",   // where source handles come from
		"Preflight check", // the validator section
		"agent_uuid",      // the resource key
		"new UUID v4",     // the caller sets every node id
	} {
		if !strings.Contains(CXAgents, must) {
			t.Errorf("the CX agents skill is missing %q", must)
		}
	}
}
