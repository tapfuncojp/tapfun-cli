package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/tapfuncojp/tapfun-cli/internal/agent"
	"github.com/tapfuncojp/tapfun-cli/internal/api"
	"github.com/tapfuncojp/tapfun-cli/internal/config"
	"github.com/tapfuncojp/tapfun-cli/internal/output"
	"github.com/tapfuncojp/tapfun-cli/internal/secret"
)

func authCmd(g *Globals) *cobra.Command {
	c := &cobra.Command{Use: "auth", Short: "Log in, inspect credentials, and manage profiles"}
	c.AddCommand(authLoginCmd(g), authLogoutCmd(g), authStatusCmd(g), authListCmd(g),
		authDeleteCmd(g), authActivateCmd(g), authDeactivateCmd(g))
	return c
}

type deviceCodeResponse struct {
	DeviceCode              string `json:"device_code"`
	UserCode                string `json:"user_code"`
	VerificationURI         string `json:"verification_uri"`
	VerificationURIComplete string `json:"verification_uri_complete"`
	ExpiresIn               int    `json:"expires_in"`
	Interval                int    `json:"interval"`
}

// pendingLogin is kept between `auth login --start` and `--finish`.
type pendingLogin struct {
	Profile                 string    `json:"profile"`
	Host                    string    `json:"host"`
	DeviceCode              string    `json:"deviceCode"`
	UserCode                string    `json:"userCode"`
	VerificationURIComplete string    `json:"verificationUriComplete"`
	ExpiresAt               time.Time `json:"expiresAt"`
	Interval                int       `json:"interval"`
}

func pendingPath(profile string) (string, error) {
	dir, err := config.Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "pending-login-"+profile+".json"), nil
}

type meResponse struct {
	Email      string `json:"email"`
	Publishers []struct {
		ID   int    `json:"id"`
		Name string `json:"name"`
		// Role is "write" or "read" (Read members can only look).
		Role string `json:"role,omitempty"`
	} `json:"publishers"`
	Token struct {
		Kind      string    `json:"kind"`
		Name      string    `json:"name"`
		ExpiresAt time.Time `json:"expiresAt"`
	} `json:"token"`
	Environment string `json:"environment"`
}

func authLoginCmd(g *Globals) *cobra.Command {
	var start, finish, withToken, noBrowser bool
	var name string
	cmd := &cobra.Command{
		Use:   "login",
		Short: "Log in to TapFun with your Publisher Console account",
		Long: `Log in with your Publisher Console account (OAuth device authorization).

tpfn shows a code and a URL. Open the URL, log in to the Publisher Console if asked,
check that the code matches, and press Approve. The login is saved in the profile
(--profile, default "default") together with the host. The first login of a profile needs
--host <TapFun host> (the host TapFun gave you); tpfn has no default host.

AGENTS: a blocking login hides the URL from the user until it ends. Run
  tpfn auth login --start     prints {"verificationUri","userCode"} and returns at once
then show the URL and code to the user, and after they approve run
  tpfn auth login --finish    waits for the approval and saves the login

For CI, issue a publisher token in the Publisher Console ("CLI (tpfn) & tokens") and either
set TAPFUN_PUBLISHER_TOKEN, or save it in a profile with: tpfn auth login --with-token < token.txt`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			e, err := loadEnv(g)
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			switch {
			case withToken:
				return loginWithToken(ctx, e)
			case finish:
				p, err := readPending(e)
				if err != nil {
					return err
				}
				return finishLogin(ctx, e, p)
			}
			p, err := startLogin(ctx, e, name)
			if err != nil {
				return err
			}
			if !noBrowser {
				openBrowser(p.VerificationURIComplete, p.Host)
			}
			if start {
				return e.P.JSON(map[string]any{
					"verificationUri": p.VerificationURIComplete,
					"userCode":        p.UserCode,
					"expiresAt":       p.ExpiresAt,
					"profile":         e.ProfileName,
					"host":            e.Host,
					"next":            "Ask the user to open verificationUri, check the code and approve it. Then run: tpfn auth login --finish" + profileFlag(e),
				})
			}
			e.P.Notice("To log in, open this URL and check that the code matches, then approve:\n\n  %s\n\n  Code: %s\n\nWaiting for approval (expires in %d minutes)...",
				p.VerificationURIComplete, p.UserCode, int(time.Until(p.ExpiresAt).Minutes()+0.5))
			return finishLogin(ctx, e, p)
		},
	}
	f := cmd.Flags()
	f.BoolVar(&start, "start", false, "start a login and return at once with the URL and code (for agents)")
	f.BoolVar(&finish, "finish", false, "wait for the login started with --start and save it")
	f.BoolVar(&withToken, "with-token", false, "read a publisher token from stdin and save it in the profile")
	f.BoolVar(&noBrowser, "no-browser", false, "do not open a browser")
	f.StringVar(&name, "name", "", "name shown in the Publisher Console for this login (default: tpfn on <hostname>)")
	cmd.MarkFlagsMutuallyExclusive("start", "finish", "with-token")
	return with(cmd, &Schema{API: "publisher", Method: "POST", Path: "/api/publisher/v1/oauth/device/code then /oauth/token",
		Notes: []string{"OAuth 2.0 device authorization grant (RFC 8628) with client_id=tpfn"}}, "login sign in authenticate oauth device token publisher token ci credentials")
}

func profileFlag(e *Env) string {
	if e.ProfileSource == "--profile" {
		return " --profile " + e.ProfileName
	}
	return ""
}

func startLogin(ctx context.Context, e *Env, name string) (*pendingLogin, error) {
	if name == "" {
		h, _ := os.Hostname()
		name = "tpfn on " + h
		if a := agent.Detect(); a != nil {
			name += " (" + a.Name + ")"
		}
	}
	if err := e.NeedHost(); err != nil {
		return nil, err
	}
	var dc deviceCodeResponse
	client := &api.Client{Host: e.Host, DryRun: e.G.DryRun}
	dry, err := client.Do(ctx, &api.Request{Method: "POST", Path: "/api/publisher/v1/oauth/device/code",
		Form: url.Values{"client_id": {"tpfn"}, "client_name": {name}}}, &dc)
	if dry != nil {
		return nil, dryRunDone(e, dry)
	}
	if err != nil {
		return nil, err
	}
	interval := dc.Interval
	if interval <= 0 {
		interval = 5
	}
	p := &pendingLogin{
		Profile: e.ProfileName, Host: e.Host, DeviceCode: dc.DeviceCode, UserCode: dc.UserCode,
		VerificationURIComplete: dc.VerificationURIComplete,
		ExpiresAt:               time.Now().Add(time.Duration(dc.ExpiresIn) * time.Second), Interval: interval,
	}
	path, err := pendingPath(e.ProfileName)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	b, _ := json.Marshal(p)
	if err := os.WriteFile(path, b, 0o600); err != nil {
		return nil, err
	}
	return p, nil
}

func readPending(e *Env) (*pendingLogin, error) {
	path, err := pendingPath(e.ProfileName)
	if err != nil {
		return nil, err
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, output.New(output.ExitUsage, "no_pending_login", "No login has been started for profile "+e.ProfileName+".", "Run `tpfn auth login --start"+profileFlag(e)+"` first.")
	}
	p := &pendingLogin{}
	if err := json.Unmarshal(b, p); err != nil {
		return nil, err
	}
	if time.Now().After(p.ExpiresAt) {
		_ = os.Remove(path)
		return nil, output.New(output.ExitAuth, "expired_token", "The login code expired before it was approved.", "Run `tpfn auth login --start"+profileFlag(e)+"` again.")
	}
	e.Host = p.Host
	return p, nil
}

// dryRunDone prints a dry-run request and ends the command successfully.
func dryRunDone(e *Env, dry *api.DryRunRequest) error {
	p := *e.P
	p.Fields = nil // --fields is for results, not for the request shown
	if err := p.JSON(dry); err != nil {
		return err
	}
	return errDryRun
}

var errDryRun = errors.New("dry run")

func finishLogin(ctx context.Context, e *Env, p *pendingLogin) error {
	client := &api.Client{Host: p.Host}
	interval := time.Duration(p.Interval) * time.Second
	var tok tokenResponse
	for {
		if time.Now().After(p.ExpiresAt) {
			return output.New(output.ExitAuth, "expired_token", "The login code expired before it was approved.", "Run `tpfn auth login` again.")
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(interval):
		}
		_, err := client.Do(ctx, &api.Request{Method: "POST", Path: "/api/publisher/v1/oauth/token", Form: url.Values{
			"grant_type":  {"urn:ietf:params:oauth:grant-type:device_code"},
			"device_code": {p.DeviceCode},
			"client_id":   {"tpfn"},
		}}, &tok)
		if err == nil {
			break
		}
		var oe *output.Error
		if !errors.As(err, &oe) || oe.Status != 400 {
			return err
		}
		switch oe.Code {
		case "authorization_pending":
			continue
		case "slow_down":
			interval += 5 * time.Second
			continue
		case "access_denied":
			removePending(p.Profile)
			return output.New(output.ExitAuth, "access_denied", "The login was denied in the Publisher Console.", "")
		case "expired_token":
			removePending(p.Profile)
			return output.New(output.ExitAuth, "expired_token", "The login code expired before it was approved.", "Run `tpfn auth login` again.")
		default:
			removePending(p.Profile)
			return output.New(output.ExitAuth, oe.Code, "The login failed: "+oe.Code, "Run `tpfn auth login` again.")
		}
	}
	removePending(p.Profile)
	creds, err := e.Creds()
	if err != nil {
		return err
	}
	creds.AccessToken, creds.RefreshToken, creds.TokenKind = tok.AccessToken, tok.RefreshToken, "oauth"
	creds.ExpiresAt = time.Now().Add(time.Duration(tok.ExpiresIn) * time.Second)
	return saveLogin(ctx, e, creds)
}

func removePending(profile string) {
	if path, err := pendingPath(profile); err == nil {
		_ = os.Remove(path)
	}
}

func loginWithToken(ctx context.Context, e *Env) error {
	b, err := io.ReadAll(io.LimitReader(os.Stdin, 4096))
	if err != nil {
		return err
	}
	token := strings.TrimSpace(string(b))
	if !strings.HasPrefix(token, "tpfn_pat_") {
		return output.Usage("stdin does not hold a publisher token (it starts with tpfn_pat_)", "Issue one in the Publisher Console under \"CLI (tpfn) & tokens\".")
	}
	creds, err := e.Creds()
	if err != nil {
		return err
	}
	creds.AccessToken, creds.RefreshToken, creds.TokenKind = token, "", "publisher-token"
	return saveLogin(ctx, e, creds)
}

// saveLogin checks the token with /me, then saves it and the profile.
func saveLogin(ctx context.Context, e *Env, creds *secret.Credentials) error {
	if err := e.NeedHost(); err != nil {
		return err
	}
	var me meResponse
	client := &api.Client{Host: e.Host, Authorization: "Bearer " + creds.AccessToken}
	if _, err := client.Do(ctx, &api.Request{Method: "GET", Path: "/api/publisher/v1/me"}, &me); err != nil {
		return err
	}
	if creds.TokenKind == "publisher-token" {
		creds.ExpiresAt = me.Token.ExpiresAt
	}
	// App credentials saved for another host must not be sent to this one
	if len(creds.Apps) > 0 && e.SavedHost() != e.Host {
		e.P.Warn("profile %s now logs in to %s; the app credentials saved for %s are removed", e.ProfileName, e.Host, e.SavedHost())
		creds.Apps = nil
	}
	if err := e.SaveCreds(creds); err != nil {
		return err
	}
	if err := e.EnsureProfile(me.Email); err != nil {
		return err
	}
	store, _ := e.Store()
	return e.P.JSON(map[string]any{
		"loggedIn":   true,
		"profile":    e.ProfileName,
		"host":       e.Host,
		"email":      me.Email,
		"publishers": me.Publishers,
		"tokenKind":  creds.TokenKind,
		"storedIn":   store.Backend(),
	})
}

func browserURLAllowed(u, host string) bool {
	pu, err := url.Parse(u)
	hu, herr := url.Parse(host)
	return err == nil && herr == nil && (pu.Scheme == "https" || pu.Scheme == "http") && pu.Scheme == hu.Scheme && pu.Host == hu.Host
}

// openBrowser opens the verification URL the server sent. Only an http(s) URL
// on the host tpfn talks to is opened, so that a bad answer cannot make the
// OS open something else (a file, another program's URL scheme).
func openBrowser(u, host string) {
	if !browserURLAllowed(u, host) {
		return
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", u)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", u)
	default:
		if os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
			return
		}
		cmd = exec.Command("xdg-open", u)
	}
	_ = cmd.Start()
}

func authLogoutCmd(g *Globals) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "logout",
		Short: "Revoke the profile's login and remove it from this computer",
		Long:  "Revoke the profile's Publisher Console login on TapFun and delete it locally. Saved app credentials stay; remove everything with `tpfn auth delete <profile>`.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			e, err := loadEnv(g)
			if err != nil {
				return err
			}
			creds, err := e.Creds()
			if err != nil {
				return err
			}
			revoked := false
			if creds.TokenKind == "oauth" && creds.RefreshToken != "" && e.SavedHost() != "" {
				// revoke it where it was issued, whatever --host / TAPFUN_HOST say
				client := &api.Client{Host: e.SavedHost()}
				if _, err := client.Do(cmd.Context(), &api.Request{Method: "POST", Path: "/api/publisher/v1/oauth/revoke",
					Form: url.Values{"token": {creds.RefreshToken}}}, nil); err != nil {
					e.P.Warn("could not revoke the login on TapFun (%v); it is removed locally. Revoke it in the Publisher Console under \"CLI (tpfn) & tokens\".", err)
				} else {
					revoked = true
				}
			}
			had := creds.AccessToken != ""
			creds.AccessToken, creds.RefreshToken, creds.TokenKind, creds.ExpiresAt = "", "", "", time.Time{}
			store, _ := e.Store()
			if creds.Empty() {
				err = store.Delete(e.ProfileName)
			} else {
				err = store.Set(e.ProfileName, creds)
			}
			if err != nil {
				return err
			}
			return e.P.JSON(map[string]any{"profile": e.ProfileName, "loggedOut": had, "revokedOnServer": revoked})
		},
	}
	return with(cmd, &Schema{API: "publisher", Method: "POST", Path: "/api/publisher/v1/oauth/revoke", BodyType: "form",
		Body: []Param{{Name: "token", Type: "string", Required: true, Desc: "the refresh token"}}}, "logout sign out revoke")
}

func authStatusCmd(g *Globals) *cobra.Command {
	var offline bool
	cmd := &cobra.Command{
		Use:     "status",
		Aliases: []string{"whoami"},
		Short:   "Show which profile, host and credentials tpfn would use, and why",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			e, err := loadEnv(g)
			if err != nil {
				return err
			}
			store, err := e.Store()
			if err != nil {
				return err
			}
			creds, err := e.Creds()
			if err != nil {
				return err
			}
			dir, _ := config.Dir()
			pub := map[string]any{"authenticated": false}
			envToken := strings.TrimSpace(os.Getenv("TAPFUN_PUBLISHER_TOKEN")) != ""
			switch {
			case envToken:
				pub = map[string]any{"authenticated": true, "source": "TAPFUN_PUBLISHER_TOKEN", "kind": "publisher-token"}
			case creds.AccessToken != "":
				pub = map[string]any{"authenticated": true, "source": "profile " + e.ProfileName, "kind": creds.TokenKind}
				if creds.TokenKind == "publisher-token" && !creds.ExpiresAt.IsZero() {
					pub["expiresAt"] = creds.ExpiresAt
				}
			}
			if pub["authenticated"] == true && !offline {
				var me meResponse
				if err := e.Publisher(cmd.Context(), &api.Request{Method: "GET", Path: "/me"}, &me); err != nil {
					var oe *output.Error
					if errors.As(err, &oe) {
						pub["valid"] = false
						pub["error"] = oe
					} else {
						return err
					}
				} else {
					pub["valid"] = true
					pub["email"] = me.Email
					pub["publishers"] = me.Publishers
					pub["token"] = me.Token
				}
			}
			apps := []map[string]any{}
			if v := os.Getenv("TAPFUN_BEARER_TOKEN"); v != "" {
				id, _, _ := strings.Cut(v, "_")
				apps = append(apps, map[string]any{"appId": id, "source": "TAPFUN_BEARER_TOKEN", "bearerToken": true, "sigKey": os.Getenv("TAPFUN_SIG_KEY") != ""})
			}
			for id, a := range creds.Apps {
				apps = append(apps, map[string]any{"appId": id, "path": a.Path, "source": "profile " + e.ProfileName, "bearerToken": a.BearerToken != "", "sigKey": a.SigKey != ""})
			}
			var harness any
			if h := agent.Detect(); h != nil {
				harness = h
			}
			return e.P.JSON(map[string]any{
				"profile":         map[string]any{"name": e.ProfileName, "source": e.ProfileSource, "exists": e.Profile != nil},
				"host":            map[string]any{"value": e.Host, "source": e.HostSource},
				"publisherApi":    pub,
				"appCredentials":  apps,
				"credentialStore": store.Backend(),
				"configDir":       dir,
				"agent":           harness,
			})
		},
	}
	cmd.Flags().BoolVar(&offline, "offline", false, "do not call TapFun to check the token")
	return with(cmd, &Schema{API: "publisher", Method: "GET", Path: "/api/publisher/v1/me", Auth: publisherAuth()},
		"whoami status credentials which account logged in token check profile host")
}

func authListCmd(g *Globals) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List profiles and the directories bound to them",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			e, err := loadEnv(g)
			if err != nil {
				return err
			}
			store, err := e.Store()
			if err != nil {
				return err
			}
			out := []map[string]any{}
			for _, n := range e.Cfg.Names() {
				p := e.Cfg.Profiles[n]
				c, _ := store.Get(n)
				host := p.Host
				dirs := []string{}
				for d, b := range e.Cfg.Bindings {
					if b == n {
						dirs = append(dirs, d)
					}
				}
				out = append(out, map[string]any{
					"name": n, "host": host, "email": p.Email, "loggedIn": c != nil && c.AccessToken != "",
					"default": n == e.Cfg.Default(), "active": n == e.ProfileName, "boundDirectories": dirs,
				})
			}
			return e.P.JSON(map[string]any{"profiles": out})
		},
	}
	return with(cmd, &Schema{API: "local"}, "profiles list accounts environments")
}

func authDeleteCmd(g *Globals) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "delete <profile>",
		Short: "Delete a profile, its saved credentials and its directory bindings",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			e, err := loadEnv(g)
			if err != nil {
				return err
			}
			name := args[0]
			if _, ok := e.Cfg.Profiles[name]; !ok {
				return output.New(output.ExitNotFound, "profile_not_found", "No profile named "+name+".", "Run `tpfn auth list`.")
			}
			if err := e.Confirm(fmt.Sprintf("Delete profile %s and its saved credentials?", name)); err != nil {
				return err
			}
			store, err := e.Store()
			if err != nil {
				return err
			}
			if c, err := store.Get(name); err == nil && c.TokenKind == "oauth" && c.RefreshToken != "" {
				if host := e.Cfg.Profiles[name].Host; host != "" {
					client := &api.Client{Host: host}
					_, _ = client.Do(cmd.Context(), &api.Request{Method: "POST", Path: "/api/publisher/v1/oauth/revoke", Form: url.Values{"token": {c.RefreshToken}}}, nil)
				}
			}
			if err := store.Delete(name); err != nil {
				return err
			}
			e.Cfg.RemoveProfile(name)
			if err := e.Cfg.Save(); err != nil {
				return err
			}
			return e.P.JSON(map[string]any{"deleted": name})
		},
	}
	return with(cmd, &Schema{API: "local"}, "remove profile delete credentials")
}

func authActivateCmd(g *Globals) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "activate <profile> [directory]",
		Short: "Bind a profile to a directory (default: the current one) so commands there use it",
		Long:  "Bind a profile to a directory. Commands run in that directory or below use the profile unless --profile or TPFN_PROFILE says otherwise. Use it to give a project (and the agent working in it) its own environment, e.g. the test environment.",
		Args:  cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			e, err := loadEnv(g)
			if err != nil {
				return err
			}
			if _, ok := e.Cfg.Profiles[args[0]]; !ok {
				return output.New(output.ExitNotFound, "profile_not_found", "No profile named "+args[0]+".", "Create it with `tpfn auth login --profile "+args[0]+" --host <host>`.")
			}
			dir := "."
			if len(args) == 2 {
				dir = args[1]
			}
			if err := e.Cfg.Bind(dir, args[0]); err != nil {
				return err
			}
			if err := e.Cfg.Save(); err != nil {
				return err
			}
			abs, _ := filepath.Abs(dir)
			return e.P.JSON(map[string]any{"profile": args[0], "directory": abs})
		},
	}
	return with(cmd, &Schema{API: "local"}, "bind directory project profile switch environment test production")
}

func authDeactivateCmd(g *Globals) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "deactivate [directory]",
		Short: "Remove the profile binding of a directory (default: the current one)",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			e, err := loadEnv(g)
			if err != nil {
				return err
			}
			dir := "."
			if len(args) == 1 {
				dir = args[0]
			}
			had, err := e.Cfg.Unbind(dir)
			if err != nil {
				return err
			}
			if err := e.Cfg.Save(); err != nil {
				return err
			}
			abs, _ := filepath.Abs(dir)
			return e.P.JSON(map[string]any{"directory": abs, "removed": had})
		},
	}
	return with(cmd, &Schema{API: "local"}, "unbind directory profile")
}
