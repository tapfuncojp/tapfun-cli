package cli

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"time"

	"github.com/spf13/cobra"
	"github.com/tapfuncojp/tapfun-cli/internal/api"
	"github.com/tapfuncojp/tapfun-cli/internal/output"
)

func savedataCmd(g *Globals) *cobra.Command {
	c := &cobra.Command{Use: "savedata", Short: "Download a player's save data (cloud gaming)"}
	var out string
	var urlOnly bool
	get := &cobra.Command{
		Use:   "get <userId>",
		Short: "Download a player's save data zip (at least an hour after the player quits)",
		Long:  "Download the save data TapFun keeps for a player (TapFun user ID) of a cloud gaming app. It is uploaded after the game ends; try at least an hour after the player quits. Find the user ID in the play screen log (?debugLog=1) or with tpfn events list.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			e, err := loadEnv(g)
			if err != nil {
				return err
			}
			ref, err := e.AppRef("")
			if err != nil {
				return err
			}
			var res struct {
				UserID string `json:"userId"`
				URL    string `json:"url"`
			}
			if err := e.Publisher(cmd.Context(), &api.Request{Method: "GET", Path: "/apps/" + url.PathEscape(ref) + "/savedata/" + url.PathEscape(args[0])}, &res); err != nil {
				return err
			}
			if urlOnly {
				return e.P.JSON(res)
			}
			if out == "" {
				out = args[0] + ".zip"
			}
			n, err := download(cmd, res.URL, out)
			if err != nil {
				return err
			}
			return e.P.JSON(map[string]any{"userId": args[0], "path": out, "bytes": n})
		},
	}
	get.Flags().StringVarP(&out, "output", "o", "", "file to write (default <userId>.zip)")
	get.Flags().BoolVar(&urlOnly, "url-only", false, "print a download URL instead of downloading")
	c.AddCommand(with(get, &Schema{API: "publisher", Method: "GET", Path: "/api/publisher/v1/apps/{app}/savedata/{userId}", Auth: publisherAuth(),
		Notes: []string{"Returns {userId, url}; tpfn then downloads url. 404 savedata_not_found when there is none yet."}, Docs: "https://tapfun.dev/en/cloudgaming/#runtime-save-data"},
		"save data savedata download player progress backup restore user"))
	return c
}

func download(cmd *cobra.Command, u, path string) (int64, error) {
	req, err := http.NewRequestWithContext(cmd.Context(), http.MethodGet, u, nil)
	if err != nil {
		return 0, err
	}
	res, err := (&http.Client{Timeout: 30 * time.Minute}).Do(req)
	if err != nil {
		return 0, output.New(output.ExitNetwork, "network", err.Error(), "")
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		return 0, output.New(output.ExitAPI, "download_failed", "download failed: HTTP "+strconv.Itoa(res.StatusCode), "")
	}
	f, err := os.Create(path)
	if err != nil {
		return 0, err
	}
	n, err := io.Copy(f, res.Body)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return n, err
}

func eventsCmd(g *Globals) *cobra.Command {
	c := &cobra.Command{Use: "events", Short: "Read the client API requests your game sent (newest first)"}
	var user, before string
	var limit int
	list := &cobra.Command{
		Use:   "list",
		Short: "List client API requests received from the game, newest first",
		Long:  "List the client API requests TapFun received from your game (exe or web app), newest first, as the Publisher Console's CustomEvents page shows them. Use it to debug the client API. Page with --before <next>.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			e, err := loadEnv(g)
			if err != nil {
				return err
			}
			ref, err := e.AppRef("")
			if err != nil {
				return err
			}
			q := url.Values{"limit": {strconv.Itoa(limit)}}
			if user != "" {
				q.Set("userId", user)
			}
			if before != "" {
				q.Set("before", before)
			}
			var out json.RawMessage
			if err := e.Publisher(cmd.Context(), &api.Request{Method: "GET", Path: "/apps/" + url.PathEscape(ref) + "/events", Query: q}, &out); err != nil {
				return err
			}
			return e.P.JSON(out)
		},
	}
	list.Flags().StringVar(&user, "user", "", "only this TapFun user ID")
	list.Flags().IntVar(&limit, "limit", 50, "how many (1-100)")
	list.Flags().StringVar(&before, "before", "", "page: the next value from the previous result")
	c.AddCommand(with(list, &Schema{API: "publisher", Method: "GET", Path: "/api/publisher/v1/apps/{app}/events", Auth: publisherAuth(),
		Query: []Param{{Name: "userId", Type: "string", Flag: "--user"}, {Name: "limit", Type: "integer", Flag: "--limit"}, {Name: "before", Type: "string", Flag: "--before"}}},
		"client api events custom events requests log debug what did the game send launchSuccessNotice getPlayerEnvironment"))
	return c
}
