package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/tapfuncojp/tapfun-cli/internal/api"
	"github.com/tapfuncojp/tapfun-cli/internal/config"
	"github.com/tapfuncojp/tapfun-cli/internal/output"
	"github.com/tapfuncojp/tapfun-cli/internal/secret"
)

// Env is everything a command needs, resolved from flags, environment
// variables and the config, with where each value came from.
type Env struct {
	G   *Globals
	Cfg *config.Config
	P   *output.Printer

	ProfileName   string
	ProfileSource string
	Profile       *config.Profile // nil when the profile does not exist yet

	Host       string
	HostSource string

	store secret.Store
}

func loadEnv(g *Globals) (*Env, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, output.New(output.ExitError, "config", err.Error(), "Fix or delete the config file.")
	}
	e := &Env{G: g, Cfg: cfg, P: output.Std}

	switch {
	case g.Profile != "":
		e.ProfileName, e.ProfileSource = g.Profile, "--profile"
	case os.Getenv("TPFN_PROFILE") != "":
		e.ProfileName, e.ProfileSource = os.Getenv("TPFN_PROFILE"), "TPFN_PROFILE"
	default:
		wd, _ := os.Getwd()
		if p, dir := cfg.Bound(wd); p != "" {
			e.ProfileName, e.ProfileSource = p, "directory binding ("+dir+")"
		} else {
			e.ProfileName, e.ProfileSource = cfg.Default(), "default"
		}
	}
	if !config.ValidName(e.ProfileName) {
		return nil, output.Usage("invalid profile name: "+e.ProfileName, "Use letters, digits, '.', '_' and '-'.")
	}
	e.Profile = cfg.Profiles[e.ProfileName]

	host, src := "", ""
	switch {
	case g.Host != "":
		host, src = g.Host, "--host"
	case os.Getenv("TAPFUN_HOST") != "":
		host, src = os.Getenv("TAPFUN_HOST"), "TAPFUN_HOST"
	case e.Profile != nil && e.Profile.Host != "":
		host, src = e.Profile.Host, "profile "+e.ProfileName
	}
	// No host is built in: it is chosen at setup (tpfn auth login --host).
	// Commands that call TapFun ask for it with NeedHost.
	h, err := config.NormalizeHost(host)
	if err != nil {
		return nil, output.Usage(err.Error(), "Pass an origin such as https://<host>.")
	}
	e.Host, e.HostSource = h, src
	return e, nil
}

// Store opens the credential store on first use.
func (e *Env) Store() (secret.Store, error) {
	if e.store == nil {
		s, err := secret.Open()
		if err != nil {
			return nil, output.New(output.ExitError, "credential_store", err.Error(), "Unset TPFN_KEYRING to fall back to a file.")
		}
		e.store = s
	}
	return e.store, nil
}

// Creds returns the stored credentials of the current profile (never nil).
func (e *Env) Creds() (*secret.Credentials, error) {
	s, err := e.Store()
	if err != nil {
		return nil, err
	}
	c, err := s.Get(e.ProfileName)
	if err != nil {
		return nil, output.New(output.ExitError, "credential_store", err.Error(), "")
	}
	return c, nil
}

// SaveCreds stores credentials for the current profile and makes sure the
// profile exists in the config with the current host.
func (e *Env) SaveCreds(c *secret.Credentials) error {
	s, err := e.Store()
	if err != nil {
		return err
	}
	if err := s.Set(e.ProfileName, c); err != nil {
		return output.New(output.ExitError, "credential_store", err.Error(), "")
	}
	return nil
}

// EnsureProfile creates the profile if needed and records the host.
func (e *Env) EnsureProfile(email string) error {
	p := e.Cfg.Profiles[e.ProfileName]
	if p == nil {
		p = &config.Profile{}
		e.Cfg.Profiles[e.ProfileName] = p
	}
	p.Host = e.Host
	if email != "" {
		p.Email = email
	}
	e.Profile = p
	return e.Cfg.Save()
}

// SavedHost is the host the profile's saved login and app credentials belong
// to ("" when the profile names none).
func (e *Env) SavedHost() string {
	if e.Profile != nil {
		return e.Profile.Host
	}
	return ""
}

// placeholderHost is shown by --dry-run when no host is set.
const placeholderHost = "https://<host>"

// NeedHost makes sure a TapFun host is set before calling TapFun. tpfn has
// no default host: it is given once at setup and kept in the profile.
func (e *Env) NeedHost() error {
	if e.Host != "" {
		return nil
	}
	if e.G.DryRun {
		e.Host, e.HostSource = placeholderHost, "dry-run"
		return nil
	}
	return output.New(output.ExitUsage, "no_host", "No TapFun host is set for profile "+e.ProfileName+".",
		"Set it up once with `tpfn auth login --host <TapFun host>` (the host TapFun gave you); it is kept in the profile. Or pass --host / set TAPFUN_HOST.")
}

// checkSavedHost refuses to send the profile's saved credentials to a host
// other than the one they were saved for (--host or TAPFUN_HOST may point
// anywhere, for example from a project's .envrc).
func (e *Env) checkSavedHost() error {
	if h := e.SavedHost(); h != e.Host {
		return output.New(output.ExitAuth, "host_mismatch",
			fmt.Sprintf("The credentials saved in profile %s are for %s, not %s. tpfn does not send them to another host.", e.ProfileName, h, e.Host),
			fmt.Sprintf("Use a profile for %s (tpfn auth login --profile <name> --host %s), or drop --host / TAPFUN_HOST to use %s.", e.Host, e.Host, h))
	}
	return nil
}

// PublisherToken returns the bearer token for the Publisher API and where it
// came from. OAuth tokens that are about to expire are refreshed.
func (e *Env) PublisherToken(ctx context.Context, forceRefresh bool) (token, source string, err error) {
	if t := strings.TrimSpace(os.Getenv("TAPFUN_PUBLISHER_TOKEN")); t != "" {
		return t, "TAPFUN_PUBLISHER_TOKEN", nil
	}
	if e.G.DryRun {
		return "<token>", "dry-run", nil
	}
	c, err := e.Creds()
	if err != nil {
		return "", "", err
	}
	if c.AccessToken == "" {
		return "", "", output.New(output.ExitAuth, "not_logged_in",
			"No Publisher API credentials for profile "+e.ProfileName+" ("+e.Host+").",
			"Run `tpfn auth login` (agents: `tpfn auth login --start`, show the URL to the user, then `tpfn auth login --finish`), or set TAPFUN_PUBLISHER_TOKEN.")
	}
	if err := e.checkSavedHost(); err != nil {
		return "", "", err
	}
	source = "profile " + e.ProfileName
	if c.TokenKind == "oauth" && c.RefreshToken != "" && (forceRefresh || time.Until(c.ExpiresAt) < time.Minute) {
		if err := e.refresh(ctx, c); err != nil {
			return "", "", err
		}
	}
	return c.AccessToken, source, nil
}

func (e *Env) refresh(ctx context.Context, c *secret.Credentials) error {
	var tok tokenResponse
	client := &api.Client{Host: e.Host}
	_, err := client.Do(ctx, &api.Request{
		Method: "POST", Path: "/api/publisher/v1/oauth/token",
		Form: url.Values{"grant_type": {"refresh_token"}, "refresh_token": {c.RefreshToken}},
	}, &tok)
	if err != nil {
		var oe *output.Error
		if errors.As(err, &oe) && oe.Status == 400 {
			return output.New(output.ExitAuth, "login_expired",
				"The login of profile "+e.ProfileName+" has expired or was revoked.",
				"Run `tpfn auth login` again.")
		}
		return err
	}
	c.AccessToken, c.RefreshToken = tok.AccessToken, tok.RefreshToken
	c.ExpiresAt = time.Now().Add(time.Duration(tok.ExpiresIn) * time.Second)
	return e.SaveCreds(c)
}

// Publisher calls the Publisher API (/api/publisher/v1). When an OAuth access
// token turns out to be expired it refreshes once and retries.
func (e *Env) Publisher(ctx context.Context, r *api.Request, out any) error {
	if err := e.NeedHost(); err != nil {
		return err
	}
	r.Path = "/api/publisher/v1" + r.Path
	for attempt := 0; ; attempt++ {
		token, source, err := e.PublisherToken(ctx, attempt > 0)
		if err != nil {
			return err
		}
		client := &api.Client{Host: e.Host, Authorization: "Bearer " + token, DryRun: e.G.DryRun}
		dry, err := client.Do(ctx, r, out)
		if dry != nil {
			return dryRunDone(e, dry)
		}
		var oe *output.Error
		if attempt == 0 && errors.As(err, &oe) && oe.Code == "token_expired" && source != "TAPFUN_PUBLISHER_TOKEN" && rewind(r) {
			continue
		}
		return err
	}
}

// rewind makes the body of r readable again for a retry. It reports false
// when the body cannot be read again.
func rewind(r *api.Request) bool {
	if r.Body == nil {
		return true
	}
	s, ok := r.Body.(io.Seeker)
	if !ok {
		return false
	}
	_, err := s.Seek(0, io.SeekStart)
	return err == nil
}

// AppRef returns the app given by --app, TAPFUN_APP or the profile.
func (e *Env) AppRef(arg string) (string, error) {
	switch {
	case arg != "":
		return arg, nil
	case e.G.App != "":
		return e.G.App, nil
	case os.Getenv("TAPFUN_APP") != "":
		return os.Getenv("TAPFUN_APP"), nil
	case e.Profile != nil && e.Profile.App != "":
		return e.Profile.App, nil
	}
	return "", output.Usage("no app given", "Pass --app <app ID or path> (see `tpfn apps list`), or set TAPFUN_APP.")
}

// AppCreds returns the Web API bearer token and sigKey to use and where they
// came from. need says which of them the command requires.
type AppCreds struct {
	AppID        string
	BearerToken  string
	SigKey       string
	BearerSource string
	SigKeySource string
}

func (e *Env) AppCreds(needBearer, needSig bool) (*AppCreds, error) {
	ac := &AppCreds{}
	if v := strings.TrimSpace(os.Getenv("TAPFUN_BEARER_TOKEN")); v != "" {
		ac.BearerToken, ac.BearerSource = v, "TAPFUN_BEARER_TOKEN"
		ac.AppID, _, _ = strings.Cut(v, "_")
	}
	if v := strings.TrimSpace(os.Getenv("TAPFUN_SIG_KEY")); v != "" {
		ac.SigKey, ac.SigKeySource = v, "TAPFUN_SIG_KEY"
	}
	if (needBearer && ac.BearerToken == "") || (needSig && ac.SigKey == "") {
		if saved, key, err := e.savedApp(ac.AppID); err != nil {
			return nil, err
		} else if saved != nil {
			if ac.BearerToken == "" && saved.BearerToken != "" {
				ac.BearerToken, ac.BearerSource = saved.BearerToken, "profile "+e.ProfileName+" (app "+key+")"
				ac.AppID = key
			}
			if ac.SigKey == "" && saved.SigKey != "" {
				ac.SigKey, ac.SigKeySource = saved.SigKey, "profile "+e.ProfileName+" (app "+key+")"
			}
		}
	}
	if e.G.DryRun {
		if ac.BearerToken == "" {
			ac.BearerToken, ac.BearerSource = "<appId>_<apiKey>", "dry-run"
		}
		if ac.SigKey == "" {
			ac.SigKey, ac.SigKeySource = "<sigKey>", "dry-run"
		}
	}
	hint := "Set TAPFUN_BEARER_TOKEN and TAPFUN_SIG_KEY, or run `tpfn apps credentials <app> --save`."
	if needBearer && ac.BearerToken == "" {
		return nil, output.New(output.ExitAuth, "no_app_credentials", "No Bearer token for the Web API.", hint)
	}
	if needSig && ac.SigKey == "" {
		return nil, output.New(output.ExitAuth, "no_app_credentials", "No sigKey.", hint)
	}
	return ac, nil
}

// savedApp finds saved app credentials: by appID if given, else by --app,
// else the only saved app.
func (e *Env) savedApp(appID string) (*secret.AppCredentials, string, error) {
	c, err := e.Creds()
	if err != nil {
		return nil, "", err
	}
	if len(c.Apps) == 0 {
		return nil, "", nil
	}
	want := appID
	if want == "" {
		ref, _ := e.AppRef("")
		want = ref
	}
	if want != "" {
		if a, ok := c.Apps[want]; ok {
			return &a, want, nil
		}
		for id, a := range c.Apps {
			if a.Path == want {
				return &a, id, nil
			}
		}
		return nil, "", nil
	}
	if len(c.Apps) == 1 {
		for id, a := range c.Apps {
			return &a, id, nil
		}
	}
	return nil, "", output.Usage("credentials for several apps are saved; which one?", "Pass --app <app ID or path>.")
}

// WebAPI calls the Web API (/api/v1) with the app's bearer token.
func (e *Env) WebAPI(ctx context.Context, r *api.Request, out any) error {
	if err := e.NeedHost(); err != nil {
		return err
	}
	ac, err := e.AppCreds(true, false)
	if err != nil {
		return err
	}
	if strings.HasPrefix(ac.BearerSource, "profile ") {
		if err := e.checkSavedHost(); err != nil {
			return err
		}
	}
	r.Path = "/api/v1" + r.Path
	client := &api.Client{Host: e.Host, Authorization: "Bearer " + ac.BearerToken, DryRun: e.G.DryRun}
	dry, err := client.Do(ctx, r, out)
	if dry != nil {
		return dryRunDone(e, dry)
	}
	return err
}

// Confirm asks before a destructive action. Without a terminal it requires --force.
func (e *Env) Confirm(what string) error {
	if e.G.Force || e.G.DryRun {
		return nil
	}
	if !output.Interactive() {
		return output.New(output.ExitAborted, "confirmation_required", what+" Confirmation is needed.", "Add --force to do it without a terminal.")
	}
	ok, err := promptYesNo(what + " Continue? [y/N] ")
	if err != nil {
		return err
	}
	if !ok {
		return output.New(output.ExitAborted, "aborted", "Aborted.", "")
	}
	return nil
}

type tokenResponse struct {
	AccessToken  string `json:"access_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int    `json:"expires_in"`
	RefreshToken string `json:"refresh_token"`
	Email        string `json:"email"`
}
