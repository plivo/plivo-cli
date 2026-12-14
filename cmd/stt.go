package cmd

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/plivo/plivo-cli/internal/api"
	"github.com/plivo/plivo-cli/internal/clierr"
	"github.com/plivo/plivo-cli/internal/output"
	"github.com/spf13/cobra"
)

const (
	sttMaxFileBytes = 8 << 20 // the most one CLI request carries; the API itself takes 10 MB
	sttMinTimeout   = 2 * time.Minute
)

var sttEncodings = []string{"linear16", "mulaw", "alaw"}

var sttCmd = &cobra.Command{
	Use:   "stt",
	Short: "Speech-to-text: transcribe an audio file, list models",
	Args:  cobra.NoArgs,
	RunE:  groupRunE,
}

var sttTranscribeCmd = &cobra.Command{
	Use:   "transcribe",
	Short: "Turn an audio file into text (billed per second of audio)",
	Long: `Turn a recording into text. It is billed per second of audio, so it needs --yes;
--dry-run prints the request and sends nothing. --file is WAV, MP3 or raw
samples, up to 8 MiB (- reads stdin); raw samples need --encoding and
--sample-rate. Without --timeout, transcribe waits up to two minutes.

--language is never detected: without it the audio is read as Hindi. For speech
that mixes languages, use --language multi and name up to four in --languages.
plivo stt models lists the codes. A stereo file gets one transcript per channel.`,
	Example: `  plivo stt transcribe --file call.wav --language en --yes
  plivo stt transcribe --file call.mp3 --language multi --languages hi,en --keyterm "Plivo,Mayna" --yes
  plivo stt transcribe --file call.ulaw --encoding mulaw --sample-rate 8000 --language hi --yes`,
	Args: cobra.NoArgs,
	RunE: runSTTTranscribe,
}

var sttModelsCmd = &cobra.Command{
	Use:   "models",
	Short: "List the speech-to-text models and their languages",
	Args:  cobra.NoArgs,
	RunE:  runSTTModels,
}

var (
	sttFile       string
	sttLanguage   string
	sttLanguages  string
	sttKeyterm    string
	sttEncoding   string
	sttSampleRate int
	sttChannels   int
	sttUtterances bool
)

func init() {
	f := sttTranscribeCmd.Flags()
	f.StringVar(&sttFile, "file", "", "audio file to transcribe (- for stdin) (required)")
	f.StringVar(&sttLanguage, "language", "", "language code of the audio, or multi (default hi)")
	f.StringVar(&sttLanguages, "languages", "", "with --language multi: up to 4 language codes, comma-separated")
	f.StringVar(&sttKeyterm, "keyterm", "", "names and words to expect, comma-separated, up to 100 words")
	f.StringVar(&sttEncoding, "encoding", "", "encoding of raw audio: "+strings.Join(sttEncodings, ", "))
	f.IntVar(&sttSampleRate, "sample-rate", 0, "sample rate of raw audio in Hz")
	f.IntVar(&sttChannels, "channels", 1, "number of channels in raw audio, 1 to 8")
	f.BoolVar(&sttUtterances, "utterances", false, "add the timed pieces of speech to the JSON output")
	_ = sttTranscribeCmd.MarkFlagRequired("file")

	sttCmd.AddCommand(sttTranscribeCmd, sttModelsCmd)
	rootCmd.AddCommand(sttCmd)
}

func runSTTTranscribe(cmd *cobra.Command, args []string) error {
	audio, err := sttReadAudio()
	if err != nil {
		return err
	}
	query, err := sttQuery(cmd, audio.ContentType)
	if err != nil {
		return err
	}
	client, _, err := getClient()
	if err != nil {
		return err
	}
	if !cmd.Flags().Changed("timeout") {
		// The default would cut off a long file after it was billed.
		client.HTTP.Timeout = max(timeoutFlag, sttMinTimeout)
	}
	proceed, dryRun, gerr := guardSpend("transcribe " + sttFile)
	if !proceed {
		return gerr
	}
	applyDryRun(client, dryRun)

	var t api.STTTranscript
	apiErr, err := client.Do("POST", client.AccountURL("STT"), audio, query, &t)
	if err != nil {
		return err
	}
	if apiErr != nil {
		// A 5xx or 408 can come back after Plivo did the work and billed it. "At
		// capacity" is a refusal: nothing was transcribed or billed.
		if (apiErr.StatusCode >= 500 || apiErr.StatusCode == http.StatusRequestTimeout) && !strings.Contains(apiErr.Message, "at capacity") {
			apiErr.Retryable = false
			apiErr.Hint = "The request may have been billed, and sending it again may bill it again."
		}
		return apiErr
	}
	if client.DryRun {
		return nil
	}
	if len(t.Channels) == 0 {
		e := clierr.Upstream("Plivo returned no transcript")
		e.Retryable, e.Hint = false, "The request was sent and may have been billed."
		return e
	}
	if effectiveFormat() == output.FormatJSON {
		return output.JSONRaw(os.Stdout, t.Raw())
	}
	for i, c := range t.Channels {
		if len(t.Channels) > 1 {
			fmt.Printf("Channel %d: ", i)
		}
		fmt.Println(output.SafeText(c.Transcript))
	}
	return nil
}

// sttReadAudio reads --file and names its content type: audio/wav, audio/mpeg,
// or application/octet-stream for raw samples.
func sttReadAudio() (api.BinaryBody, error) {
	var audio api.BinaryBody
	in := os.Stdin
	if sttFile != "-" {
		f, err := os.Open(sttFile)
		if err != nil {
			return audio, clierr.Wrap(err)
		}
		defer f.Close()
		in = f
	}
	data, err := io.ReadAll(io.LimitReader(in, sttMaxFileBytes+1))
	if err != nil {
		return audio, clierr.Wrap(err)
	}
	if len(data) == 0 {
		return audio, clierr.BadFlag("file", "the audio is empty")
	}
	if len(data) > sttMaxFileBytes {
		e := clierr.BadFlag("file", "the audio is more than 8 MiB")
		e.Hint = "Split the recording, or save it as MP3 or 8 kHz mono."
		return audio, e
	}
	audio.Data, audio.ContentType = data, "application/octet-stream"
	switch kind := http.DetectContentType(data); {
	case kind == "audio/wave":
		audio.ContentType = "audio/wav"
	case kind == "audio/mpeg" || strings.EqualFold(filepath.Ext(sttFile), ".mp3"),
		// an MP3 frame header, with no ID3 tag; quiet mu-law can start like one, so the bit and sample rates must be valid
		sttEncoding == "" && len(data) > 2 && data[0] == 0xff && data[1]&0xe6 == 0xe2 && data[2] < 0xf0 && data[2]&0x0c != 0x0c:
		audio.ContentType = "audio/mpeg"
	}
	return audio, nil
}

// sttQuery checks the transcribe flags and builds a query of the ones given.
func sttQuery(cmd *cobra.Command, contentType string) (url.Values, error) {
	if sttLanguages != "" && !strings.EqualFold(sttLanguage, "multi") {
		return nil, clierr.BadFlag("languages", "needs --language multi")
	}
	if sttEncoding != "" && !slices.Contains(sttEncodings, sttEncoding) {
		return nil, clierr.BadFlag("encoding", fmt.Sprintf("%q is not one of %s", sttEncoding, strings.Join(sttEncodings, ", ")))
	}
	// Read at the API's defaults, 8 kHz phone audio would come back as noise, and billed.
	if contentType == "application/octet-stream" && (sttEncoding == "" || sttSampleRate <= 0) {
		return nil, clierr.BadInput("the audio is not a WAV or MP3 file; raw samples need --encoding and --sample-rate")
	}
	q := url.Values{}
	for flag, kv := range map[string][2]string{
		"language":    {"language", sttLanguage},
		"languages":   {"mayna_languages", sttLanguages},
		"keyterm":     {"keyterm", sttKeyterm},
		"encoding":    {"encoding", sttEncoding},
		"sample-rate": {"sample_rate", strconv.Itoa(sttSampleRate)},
		"channels":    {"channels", strconv.Itoa(sttChannels)},
		"utterances":  {"utterances", strconv.FormatBool(sttUtterances)},
	} {
		if cmd.Flags().Changed(flag) {
			q.Set(kv[0], kv[1])
		}
	}
	return q, nil
}

func runSTTModels(cmd *cobra.Command, args []string) error {
	client, _, err := getClient()
	if err != nil {
		return err
	}
	var resp api.STTModelList
	apiErr, err := client.Do("GET", client.AccountURL("STT", "Models"), nil, nil, &resp)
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
	table := [][]string{{"MODEL_ID", "LANGUAGES"}}
	for _, m := range resp.Objects {
		table = append(table, []string{m.ModelID, strings.Join(m.Languages, ",")})
	}
	return output.Table(os.Stdout, table)
}
