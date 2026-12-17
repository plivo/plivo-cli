package cmd

import (
	"fmt"
	"maps"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/plivo/plivo-cli/internal/api"
	"github.com/plivo/plivo-cli/internal/clierr"
	"github.com/plivo/plivo-cli/internal/output"
	"github.com/spf13/cobra"
)

var applicationCmd = &cobra.Command{
	Use:     "applications",
	Aliases: []string{"app", "application"},
	Short:   "Manage Plivo applications (voice/messaging webhooks)",
	Args:    cobra.NoArgs,
	RunE:    groupRunE,
}

var (
	appCreateName              string
	appCreateAnswerURL         string
	appCreateAnswerMethod      string
	appCreateHangupURL         string
	appCreateMessageURL        string
	appCreateFallbackAnswerURL string
	appCreateDefaultNumberApp  bool
	appCreateLogIncoming       bool
)

var applicationCreateCmd = &cobra.Command{
	Use:   "create",
	Short: "Create a new application",
	Args:  cobra.NoArgs,
	RunE:  runAppCreate,
}

var (
	appListLimit  int
	appListOffset int
	appListName   string
)

var applicationListCmd = &cobra.Command{
	Use:   "list",
	Short: "List applications",
	Args:  cobra.NoArgs,
	RunE:  runAppList,
}

var applicationGetCmd = &cobra.Command{
	Use:   "get <app_id>",
	Short: "Get application details",
	Args:  cobra.ExactArgs(1),
	RunE:  runAppGet,
}

var (
	appUpdateName         string
	appUpdateAnswerURL    string
	appUpdateAnswerMethod string
	appUpdateHangupURL    string
	appUpdateMessageURL   string
	appUpdateFallbackURL  string
	appUpdateSIPAuthType  string
	appUpdateIPACL        string
	appUpdateCredential   string
)

var appSIPAuthTypes = []string{"ip_acl", "credential", "ip_acl_and_credential"}

// appSIPAuthNone is the --sip-auth-type that clears an app's SIP authentication
// (the API takes an empty sip_auth_type, which must be set before an assigned
// credential or IP access control list can be deleted).
const appSIPAuthNone = "none"

var applicationUpdateCmd = &cobra.Command{
	Use:   "update <app_id>",
	Short: "Update an application",
	Args:  cobra.ExactArgs(1),
	RunE:  runAppUpdate,
}

var (
	appDeleteCascade        bool
	appDeleteNewEndpointApp string
)

var applicationDeleteCmd = &cobra.Command{
	Use:   "delete <app_id>",
	Short: "Delete an application (requires --yes)",
	Long: `Delete an application (requires --yes).

Plivo deletes the app's endpoints with it. --cascade=false keeps them,
detached from any app, or attached to the app --new-endpoint-application
names.`,
	Args: cobra.ExactArgs(1),
	RunE: runAppDelete,
}

func init() {
	applicationCreateCmd.Flags().StringVar(&appCreateName, "app-name", "", "application name (required)")
	_ = applicationCreateCmd.MarkFlagRequired("app-name")
	applicationCreateCmd.Flags().StringVar(&appCreateAnswerURL, "answer-url", "", "webhook for incoming calls (required)")
	_ = applicationCreateCmd.MarkFlagRequired("answer-url")
	applicationCreateCmd.Flags().StringVar(&appCreateAnswerMethod, "answer-method", "POST", "GET|POST")
	applicationCreateCmd.Flags().StringVar(&appCreateHangupURL, "hangup-url", "", "webhook for call hangup")
	applicationCreateCmd.Flags().StringVar(&appCreateMessageURL, "message-url", "", "webhook for inbound SMS")
	applicationCreateCmd.Flags().StringVar(&appCreateFallbackAnswerURL, "fallback-answer-url", "", "backup webhook if answer-url fails")
	applicationCreateCmd.Flags().BoolVar(&appCreateDefaultNumberApp, "default-number-app", false, "set as default for new numbers")
	applicationCreateCmd.Flags().BoolVar(&appCreateLogIncoming, "log-incoming-messages", true, "log inbound SMS content")
	registerExplainFlag(applicationCreateCmd)

	applicationListCmd.Flags().StringVar(&appListName, "app-name", "", "only the applications with this name")
	registerListFlags(applicationListCmd, &appListLimit, &appListOffset)

	applicationUpdateCmd.Flags().StringVar(&appUpdateName, "app-name", "", "new application name")
	applicationUpdateCmd.Flags().StringVar(&appUpdateAnswerURL, "answer-url", "", "new answer URL")
	applicationUpdateCmd.Flags().StringVar(&appUpdateAnswerMethod, "answer-method", "", "GET|POST")
	applicationUpdateCmd.Flags().StringVar(&appUpdateHangupURL, "hangup-url", "", "new hangup URL")
	applicationUpdateCmd.Flags().StringVar(&appUpdateMessageURL, "message-url", "", "new message URL")
	applicationUpdateCmd.Flags().StringVar(&appUpdateFallbackURL, "fallback-answer-url", "", "backup webhook if answer-url fails")
	applicationUpdateCmd.Flags().StringVar(&appUpdateSIPAuthType, "sip-auth-type", "", "how the app's SIP calls authenticate: "+oneOf(appSIPAuthTypes)+"; none clears it")
	applicationUpdateCmd.Flags().StringVar(&appUpdateIPACL, "ip-acl", "", "IP access control list uuid from the SIP Authentication API, POST /SipAuth/IpAccessControlList/ (not a plivo sip ip-acl one); with --sip-auth-type ip_acl or ip_acl_and_credential")
	applicationUpdateCmd.Flags().StringVar(&appUpdateCredential, "credential", "", "credential uuid from the SIP Authentication API, POST /SipAuth/Credential/ (not a plivo sip credentials one); with --sip-auth-type credential or ip_acl_and_credential")

	applicationDeleteCmd.Flags().BoolVar(&appDeleteCascade, "cascade", true, "delete the app's endpoints too; --cascade=false keeps them")
	applicationDeleteCmd.Flags().StringVar(&appDeleteNewEndpointApp, "new-endpoint-application", "", "with --cascade=false, the app_id the endpoints move to")

	applicationCmd.AddCommand(applicationCreateCmd, applicationListCmd, applicationGetCmd, applicationUpdateCmd, applicationDeleteCmd)
	accountCmd.AddCommand(applicationCmd)
}

func runAppCreate(cmd *cobra.Command, args []string) error {
	client, _, err := getClient()
	if err != nil {
		return err
	}
	body := map[string]any{
		"app_name":              appCreateName,
		"answer_url":            appCreateAnswerURL,
		"answer_method":         appCreateAnswerMethod,
		"log_incoming_messages": appCreateLogIncoming,
	}
	if appCreateHangupURL != "" {
		body["hangup_url"] = appCreateHangupURL
	}
	if appCreateMessageURL != "" {
		body["message_url"] = appCreateMessageURL
	}
	if appCreateFallbackAnswerURL != "" {
		body["fallback_answer_url"] = appCreateFallbackAnswerURL
	}
	if appCreateDefaultNumberApp {
		body["default_number_app"] = true
	}

	if explainFlag {
		fmt.Fprintf(os.Stderr, "Will POST %s\n", client.AccountURL("Application"))
	}

	var resp struct {
		api.RawBody
		APIID   string `json:"api_id"`
		AppID   string `json:"app_id"`
		Message string `json:"message"`
	}
	apiErr, err := client.Do("POST", client.AccountURL("Application"), body, nil, &resp)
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
	fmt.Fprintf(os.Stderr, "%s\n", resp.Message)
	return output.KV(os.Stdout, [][2]string{
		{"app_id", resp.AppID},
		{"api_id", resp.APIID},
	})
}

func runAppList(cmd *cobra.Command, args []string) error {
	client, _, err := getClient()
	if err != nil {
		return err
	}
	q := url.Values{}
	q.Set("limit", strconv.Itoa(appListLimit))
	q.Set("offset", strconv.Itoa(appListOffset))
	if name := strings.TrimSpace(appListName); name != "" {
		q.Set("app_name", name)
	}

	var resp api.ApplicationList
	if err := fetchList(client, client.AccountURL("Application"), q, "objects", &resp); err != nil {
		return err
	}
	if dryRunFlag {
		return nil
	}
	if effectiveFormat() == output.FormatJSON {
		return listJSON(os.Stdout, resp.Raw(), "objects")
	}
	rows := [][]string{{"APP_ID", "NAME", "ANSWER_URL", "MESSAGE_URL", "ENABLED"}}
	for _, a := range resp.Objects {
		rows = append(rows, []string{a.AppID, a.AppName, a.AnswerURL, a.MessageURL, fmt.Sprintf("%v", a.Enabled)})
	}
	return output.Table(os.Stdout, rows)
}

func runAppGet(cmd *cobra.Command, args []string) error {
	appID := args[0]
	client, _, err := getClient()
	if err != nil {
		return err
	}
	var a api.Application
	apiErr, err := client.Do("GET", client.AccountURL("Application", appID), nil, nil, &a)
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
		return output.JSONRaw(os.Stdout, a.Raw())
	}
	return output.KV(os.Stdout, [][2]string{
		{"app_id", a.AppID},
		{"app_name", a.AppName},
		{"answer_url", a.AnswerURL},
		{"answer_method", a.AnswerMethod},
		{"hangup_url", a.HangupURL},
		{"message_url", a.MessageURL},
		{"enabled", fmt.Sprintf("%v", a.Enabled)},
		{"sip_uri", a.SIPURI},
		{"public_uri", fmt.Sprintf("%v", a.PublicURI)},
	})
}

// appUpdateSIPAuth returns the SIP authentication fields of an update, and
// refuses a --sip-auth-type that does not match the --ip-acl and --credential
// given, before any request.
func appUpdateSIPAuth() (map[string]any, error) {
	if err := validateEnum("sip-auth-type", &appUpdateSIPAuthType, append(slices.Clone(appSIPAuthTypes), appSIPAuthNone)...); err != nil {
		return nil, err
	}
	typ, acl, cred := appUpdateSIPAuthType, strings.TrimSpace(appUpdateIPACL), strings.TrimSpace(appUpdateCredential)
	if typ == appSIPAuthNone {
		switch {
		case acl != "":
			return nil, clierr.BadFlag("ip-acl", "can't be used with --sip-auth-type none")
		case cred != "":
			return nil, clierr.BadFlag("credential", "can't be used with --sip-auth-type none")
		}
		return map[string]any{"sip_auth_type": ""}, nil
	}
	needACL, needCred := typ != "credential", typ != "ip_acl"
	switch {
	case typ == "" && acl == "" && cred == "":
		return nil, nil
	case typ == "":
		return nil, clierr.BadFlag("sip-auth-type", "is required with --ip-acl or --credential: "+oneOf(appSIPAuthTypes))
	case !needACL && acl != "":
		return nil, clierr.BadFlag("ip-acl", "can't be used with --sip-auth-type "+typ)
	case !needCred && cred != "":
		return nil, clierr.BadFlag("credential", "can't be used with --sip-auth-type "+typ)
	case needACL && acl == "":
		return nil, clierr.BadFlag("ip-acl", "is required with --sip-auth-type "+typ)
	case needCred && cred == "":
		return nil, clierr.BadFlag("credential", "is required with --sip-auth-type "+typ)
	}
	fields := map[string]any{"sip_auth_type": typ}
	if needACL {
		fields["ip_acl_uuid"] = acl
	}
	if needCred {
		fields["credential_uuid"] = cred
	}
	return fields, nil
}

func runAppUpdate(cmd *cobra.Command, args []string) error {
	appID := args[0]
	auth, err := appUpdateSIPAuth()
	if err != nil {
		return err
	}
	client, _, err := getClient()
	if err != nil {
		return err
	}
	body := map[string]any{}
	maps.Copy(body, auth)
	if appUpdateName != "" {
		body["app_name"] = appUpdateName
	}
	if appUpdateAnswerURL != "" {
		body["answer_url"] = appUpdateAnswerURL
	}
	if appUpdateAnswerMethod != "" {
		body["answer_method"] = appUpdateAnswerMethod
	}
	if appUpdateHangupURL != "" {
		body["hangup_url"] = appUpdateHangupURL
	}
	if appUpdateMessageURL != "" {
		body["message_url"] = appUpdateMessageURL
	}
	if appUpdateFallbackURL != "" {
		body["fallback_answer_url"] = appUpdateFallbackURL
	}
	if len(body) == 0 {
		return fmt.Errorf("at least one update flag required")
	}
	var resp api.GenericResponse
	apiErr, err := client.Do("POST", client.AccountURL("Application", appID), body, nil, &resp)
	if err != nil {
		return err
	}
	if apiErr != nil {
		return apiErr
	}
	if dryRunFlag {
		return nil
	}
	return emitResponse(fmt.Sprintf("Updated %s: %s", appID, resp.Message), resp.Raw())
}

func runAppDelete(cmd *cobra.Command, args []string) error {
	appID := args[0]
	if appDeleteNewEndpointApp != "" && appDeleteCascade {
		return clierr.BadFlag("new-endpoint-application", "needs --cascade=false: without it the endpoints are deleted with the app")
	}
	action := "delete application " + appID + " and its endpoints"
	if !appDeleteCascade {
		action = "delete application " + appID + ", keeping its endpoints"
	}
	if err := confirmDestructive(action); err != nil {
		return err
	}
	client, _, err := getClient()
	if err != nil {
		return err
	}
	// Sent whenever given: the API's own default is true, so leaving out a
	// false deletes the endpoints.
	q := url.Values{}
	if cmd.Flags().Changed("cascade") {
		q.Set("cascade", strconv.FormatBool(appDeleteCascade))
	}
	if appDeleteNewEndpointApp != "" {
		q.Set("new_endpoint_application", appDeleteNewEndpointApp)
	}
	apiErr, err := client.Do("DELETE", client.AccountURL("Application", appID), nil, q, nil)
	if err != nil {
		return err
	}
	if apiErr != nil {
		return apiErr
	}
	if dryRunFlag {
		return nil
	}
	return emitWrite(fmt.Sprintf("Deleted application %s", appID), map[string]any{"app_id": appID, "deleted": true})
}
