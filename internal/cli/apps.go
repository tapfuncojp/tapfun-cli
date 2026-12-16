package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/tapfuncojp/tapfun-cli/internal/api"
	"github.com/tapfuncojp/tapfun-cli/internal/output"
	"github.com/tapfuncojp/tapfun-cli/internal/secret"
)

func appsCmd(g *Globals) *cobra.Command {
	c := &cobra.Command{Use: "apps", Short: "List your apps, read and change their settings, get their credentials"}
	c.AddCommand(appsListCmd(g), appsGetCmd(g), appsUpdateCmd(g), appsCredentialsCmd(g), appsRotateKeyCmd(g), appsDeletePreviousKeyCmd(g), appsCarInfoCmd(g))
	return c
}

// App is the shape of an app in the Publisher API. Only the fields tpfn
// itself uses are typed; the rest pass through.
type App struct {
	ID     int    `json:"id"`
	Name   string `json:"name"`
	Type   string `json:"type"`
	Path   string `json:"path"`
	Folder string `json:"folder"`
	Exe    string `json:"exe"`
}

func appsListCmd(g *Globals) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List the apps of the publishers you have access to",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			e, err := loadEnv(g)
			if err != nil {
				return err
			}
			var out json.RawMessage
			if err := e.Publisher(cmd.Context(), &api.Request{Method: "GET", Path: "/apps"}, &out); err != nil {
				return err
			}
			return e.P.JSON(out)
		},
	}
	return with(cmd, &Schema{API: "publisher", Method: "GET", Path: "/api/publisher/v1/apps", Auth: publisherAuth()},
		"apps games titles list my apps app id path type car ubitus web")
}

func appsGetCmd(g *Globals) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "get [app]",
		Short: "Show an app's settings (app ID or path; default --app)",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			e, err := loadEnv(g)
			if err != nil {
				return err
			}
			ref, err := e.AppRef(argOr(args, 0))
			if err != nil {
				return err
			}
			var out json.RawMessage
			if err := e.Publisher(cmd.Context(), &api.Request{Method: "GET", Path: "/apps/" + url.PathEscape(ref)}, &out); err != nil {
				return err
			}
			return e.P.JSON(out)
		},
	}
	return with(cmd, &Schema{API: "publisher", Method: "GET", Path: "/api/publisher/v1/apps/{app}", Auth: publisherAuth()},
		"app settings detail show maintenance callback url launch url exe folder car args")
}

func appsCarInfoCmd(g *Globals) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "car-info [app]",
		Short: "Show where a cloud gaming (CAR) app's save data is kept (the save data directory)",
		Long:  "The save data settings TapFun has for a cloud gaming app on CAR: saveDataDirectory (the directory whose files are kept between plays) and archiveStore (the settings as they are). Apps that are not CAR: 409 wrong_app_type.",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			e, err := loadEnv(g)
			if err != nil {
				return err
			}
			ref, err := e.AppRef(argOr(args, 0))
			if err != nil {
				return err
			}
			var out json.RawMessage
			if err := e.Publisher(cmd.Context(), &api.Request{Method: "GET", Path: "/apps/" + url.PathEscape(ref) + "/car-info"}, &out); err != nil {
				return err
			}
			return e.P.JSON(out)
		},
	}
	return with(cmd, &Schema{API: "publisher", Method: "GET", Path: "/api/publisher/v1/apps/{app}/car-info", Auth: publisherAuth(),
		Notes: []string{"Returns {archiveStore, saveDataDirectory}. Not a CAR app: 409 wrong_app_type. TapFun could not read it from the cloud: 502 car_unavailable."},
		Docs:  "https://tapfun.dev/en/cloudgaming/#runtime-save-data"},
		"car info save data directory folder location where is save data stored archive store savedata path appdata")
}

func argOr(args []string, i int) string {
	if len(args) > i {
		return args[i]
	}
	return ""
}

func appsUpdateCmd(g *Globals) *cobra.Command {
	var sets []string
	var maintenance, webFrameless string
	var callback, webURL, carArgs, maintIgnores string
	cmd := &cobra.Command{
		Use:   "update [app]",
		Short: "Change an app's settings (maintenance mode, callback URL, launch URL, exe launch parameters, ...)",
		Long: `Change an app's settings. Only the flags you pass are changed.

Common settings have flags. Any other setting the Publisher Console lets you change
can be set with --set key=value (repeatable; the value is parsed as JSON when it is
valid JSON, e.g. --set carForceShowCursor=false, otherwise taken as a string).
Settable keys: title, carArgs, callback, callbackNoticeEmail, callbackNoticeWebhook,
deployWebhook, maintenance, maintIgnores, dlcs, carForceShowCursor, carGamepadType,
carVirtualpadDefault, pointerDevice, gamepad, webUrl, webFrameless, developer,
publisher, genre, description, detail, eula, steamUtm, gaMeasurementId.

sigRequired and legacyPurchases (the API options) are changed only by TapFun: sending
them is 400 admin_only_field and changes nothing. tpfn apps get shows their values.

Turning maintenance on for a cloud gaming (CAR) app also ends the sessions being played.`,
		Example: `  tpfn apps update mygame --maintenance on --maint-ignores "qa@example.com"
  tpfn apps update 123 --callback https://game.example.com/tapfun/callback
  tpfn apps update 123 --car-args "--tapfun-user-id {userId} --api-host {apiHost} --bearer-token {bearerToken} --port {port}"`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			e, err := loadEnv(g)
			if err != nil {
				return err
			}
			ref, err := e.AppRef(argOr(args, 0))
			if err != nil {
				return err
			}
			body := map[string]any{}
			for _, b := range []struct{ flag, key, val string }{
				{"maintenance", "maintenance", maintenance}, {"web-frameless", "webFrameless", webFrameless},
			} {
				if cmd.Flags().Changed(b.flag) {
					v, err := parseOnOff(b.val)
					if err != nil {
						return output.Usage("--"+b.flag+": "+err.Error(), "Use on or off.")
					}
					body[b.key] = v
				}
			}
			for _, s := range []struct{ flag, key, val string }{
				{"callback", "callback", callback}, {"web-url", "webUrl", webURL}, {"car-args", "carArgs", carArgs}, {"maint-ignores", "maintIgnores", maintIgnores},
			} {
				if cmd.Flags().Changed(s.flag) {
					body[s.key] = s.val
				}
			}
			for _, kv := range sets {
				k, v, ok := strings.Cut(kv, "=")
				if !ok || k == "" {
					return output.Usage("--set needs key=value: "+kv, "")
				}
				var parsed any
				if json.Unmarshal([]byte(v), &parsed) == nil {
					body[k] = parsed
				} else {
					body[k] = v
				}
			}
			if len(body) == 0 {
				return output.Usage("nothing to change", "Pass at least one setting flag or --set key=value.")
			}
			var out json.RawMessage
			if err := e.Publisher(cmd.Context(), &api.Request{Method: "PATCH", Path: "/apps/" + url.PathEscape(ref), JSON: body}, &out); err != nil {
				return err
			}
			return e.P.JSON(out)
		},
	}
	f := cmd.Flags()
	f.StringVar(&maintenance, "maintenance", "", "maintenance mode: on or off")
	f.StringVar(&maintIgnores, "maint-ignores", "", "email addresses that can play during maintenance (one per line)")
	f.StringVar(&callback, "callback", "", "callback HTTP POST URL")
	f.StringVar(&webURL, "web-url", "", "Web App launch URL (https, with placeholders such as {token})")
	f.StringVar(&carArgs, "car-args", "", "exe launch parameters (cloud gaming, max 255 characters)")
	f.StringVar(&webFrameless, "web-frameless", "", "Web App without the TapFun frame: on or off")
	f.StringArrayVar(&sets, "set", nil, "any other setting as key=value (repeatable)")
	return with(cmd, &Schema{API: "publisher", Method: "PATCH", Path: "/api/publisher/v1/apps/{app}", Auth: publisherAuth(), BodyType: "json",
		Body: []Param{
			{Name: "maintenance", Type: "boolean", Flag: "--maintenance on|off"},
			{Name: "maintIgnores", Type: "string", Flag: "--maint-ignores"},
			{Name: "callback", Type: "string", Flag: "--callback"},
			{Name: "webUrl", Type: "string", Flag: "--web-url"},
			{Name: "carArgs", Type: "string", Flag: "--car-args"},
			{Name: "webFrameless", Type: "boolean", Flag: "--web-frameless on|off"},
			{Name: "<other setting>", Type: "any", Flag: "--set key=value"},
		},
		Notes: []string{"Unknown keys are rejected with 400 unknown_field; the error lists the keys you can change.",
			"sigRequired and legacyPurchases are changed only by TapFun: 400 admin_only_field, and nothing is changed."}},
		"change settings update maintenance mode on off callback url launch url web url exe launch parameters car args")
}

func parseOnOff(s string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "on", "true", "1", "yes":
		return true, nil
	case "off", "false", "0", "no":
		return false, nil
	}
	return false, fmt.Errorf("not on/off: %q", s)
}

type credentialsResponse struct {
	AppID       int    `json:"appId"`
	APIKey      string `json:"apiKey"`
	BearerToken string `json:"bearerToken"`
	SigKey      string `json:"sigKey"`
	// The previous keys, kept after a rotation until they are deleted. They
	// work as well as the current ones while they are kept.
	PreviousAPIKey      string     `json:"previousApiKey"`
	PreviousBearerToken string     `json:"previousBearerToken"`
	PreviousSigKey      string     `json:"previousSigKey"`
	APIKeyRotatedAt     *time.Time `json:"apiKeyRotatedAt"`
	SigKeyRotatedAt     *time.Time `json:"sigKeyRotatedAt"`
}

func orNull(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func appsCredentialsCmd(g *Globals) *cobra.Command {
	var code string
	var save, show bool
	cmd := &cobra.Command{
		Use:   "credentials [app]",
		Short: "Get an app's apiKey, Bearer token and sigKey (asks for a code sent by email)",
		Long: `Get an app's credentials for the Web API and signatures.

TapFun sends a 6-digit code to your email address first (as the Publisher Console's
Credentials tab does); after you enter it, credentials of all your apps can be read
for 10 minutes.

  --save   keep them in the profile, so that tpfn webapi / sign / callback commands work
           without TAPFUN_BEARER_TOKEN and TAPFUN_SIG_KEY. The values are not printed.
  --show   print the values (they then end up in your terminal or the agent's context)

After a key is rotated (tpfn apps rotate-key), the previous key keeps working until it
is deleted; hasPreviousApiKey / hasPreviousSigKey say whether one is kept, and --show
prints it as previousApiKey, previousBearerToken and previousSigKey. Only Write members
can read credentials (403 read_only for Read members).

Without a terminal (agents, CI) the code cannot be typed in: run the command once to
send the code, ask the user for it, then run it again with --code <code>.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			e, err := loadEnv(g)
			if err != nil {
				return err
			}
			if !save && !show {
				return output.Usage("choose --save (keep them in the profile) or --show (print them)", "--save is safer: the values are not printed.")
			}
			ref, err := e.AppRef(argOr(args, 0))
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			creds, err := fetchCredentials(ctx, e, ref, code)
			if err != nil {
				return err
			}
			return printCredentials(ctx, e, ref, creds, save, show)
		},
	}
	f := cmd.Flags()
	f.StringVar(&code, "code", "", "the 6-digit code sent by email (when there is no terminal to type it in)")
	f.BoolVar(&save, "save", false, "save the credentials in the profile without printing them")
	f.BoolVar(&show, "show", false, "print the credentials")
	return with(cmd, &Schema{API: "publisher", Method: "GET", Path: "/api/publisher/v1/apps/{app}/credentials", Auth: publisherAuth(),
		Notes: []string{"403 verification_required until a code is verified: POST /api/publisher/v1/credentials/code, then POST /api/publisher/v1/credentials/verify {code}. Valid 10 minutes for all apps.",
			"403 read_only for Read members. previous* are the previous keys kept after a rotation (null when none)."}},
		"credentials api key apikey bearer token sigkey sig key secret web api keys")
}

// fetchCredentials gets credentials, going through the email code when needed.
// keyName turns apiKey / api-key / sigkey ... into the name the Publisher API takes.
func keyName(arg string) (string, error) {
	switch strings.ToLower(strings.ReplaceAll(arg, "-", "")) {
	case "apikey":
		return "apiKey", nil
	case "sigkey":
		return "sigKey", nil
	}
	return "", output.Usage(fmt.Sprintf("%q is not a key: use apiKey or sigKey", arg), "")
}

func appsRotateKeyCmd(g *Globals) *cobra.Command {
	var code string
	var save, show bool
	cmd := &cobra.Command{
		Use:   "rotate-key <apiKey|sigKey> [app]",
		Short: "Make a new apiKey or sigKey; the current one keeps working until you delete it",
		Long: `Makes a new apiKey (the Bearer token) or sigKey. The current key becomes the previous
key and keeps working until you delete it, so your servers can switch without downtime:

  1. tpfn apps rotate-key sigKey --save     the new key, saved in the profile
  2. switch your game server to the new key. While the previous sigKey is kept, callbacks
     carry X-TapFun-Signature (previous key) and X-TapFun-Signature-Next (new key)
  3. tpfn apps delete-previous-key sigKey   the previous key stops working

While a previous key is kept, that key cannot be rotated again (409 previous_key_exists).
Needs the email code like tpfn apps credentials, and Write members only (403 read_only).
--save and --show work as in tpfn apps credentials.`,
		Example: "  tpfn apps rotate-key sigKey --app mygame --save",
		Args:    cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			key, err := keyName(args[0])
			if err != nil {
				return err
			}
			e, err := loadEnv(g)
			if err != nil {
				return err
			}
			ref, err := e.AppRef(argOr(args, 1))
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			creds := &credentialsResponse{}
			err = withCode(ctx, e, code, func() error {
				*creds = credentialsResponse{}
				return e.Publisher(ctx, &api.Request{Method: "POST", Path: "/apps/" + url.PathEscape(ref) + "/credentials/rotate", JSON: map[string]string{"key": key}}, creds)
			})
			if err != nil {
				return err
			}
			e.P.Notice("Rotated the %s of %s. Switch your servers to the new key, then run `tpfn apps delete-previous-key %s`.", key, ref, key)
			return printCredentials(ctx, e, ref, creds, save, show)
		},
	}
	f := cmd.Flags()
	f.StringVar(&code, "code", "", "the 6-digit code sent by email (when there is no terminal to type it in)")
	f.BoolVar(&save, "save", false, "save the new credentials in the profile without printing them")
	f.BoolVar(&show, "show", false, "print the credentials, the new and the previous key")
	return with(cmd, &Schema{API: "publisher", Method: "POST", Path: "/api/publisher/v1/apps/{app}/credentials/rotate", Auth: publisherAuth(),
		Body: []Param{{Name: "key", Type: "string", Required: true, Flag: "<apiKey|sigKey>", Desc: "apiKey or sigKey"}}, BodyType: "json",
		Notes: []string{"Returns the credentials as GET /apps/{app}/credentials does, with the previous key in previous*.",
			"409 previous_key_exists while the previous key is kept. 403 verification_required before the email code (tpfn handles it), 403 read_only for Read members."}},
		"rotate regenerate renew new api key apikey sigkey sig key secret leaked change credentials")
}

func appsDeletePreviousKeyCmd(g *Globals) *cobra.Command {
	var code string
	var save, show bool
	cmd := &cobra.Command{
		Use:   "delete-previous-key <apiKey|sigKey> [app]",
		Short: "Stop the previous apiKey or sigKey kept after a rotation (it stops working at once)",
		Long: `Deletes the previous apiKey or sigKey that tpfn apps rotate-key kept. It stops working at
once: run it after your servers use the new key. Callbacks then carry X-TapFun-Signature
with the new sigKey and no X-TapFun-Signature-Next.

Asks for confirmation in a terminal; --force otherwise. 404 previous_key_not_found when
no previous key is kept. Needs the email code like tpfn apps credentials, and Write members
only (403 read_only). --save and --show work as in tpfn apps credentials.`,
		Example: "  tpfn apps delete-previous-key sigKey --app mygame",
		Args:    cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			key, err := keyName(args[0])
			if err != nil {
				return err
			}
			e, err := loadEnv(g)
			if err != nil {
				return err
			}
			ref, err := e.AppRef(argOr(args, 1))
			if err != nil {
				return err
			}
			if err := e.Confirm(fmt.Sprintf("The previous %s of %s will stop working at once.", key, ref)); err != nil {
				return err
			}
			ctx := cmd.Context()
			creds := &credentialsResponse{}
			err = withCode(ctx, e, code, func() error {
				*creds = credentialsResponse{}
				return e.Publisher(ctx, &api.Request{Method: "DELETE", Path: "/apps/" + url.PathEscape(ref) + "/credentials/previous/" + key}, creds)
			})
			if err != nil {
				return err
			}
			return printCredentials(ctx, e, ref, creds, save, show)
		},
	}
	f := cmd.Flags()
	f.StringVar(&code, "code", "", "the 6-digit code sent by email (when there is no terminal to type it in)")
	f.BoolVar(&save, "save", false, "save the credentials in the profile without printing them")
	f.BoolVar(&show, "show", false, "print the credentials")
	return with(cmd, &Schema{API: "publisher", Method: "DELETE", Path: "/api/publisher/v1/apps/{app}/credentials/previous/{apiKey|sigKey}", Auth: publisherAuth(),
		Notes: []string{"Returns the credentials as GET /apps/{app}/credentials does.",
			"404 previous_key_not_found when none is kept. 403 verification_required before the email code (tpfn handles it), 403 read_only for Read members."}},
		"delete remove previous old key api key apikey sigkey sig key rotation finish revoke")
}

func fetchCredentials(ctx context.Context, e *Env, ref, code string) (*credentialsResponse, error) {
	creds := &credentialsResponse{}
	err := withCode(ctx, e, code, func() error {
		*creds = credentialsResponse{}
		return e.Publisher(ctx, &api.Request{Method: "GET", Path: "/apps/" + url.PathEscape(ref) + "/credentials"}, creds)
	})
	return creds, err
}

// printCredentials saves the credentials in the profile (save) and prints them
// (show) or only what is not secret.
func printCredentials(ctx context.Context, e *Env, ref string, creds *credentialsResponse, save, show bool) error {
	result := map[string]any{
		"appId":             creds.AppID,
		"hasPreviousApiKey": creds.PreviousAPIKey != "",
		"hasPreviousSigKey": creds.PreviousSigKey != "",
		"apiKeyRotatedAt":   creds.APIKeyRotatedAt,
		"sigKeyRotatedAt":   creds.SigKeyRotatedAt,
	}
	if save {
		var app struct {
			App App `json:"app"`
		}
		if err := e.Publisher(ctx, &api.Request{Method: "GET", Path: "/apps/" + url.PathEscape(ref)}, &app); err != nil {
			return err
		}
		stored, err := e.Creds()
		if err != nil {
			return err
		}
		if stored.Apps == nil {
			stored.Apps = map[string]secret.AppCredentials{}
		}
		stored.Apps[strconv.Itoa(creds.AppID)] = secret.AppCredentials{Path: app.App.Path, BearerToken: creds.BearerToken, SigKey: creds.SigKey}
		if err := e.SaveCreds(stored); err != nil {
			return err
		}
		if e.Profile == nil {
			if err := e.EnsureProfile(""); err != nil {
				return err
			}
		}
		result["saved"] = true
		result["profile"] = e.ProfileName
		result["hasBearerToken"] = creds.BearerToken != ""
		result["hasSigKey"] = creds.SigKey != ""
	}
	if show {
		result["apiKey"] = creds.APIKey
		result["bearerToken"] = creds.BearerToken
		result["sigKey"] = creds.SigKey
		result["previousApiKey"] = orNull(creds.PreviousAPIKey)
		result["previousBearerToken"] = orNull(creds.PreviousBearerToken)
		result["previousSigKey"] = orNull(creds.PreviousSigKey)
	}
	return e.P.JSON(result)
}

// withCode runs call. When TapFun answers verification_required, it sends the
// email code (or takes --code), verifies it and runs call again.
func withCode(ctx context.Context, e *Env, code string, call func() error) error {
	err := call()
	var oe *output.Error
	if err == nil || !errors.As(err, &oe) || oe.Code != "verification_required" {
		return err
	}
	if code == "" {
		var sent struct {
			Email string `json:"email"`
		}
		err := e.Publisher(ctx, &api.Request{Method: "POST", Path: "/credentials/code", JSON: map[string]string{"lang": "en"}}, &sent)
		if err != nil && !(errors.As(err, &oe) && oe.Code == "too_soon") {
			return err
		}
		if !output.Interactive() {
			where := "your email"
			if sent.Email != "" {
				where = sent.Email
			}
			return output.New(output.ExitAuth, "verification_code_sent",
				"A 6-digit verification code was sent to "+where+".",
				"Ask the user for the code, then run the same command again with --code <code> within 10 minutes.")
		}
		if sent.Email != "" {
			e.P.Notice("A verification code was sent to %s.", sent.Email)
		}
		code, err = promptLine("Code: ")
		if err != nil {
			return err
		}
	}
	if err := e.Publisher(ctx, &api.Request{Method: "POST", Path: "/credentials/verify", JSON: map[string]string{"code": strings.TrimSpace(code)}}, nil); err != nil {
		return err
	}
	return call()
}
