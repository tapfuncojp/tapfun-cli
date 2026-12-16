package cli

import (
	"strings"
	"testing"
)

// The example in the developer portal (webapp#purchaseitem-sig).
func TestPurchaseString(t *testing.T) {
	got := PurchaseString("PLYR123456DBG", "ABCD", "gem300", "", "500", "300 Gems", "", "", "")
	if want := "PLYR123456DBG&ABCD&gem300&&500&300 Gems&&&"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	// Same value as Node's createHmac('sha256', 'testkey').update(s).digest('hex').
	if sig := hmacHex("testkey", []byte(got)); sig != "7690a464828349d389526a7d39765f605a305563216b8f0a8e1e41663ba7e9f4" {
		t.Fatalf("sig = %s", sig)
	}
}

func TestSearchFindsTheRightCommand(t *testing.T) {
	root, _ := NewRoot()
	cases := map[string]string{
		"upload a new build":                "tpfn builds upload",
		"verify callback signature":         "tpfn callback verify",
		"release a version":                 "tpfn builds release",
		"turn on maintenance mode":          "tpfn apps update",
		"download player save data":         "tpfn savedata get",
		"sign purchaseItem":                 "tpfn sign purchase",
		"log in":                            "tpfn auth login",
		"which account am I logged in":      "tpfn auth status",
		"check zip before upload":           "tpfn builds check",
		"send a test callback to my server": "tpfn callback send",
		"how much did we sell last month":   "tpfn stats get",
		"monthly sales":                     "tpfn sales monthly",
		"list purchases":                    "tpfn purchases list",
		"why did the callback fail":         "tpfn callback list",
		"resend subscription notification":  "tpfn subscription-events resend",
		"delete a leaderboard entry":        "tpfn leaderboards entries delete",
		"where is the save data directory":  "tpfn apps car-info",
		"change the app icon":               "tpfn media set",
		"reorder screenshots":               "tpfn media set-list",
		"who played my game":                "tpfn players list",
		"list subscribers":                  "tpfn subscriptions list",
		"subscription events":               "tpfn subscription-events list",
		"rotate the sig key":                "tpfn apps rotate-key",
		"delete the old api key":            "tpfn apps delete-previous-key",
		"set up claude code to use tpfn":    "tpfn agent setup",
	}
	for q, want := range cases {
		res := searchCommands(root, q, 5)
		if len(res) == 0 || res[0].Command != want {
			got := []string{}
			for _, r := range res {
				got = append(got, r.Command)
			}
			t.Errorf("search %q: got %v, want %s first", q, got, want)
		}
	}
}

// Every runnable command must be findable and explain itself.
func TestEveryCommandHasShortAndSchema(t *testing.T) {
	root, _ := NewRoot()
	for _, c := range allCommands(root) {
		if c.Short == "" {
			t.Errorf("%s has no Short", c.CommandPath())
		}
		if schemaOf(c) == nil && !strings.HasPrefix(c.CommandPath(), "tpfn completion") {
			t.Errorf("%s has no schema annotation", c.CommandPath())
		}
	}
}
