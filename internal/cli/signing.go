package cli

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/tapfuncojp/tapfun-cli/internal/api"
	"github.com/tapfuncojp/tapfun-cli/internal/output"
)

// hmacHex is HMAC-SHA256 as lowercase hex, the signature TapFun uses everywhere.
func hmacHex(key string, msg []byte) string {
	m := hmac.New(sha256.New, []byte(key))
	m.Write(msg)
	return hex.EncodeToString(m.Sum(nil))
}

// PurchaseString is the string signed for purchaseItem's sig.
func PurchaseString(user, tran, code, item, amount, name, img, note, ret string) string {
	return strings.Join([]string{user, tran, code, item, amount, name, img, note, ret}, "&")
}

func signCmd(g *Globals) *cobra.Command {
	c := &cobra.Command{Use: "sign", Short: "Compute signatures with the app's sigKey"}
	var user, tran, code, item, amount, name, img, note, ret string
	purchase := &cobra.Command{
		Use:   "purchase",
		Short: "Compute the sig for purchaseItem (Web App / Ubitus)",
		Long: `Compute the sig parameter of the purchaseItem client API: HMAC-SHA256 with the sigKey
over tapfunUserId&tran&code&item&amount&name&img&note&ret (empty values stay empty,
keeping every &). Use it to check what your game server computes.`,
		Example: `  tpfn sign purchase --user PLYR123456DBG --tran ABCD --code gem300 --amount 500 --name "300 Gems"`,
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			e, err := loadEnv(g)
			if err != nil {
				return err
			}
			ac, err := e.AppCreds(false, true)
			if err != nil {
				return err
			}
			s := PurchaseString(user, tran, code, item, amount, name, img, note, ret)
			return e.P.JSON(map[string]any{"sig": hmacHex(ac.SigKey, []byte(s)), "signedString": s, "sigKeySource": ac.SigKeySource})
		},
	}
	f := purchase.Flags()
	f.StringVar(&user, "user", "", "TapFun user ID (signed, not sent)")
	f.StringVar(&tran, "tran", "", "transaction ID")
	f.StringVar(&code, "code", "", "product code")
	f.StringVar(&item, "item", "", "composite product code")
	f.StringVar(&amount, "amount", "", "price")
	f.StringVar(&name, "name", "", "product name")
	f.StringVar(&img, "img", "", "thumbnail URL")
	f.StringVar(&note, "note", "", "note")
	f.StringVar(&ret, "ret", "", "return path (Web App)")
	for _, r := range []string{"user", "tran", "code", "amount", "name"} {
		_ = purchase.MarkFlagRequired(r)
	}
	c.AddCommand(with(purchase, &Schema{API: "local", Docs: "https://tapfun.dev/en/webapp/#purchaseitem-sig"},
		"sign signature sig purchaseItem hmac sigkey purchase item"))
	return c
}

func readBody(file string) ([]byte, error) {
	if file == "" || file == "-" {
		return io.ReadAll(os.Stdin)
	}
	return os.ReadFile(file)
}

func callbackCmd(g *Globals) *cobra.Command {
	c := &cobra.Command{Use: "callback", Short: "The callbacks TapFun sends to your game server: history, verify, simulate, resend"}
	c.AddCommand(callbackVerifyCmd(g), callbackSendCmd(g), callbackResendCmd(g))
	c.AddCommand(callbackHistoryCmds(g)...)
	return c
}

func callbackVerifyCmd(g *Globals) *cobra.Command {
	var signature, signatureNext, bodyFile string
	cmd := &cobra.Command{
		Use:   "verify",
		Short: "Check an X-TapFun-Signature (and X-TapFun-Signature-Next) against a callback body",
		Long: `Check that X-TapFun-Signature is the HMAC-SHA256 (hex) of the raw body with the sigKey. Pass the body
exactly as received (--body-file, or stdin). Exit code 8 when it does not match.

While a previous sigKey is kept after tpfn apps rotate-key, TapFun signs callbacks twice:
X-TapFun-Signature with the previous key and X-TapFun-Signature-Next with the new one.
Pass both (--signature-next); the callback is valid when either matches the sigKey in use,
and matched says which header did. Your game server should accept either until the
previous key is deleted.`,
		Example: "  tpfn callback verify --signature 3f2a... --body-file body.json\n  tpfn callback verify --signature 3f2a... --signature-next 9b1c... --body-file body.json",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			e, err := loadEnv(g)
			if err != nil {
				return err
			}
			ac, err := e.AppCreds(false, true)
			if err != nil {
				return err
			}
			body, err := readBody(bodyFile)
			if err != nil {
				return err
			}
			expected := hmacHex(ac.SigKey, body)
			same := func(sig string) bool {
				return sig != "" && hmac.Equal([]byte(expected), []byte(strings.ToLower(strings.TrimSpace(sig))))
			}
			var matched any
			switch {
			case same(signature):
				matched = "X-TapFun-Signature"
			case same(signatureNext):
				matched = "X-TapFun-Signature-Next"
			}
			valid := matched != nil
			res := map[string]any{"valid": valid, "matched": matched, "bodyBytes": len(body), "sigKeySource": ac.SigKeySource}
			if !valid {
				res["expected"] = expected
				res["hint"] = "Sign the raw body bytes as received, before any JSON parsing or re-serialization, and check that the sigKey belongs to this app and environment. During a sigKey rotation, also pass X-TapFun-Signature-Next with --signature-next."
			}
			if err := e.P.JSON(res); err != nil {
				return err
			}
			if !valid {
				return output.New(output.ExitCheckFail, "signature_mismatch", "The signature does not match the body.", "")
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&signature, "signature", "", "value of the X-TapFun-Signature header")
	cmd.Flags().StringVar(&signatureNext, "signature-next", "", "value of the X-TapFun-Signature-Next header (sent while a previous sigKey is kept)")
	cmd.Flags().StringVar(&bodyFile, "body-file", "", "file with the raw body (default: stdin)")
	_ = cmd.MarkFlagRequired("signature")
	return with(cmd, &Schema{API: "local", Docs: "https://tapfun.dev/en/webapp/#callback-spec"},
		"verify callback signature X-TapFun-Signature X-TapFun-Signature-Next hmac check webhook rotation")
}

func randomKey() string {
	const chars = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"
	b := make([]byte, 26)
	_, _ = rand.Read(b)
	for i := range b {
		b[i] = chars[int(b[i])%len(chars)]
	}
	return string(b)
}

// sampleCallback builds a callback body like the one TapFun sends.
func sampleCallback(event, appID, user string, amount int) map[string]any {
	now := time.Now().UTC().Truncate(time.Millisecond)
	base := map[string]any{
		"key": randomKey(), "appId": appIDNumber(appID), "userId": user, "publisherUserId": nil,
		"fromRegisterDevice": "PC", "purchaseDevice": "PC", "salesDistinction": "Publisher",
	}
	switch event {
	case "purchaseItem":
		base["req"], base["event"], base["result"] = "purchaseItem", "purchaseItem", "success"
		base["tran"] = "tpfn-test-" + strings.ToLower(randomKey()[:10])
		base["code"], base["item"], base["amount"], base["name"] = "test_code", nil, amount, "tpfn test item"
		base["img"], base["note"], base["createdAt"] = nil, nil, now
	default:
		start := now.AddDate(0, 0, -30)
		base["event"], base["period"], base["startedAt"], base["createdAt"] = event, 1, start, now
		base["expiresAt"] = now.AddDate(0, 1, 0)
		if event == "subscriptionStart" {
			base["startedAt"] = now
		} else {
			base["period"] = 2
		}
		if event != "subscriptionEnd" {
			base["amount"] = amount
		}
	}
	return base
}

func appIDNumber(s string) any {
	if n, err := strconv.Atoi(s); err == nil {
		return n
	}
	return s
}

func callbackSendCmd(g *Globals) *cobra.Command {
	var event, bodyFile, user string
	var amount, retry int
	var timeout time.Duration
	cmd := &cobra.Command{
		Use:   "send <url>",
		Short: "Send a signed test callback to your game server, as TapFun would",
		Long: `POST a callback to your game server the way TapFun does: JSON body, X-TapFun-Signature
(HMAC-SHA256 of the body with the sigKey), X-TapFun-Callback-Key, and X-TapFun-Retry-Count
when --retry is given. Then check the answer as TapFun would: {"result":"success"} or
{"result":"reject"} within 5 seconds; anything else would be retried.

The body is a sample of --event (purchaseItem, subscriptionStart, subscriptionRenew,
subscriptionEnd), or your own with --body-file. Nothing is recorded on TapFun.
Exit code 8 when the answer would not be accepted.`,
		Example: `  tpfn callback send http://localhost:8080/tapfun/callback --event purchaseItem --user PLYR123
  tpfn callback send https://game.example.com/cb --body-file body.json`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			e, err := loadEnv(g)
			if err != nil {
				return err
			}
			ac, err := e.AppCreds(false, true)
			if err != nil {
				return err
			}
			var body []byte
			if bodyFile != "" {
				if body, err = readBody(bodyFile); err != nil {
					return err
				}
			} else {
				switch event {
				case "purchaseItem", "subscriptionStart", "subscriptionRenew", "subscriptionEnd":
				default:
					return output.Usage("unknown --event "+event, "Use purchaseItem, subscriptionStart, subscriptionRenew or subscriptionEnd.")
				}
				appID := ac.AppID
				if appID == "" {
					appID, _ = e.AppRef("")
				}
				body, _ = json.Marshal(sampleCallback(event, appID, user, amount))
			}
			return sendCallback(cmd.Context(), e, args[0], body, ac.SigKey, retry, timeout)
		},
	}
	f := cmd.Flags()
	f.StringVar(&event, "event", "purchaseItem", "sample body: purchaseItem, subscriptionStart, subscriptionRenew or subscriptionEnd")
	f.StringVar(&bodyFile, "body-file", "", "send this body instead of a sample ('-' for stdin)")
	f.StringVar(&user, "user", "PLYRTPFNTEST0000000000000000000DBG", "TapFun user ID in the sample body")
	f.IntVar(&amount, "amount", 500, "amount in the sample body")
	f.IntVar(&retry, "retry", 0, "send X-TapFun-Retry-Count with this value (0: not sent)")
	f.DurationVar(&timeout, "timeout", 5*time.Second, "TapFun's timeout")
	return with(cmd, &Schema{API: "external", Method: "POST", Path: "<url>", BodyType: "json",
		Notes: []string{"Headers: Content-Type: application/json, X-TapFun-Callback-Key, X-TapFun-Signature (hex HMAC-SHA256 of the body with sigKey), X-TapFun-Retry-Count on retries"},
		Docs:  "https://tapfun.dev/en/webapp/#callback-api"},
		"send test simulate callback webhook game server purchase subscription notify local development")
}

func sendCallback(ctx context.Context, e *Env, target string, body []byte, sigKey string, retry int, timeout time.Duration) error {
	u, err := url.Parse(target)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return output.Usage("not an http(s) URL: "+target, "")
	}
	key := randomKey()
	sig := hmacHex(sigKey, body)
	headers := map[string]string{
		"Content-Type": "application/json", "User-Agent": "TapFun/1.0.0 (" + api.UserAgent() + ")",
		"X-TapFun-Callback-Key": key, "X-TapFun-Signature": sig,
	}
	if retry > 0 {
		headers["X-TapFun-Retry-Count"] = strconv.Itoa(retry)
	}
	var shown any = string(body)
	var parsed any
	if json.Unmarshal(body, &parsed) == nil {
		shown = parsed
	}
	if e.G.DryRun {
		return dryRunDone(e, &api.DryRunRequest{DryRun: true, Method: "POST", URL: target, Headers: headers, Body: shown})
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(body))
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	client := &http.Client{Timeout: timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	started := time.Now()
	res, err := client.Do(req)
	elapsed := time.Since(started)
	result := map[string]any{"url": target, "sent": map[string]any{"headers": headers, "body": shown}, "elapsedMs": elapsed.Milliseconds()}
	accepted := false
	problems := []string{}
	if err != nil {
		problems = append(problems, "request failed: "+err.Error())
	} else {
		defer res.Body.Close()
		data, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
		result["status"] = res.StatusCode
		var ans struct {
			Result string `json:"result"`
		}
		if json.Unmarshal(data, &ans) == nil && (ans.Result == "success" || ans.Result == "reject") {
			accepted = true
			result["result"] = ans.Result
		} else {
			problems = append(problems, `the answer is not JSON with "result":"success" or "reject"; TapFun would retry`)
			result["responseBody"] = string(data)
		}
		if res.StatusCode >= 300 && res.StatusCode < 400 {
			problems = append(problems, "TapFun does not follow redirects")
		} else if res.StatusCode != 200 {
			result["note"] = "the HTTP status is not evaluated by TapFun, but 200 is recommended"
		}
	}
	result["accepted"] = accepted
	result["problems"] = problems
	if err := e.P.JSON(result); err != nil {
		return err
	}
	if !accepted {
		return output.New(output.ExitCheckFail, "callback_not_accepted", "TapFun would not accept this answer.", strings.Join(problems, "; "))
	}
	return nil
}

func callbackResendCmd(g *Globals) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "resend <purchaseId>",
		Short: "Resend a failed item purchase callback now (as the Publisher Console's resend)",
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
			if err := e.Publisher(cmd.Context(), &api.Request{Method: "POST", Path: "/apps/" + url.PathEscape(ref) + "/purchases/" + url.PathEscape(args[0]) + "/callback"}, &out); err != nil {
				return err
			}
			return e.P.JSON(out)
		},
	}
	return with(cmd, &Schema{API: "publisher", Method: "POST", Path: "/api/publisher/v1/apps/{app}/purchases/{purchaseId}/callback", Auth: publisherAuth(),
		Notes: []string{"Only purchases whose callback has not succeeded and that are not cancelled."}},
		"resend retry callback failed purchase unfinished")
}
