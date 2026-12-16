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
	"github.com/spf13/pflag"
)

var callCmd = &cobra.Command{
	Use:     "calls",
	Aliases: []string{"call"},
	Short:   "Make and inspect voice calls",
	Args:    cobra.NoArgs,
	RunE:    groupRunE,
}

var (
	callListLimit     int
	callListOffset    int
	callListFrom      string
	callListTo        string
	callListDirection string
	callListRange     listTimeRange
	callListLive      bool
)

var callListCmd = &cobra.Command{
	Use:   "list",
	Short: "List calls",
	Long: `List voice calls, newest first. Without --since, Plivo returns the last 7 days.

--since and --until (or --from-date and --to-date) filter on when a call ended,
in UTC, and a bare --until date includes that day. --until needs --since. Plivo
searches only the last 90 days, at most 31 days per request; a range past
either is refused before any request, and the error says what to run instead.

--live lists the calls in progress instead, which have no record until they
end. Plivo returns their UUIDs alone, with no filter or page, so --live takes
no other list flag; -o json has api_id and calls[], the UUIDs.
` + "`plivo voice calls get <call_uuid> --live`" + ` reads one.`,
	Example: `  plivo voice calls list --since 2026-10-01
  plivo voice calls list --from-date 2026-09-15 --to-date 2026-10-14 -o json
  plivo voice calls list --live`,
	Args: cobra.NoArgs,
	RunE: runCallList,
}

var callGetLive bool

var callGetCmd = &cobra.Command{
	Use:   "get <call_uuid>",
	Short: "Get a call by UUID",
	Args:  cobra.ExactArgs(1),
	RunE:  runCallGet,
}

var (
	callMakeFrom          string
	callMakeTo            string
	callMakeAnswerURL     string
	callMakeAnswerMethod  string
	callMakeHangupURL     string
	callMakeRingURL       string
	callMakeMachineDetect string
	callMakeMachineURL    string
	callMakeMachineMethod string
)

// callMachineMethods are the HTTP methods --machine-detection-method takes.
var callMachineMethods = []string{"GET", "POST"}

// callMakeMachineTuning are the integer machine-detection flags of calls make,
// each sent as its API field when given, within the range the Make a Call
// reference lists. usage takes that range as its two %d.
var callMakeMachineTuning = []struct {
	flag, field, usage string
	min, max           int
	val                int
}{
	{"machine-detection-time", "machine_detection_time", "time in ms to analyze the call for a machine (%d-%d; Plivo's default: 5000)", 2000, 10000, 0},
	{"machine-detection-maximum-speech-length", "machine_detection_maximum_speech_length", "longest speech in ms to analyze before deciding (%d-%d)", 1000, 6000, 0},
	{"machine-detection-initial-silence", "machine_detection_initial_silence", "silence in ms at the start of the answer before the call is classified (%d-%d)", 2000, 10000, 0},
	{"machine-detection-maximum-words", "machine_detection_maximum_words", "most words to listen for before deciding, a count not ms (%d-%d)", 2, 10, 0},
	{"machine-detection-initial-greeting", "machine_detection_initial_greeting", "longest initial greeting in ms to analyze (%d-%d)", 1000, 5000, 0},
	{"machine-detection-silence", "machine_detection_silence", "silence in ms after speech that ends the greeting (%d-%d)", 500, 5000, 0},
	{"machine-detection-answer-time", "machine_detection_answer_time", "total time in ms allotted to the analysis (%d-%d)", 100, 45000, 0},
}

// demoAnswerURL is Plivo's hello-world answer XML, the --answer-url default: a
// static file, so it is fetched with GET.
const demoAnswerURL = "https://s3.amazonaws.com/static.plivo.com/answer.xml"

var callMakeCmd = &cobra.Command{
	Use:   "make",
	Short: "Make an outbound call (requires --yes; spends money — use --dry-run to preview)",
	Args:  cobra.NoArgs,
	RunE:  runCallMake,
}

func init() {
	registerListFlags(callListCmd, &callListLimit, &callListOffset)
	callListCmd.Flags().StringVar(&callListFrom, "from", "", "filter by from_number")
	callListCmd.Flags().StringVar(&callListTo, "to", "", "filter by to_number")
	callListCmd.Flags().StringVar(&callListDirection, "direction", "", oneOf(directionValues))
	registerTimeRangeFlags(callListCmd, &callListRange, "calls ending", rangeLimits{retainDays: listRetainDays, spanDays: listSpanDays})
	callListCmd.Flags().BoolVar(&callListLive, "live", false, "list the UUIDs of the calls in progress, not call records (takes no other list flag)")
	callGetCmd.Flags().BoolVar(&callGetLive, "live", false, "get a call in progress, not its record (written once the call ends)")

	callMakeCmd.Flags().StringVar(&callMakeFrom, "from", "", "source number (E.164), must be on your account (required)")
	_ = callMakeCmd.MarkFlagRequired("from")
	callMakeCmd.Flags().StringVar(&callMakeTo, "to", "", "destination: an E.164 number or a sip: URI, or several joined with < (required)")
	_ = callMakeCmd.MarkFlagRequired("to")
	callMakeCmd.Flags().StringVar(&callMakeAnswerURL, "answer-url", demoAnswerURL,
		"URL returning PlivoXML to play on answer (default: Plivo's hello demo)")
	callMakeCmd.Flags().StringVar(&callMakeAnswerMethod, "answer-method", "", "GET|POST (default: GET for the hello demo, else Plivo's POST)")
	callMakeCmd.Flags().StringVar(&callMakeHangupURL, "hangup-url", "", "URL hit when call ends")
	callMakeCmd.Flags().StringVar(&callMakeRingURL, "ring-url", "", "URL hit when call starts ringing")
	callMakeCmd.Flags().StringVar(&callMakeMachineDetect, "machine-detection", "", "answering-machine detection: true|hangup (off when omitted)")
	callMakeCmd.Flags().StringVar(&callMakeMachineURL, "machine-detection-url", "", "webhook Plivo calls with the machine-detection result (used with --machine-detection)")
	callMakeCmd.Flags().StringVar(&callMakeMachineMethod, "machine-detection-method", "", "HTTP method for --machine-detection-url: "+oneOf(callMachineMethods)+" (used with --machine-detection; Plivo's default: POST)")
	for i := range callMakeMachineTuning {
		t := &callMakeMachineTuning[i]
		callMakeCmd.Flags().IntVar(&t.val, t.flag, 0, fmt.Sprintf(t.usage, t.min, t.max)+" (used with --machine-detection)")
	}
	registerExplainFlag(callMakeCmd)

	callTransferCmd.Flags().StringVar(&callTransferLegs, "legs", "aleg", "which leg(s) to act on: aleg|bleg|both")
	callTransferCmd.Flags().StringVar(&callTransferAlegURL, "aleg-url", "", "new URL for A-leg (caller side)")
	callTransferCmd.Flags().StringVar(&callTransferBlegURL, "bleg-url", "", "new URL for B-leg (callee side)")
	callTransferCmd.Flags().StringVar(&callTransferAlegMethod, "aleg-method", "POST", "GET|POST")
	callTransferCmd.Flags().StringVar(&callTransferBlegMethod, "bleg-method", "POST", "GET|POST")

	callPlayCmd.Flags().StringVar(&callPlayURLs, "urls", "", "comma-separated list of audio file URLs to play (required)")
	_ = callPlayCmd.MarkFlagRequired("urls")
	callPlayCmd.Flags().IntVar(&callPlayLength, "length", 0, "stop after N seconds (0 = full file)")
	callPlayCmd.Flags().StringVar(&callPlayLegs, "legs", "aleg", "aleg|bleg|both")
	callPlayCmd.Flags().BoolVar(&callPlayLoop, "loop", false, "loop the playback")
	callPlayCmd.Flags().BoolVar(&callPlayMix, "mix", true, "mix with the call audio (else replace)")

	callSpeakCmd.Flags().StringVar(&callSpeakText, "text", "", "text to speak via TTS (required)")
	_ = callSpeakCmd.MarkFlagRequired("text")
	callSpeakCmd.Flags().StringVar(&callSpeakVoice, "voice", "WOMAN", "voice: MAN|WOMAN")
	callSpeakCmd.Flags().StringVar(&callSpeakLang, "language", "en-US", "language code, e.g. en-US, en-GB, hi-IN")
	callSpeakCmd.Flags().StringVar(&callSpeakLegs, "legs", "aleg", "aleg|bleg|both")
	callSpeakCmd.Flags().BoolVar(&callSpeakMix, "mix", true, "mix with the call audio (else replace)")

	callDTMFCmd.Flags().StringVar(&callDTMFDigits, "digits", "", "DTMF digits to send, e.g. 1234# (required)")
	_ = callDTMFCmd.MarkFlagRequired("digits")
	callDTMFCmd.Flags().StringVar(&callDTMFLeg, "leg", "aleg", "aleg|bleg")

	callRecordCmd.Flags().IntVar(&callRecordTimeLimit, "time-limit", 60, "max recording length in seconds")
	callRecordCmd.Flags().StringVar(&callRecordFileFormat, "file-format", "mp3", "mp3|wav")
	callRecordCmd.Flags().StringVar(&callRecordCallbackURL, "callback-url", "", "URL hit when recording finishes")
	callRecordCmd.Flags().StringVar(&callRecordCallbackMethod, "callback-method", "POST", "GET|POST")
	callRecordCmd.Flags().StringVar(&callRecordChannelType, "record-channel-type", "", "mono|stereo (stereo puts each leg on its own channel)")
	callRecordCmd.Flags().StringVar(&callRecordTransType, "transcription-type", "", "transcription type: auto|hybrid|manual (results go to --transcription-url)")
	callRecordCmd.Flags().StringVar(&callRecordTransURL, "transcription-url", "", "URL the transcription is sent to")
	ignoredFlag(callRecordCmd, "both-legs", true, "the API always records both legs; --record-channel-type stereo puts each on its own channel")
	ignoredFlag(callRecordCmd, "transcribe", true, transcribeNote)

	callCmd.AddCommand(callListCmd, callGetCmd, callMakeCmd, callHangupCmd, callTransferCmd,
		callPlayCmd, callStopPlayCmd, callSpeakCmd, callStopSpeakCmd, callDTMFCmd,
		callRecordCmd, callStopRecordCmd)
	voiceCmd.AddCommand(callCmd)
}

var callHangupCmd = &cobra.Command{
	Use:   "hangup <call_uuid>",
	Short: "Hang up a live call (requires --yes)",
	Args:  cobra.ExactArgs(1),
	RunE:  runCallHangup,
}

var (
	callTransferLegs       string
	callTransferAlegURL    string
	callTransferBlegURL    string
	callTransferAlegMethod string
	callTransferBlegMethod string
)

var callTransferCmd = &cobra.Command{
	Use:   "transfer <call_uuid>",
	Short: "Transfer one or both legs of a live call to new PlivoXML URLs",
	Args:  cobra.ExactArgs(1),
	RunE:  runCallTransfer,
}

func runCallHangup(cmd *cobra.Command, args []string) error {
	uuidStr := args[0]
	if err := confirmDestructive("hangup call " + uuidStr); err != nil {
		return err
	}
	client, _, err := getClient()
	if err != nil {
		return err
	}
	apiErr, err := client.Do("DELETE", client.AccountURL("Call", uuidStr), nil, nil, nil)
	if err != nil {
		return err
	}
	if apiErr != nil {
		return apiErr
	}
	if dryRunFlag {
		return nil
	}
	return emitWrite(fmt.Sprintf("Hung up %s", uuidStr), map[string]any{"call_uuid": uuidStr, "hung_up": true})
}

func runCallTransfer(cmd *cobra.Command, args []string) error {
	uuidStr := args[0]
	if callTransferAlegURL == "" && callTransferBlegURL == "" {
		return clierr.BadInput("at least one of --aleg-url or --bleg-url required")
	}
	client, _, err := getClient()
	if err != nil {
		return err
	}
	body := map[string]any{"legs": callTransferLegs}
	if callTransferAlegURL != "" {
		body["aleg_url"] = callTransferAlegURL
		body["aleg_method"] = callTransferAlegMethod
	}
	if callTransferBlegURL != "" {
		body["bleg_url"] = callTransferBlegURL
		body["bleg_method"] = callTransferBlegMethod
	}
	var resp api.GenericResponse
	apiErr, err := client.Do("POST", client.AccountURL("Call", uuidStr), body, nil, &resp)
	if err != nil {
		return err
	}
	if apiErr != nil {
		return apiErr
	}
	if dryRunFlag {
		return nil
	}
	return emitResponse(fmt.Sprintf("Transferred %s: %s", uuidStr, resp.Message), resp.Raw())
}

var (
	callPlayURLs   string
	callPlayLength int
	callPlayLegs   string
	callPlayLoop   bool
	callPlayMix    bool
)

var callPlayCmd = &cobra.Command{
	Use:   "play <call_uuid>",
	Short: "Play audio file(s) into a live call",
	Args:  cobra.ExactArgs(1),
	RunE:  runCallPlay,
}

var callStopPlayCmd = &cobra.Command{
	Use:   "stop-play <call_uuid>",
	Short: "Stop any audio currently playing in a live call",
	Args:  cobra.ExactArgs(1),
	RunE:  runCallStopPlay,
}

var (
	callSpeakText  string
	callSpeakVoice string
	callSpeakLang  string
	callSpeakLegs  string
	callSpeakMix   bool
)

var callSpeakCmd = &cobra.Command{
	Use:   "speak <call_uuid>",
	Short: "Speak text into a live call via TTS",
	Args:  cobra.ExactArgs(1),
	RunE:  runCallSpeak,
}

var callStopSpeakCmd = &cobra.Command{
	Use:   "stop-speak <call_uuid>",
	Short: "Stop any TTS currently playing in a live call",
	Args:  cobra.ExactArgs(1),
	RunE:  runCallStopSpeak,
}

func runCallPlay(cmd *cobra.Command, args []string) error {
	uuidStr := args[0]
	client, _, err := getClient()
	if err != nil {
		return err
	}
	body := map[string]any{
		"urls": callPlayURLs,
		"legs": callPlayLegs,
		"loop": callPlayLoop,
		"mix":  callPlayMix,
	}
	if callPlayLength > 0 {
		body["length"] = callPlayLength
	}
	var resp api.GenericResponse
	apiErr, err := client.Do("POST", client.AccountURL("Call", uuidStr, "Play"), body, nil, &resp)
	if err != nil {
		return err
	}
	if apiErr != nil {
		return apiErr
	}
	if dryRunFlag {
		return nil
	}
	return emitResponse(fmt.Sprintf("Playing on %s: %s", uuidStr, resp.Message), resp.Raw())
}

func runCallStopPlay(cmd *cobra.Command, args []string) error {
	return runSubresourceDelete(cmd, args[0], "Play", "stopped audio")
}

func runCallSpeak(cmd *cobra.Command, args []string) error {
	uuidStr := args[0]
	client, _, err := getClient()
	if err != nil {
		return err
	}
	body := map[string]any{
		"text":     callSpeakText,
		"voice":    callSpeakVoice,
		"language": callSpeakLang,
		"legs":     callSpeakLegs,
		"mix":      callSpeakMix,
	}
	var resp api.GenericResponse
	apiErr, err := client.Do("POST", client.AccountURL("Call", uuidStr, "Speak"), body, nil, &resp)
	if err != nil {
		return err
	}
	if apiErr != nil {
		return apiErr
	}
	if dryRunFlag {
		return nil
	}
	return emitResponse(fmt.Sprintf("Speaking on %s: %s", uuidStr, resp.Message), resp.Raw())
}

func runCallStopSpeak(cmd *cobra.Command, args []string) error {
	return runSubresourceDelete(cmd, args[0], "Speak", "stopped TTS")
}

var (
	callDTMFDigits string
	callDTMFLeg    string
)

var callDTMFCmd = &cobra.Command{
	Use:   "dtmf <call_uuid>",
	Short: "Send DTMF tones into a live call",
	Args:  cobra.ExactArgs(1),
	RunE:  runCallDTMF,
}

var (
	callRecordTimeLimit      int
	callRecordFileFormat     string
	callRecordCallbackURL    string
	callRecordCallbackMethod string
	callRecordChannelType    string
	callRecordTransType      string
	callRecordTransURL       string
)

// transcribeNote is what --transcribe, which the Record APIs never read, says.
const transcribeNote = "the API never read it, so nothing was transcribed; use --transcription-type auto with --transcription-url"

var callRecordCmd = &cobra.Command{
	Use:   "record <call_uuid>",
	Short: "Start recording a live call",
	Args:  cobra.ExactArgs(1),
	RunE:  runCallRecord,
}

var callStopRecordCmd = &cobra.Command{
	Use:   "stop-record <call_uuid>",
	Short: "Stop the active recording on a live call",
	Args:  cobra.ExactArgs(1),
	RunE:  runCallStopRecord,
}

func runCallDTMF(cmd *cobra.Command, args []string) error {
	uuidStr := args[0]
	client, _, err := getClient()
	if err != nil {
		return err
	}
	body := map[string]any{
		"digits": callDTMFDigits,
		"leg":    callDTMFLeg,
	}
	var resp api.GenericResponse
	apiErr, err := client.Do("POST", client.AccountURL("Call", uuidStr, "DTMF"), body, nil, &resp)
	if err != nil {
		return err
	}
	if apiErr != nil {
		return apiErr
	}
	if dryRunFlag {
		return nil
	}
	return emitResponse(fmt.Sprintf("Sent DTMF on %s: %s", uuidStr, resp.Message), resp.Raw())
}

func runCallRecord(cmd *cobra.Command, args []string) error {
	uuidStr := args[0]
	client, _, err := getClient()
	if err != nil {
		return err
	}
	body := map[string]any{
		"time_limit":  callRecordTimeLimit,
		"file_format": callRecordFileFormat,
	}
	putSet(body, map[string]string{"record_channel_type": callRecordChannelType,
		"transcription_type": callRecordTransType, "transcription_url": callRecordTransURL})
	if callRecordCallbackURL != "" {
		body["callback_url"] = callRecordCallbackURL
		body["callback_method"] = callRecordCallbackMethod
	}
	var resp struct {
		api.RawBody
		APIID       string `json:"api_id"`
		Message     string `json:"message"`
		RecordingID string `json:"recording_id"`
		URL         string `json:"url"`
	}
	apiErr, err := client.Do("POST", client.AccountURL("Call", uuidStr, "Record"), body, nil, &resp)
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
		return output.JSONRaw(os.Stdout, resp.Raw())
	}
	return output.KV(os.Stdout, [][2]string{
		{"recording_id", resp.RecordingID},
		{"url", resp.URL},
		{"message", resp.Message},
	})
}

// putSet adds to body each of fields that is set.
func putSet(body map[string]any, fields map[string]string) {
	for key, v := range fields {
		if v != "" {
			body[key] = v
		}
	}
}

func runCallStopRecord(cmd *cobra.Command, args []string) error {
	return runSubresourceDelete(cmd, args[0], "Record", "stopped recording")
}

// runSubresourceDelete is a tiny helper for the symmetrical stop-* commands
// (stop-play, stop-speak, stop-record) — they all DELETE the matching subresource.
func runSubresourceDelete(cmd *cobra.Command, uuidStr, sub, doneLabel string) error {
	client, _, err := getClient()
	if err != nil {
		return err
	}
	apiErr, err := client.Do("DELETE", client.AccountURL("Call", uuidStr, sub), nil, nil, nil)
	if err != nil {
		return err
	}
	if apiErr != nil {
		return apiErr
	}
	if dryRunFlag {
		return nil
	}
	return emitWrite(fmt.Sprintf("%s on %s", doneLabel, uuidStr),
		map[string]any{"call_uuid": uuidStr, "resource": sub, "stopped": true})
}

func runCallMake(cmd *cobra.Command, args []string) error {
	if err := validateCallParties(callMakeFrom, callMakeTo); err != nil {
		return err
	}
	if err := validateEnum("machine-detection", &callMakeMachineDetect, "true", "hangup"); err != nil {
		return err
	}
	machine, err := callMakeMachineFields(cmd)
	if err != nil {
		return err
	}
	client, _, err := getClient()
	if err != nil {
		return err
	}

	body := map[string]any{
		"from":       callMakeFrom,
		"to":         callMakeTo,
		"answer_url": callMakeAnswerURL,
	}
	// GET is for the demo's static XML. Any other URL gets Plivo's default,
	// POST, unless --answer-method is given.
	method := callMakeAnswerMethod
	if method == "" && callMakeAnswerURL == demoAnswerURL {
		method = "GET"
	}
	if method != "" {
		body["answer_method"] = method
	}
	if callMakeHangupURL != "" {
		body["hangup_url"] = callMakeHangupURL
	}
	if callMakeRingURL != "" {
		body["ring_url"] = callMakeRingURL
	}
	if callMakeMachineDetect != "" {
		body["machine_detection"] = callMakeMachineDetect
	}
	maps.Copy(body, machine)

	proceed, dryRun, gerr := guardSpend(fmt.Sprintf("make outbound call from %s to %s", callMakeFrom, callMakeTo))
	if !proceed {
		return gerr
	}
	applyDryRun(client, dryRun)

	if explainFlag {
		fmt.Fprintf(os.Stderr, "Will POST %s (from=%s to=%s answer_url=%s)\n",
			client.AccountURL("Call"), callMakeFrom, callMakeTo, callMakeAnswerURL)
	}

	var resp struct {
		api.RawBody
		APIID       string `json:"api_id"`
		Message     string `json:"message"`
		RequestUUID string `json:"request_uuid"`
	}
	apiErr, err := client.Do("POST", client.AccountURL("Call"), body, nil, &resp)
	if err != nil {
		return err
	}
	if apiErr != nil {
		return apiErr
	}
	if dryRun {
		return nil
	}
	if effectiveFormat() == output.FormatJSON {
		return output.JSONRaw(os.Stdout, resp.Raw())
	}
	return output.KV(os.Stdout, [][2]string{
		{"request_uuid", resp.RequestUUID},
		{"message", resp.Message},
	})
}

// callMakeMachineFields returns the machine-detection fields beyond
// machine_detection that were given. The URL is sent as is, with or without
// --machine-detection; the method is case-insensitive, and a method or number
// the API does not take is refused before any request.
func callMakeMachineFields(cmd *cobra.Command) (map[string]any, error) {
	callMakeMachineMethod = strings.ToUpper(strings.TrimSpace(callMakeMachineMethod))
	if err := validateEnum("machine-detection-method", &callMakeMachineMethod, callMachineMethods...); err != nil {
		return nil, err
	}
	fields := map[string]any{}
	if callMakeMachineURL != "" {
		fields["machine_detection_url"] = callMakeMachineURL
	}
	if callMakeMachineMethod != "" {
		fields["machine_detection_method"] = callMakeMachineMethod
	}
	for _, t := range callMakeMachineTuning {
		if !cmd.Flags().Changed(t.flag) {
			continue
		}
		if t.val < t.min || t.val > t.max {
			return nil, clierr.BadFlag(t.flag, fmt.Sprintf("must be between %d and %d, got %d", t.min, t.max, t.val))
		}
		fields[t.field] = t.val
	}
	return fields, nil
}

// validateCallParties refuses what the call API cannot dial, before anything is
// sent: from is an E.164 number, to one or more joined by <, each an E.164
// number or a sip: URI.
func validateCallParties(from, to string) error {
	if !isE164Digits(strings.TrimPrefix(from, "+")) {
		return clierr.BadFlag("from", fmt.Sprintf("%q is not an E.164 number", from))
	}
	for _, part := range strings.Split(to, "<") {
		sip := len(part) > len("sip:") && strings.EqualFold(part[:len("sip:")], "sip:")
		if !sip && !isE164Digits(strings.TrimPrefix(part, "+")) {
			return clierr.BadFlag("to", fmt.Sprintf("%q is not an E.164 number or a sip: URI", part))
		}
	}
	return nil
}

func runCallList(cmd *cobra.Command, args []string) error {
	if callListLive {
		return runCallListLive(cmd)
	}
	if err := validateEnum("direction", &callListDirection, directionValues...); err != nil {
		return err
	}
	since, until, err := callListRange.bounds(cmd)
	if err != nil {
		return err
	}
	client, _, err := getClient()
	if err != nil {
		return err
	}
	q := url.Values{}
	q.Set("limit", strconv.Itoa(callListLimit))
	q.Set("offset", strconv.Itoa(callListOffset))
	if callListFrom != "" {
		q.Set("from_number", callListFrom)
	}
	if callListTo != "" {
		q.Set("to_number", callListTo)
	}
	if callListDirection != "" {
		q.Set("call_direction", callListDirection)
	}
	setTimeRange(q, "end_time", since, until)

	var resp api.CallList
	if err := fetchList(client, client.AccountURL("Call"), q, "objects", &resp); err != nil {
		return err
	}
	if dryRunFlag {
		return nil
	}
	if effectiveFormat() == output.FormatJSON {
		return listJSON(os.Stdout, resp.Raw(), "objects")
	}
	rows := [][]string{{"UUID", "FROM", "TO", "DIR", "DUR", "TIME", "AMOUNT"}}
	for _, c := range resp.Objects {
		rows = append(rows, []string{c.CallUUID, c.From, c.To, c.Direction, strconv.Itoa(c.BillDuration), c.InitTime, c.TotalAmount})
	}
	return output.Table(os.Stdout, rows)
}

// runCallListLive lists the calls in progress: the Call API with status=live,
// which takes no filter or page and answers with UUIDs alone. A list flag
// given with it is refused, not left unsent.
func runCallListLive(cmd *cobra.Command) error {
	var given []string
	cmd.LocalFlags().VisitAll(func(f *pflag.Flag) {
		if f.Changed && f.Name != "live" {
			given = append(given, "--"+f.Name)
		}
	})
	if len(given) > 0 {
		e := clierr.BadFlag("live", "can't be combined with "+strings.Join(given, ", "))
		e.Hint = "Plivo lists the calls in progress without filters or pages. Drop --live to filter the call records."
		return e
	}
	client, _, err := getClient()
	if err != nil {
		return err
	}
	var resp api.LiveCallList
	apiErr, err := client.Do("GET", client.AccountURL("Call"), nil, url.Values{"status": {"live"}}, &resp)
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
		return listJSON(os.Stdout, resp.Raw(), "calls")
	}
	rows := [][]string{{"UUID"}}
	for _, uuid := range resp.Calls {
		rows = append(rows, []string{uuid})
	}
	return output.Table(os.Stdout, rows)
}

func runCallGet(cmd *cobra.Command, args []string) error {
	uuid := args[0]
	client, _, err := getClient()
	if err != nil {
		return err
	}
	if callGetLive {
		return runCallGetLive(client, uuid)
	}
	var c api.Call
	apiErr, err := client.Do("GET", client.AccountURL("Call", uuid), nil, nil, &c)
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
		return output.JSONRaw(os.Stdout, c.Raw())
	}
	return output.KV(os.Stdout, [][2]string{
		{"uuid", c.CallUUID},
		{"from", c.From},
		{"to", c.To},
		{"direction", c.Direction},
		{"bill_duration", strconv.Itoa(c.BillDuration)},
		{"call_duration", strconv.Itoa(c.CallDuration)},
		{"answer_time", c.AnswerTime},
		{"end_time", c.EndTime},
		{"init_time", c.InitTime},
		{"hangup_cause", c.HangupCause},
		{"hangup_source", c.HangupSource},
		{"total_amount", c.TotalAmount},
	})
}

// runCallGetLive reads a call in progress: the same URL with status=live,
// answered in another shape (from and to, not from_number and to_number).
func runCallGetLive(client *api.Client, uuid string) error {
	var c api.LiveCall
	apiErr, err := client.Do("GET", client.AccountURL("Call", uuid), nil, url.Values{"status": {"live"}}, &c)
	if err != nil {
		return err
	}
	if apiErr != nil {
		if apiErr.Code == clierr.CodeResourceNotFound {
			apiErr.Hint = "No call in progress has this UUID. If the call has ended, drop --live to get its record."
		}
		return apiErr
	}
	if dryRunFlag {
		return nil
	}
	if effectiveFormat() == output.FormatJSON {
		return output.JSONRaw(os.Stdout, c.Raw())
	}
	return output.KV(os.Stdout, [][2]string{
		{"uuid", c.CallUUID},
		{"status", c.CallStatus},
		{"from", c.From},
		{"to", c.To},
		{"direction", c.Direction},
		{"caller_name", c.CallerName},
		{"session_start", c.SessionStart},
	})
}
