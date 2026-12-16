package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/textproto"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
	"github.com/tapfuncojp/tapfun-cli/internal/api"
	"github.com/tapfuncojp/tapfun-cli/internal/output"
)

// webapiCmd groups the Web API (/api/v1). It authenticates with the app's Bearer
// token, as your game server or exe does. (Most other commands use the
// Publisher API with the publisher's login or publisher token.)
func webapiCmd(g *Globals) *cobra.Command {
	c := &cobra.Command{
		Use:        "webapi",
		SuggestFor: []string{"api"},
		Short:      "Call the Web API (/api/v1) with an app's Bearer token, as your game server does",
		Long: agentBanner + `
Call the Web API with the app's Bearer token (<AppID>_<apiKey>), from
TAPFUN_BEARER_TOKEN or saved with tpfn apps credentials <app> --save.
The spec: https://tapfun.dev/en/webapp/#web-api (tpfn docs get webapp#web-api).`,
	}
	c.AddCommand(apiCreateSessionCmd(g), apiPurchasesCmd(g), apiSubscriptionCmd(g), apiSubscriptionEventsCmd(g),
		apiViaCmd(g), apiPhotosCmd(g), apiLeaderboardCmd(g), apiCustomEventCmd(g))
	return c
}

func webSchema(method, path string, params []Param, bodyType string, docs string) *Schema {
	s := &Schema{API: "web", Method: method, Path: "/api/v1" + path, Auth: webAuth(), Docs: docs, BodyType: bodyType}
	if method == "GET" {
		s.Query = params
	} else {
		s.Body = params
	}
	return s
}

func runWeb(g *Globals, r func() *api.Request) func(*cobra.Command, []string) error {
	return func(cmd *cobra.Command, args []string) error {
		e, err := loadEnv(g)
		if err != nil {
			return err
		}
		var out json.RawMessage
		if err := e.WebAPI(cmd.Context(), r(), &out); err != nil {
			return err
		}
		return e.P.JSON(out)
	}
}

// setIf adds the flag's value when it was given.
func setIf(cmd *cobra.Command, v url.Values, flag, key, val string) {
	if cmd.Flags().Changed(flag) {
		v.Set(key, val)
	}
}

func apiCreateSessionCmd(g *Globals) *cobra.Command {
	var token string
	cmd := &cobra.Command{
		Use:   "create-session",
		Short: "Web App: exchange the {token} from the launch URL for the TapFun user ID",
		Args:  cobra.NoArgs,
	}
	cmd.RunE = runWeb(g, func() *api.Request {
		return &api.Request{Method: "POST", Path: "/create_session", JSON: map[string]string{"token": token}}
	})
	cmd.Flags().StringVar(&token, "token", "", "the {token} value passed in the launch URL (valid 180 seconds)")
	_ = cmd.MarkFlagRequired("token")
	return with(cmd, webSchema("POST", "/create_session", []Param{{Name: "token", Type: "string", Required: true, Flag: "--token"}}, "json", "https://tapfun.dev/en/webapp/#api-create-session"),
		"create session token user id login web app launch authenticate player")
}

func apiPurchasesCmd(g *Globals) *cobra.Command {
	c := &cobra.Command{Use: "purchases", Short: "Item purchases of your app"}
	var user, key, tran, next string
	var limit int
	list := &cobra.Command{Use: "list", Short: "List item purchases, newest first (page with --next)", Args: cobra.NoArgs}
	list.RunE = func(cmd *cobra.Command, args []string) error {
		q := url.Values{"limit": {strconv.Itoa(limit)}}
		setIf(cmd, q, "user", "userId", user)
		setIf(cmd, q, "key", "key", key)
		setIf(cmd, q, "tran", "tran", tran)
		setIf(cmd, q, "next", "nextKey", next)
		return runWeb(g, func() *api.Request { return &api.Request{Method: "GET", Path: "/purchases", Query: q} })(cmd, args)
	}
	f := list.Flags()
	f.StringVar(&user, "user", "", "TapFun user ID")
	f.StringVar(&key, "key", "", "purchase key")
	f.StringVar(&tran, "tran", "", "your transaction ID")
	f.IntVar(&limit, "limit", 10, "1-100")
	f.StringVar(&next, "next", "", "nextKey from the previous page")
	c.AddCommand(with(list, webSchema("GET", "/purchases", []Param{
		{Name: "userId", Type: "string", Flag: "--user"}, {Name: "key", Type: "string", Flag: "--key"}, {Name: "tran", Type: "string", Flag: "--tran"},
		{Name: "limit", Type: "integer", Flag: "--limit"}, {Name: "nextKey", Type: "string", Flag: "--next"}}, "", "https://tapfun.dev/en/webapp/#api-purchases"),
		"purchases item purchase history sales transactions callback success tran"))
	return c
}

func apiSubscriptionCmd(g *Globals) *cobra.Command {
	c := &cobra.Command{Use: "subscription", Short: "A player's subscription to your app"}
	var user string
	get := &cobra.Command{Use: "get", Short: "Whether a player is subscribed, and until when", Args: cobra.NoArgs}
	get.RunE = func(cmd *cobra.Command, args []string) error {
		return runWeb(g, func() *api.Request {
			return &api.Request{Method: "GET", Path: "/subscription", Query: url.Values{"userId": {user}}}
		})(cmd, args)
	}
	get.Flags().StringVar(&user, "user", "", "TapFun user ID")
	_ = get.MarkFlagRequired("user")
	c.AddCommand(with(get, webSchema("GET", "/subscription", []Param{{Name: "userId", Type: "string", Required: true, Flag: "--user"}}, "", "https://tapfun.dev/en/webapp/#api-subscription"),
		"subscription subscribed member expires"))
	return c
}

func apiSubscriptionEventsCmd(g *Globals) *cobra.Command {
	c := &cobra.Command{Use: "subscription-events", Short: "Subscription notifications and their callback results"}
	var user, key, event, next string
	var limit int
	list := &cobra.Command{Use: "list", Short: "List subscription notifications, newest first", Args: cobra.NoArgs}
	list.RunE = func(cmd *cobra.Command, args []string) error {
		q := url.Values{"limit": {strconv.Itoa(limit)}}
		setIf(cmd, q, "user", "userId", user)
		setIf(cmd, q, "key", "key", key)
		setIf(cmd, q, "event", "event", event)
		setIf(cmd, q, "next", "nextKey", next)
		return runWeb(g, func() *api.Request { return &api.Request{Method: "GET", Path: "/subscription_events", Query: q} })(cmd, args)
	}
	f := list.Flags()
	f.StringVar(&user, "user", "", "TapFun user ID")
	f.StringVar(&key, "key", "", "notification key")
	f.StringVar(&event, "event", "", "subscriptionStart, subscriptionRenew or subscriptionEnd")
	f.IntVar(&limit, "limit", 10, "1-100")
	f.StringVar(&next, "next", "", "nextKey from the previous page")
	c.AddCommand(with(list, webSchema("GET", "/subscription_events", []Param{
		{Name: "userId", Type: "string", Flag: "--user"}, {Name: "key", Type: "string", Flag: "--key"}, {Name: "event", Type: "string", Flag: "--event"},
		{Name: "limit", Type: "integer", Flag: "--limit"}, {Name: "nextKey", Type: "string", Flag: "--next"}}, "", "https://tapfun.dev/en/webapp/#api-subscription-events"),
		"subscription events notifications renew end start callback result missed"))
	return c
}

func apiViaCmd(g *Globals) *cobra.Command {
	var user, publisherUser string
	cmd := &cobra.Command{Use: "via-publisher-user", Short: "Ubitus: record your own user ID for a TapFun user (publisher-referred user)", Args: cobra.NoArgs}
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		return runWeb(g, func() *api.Request {
			return &api.Request{Method: "POST", Path: "/via-publisher-user", Form: url.Values{"userId": {user}, "publisherUserId": {publisherUser}}}
		})(cmd, args)
	}
	cmd.Flags().StringVar(&user, "user", "", "TapFun user ID")
	cmd.Flags().StringVar(&publisherUser, "publisher-user", "", "your user ID (up to 255 bytes)")
	_ = cmd.MarkFlagRequired("user")
	_ = cmd.MarkFlagRequired("publisher-user")
	return with(cmd, webSchema("POST", "/via-publisher-user", []Param{{Name: "userId", Type: "string", Required: true, Flag: "--user"},
		{Name: "publisherUserId", Type: "string", Required: true, Flag: "--publisher-user"}}, "form", ""),
		"via publisher user referral ubitus link account")
}

func apiPhotosCmd(g *Globals) *cobra.Command {
	c := &cobra.Command{Use: "photos", Short: "Save images to a player's TapFun photos"}
	var user, file string
	upload := &cobra.Command{Use: "upload", Short: "Save an image (PNG, JPEG or WebP, up to 10 MB) to a player's photos", Args: cobra.NoArgs}
	upload.RunE = func(cmd *cobra.Command, args []string) error {
		data, err := os.ReadFile(file)
		if err != nil {
			return output.New(output.ExitUsage, "file", err.Error(), "")
		}
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		h := textproto.MIMEHeader{}
		h.Set("Content-Disposition", `form-data; name="file"; filename="`+strings.ReplaceAll(filepath.Base(file), `"`, "")+`"`)
		h.Set("Content-Type", imageType(file))
		w, _ := mw.CreatePart(h)
		_, _ = io.Copy(w, bytes.NewReader(data))
		_ = mw.Close()
		return runWeb(g, func() *api.Request {
			return &api.Request{Method: "POST", Path: "/photos", Query: url.Values{"userId": {user}}, Body: &buf, ContentType: mw.FormDataContentType()}
		})(cmd, args)
	}
	upload.Flags().StringVar(&user, "user", "", "TapFun user ID")
	upload.Flags().StringVar(&file, "file", "", "image file")
	_ = upload.MarkFlagRequired("user")
	_ = upload.MarkFlagRequired("file")
	c.AddCommand(with(upload, webSchema("POST", "/photos?userId={userId}", []Param{{Name: "file", Type: "file", Required: true, Flag: "--file"}}, "multipart", "https://tapfun.dev/en/cloudgaming/#api-photos"),
		"photos screenshot image upload album"))
	return c
}

func imageType(name string) string {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".webp":
		return "image/webp"
	case ".gif":
		return "image/gif"
	case ".svg":
		return "image/svg+xml"
	}
	return "application/octet-stream"
}

func apiLeaderboardCmd(g *Globals) *cobra.Command {
	c := &cobra.Command{Use: "leaderboard", Short: "Read and write leaderboard entries"}
	var name, sort, user, note string
	var around, offset, limit int
	var score float64
	var force bool
	list := &cobra.Command{Use: "list", Short: "Read entries (top N, or around a player with --user --around)", Args: cobra.NoArgs}
	list.RunE = func(cmd *cobra.Command, args []string) error {
		q := url.Values{"name": {name}}
		setIf(cmd, q, "sort", "sort", sort)
		setIf(cmd, q, "user", "userId", user)
		setIf(cmd, q, "around", "arround", strconv.Itoa(around))
		setIf(cmd, q, "offset", "offset", strconv.Itoa(offset))
		setIf(cmd, q, "limit", "limit", strconv.Itoa(limit))
		return runWeb(g, func() *api.Request { return &api.Request{Method: "GET", Path: "/leaderboard/entries", Query: q} })(cmd, args)
	}
	lf := list.Flags()
	lf.StringVar(&name, "name", "", "leaderboard name")
	lf.StringVar(&sort, "sort", "", "asc or desc")
	lf.StringVar(&user, "user", "", "TapFun user ID")
	lf.IntVar(&around, "around", 0, "with --user: entries around the player (1-100)")
	lf.IntVar(&offset, "offset", 0, "offset")
	lf.IntVar(&limit, "limit", 0, "how many (up to 1000)")
	_ = list.MarkFlagRequired("name")

	post := &cobra.Command{Use: "post", Short: "Write a player's score (keeps the better score unless --force-score)", Args: cobra.NoArgs}
	post.RunE = func(cmd *cobra.Command, args []string) error {
		form := url.Values{"name": {name}, "userId": {user}, "score": {strconv.FormatFloat(score, 'f', -1, 64)}}
		setIf(cmd, form, "note", "note", note)
		if force {
			form.Set("force", "1")
		}
		return runWeb(g, func() *api.Request { return &api.Request{Method: "POST", Path: "/leaderboard/entries", Form: form} })(cmd, args)
	}
	pf := post.Flags()
	pf.StringVar(&name, "name", "", "leaderboard name ([0-9a-zA-Z_-], up to 64)")
	pf.StringVar(&user, "user", "", "TapFun user ID")
	pf.Float64Var(&score, "score", 0, "score (0 or more)")
	pf.StringVar(&note, "note", "", "note (up to 8192 characters)")
	pf.BoolVar(&force, "force-score", false, "overwrite even if the new score is worse")
	for _, f := range []string{"name", "user", "score"} {
		_ = post.MarkFlagRequired(f)
	}

	del := &cobra.Command{Use: "delete", Short: "Delete a player's entry", Args: cobra.NoArgs}
	del.RunE = func(cmd *cobra.Command, args []string) error {
		return runWeb(g, func() *api.Request {
			return &api.Request{Method: "POST", Path: "/leaderboard/entries/delete", Form: url.Values{"name": {name}, "userId": {user}}}
		})(cmd, args)
	}
	df := del.Flags()
	df.StringVar(&name, "name", "", "leaderboard name")
	df.StringVar(&user, "user", "", "TapFun user ID")
	_ = del.MarkFlagRequired("name")
	_ = del.MarkFlagRequired("user")

	docs := "https://tapfun.dev/en/webapp/#web-api"
	c.AddCommand(
		with(list, webSchema("GET", "/leaderboard/entries", []Param{{Name: "name", Type: "string", Required: true, Flag: "--name"}, {Name: "sort", Type: "string", Flag: "--sort"},
			{Name: "userId", Type: "string", Flag: "--user"}, {Name: "arround", Type: "integer", Flag: "--around", Desc: "spelled arround in the API"},
			{Name: "offset", Type: "integer", Flag: "--offset"}, {Name: "limit", Type: "integer", Flag: "--limit"}}, "", docs), "leaderboard ranking scores top read list"),
		with(post, webSchema("POST", "/leaderboard/entries", []Param{{Name: "name", Type: "string", Required: true, Flag: "--name"}, {Name: "userId", Type: "string", Required: true, Flag: "--user"},
			{Name: "score", Type: "number", Required: true, Flag: "--score"}, {Name: "note", Type: "string", Flag: "--note"}, {Name: "force", Type: "1", Flag: "--force-score"}}, "form", docs), "leaderboard post score submit ranking write"),
		with(del, webSchema("POST", "/leaderboard/entries/delete", []Param{{Name: "name", Type: "string", Required: true, Flag: "--name"}, {Name: "userId", Type: "string", Required: true, Flag: "--user"}}, "form", docs), "leaderboard delete entry remove score"),
	)
	return c
}

func apiCustomEventCmd(g *Globals) *cobra.Command {
	var user string
	var data []string
	cmd := &cobra.Command{
		Use:     "custom-event",
		Short:   "Cloud gaming: send a client API request to a player's browser, as the exe does",
		Long:    "Send a client API request (e.g. req=showText) to the browser of a player who is playing now, the way your exe does with POST /api/v1/custom_event. Useful to test the client API without the exe. Answers go to the exe over UDP, not to tpfn.",
		Example: `  tpfn webapi custom-event --user PLYR... --data req=showText --data text=hello`,
		Args:    cobra.NoArgs,
	}
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		form := url.Values{}
		for _, kv := range data {
			k, v, ok := strings.Cut(kv, "=")
			if !ok {
				return output.Usage("--data needs key=value: "+kv, "")
			}
			form.Add(k, v)
		}
		if form.Get("req") == "" {
			return output.Usage("--data req=<client API name> is required", "e.g. --data req=getPlayerEnvironment")
		}
		return runWeb(g, func() *api.Request {
			return &api.Request{Method: "POST", Path: "/custom_event", Query: url.Values{"userId": {user}}, Form: form}
		})(cmd, args)
	}
	cmd.Flags().StringVar(&user, "user", "", "TapFun user ID of a player who is playing now")
	cmd.Flags().StringArrayVar(&data, "data", nil, "request field as key=value (repeatable; req is required)")
	_ = cmd.MarkFlagRequired("user")
	return with(cmd, webSchema("POST", "/custom_event?userId={userId}", []Param{{Name: "req", Type: "string", Required: true, Flag: "--data req=..."}, {Name: "<field>", Type: "string", Flag: "--data key=value"}}, "form", "https://tapfun.dev/en/cloudgaming/#client-api-transport"),
		"custom event client api send request exe udp showText openUrl test")
}
