package cli

// The Publisher Console's numbers and records (stats, sales, purchases,
// callbacks, subscription notifications, leaderboards, players linked through
// the publisher, play time) through the Publisher API. They read the same rows
// and numbers as the Publisher Console.

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
	"github.com/tapfuncojp/tapfun-cli/internal/api"
	"github.com/tapfuncojp/tapfun-cli/internal/output"
)

// qflag is a flag that becomes one query parameter.
type qflag struct {
	name  string // flag name, without --
	param string // query parameter (default: name)
	kind  string // "string" (default), "int", "tri" (--x, --x=false or unset), "bool" (sent only when set)
	usage string
	// choices are the accepted values of a string flag (nil: anything).
	choices []string
	// send maps an accepted value to what is sent (missing: sent as is).
	send map[string]string
	// yes and no are sent for --x and --x=false of a "tri" flag.
	yes, no string
	// max is the largest value the server takes (the limit flag of a list).
	max int
}

func (f qflag) paramName() string {
	if f.param != "" {
		return f.param
	}
	return f.name
}

// readSpec is a read-only command on one app: GET /apps/{app}<path>.
type readSpec struct {
	use, short, long string
	example          string
	// args are positional arguments that fill {name} in path, in order.
	args     []string
	path     string
	flags    []qflag
	notes    []string
	docs     string
	keywords string
	// check looks at the query before it is sent.
	check func(q url.Values) error
}

func appRead(g *Globals, s readSpec) *cobra.Command {
	strs := map[string]*string{}
	ints := map[string]*int{}
	bools := map[string]*bool{}
	var all bool
	cmd := &cobra.Command{
		Use:     s.use,
		Short:   s.short,
		Long:    s.long,
		Example: s.example,
		Args:    cobra.ExactArgs(len(s.args)),
		RunE: func(cmd *cobra.Command, args []string) error {
			q, err := queryOf(cmd, s.flags, strs, ints, bools)
			if err != nil {
				return err
			}
			if s.check != nil {
				if err := s.check(q); err != nil {
					return err
				}
			}
			e, err := loadEnv(g)
			if err != nil {
				return err
			}
			ref, err := e.AppRef("")
			if err != nil {
				return err
			}
			path := s.path
			for i, name := range s.args {
				path = strings.Replace(path, "{"+name+"}", url.PathEscape(args[i]), 1)
			}
			get := func(q url.Values) (json.RawMessage, error) {
				var out json.RawMessage
				err := e.Publisher(cmd.Context(), &api.Request{Method: "GET", Path: "/apps/" + url.PathEscape(ref) + path, Query: q}, &out)
				return out, err
			}
			if all {
				return readAll(e, s.flags, q, get)
			}
			out, err := get(q)
			if err != nil {
				return err
			}
			return e.P.JSON(out)
		},
	}
	if pageable(s.flags) {
		cmd.Flags().BoolVar(&all, "all", false, fmt.Sprintf("read every page and print them as one list (up to %d rows)", maxAllRows))
	}
	schema := &Schema{API: "publisher", Method: "GET", Path: "/api/publisher/v1/apps/{app}" + s.path, Auth: publisherAuth(), Notes: s.notes, Docs: s.docs}
	for _, f := range s.flags {
		usage := f.usage
		if f.choices != nil {
			usage += " (" + strings.Join(f.choices, ", ") + ")"
		}
		typ := "string"
		switch f.kind {
		case "int":
			v := 0
			ints[f.name] = &v
			cmd.Flags().IntVar(&v, f.name, 0, usage)
			typ = "integer"
		case "tri", "bool":
			v := false
			bools[f.name] = &v
			cmd.Flags().BoolVar(&v, f.name, false, usage)
		default:
			v := ""
			strs[f.name] = &v
			cmd.Flags().StringVar(&v, f.name, "", usage)
		}
		desc := f.usage
		switch {
		case f.kind == "tri":
			desc += fmt.Sprintf(" --%s sends %s, --%s=false sends %s", f.name, f.yes, f.name, f.no)
		case f.kind == "bool":
			desc += fmt.Sprintf(" --%s sends true", f.name)
		case len(f.send) > 0:
			pairs := []string{}
			for _, c := range f.choices {
				if to, ok := f.send[c]; ok && to != c {
					pairs = append(pairs, c+" → "+to)
				}
			}
			desc += " (" + strings.Join(pairs, ", ") + ")"
		}
		schema.Query = append(schema.Query, Param{Name: f.paramName(), Type: typ, Flag: "--" + f.name, Desc: desc})
	}
	for _, name := range s.args {
		schema.Notes = append([]string{"{" + name + "} is the argument <" + name + ">."}, schema.Notes...)
	}
	return with(cmd, schema, s.keywords)
}

// queryOf turns the flags that were given into query parameters.
func queryOf(cmd *cobra.Command, flags []qflag, strs map[string]*string, ints map[string]*int, bools map[string]*bool) (url.Values, error) {
	q := url.Values{}
	for _, f := range flags {
		if !cmd.Flags().Changed(f.name) {
			continue
		}
		p := f.paramName()
		switch f.kind {
		case "int":
			q.Set(p, strconv.Itoa(*ints[f.name]))
		case "tri":
			if *bools[f.name] {
				q.Set(p, f.yes)
			} else {
				q.Set(p, f.no)
			}
		case "bool":
			if *bools[f.name] {
				q.Set(p, "true")
			}
		default:
			v := strings.TrimSpace(*strs[f.name])
			if v == "" {
				continue
			}
			if f.choices != nil {
				ok := false
				for _, c := range f.choices {
					if v == c {
						ok = true
					}
				}
				if !ok {
					return nil, output.Usage(fmt.Sprintf("--%s %q: use one of %s", f.name, v, strings.Join(f.choices, ", ")), "Run `"+cmd.CommandPath()+" --help`.")
				}
			}
			if to, ok := f.send[v]; ok {
				v = to
			}
			q.Set(p, v)
		}
	}
	return q, nil
}

// Common flags.

func periodDays() []qflag {
	return []qflag{
		{name: "from", usage: "first day, YYYY-MM-DD in Japan time (default: 29 days before --to)"},
		{name: "to", usage: "last day, inclusive, YYYY-MM-DD in Japan time (default: today; up to 400 days)"},
	}
}

func periodTimes() []qflag {
	return []qflag{
		{name: "from", usage: "from: YYYY-MM-DD (Japan time) or an ISO 8601 date-time with a time zone"},
		{name: "to", usage: "to, inclusive: YYYY-MM-DD (Japan time) or an ISO 8601 date-time with a time zone"},
	}
}

func pageFlag() qflag {
	return qflag{name: "page", kind: "int", usage: "page, 100 rows each (default 1); see pagination.hasNext"}
}

func cursorFlags(maxLimit, defLimit int) []qflag {
	return []qflag{
		{name: "limit", kind: "int", usage: fmt.Sprintf("how many (1-%d, default %d)", maxLimit, defLimit), max: maxLimit},
		{name: "before", usage: "next page: the next value of the previous result"},
	}
}

func paidFlag(usage string) qflag {
	return qflag{name: "paid", usage: usage, choices: []string{"paid", "free"}}
}

func flags(groups ...[]qflag) []qflag {
	var all []qflag
	for _, g := range groups {
		all = append(all, g...)
	}
	return all
}

const statsPeriodNote = "Days are Japan time; up to 400 days. A date that is not YYYY-MM-DD is 400 invalid_request; to before from is 400 invalidPeriod; over 400 days is 400 periodTooLong."
const cursorNote = "Newest first. When next is not null, pass it to --before for older rows."

func statsCmd(g *Globals) *cobra.Command {
	c := &cobra.Command{Use: "stats", Short: "Totals for a period, as the Publisher Console's Overview shows them"}
	c.AddCommand(appRead(g, readSpec{
		use:   "get",
		short: "Sales, new players, plays, energy and subscriptions for a period, with daily numbers",
		long: `Totals of an app for a period of Japan time days: the same numbers as the Overview page of the Publisher Console.

sales: purchases made in the period (count, amount, cancel, net = amount - cancel, payers) and byType
(pass = title pass, continue = play time, energy, item = in-game item, dlc, subscription).
newPlayers: logged-in players who opened the app for the first time. daily: the numbers per day.
Time-sold apps also have plays (players, paid players, minutes, peak concurrent players), energy and passes.
Web apps also have subscriptions (active, started, cancellation scheduled, ended, renewed, revenue). Amounts are JPY.`,
		example: "  tpfn stats get --app mygame\n  tpfn stats get --app mygame --from 2026-11-01 --to 2026-11-30",
		path:    "/stats",
		flags:   flags(periodDays(), []qflag{paidFlag("count plays of paid (or free) play only (default both)")}),
		notes:   []string{statsPeriodNote},
		keywords: "stats statistics overview totals kpi report dashboard revenue earnings sales net income how much money paying players new players " +
			"plays minutes played concurrent peak energy passes subscriptions daily numbers period month week",
	}))
	return c
}

func playersCmd(g *Globals) *cobra.Command {
	c := &cobra.Command{Use: "players", Short: "Players who played a time-sold app"}
	c.AddCommand(appRead(g, readSpec{
		use:   "list",
		short: "List players who played in a period, with minutes played (time-sold apps)",
		long:  "Players who played a time-sold app in the period (Japan time days), with minutes played (and paid minutes), first and last play, first play ever, title pass purchase and total play time. userId is the TapFun user ID your game receives. Paged by --page (100 rows each).",
		path:  "/players",
		flags: flags(periodDays(), []qflag{
			paidFlag("only paid (or only free) play"),
			{name: "sort", usage: "minutes = most played first (default), last = most recent first", choices: []string{"minutes", "last"}},
			pageFlag(),
		}),
		notes:    []string{statsPeriodNote},
		keywords: "players who played users active players play time minutes played heavy users ranking timer time-sold",
	}))
	return c
}

func energyCmd(g *Globals) *cobra.Command {
	c := &cobra.Command{Use: "energy", Short: "Energy used to play a time-sold app"}
	c.AddCommand(appRead(g, readSpec{
		use:   "list",
		short: "List each use of energy in a period, newest first (time-sold apps)",
		long:  "Each use of energy to play a time-sold app in the period (Japan time days), newest first. context: rentalConsume = without a title pass, passConsume = with a pass. Paged by --page (100 rows each).",
		path:  "/energy-usage",
		flags: flags(periodDays(), []qflag{
			{name: "context", param: "context", usage: "rental = without a title pass, pass = with a pass", choices: []string{"rental", "pass", "rentalConsume", "passConsume"},
				send: map[string]string{"rental": "rentalConsume", "pass": "passConsume"}},
			pageFlag(),
		}),
		notes:    []string{statsPeriodNote},
		keywords: "energy usage used consumed rental pass time-sold timer",
	}))
	return c
}

func subscriptionsCmd(g *Globals) *cobra.Command {
	c := &cobra.Command{Use: "subscriptions", Short: "Subscription contracts of a web app"}
	c.AddCommand(appRead(g, readSpec{
		use:   "list",
		short: "List subscription contracts, newest first (web apps)",
		long:  "Subscription contracts of a web app, newest first, with start date, period number, expiry, scheduled cancellation and end. For one player's current subscription from your game server, use tpfn webapi subscription get. Paged by --page (100 rows each).",
		path:  "/subscriptions",
		flags: []qflag{
			{name: "status", usage: "active = continuing now (default all)", choices: []string{"active", "cancelReserved", "ended", "all"}},
			pageFlag(),
		},
		keywords: "subscriptions subscribers contracts members active cancelled churn monthly plan web app",
	}))
	return c
}

func salesCmd(g *Globals) *cobra.Command {
	c := &cobra.Command{Use: "sales", Short: "Monthly sales and the sales summary, as the Publisher Console shows them"}
	c.AddCommand(appRead(g, readSpec{
		use:   "monthly",
		short: "Sales per month and per day (Japan time), split into TapFun and through the publisher",
		long: `Sales per month ('yyyy-MM') with daily numbers ('yyyy-MM-dd'), months and days in Japan time, as the Publisher Console's monthly sales page shows them.
platform = sold on TapFun, via = sold through the publisher. energy is the energy used without a title pass.
Without --from and --to, every month; give both to limit the days.`,
		path:  "/sales",
		flags: []qflag{{name: "from", usage: "first day, YYYY-MM-DD in Japan time (needs --to)"}, {name: "to", usage: "last day, inclusive, YYYY-MM-DD in Japan time (needs --from)"}},
		check: func(q url.Values) error {
			if (q.Get("from") == "") != (q.Get("to") == "") {
				return output.Usage("give both --from and --to, or neither", "")
			}
			return nil
		},
		notes:    []string{"Both from and to, or neither. A date that is not YYYY-MM-DD is 400 invalid_request."},
		keywords: "monthly sales revenue per month per day earnings amount cancel payout invoice accounting via publisher platform",
	}))
	c.AddCommand(appRead(g, readSpec{
		use:      "summary",
		short:    "Sales of the last two weeks and per month (the Publisher Console home)",
		long:     "The sales on the Publisher Console's home: the last two weeks (twoWeek) and per month (months, Japan time).",
		path:     "/sales/summary",
		keywords: "sales summary recent revenue two weeks home",
	}))
	return c
}

func purchasesCmd(g *Globals) *cobra.Command {
	c := &cobra.Command{Use: "purchases", Short: "Purchases of your app, as the Publisher Console's purchase pages show them"}
	c.AddCommand(appRead(g, readSpec{
		use:   "list",
		short: "List and search all purchases of an app (any player), newest first",
		long: `Purchases of an app by any player, newest first, with the Publisher Console's filters.
type: pass = title pass, continue = play time, energy, item = in-game item (has a callback to your game server), dlc, subscription.
To find item purchases your server has not accepted yet: --type item --callback pending. Resend one with tpfn callback resend <id>.
(tpfn webapi purchases list is the Web API call your game server makes for one player.)`,
		example: "  tpfn purchases list --app mygame --from 2026-12-01\n  tpfn purchases list --app mygame --type item --callback pending",
		path:    "/purchases",
		flags: flags(periodTimes(), []qflag{
			{name: "id", usage: "purchase ID"},
			{name: "type", usage: "purchase type", choices: []string{"pass", "continue", "energy", "item", "dlc", "subscription"}},
			{name: "callback", usage: "items only: done = callback succeeded, pending = not yet", choices: []string{"done", "pending"}, send: map[string]string{"done": "1", "pending": "-1"}},
			{name: "cancelled", param: "cancel", kind: "tri", usage: "only cancelled purchases (--cancelled=false: only not cancelled)", yes: "1", no: "-1"},
			{name: "via", kind: "tri", usage: "only purchases through the publisher (--via=false: only on TapFun)", yes: "1", no: "-1"},
			{name: "key", usage: "purchase key"},
			{name: "tran", usage: "tran your game sent"},
			{name: "code", usage: "code your game sent"},
			{name: "item", usage: "item your game sent"},
			{name: "user", param: "playerKey", usage: "TapFun user ID (playerKey)"},
		}, cursorFlags(100, 50)),
		notes: []string{cursorNote, "A from/to in a wrong format is 400 invalid."},
		keywords: "purchases list search find all purchases sales transactions orders receipts payments history who bought refund cancelled " +
			"item purchase callback pending failed tran code player",
	}))
	c.AddCommand(appRead(g, readSpec{
		use:      "get <purchaseId>",
		short:    "Show one purchase",
		long:     "One purchase with the same fields as purchases list, and subscriptionEventId for a subscription payment. 404 purchase_not_found when the app has no such purchase.",
		args:     []string{"purchaseId"},
		path:     "/purchases/{purchaseId}",
		keywords: "purchase detail show one purchase receipt",
	}))
	return c
}

func callbackHistoryCmds(g *Globals) []*cobra.Command {
	list := appRead(g, readSpec{
		use:   "list",
		short: "List the callbacks TapFun sent to your game server, with the responses, newest first",
		long: `The callbacks TapFun sent to your game server (item purchases and subscription notifications, resends included), newest first,
with the request (url, headers, body) and your server's response (status, headers, body, time) or the exception.
Use it to see why a callback failed.`,
		example: "  tpfn callback list --app mygame --purchase <purchase key>",
		path:    "/callbacks",
		flags: flags(periodTimes(), []qflag{
			{name: "id", usage: "callback ID"},
			{name: "key", usage: "callback key"},
			{name: "success", kind: "bool", usage: "only callbacks your server accepted"},
			{name: "purchase", param: "purchaseKey", usage: "only the callbacks of this purchase (purchase key)"},
			{name: "subscription-event", param: "subscriptionEventKey", usage: "only the callbacks of this subscription notification (its key)"},
		}, cursorFlags(100, 50)),
		notes:    []string{cursorNote},
		keywords: "callback history log records sent response status error failed why did the callback fail delivery game server webhook",
	})
	get := appRead(g, readSpec{
		use:      "get <callbackId>",
		short:    "Show one callback TapFun sent, with your server's response",
		args:     []string{"callbackId"},
		path:     "/callbacks/{callbackId}",
		notes:    []string{"404 callback_not_found when the app has no such callback."},
		keywords: "callback detail response body status",
	})
	return []*cobra.Command{list, get}
}

func subscriptionEventsCmd(g *Globals) *cobra.Command {
	c := &cobra.Command{Use: "subscription-events", Short: "Subscription notifications of a web app and their callbacks"}
	c.AddCommand(appRead(g, readSpec{
		use:   "list",
		short: "List subscription notifications (start, renew, end), newest first",
		long:  "Subscription notifications of a web app, newest first, as the Publisher Console shows them. To find notifications your server has not accepted: --callback pending. Resend one with tpfn subscription-events resend <id>. (tpfn webapi subscription-events list is the Web API call your game server makes.)",
		path:  "/subscription-events",
		flags: flags(periodTimes(), []qflag{
			{name: "id", usage: "notification ID"},
			{name: "key", usage: "notification key"},
			{name: "event", usage: "kind of notification", choices: []string{"start", "renew", "end", "subscriptionStart", "subscriptionRenew", "subscriptionEnd"},
				send: map[string]string{"start": "subscriptionStart", "renew": "subscriptionRenew", "end": "subscriptionEnd"}},
			{name: "callback", usage: "done = callback completed, pending = not yet", choices: []string{"done", "pending"}, send: map[string]string{"done": "1", "pending": "-1"}},
			{name: "user", param: "userId", usage: "TapFun user ID"},
		}, cursorFlags(100, 50)),
		notes:    []string{cursorNote},
		keywords: "subscription notifications events start renew end callback pending failed web app",
	}))
	c.AddCommand(appRead(g, readSpec{
		use:      "get <eventId>",
		short:    "Show one subscription notification",
		args:     []string{"eventId"},
		path:     "/subscription-events/{eventId}",
		notes:    []string{"404 subscription_event_not_found when the app has no such notification. rejectableUntil is set for a start notification."},
		keywords: "subscription notification detail",
	}))
	resend := &cobra.Command{
		Use:   "resend <eventId>",
		Short: "Send a subscription notification's callback to your game server again now",
		Long:  "Sends the callback of a subscription notification again now, as the Publisher Console's resend does. A notification whose callback has completed is 409 callback_completed.",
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
			var out json.RawMessage
			if err := e.Publisher(cmd.Context(), &api.Request{Method: "POST", Path: "/apps/" + url.PathEscape(ref) + "/subscription-events/" + url.PathEscape(args[0]) + "/callback"}, &out); err != nil {
				return err
			}
			return e.P.JSON(out)
		},
	}
	c.AddCommand(with(resend, &Schema{API: "publisher", Method: "POST", Path: "/api/publisher/v1/apps/{app}/subscription-events/{eventId}/callback", Auth: publisherAuth(),
		Notes: []string{"Returns {callback, subscriptionEvent}. 409 callback_completed when it has already completed."}},
		"resend retry subscription notification callback failed"))
	return c
}

func leaderboardsCmd(g *Globals) *cobra.Command {
	c := &cobra.Command{Use: "leaderboards", Short: "Your app's leaderboards and their entries"}
	c.AddCommand(appRead(g, readSpec{
		use:      "list",
		short:    "List the app's leaderboards",
		path:     "/leaderboards",
		keywords: "leaderboards ranking boards scores high score",
	}))
	entries := &cobra.Command{Use: "entries", Short: "Entries of a leaderboard"}
	entries.AddCommand(appRead(g, readSpec{
		use:      "list <board>",
		short:    "List a leaderboard's entries, highest score first",
		long:     "Entries of a leaderboard (by its name), highest score first. When next is not null, pass it to --before for the following entries. (tpfn webapi leaderboard list is the Web API call your game makes.)",
		args:     []string{"board"},
		path:     "/leaderboards/{board}/entries",
		flags:    cursorFlags(1000, 100),
		notes:    []string{"Highest score first. next is the position to continue from: pass it to --before as is. 404 leaderboard_not_found."},
		keywords: "leaderboard entries scores ranking top players cheaters",
	}))
	del := &cobra.Command{
		Use:   "delete <board> <entryId>",
		Short: "Delete one entry from a leaderboard (for example a cheated score)",
		Long:  "Deletes one entry (by its ID from leaderboards entries list) from the leaderboard. It cannot be undone. Asks for confirmation in a terminal; --force otherwise.",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			e, err := loadEnv(g)
			if err != nil {
				return err
			}
			ref, err := e.AppRef("")
			if err != nil {
				return err
			}
			if err := e.Confirm(fmt.Sprintf("Delete entry %s from leaderboard %q of %s.", args[1], args[0], ref)); err != nil {
				return err
			}
			var out json.RawMessage
			if err := e.Publisher(cmd.Context(), &api.Request{Method: "DELETE", Path: "/apps/" + url.PathEscape(ref) + "/leaderboards/" + url.PathEscape(args[0]) + "/entries/" + url.PathEscape(args[1])}, &out); err != nil {
				return err
			}
			return e.P.JSON(out)
		},
	}
	entries.AddCommand(with(del, &Schema{API: "publisher", Method: "DELETE", Path: "/api/publisher/v1/apps/{app}/leaderboards/{board}/entries/{entryId}", Auth: publisherAuth(),
		Notes: []string{"Returns {deletedEntryId}. 404 entry_not_found when the entry is not on that board."}},
		"delete remove leaderboard entry score cheat"))
	c.AddCommand(entries)
	return c
}

func viaPublisherUsersCmd(g *Globals) *cobra.Command {
	c := &cobra.Command{Use: "via-publisher-users", Short: "Players linked to your own user IDs"}
	c.AddCommand(appRead(g, readSpec{
		use:   "list",
		short: "List players who came through the publisher (linked to your user IDs), newest first",
		long:  "Players linked to your own user IDs (ViaPublisherUsers), newest first. Link one with tpfn webapi via-publisher-user.",
		path:  "/via-publisher-users",
		flags: flags([]qflag{
			{name: "id", usage: "ID"},
			{name: "user", param: "userId", usage: "TapFun user ID"},
			{name: "publisher-user", param: "publisherUserId", usage: "your user ID"},
		}, cursorFlags(100, 50)),
		notes:    []string{cursorNote},
		keywords: "via publisher users linked accounts referral your user id",
	}))
	return c
}

func timesCmd(g *Globals) *cobra.Command {
	c := &cobra.Command{Use: "times", Short: "Play time records per player of a time-sold app"}
	c.AddCommand(appRead(g, readSpec{
		use:   "list",
		short: "List play time records per player (trial, title pass, seconds played by kind), newest first",
		long:  "Play time records per player of a time-sold app, newest first: trial start, title pass purchase and start, seconds played by kind (free, trial, rental = energy without a pass, free with a pass, energy with a pass). userType is loggedIn or guest.",
		path:  "/times",
		flags: flags([]qflag{
			{name: "passed", kind: "tri", usage: "only players who bought the title pass (--passed=false: not yet)", yes: "was", no: "yet"},
			{name: "user-type", param: "userType", usage: "logged-in or guest", choices: []string{"logged-in", "guest", "loggedIn"}, send: map[string]string{"logged-in": "loggedIn"}},
		}, cursorFlags(100, 50)),
		notes:    []string{cursorNote},
		keywords: "times play time records trial title pass seconds played guest logged in time-sold timer",
	}))
	return c
}

// maxAllRows is where --all stops; the result then has "truncated": true.
const maxAllRows = 10000

func flagNamed(flags []qflag, name string) (qflag, bool) {
	for _, f := range flags {
		if f.name == name {
			return f, true
		}
	}
	return qflag{}, false
}

// pageable reports whether a list reads in pages (--before or --page).
func pageable(flags []qflag) bool {
	_, cursor := flagNamed(flags, "before")
	_, page := flagNamed(flags, "page")
	return cursor || page
}

// listKey is the one field of a list answer that holds the rows.
func listKey(m map[string]json.RawMessage) (string, error) {
	key := ""
	for k, v := range m {
		if len(v) > 0 && v[0] == '[' {
			if key != "" {
				return "", fmt.Errorf("more than one list in the answer (%s, %s)", key, k)
			}
			key = k
		}
	}
	if key == "" {
		return "", fmt.Errorf("no list in the answer")
	}
	return key, nil
}

// readAll follows next (--before) or pagination.hasNext (--page) and prints
// the rows of every page as one list, with the other fields of the first page.
func readAll(e *Env, flags []qflag, q url.Values, get func(url.Values) (json.RawMessage, error)) error {
	_, cursor := flagNamed(flags, "before")
	if limit, ok := flagNamed(flags, "limit"); ok && q.Get("limit") == "" && limit.max > 0 {
		q.Set("limit", fmt.Sprint(limit.max))
	}
	page := 1
	if !cursor {
		if p := q.Get("page"); p != "" {
			fmt.Sscan(p, &page)
		}
	}
	var first map[string]json.RawMessage
	var key string
	rows := []json.RawMessage{}
	pages := 0
	for {
		if !cursor {
			q.Set("page", fmt.Sprint(page))
		}
		raw, err := get(q)
		if err != nil {
			return err
		}
		var m map[string]json.RawMessage
		if err := json.Unmarshal(raw, &m); err != nil {
			return output.New(output.ExitAPI, "bad_response", "TapFun answered with something that is not a list.", "")
		}
		if first == nil {
			first = m
			if key, err = listKey(m); err != nil {
				return output.New(output.ExitAPI, "bad_response", err.Error(), "")
			}
		}
		var part []json.RawMessage
		if err := json.Unmarshal(m[key], &part); err != nil {
			return output.New(output.ExitAPI, "bad_response", "TapFun answered with something that is not a list.", "")
		}
		rows = append(rows, part...)
		pages++
		more := false
		if cursor {
			var next *string
			_ = json.Unmarshal(m["next"], &next)
			if next != nil && *next != "" && len(part) > 0 {
				q.Set("before", *next)
				more = true
			}
			first["next"] = m["next"]
		} else {
			var p struct {
				HasNext bool `json:"hasNext"`
			}
			_ = json.Unmarshal(m["pagination"], &p)
			more = p.HasNext && len(part) > 0
			page++
		}
		if !more {
			break
		}
		if len(rows) >= maxAllRows {
			first["truncated"] = json.RawMessage("true")
			break
		}
		e.P.Notice("  read %d rows (%d pages)...", len(rows), pages)
	}
	b, _ := json.Marshal(rows)
	first[key] = b
	if !cursor {
		delete(first, "pagination")
	}
	first["pages"] = json.RawMessage(fmt.Sprint(pages))
	return e.P.JSON(first)
}
