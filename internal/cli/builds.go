package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/spf13/cobra"
	"github.com/tapfuncojp/tapfun-cli/internal/api"
	"github.com/tapfuncojp/tapfun-cli/internal/output"
	"github.com/tapfuncojp/tapfun-cli/internal/zipcheck"
)

func buildsCmd(g *Globals) *cobra.Command {
	c := &cobra.Command{Use: "builds", Short: "Check, upload, release and delete game builds (cloud gaming / Ubitus)"}
	c.AddCommand(buildsCheckCmd(g), buildsUploadCmd(g), buildsListCmd(g), buildsWaitCmd(g),
		buildsReleaseCmd(g), buildsDeleteCmd(g), buildsDeployCmd(g))
	return c
}

func getApp(ctx context.Context, e *Env, ref string) (*App, error) {
	var res struct {
		App App `json:"app"`
	}
	if err := e.Publisher(ctx, &api.Request{Method: "GET", Path: "/apps/" + url.PathEscape(ref)}, &res); err != nil {
		return nil, err
	}
	return &res.App, nil
}

func buildsCheckCmd(g *Globals) *cobra.Command {
	var folder, exe, typ string
	var noExe bool
	cmd := &cobra.Command{
		Use:   "check <zip>",
		Short: "Check a build zip on this computer before uploading it",
		Long: `Check a build zip with the same rules as the Publisher Console and the TapFun uploader:
one top folder, <folder>/<exe> present (as the app is set up), ASCII names up to the exe,
other names in UTF-8, no encryption, 5 MB or more. Nothing is uploaded.

With --app (and a login), the app's folder, exe and type are read from TapFun.
Without it, pass --folder and --exe, or let tpfn only do the general checks.
Exit code 8 when the zip has errors; the report is on stdout either way.`,
		Example: "  tpfn builds check MyGame.zip --app mygame\n  tpfn builds check MyGame.zip --folder MyGame --exe MyGame.exe --type car",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			e, err := loadEnv(g)
			if err != nil {
				return err
			}
			opt := zipcheck.Options{Type: typ, Folder: folder, Exe: exe, NoExe: noExe}
			if g.App != "" || os.Getenv("TAPFUN_APP") != "" {
				ref, _ := e.AppRef("")
				app, err := getApp(cmd.Context(), e, ref)
				if err != nil {
					return err
				}
				opt.Type, opt.Folder, opt.Exe = app.Type, app.Folder, app.Exe
			}
			return checkAndReport(e, args[0], opt, true)
		},
	}
	f := cmd.Flags()
	f.StringVar(&folder, "folder", "", "the app's folder (the top folder of the zip)")
	f.StringVar(&exe, "exe", "", "the app's exe inside the folder")
	f.StringVar(&typ, "type", "car", "app type: car or ubitus")
	f.BoolVar(&noExe, "no-exe", false, "the build has no exe (Ubitus only)")
	return with(cmd, &Schema{API: "local", Docs: "https://tapfun.dev/en/cloudgaming/#intro-exe-requirements"},
		"check validate inspect zip build structure exe folder lint before upload")
}

// checkAndReport prints the report and returns exit 8 when it has errors.
func checkAndReport(e *Env, file string, opt zipcheck.Options, print bool) error {
	r, err := zipcheck.Check(file, opt)
	if err != nil {
		return output.New(output.ExitUsage, "file", err.Error(), "")
	}
	if print || !r.OK {
		if err := e.P.JSON(r); err != nil {
			return err
		}
	}
	if !r.OK {
		return output.New(output.ExitCheckFail, "zip_check_failed", fmt.Sprintf("%s has %d problem(s); see the report on stdout.", filepath.Base(file), len(r.Errors)), "Fix the zip and run `tpfn builds check` again.")
	}
	return nil
}

type uploadStart struct {
	Version  int       `json:"version"`
	Date     time.Time `json:"date"`
	UploadID string    `json:"uploadId"`
	PartSize int64     `json:"partSize"`
	URLs     []string  `json:"urls"`
}

func buildsUploadCmd(g *Globals) *cobra.Command {
	var noWait, release, skipCheck, deploy bool
	var parallel int
	var timeout time.Duration
	cmd := &cobra.Command{
		Use:   "upload <zip>",
		Short: "Upload a build zip and wait until TapFun has processed it",
		Long: `Upload a build (cloud gaming or Ubitus) the way the Publisher Console's Binary tab does.

1. Checks the zip against the app's folder and exe (skip with --skip-check).
2. Uploads it in parts.
3. Cloud gaming: TapFun creates a new version (1-5 GB takes up to 30 minutes).
   tpfn waits until it is ready (or failed); --release then makes it the
   "First Release" that players launch. Without --release, release it later with
   tpfn builds release <versionId>.
   Ubitus: TapFun transfers the zip to Ubitus. tpfn waits and prints the upload
   path to send to Ubitus. In the test environment --deploy also deploys it and
   waits until Ubitus's servers have it (a few minutes).

Only one version can wait for release at a time, and up to 5 versions are kept;
delete old ones with tpfn builds delete.`,
		Example: "  tpfn builds upload MyGame.zip --app mygame\n  tpfn builds upload MyGame.zip --app mygame --release --force",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			e, err := loadEnv(g)
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			file := args[0]
			st, err := os.Stat(file)
			if err != nil {
				return output.New(output.ExitUsage, "file", err.Error(), "")
			}
			ref, err := e.AppRef("")
			if err != nil {
				return err
			}
			if deploy && noWait {
				return output.Usage("--deploy waits for the transfer to Ubitus, so it cannot be used with --no-wait.", "Leave out --no-wait, or run `tpfn builds deploy` once `tpfn builds list` shows the new version.")
			}
			if release {
				if err := e.Confirm("The new version will be released to players when it is ready."); err != nil {
					return err
				}
			}
			var app *App
			if g.DryRun {
				app = &App{Type: "car"}
			} else if app, err = getApp(ctx, e, ref); err != nil {
				return err
			}
			if app.Type != "car" && app.Type != "ubitus" {
				return output.New(output.ExitUsage, "wrong_app_type", "Builds are only for cloud gaming and Ubitus apps; this app is "+app.Type+".", "")
			}
			if deploy && app.Type != "ubitus" && !g.DryRun {
				return output.Usage("--deploy is for Ubitus apps.", "For cloud gaming, use --release.")
			}
			if !skipCheck && !g.DryRun {
				if err := checkAndReport(e, file, zipcheck.Options{Type: app.Type, Folder: app.Folder, Exe: app.Exe}, false); err != nil {
					return err
				}
			}
			var start uploadStart
			if err := e.Publisher(ctx, &api.Request{Method: "POST", Path: "/apps/" + url.PathEscape(ref) + "/builds",
				JSON: map[string]any{"fileName": filepath.Base(file), "fileSize": st.Size()}}, &start); err != nil {
				return err
			}
			e.P.Notice("Uploading %s (%s) as version %d in %d part(s)...", filepath.Base(file), humanBytes(st.Size()), start.Version, len(start.URLs))
			if err := uploadParts(ctx, e, file, st.Size(), &start, parallel); err != nil {
				return err
			}
			var done struct {
				Type      string `json:"type"`
				Version   int    `json:"version"`
				VersionID string `json:"versionId"`
			}
			if err := e.Publisher(ctx, &api.Request{Method: "POST", Path: "/apps/" + url.PathEscape(ref) + "/builds/complete", JSON: map[string]any{
				"uploadId": start.UploadID, "version": start.Version, "date": start.Date, "fileName": filepath.Base(file), "fileSize": st.Size(),
			}}, &done); err != nil {
				return err
			}
			result := map[string]any{"app": ref, "type": app.Type, "version": start.Version, "uploaded": true}
			if app.Type == "car" {
				result["versionId"] = done.VersionID
				if noWait {
					result["status"] = "Creating"
					result["next"] = "tpfn builds wait " + done.VersionID + " --app " + ref
					return e.P.JSON(result)
				}
				v, err := waitCarVersion(ctx, e, ref, done.VersionID, timeout)
				if err != nil {
					return err
				}
				result["status"] = v.Status
				if release {
					if err := e.Publisher(ctx, &api.Request{Method: "POST", Path: "/apps/" + url.PathEscape(ref) + "/builds/" + url.PathEscape(done.VersionID) + "/release"}, nil); err != nil {
						return err
					}
					result["released"] = true
				} else {
					result["next"] = "tpfn builds release " + done.VersionID + " --app " + ref
				}
				return e.P.JSON(result)
			}
			if noWait {
				result["next"] = "tpfn builds list --app " + ref
				return e.P.JSON(result)
			}
			uploadPath, err := waitUbitusTransfer(ctx, e, ref, &start, st.Size(), timeout)
			if err != nil {
				return err
			}
			result["uploadPath"] = uploadPath
			if deploy {
				res, err := runDeploy(ctx, e, ref, filepath.Base(file), false, timeout)
				if err != nil {
					return err
				}
				result["deploy"] = res
			}
			return e.P.JSON(result)
		},
	}
	f := cmd.Flags()
	f.BoolVar(&noWait, "no-wait", false, "return as soon as the upload is done, without waiting for TapFun to process it")
	f.BoolVar(&release, "release", false, "cloud gaming: release the version (First Release) when it is ready")
	f.BoolVar(&deploy, "deploy", false, "Ubitus, test environment: deploy after the transfer")
	f.BoolVar(&skipCheck, "skip-check", false, "do not check the zip before uploading")
	f.IntVar(&parallel, "parallel", 4, "parts to upload at the same time")
	f.DurationVar(&timeout, "timeout", 90*time.Minute, "how long to wait for TapFun to process the build")
	return with(cmd, &Schema{API: "publisher", Method: "POST", Path: "/api/publisher/v1/apps/{app}/builds", Auth: publisherAuth(), BodyType: "json",
		Body: []Param{{Name: "fileName", Type: "string", Required: true, Flag: "<zip>"}, {Name: "fileSize", Type: "integer", Required: true, Flag: "<zip>"}},
		Notes: []string{
			"Returns {version, date, uploadId, partSize, urls}. PUT each part of the file to urls[i] (part i is bytes i*partSize ..).",
			"Then POST /api/publisher/v1/apps/{app}/builds/complete {uploadId, version, date, fileName, fileSize}.",
			"Cloud gaming: the answer has versionId; poll GET /api/publisher/v1/apps/{app}/builds until its status is not Creating.",
			"Ubitus: poll GET /api/publisher/v1/apps/{app}/builds/transfer?version&date&fileSize until done.",
			"Ubitus with --deploy: then POST /api/publisher/v1/apps/{app}/builds/deploy and poll GET /api/publisher/v1/apps/{app}/builds/deploys/{id} until state is completed or failed.",
		}, Docs: "https://tapfun.dev/en/cloudgaming/#pc-binary-update"},
		"upload build zip binary deploy new version publish exe game files ci release")
}

func humanBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "KMGTPE"[exp])
}

type countingReader struct {
	r io.Reader
	n *atomic.Int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n.Add(int64(n))
	return n, err
}

func uploadParts(ctx context.Context, e *Env, file string, size int64, s *uploadStart, parallel int) error {
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	if parallel < 1 {
		parallel = 1
	}
	var sent atomic.Int64
	pr := e.P.Progress("upload")
	pr.Hint = "uploading"
	sentNow := func() string {
		return fmt.Sprintf("%d%% (%s / %s)", sent.Load()*100/max(size, 1), humanBytes(sent.Load()), humanBytes(size))
	}
	pr.Set(sentNow())
	stop := make(chan struct{})
	var ticking sync.WaitGroup
	ticking.Add(1)
	go func() {
		defer ticking.Done()
		t := time.NewTicker(5 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-stop:
				return
			case <-t.C:
				pr.Set(sentNow())
			}
		}
	}()
	// stops the ticker, then shows the final line (once)
	var finish sync.Once
	done := func(status string) {
		finish.Do(func() {
			close(stop)
			ticking.Wait()
			pr.Done(status)
		})
	}
	defer func() { done(sentNow()) }()

	client := &http.Client{Timeout: 30 * time.Minute}
	sem := make(chan struct{}, parallel)
	var wg sync.WaitGroup
	var mu sync.Mutex
	var firstErr error
	for i, u := range s.URLs {
		off := int64(i) * s.PartSize
		n := min(s.PartSize, size-off)
		if n <= 0 {
			break
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(i int, u string, off, n int64) {
			defer wg.Done()
			defer func() { <-sem }()
			var err error
			for attempt := 1; attempt <= 4; attempt++ {
				var partSent atomic.Int64
				body := &countingReader{r: io.NewSectionReader(f, off, n), n: &partSent}
				req, _ := http.NewRequestWithContext(ctx, http.MethodPut, u, body)
				req.ContentLength = n
				req.Header.Set("Content-Type", "application/zip")
				var res *http.Response
				res, err = client.Do(req)
				if err == nil {
					io.Copy(io.Discard, res.Body)
					res.Body.Close()
					if res.StatusCode < 300 {
						sent.Add(n)
						return
					}
					err = fmt.Errorf("part %d: HTTP %d", i+1, res.StatusCode)
				}
				if ctx.Err() != nil {
					break
				}
				time.Sleep(time.Duration(attempt*attempt) * time.Second)
			}
			mu.Lock()
			if firstErr == nil {
				firstErr = err
			}
			mu.Unlock()
		}(i, u, off, n)
	}
	wg.Wait()
	if firstErr != nil {
		return output.New(output.ExitNetwork, "upload_failed", firstErr.Error(), "Run the upload again. The unfinished upload is discarded by TapFun.")
	}
	done("100% (" + humanBytes(size) + ")")
	return nil
}

// CarVersion is one cloud gaming version as GET /builds returns it.
type CarVersion struct {
	ApplicationVersionID string `json:"applicationVersionId"`
	FileName             string `json:"fileName"`
	Status               string `json:"status"`
	Version              *int   `json:"version"`
	Released             bool   `json:"released"`
}

type carBuilds struct {
	ReleasedVersionID string       `json:"releasedVersionId"`
	UpdateProgress    *int         `json:"updateProgress"`
	Versions          []CarVersion `json:"versions"`
}

func waitCarVersion(ctx context.Context, e *Env, ref, versionID string, timeout time.Duration) (*CarVersion, error) {
	deadline := time.Now().Add(timeout)
	e.P.Notice("Waiting for TapFun to create version %s (this can take up to 30 minutes)...", versionID)
	pr := e.P.Progress("create")
	pr.Hint = "usually done within 30 minutes"
	last := "Waiting"
	defer func() { pr.Done(last) }()
	for {
		var b carBuilds
		if err := e.Publisher(ctx, &api.Request{Method: "GET", Path: "/apps/" + url.PathEscape(ref) + "/builds"}, &b); err != nil {
			return nil, err
		}
		for _, v := range b.Versions {
			if v.ApplicationVersionID != versionID {
				continue
			}
			last = v.Status
			pr.Set(v.Status)
			switch v.Status {
			case "Creating":
			case "CreateFailed":
				return nil, output.New(output.ExitAPI, "version_failed", "TapFun could not create version "+versionID+".",
					"Delete it with `tpfn builds delete "+versionID+"` and upload again. If it keeps failing, contact TapFun.")
			default:
				return &v, nil
			}
		}
		if time.Now().After(deadline) {
			return nil, output.New(output.ExitError, "timeout", "Version "+versionID+" is still being created.", "Check later with `tpfn builds wait "+versionID+"`.")
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(15 * time.Second):
		}
	}
}

func waitUbitusTransfer(ctx context.Context, e *Env, ref string, s *uploadStart, size int64, timeout time.Duration) (string, error) {
	deadline := time.Now().Add(timeout)
	e.P.Notice("Waiting for TapFun to transfer the build to Ubitus...")
	pr := e.P.Progress("transfer")
	last := "Waiting"
	defer func() { pr.Done(last) }()
	q := url.Values{"version": {strconv.Itoa(s.Version)}, "date": {s.Date.Format(time.RFC3339Nano)}, "fileSize": {strconv.FormatInt(size, 10)}}
	for {
		var t struct {
			Done       bool   `json:"done"`
			Progress   int    `json:"progress"`
			UploadPath string `json:"uploadPath"`
		}
		if err := e.Publisher(ctx, &api.Request{Method: "GET", Path: "/apps/" + url.PathEscape(ref) + "/builds/transfer", Query: q}, &t); err != nil {
			return "", err
		}
		if t.Done {
			last = "Transferred"
			return t.UploadPath, nil
		}
		last = strconv.Itoa(t.Progress) + "%"
		pr.Set(last)
		if time.Now().After(deadline) {
			return "", output.New(output.ExitError, "timeout", "The transfer to Ubitus has not finished.", "Check later with `tpfn builds list`.")
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(15 * time.Second):
		}
	}
}

func buildsListCmd(g *Globals) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List the app's versions and whether a new build can be uploaded",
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
			var out json.RawMessage
			if err := e.Publisher(cmd.Context(), &api.Request{Method: "GET", Path: "/apps/" + url.PathEscape(ref) + "/builds"}, &out); err != nil {
				return err
			}
			return e.P.JSON(out)
		},
	}
	return with(cmd, &Schema{API: "publisher", Method: "GET", Path: "/api/publisher/v1/apps/{app}/builds", Auth: publisherAuth(),
		Notes: []string{"Cloud gaming: versions with status Creating / CreateFailed / Normal (waiting for release) / Usable (can be released) / Inuse (released), released flag, uploadable and notUploadableReason.", "Ubitus: version, uploadPath (send it to Ubitus), deployAvailable, deploys (wait for one with tpfn builds wait <id>)."}},
		"list versions builds status released which version is live upload path")
}

func buildsWaitCmd(g *Globals) *cobra.Command {
	var timeout time.Duration
	cmd := &cobra.Command{
		Use:   "wait <versionId | deployId...>",
		Short: "Wait until a cloud gaming version has been created, or a Ubitus deploy has finished",
		Long: `Cloud gaming: wait until the version (ver-...) has been created.
Ubitus (test environment): wait until the deploys finish on Ubitus's servers. Pass the deploy IDs
from tpfn builds deploy --no-wait, or deploys[].id from tpfn builds list.`,
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			e, err := loadEnv(g)
			if err != nil {
				return err
			}
			ref, err := e.AppRef("")
			if err != nil {
				return err
			}
			if ids, ok := deployIDs(args); ok {
				sts, err := waitDeploys(cmd.Context(), e, ref, ids, timeout)
				if err != nil {
					return err
				}
				return e.P.JSON(map[string]any{"deploys": sts})
			}
			if len(args) > 1 {
				return output.Usage("Pass one version ID, or Ubitus deploy IDs (numbers).", "")
			}
			v, err := waitCarVersion(cmd.Context(), e, ref, args[0], timeout)
			if err != nil {
				return err
			}
			return e.P.JSON(v)
		},
	}
	cmd.Flags().DurationVar(&timeout, "timeout", 90*time.Minute, "how long to wait")
	return with(cmd, &Schema{API: "publisher", Method: "GET", Path: "/api/publisher/v1/apps/{app}/builds", Auth: publisherAuth(),
		Notes: []string{"Cloud gaming: polls GET /api/publisher/v1/apps/{app}/builds every 15 seconds.",
			"Ubitus deploy IDs: polls GET /api/publisher/v1/apps/{app}/builds/deploys/{id} every 10 seconds until state is completed or failed."}},
		"wait poll version creating processing ready ubitus deploy finished")
}

func versionAction(g *Globals, use, short, method, suffix, keywords, confirm string) *cobra.Command {
	cmd := &cobra.Command{
		Use:   use + " <versionId>",
		Short: short,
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
			if err := e.Confirm(fmt.Sprintf(confirm, args[0])); err != nil {
				return err
			}
			var out json.RawMessage
			if err := e.Publisher(cmd.Context(), &api.Request{Method: method, Path: "/apps/" + url.PathEscape(ref) + "/builds/" + url.PathEscape(args[0]) + suffix}, &out); err != nil {
				return err
			}
			return e.P.JSON(out)
		},
	}
	return with(cmd, &Schema{API: "publisher", Method: method, Path: "/api/publisher/v1/apps/{app}/builds/{versionId}" + suffix, Auth: publisherAuth()}, keywords)
}

func buildsReleaseCmd(g *Globals) *cobra.Command {
	c := versionAction(g, "release", "Release a cloud gaming version (First Release), or roll back to an earlier one", "POST", "/release",
		"release first release publish go live rollback revert version switch",
		"Version %s will be launched by players from now on (sessions already running continue).")
	c.Long = `Make a version the one players launch ("First Release" in the Publisher Console).
Releasing an earlier version rolls back ("Revert Version"). Sessions that are already
running keep their version; to move everyone, turn maintenance on first
(tpfn apps update <app> --maintenance on).`
	return c
}

func buildsDeleteCmd(g *Globals) *cobra.Command {
	return versionAction(g, "delete", "Delete a cloud gaming version that is not released", "DELETE", "",
		"delete remove version failed old build cleanup", "Version %s will be deleted.")
}

func buildsDeployCmd(g *Globals) *cobra.Command {
	var fileName string
	var noWait bool
	var timeout time.Duration
	cmd := &cobra.Command{
		Use:   "deploy",
		Short: "Ubitus, test environment: deploy the last transferred build",
		Long: `Deploy the build last transferred to Ubitus (test environment only), and wait until Ubitus's
servers have downloaded, unzipped and activated it (a few minutes). With --no-wait, return the deploy
IDs at once; wait for them later with tpfn builds wait <id>.

In production, send the upload path from tpfn builds list to Ubitus instead.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			e, err := loadEnv(g)
			if err != nil {
				return err
			}
			ref, err := e.AppRef("")
			if err != nil {
				return err
			}
			if err := e.Confirm("The last transferred build will be deployed."); err != nil {
				return err
			}
			res, err := runDeploy(cmd.Context(), e, ref, fileName, noWait, timeout)
			if err != nil {
				return err
			}
			return e.P.JSON(res)
		},
	}
	cmd.Flags().StringVar(&fileName, "file-name", "", "zip file name to record with the deploy")
	cmd.Flags().BoolVar(&noWait, "no-wait", false, "return the deploy IDs without waiting for Ubitus")
	cmd.Flags().DurationVar(&timeout, "timeout", 30*time.Minute, "how long to wait for Ubitus")
	return with(cmd, &Schema{API: "publisher", Method: "POST", Path: "/api/publisher/v1/apps/{app}/builds/deploy", Auth: publisherAuth(), BodyType: "json",
		Body: []Param{{Name: "fileName", Type: "string", Flag: "--file-name"}},
		Notes: []string{"Answers {result, deploys: [{id, host, uuid}]}, one deploy per Ubitus server.",
			"Then poll GET /api/publisher/v1/apps/{app}/builds/deploys/{id}: {id, version, fileName, createdAt, host, state (deploying, completed or failed), step (download, unzip, activate), error}."}},
		"ubitus deploy test environment wait finished")
}

// A Ubitus deploy, one per Ubitus server, as POST /builds/deploy starts it.
type deployStarted struct {
	ID   int     `json:"id"`
	Host string  `json:"host"`
	UUID *string `json:"uuid"`
}

// deployStatus is GET /builds/deploys/{id}.
type deployStatus struct {
	ID        int    `json:"id"`
	Version   int    `json:"version,omitempty"`
	FileName  string `json:"fileName,omitempty"`
	CreatedAt string `json:"createdAt,omitempty"`
	Host      string `json:"host,omitempty"`
	State     string `json:"state"`
	Step      string `json:"step,omitempty"`
	Error     string `json:"error,omitempty"`
}

// deployPoll is how often a deploy is polled (a variable for tests).
var deployPoll = 10 * time.Second

// runDeploy deploys the last transferred build and, unless noWait, waits for it.
func runDeploy(ctx context.Context, e *Env, ref, fileName string, noWait bool, timeout time.Duration) (map[string]any, error) {
	var res struct {
		Result  json.RawMessage `json:"result"`
		Deploys []deployStarted `json:"deploys"`
	}
	if err := e.Publisher(ctx, &api.Request{Method: "POST", Path: "/apps/" + url.PathEscape(ref) + "/builds/deploy",
		JSON: map[string]any{"fileName": fileName}}, &res); err != nil {
		return nil, err
	}
	if len(res.Deploys) == 0 {
		// A TapFun server from before deploys were reported: the deploy started, but it cannot be followed.
		e.P.Warn("TapFun started the deploy but does not report its progress here; Ubitus usually takes a few minutes.")
		return map[string]any{"result": res.Result}, nil
	}
	ids := make([]int, len(res.Deploys))
	for i, d := range res.Deploys {
		ids[i] = d.ID
	}
	if noWait {
		return map[string]any{"deploys": res.Deploys, "next": "tpfn builds wait " + joinIDs(ids) + " --app " + ref}, nil
	}
	sts, err := waitDeploys(ctx, e, ref, ids, timeout)
	if err != nil {
		return nil, err
	}
	return map[string]any{"deploys": sts}, nil
}

// deployIDs reports whether every argument is a deploy ID (a number; version IDs are ver-...).
func deployIDs(args []string) ([]int, bool) {
	ids := make([]int, 0, len(args))
	for _, a := range args {
		id, err := strconv.Atoi(a)
		if err != nil || id <= 0 {
			return nil, false
		}
		ids = append(ids, id)
	}
	return ids, true
}

func joinIDs(ids []int) string {
	s := make([]string, len(ids))
	for i, id := range ids {
		s[i] = strconv.Itoa(id)
	}
	return strings.Join(s, " ")
}

var deploySteps = map[string]string{"download": "Downloading", "unzip": "Unzipping", "activate": "Activating"}

// waitDeploys polls the deploys until all have completed, or one has failed.
func waitDeploys(ctx context.Context, e *Env, ref string, ids []int, timeout time.Duration) ([]deployStatus, error) {
	deadline := time.Now().Add(timeout)
	e.P.Notice("Waiting for Ubitus to deploy the build...")
	pr := e.P.Progress("deploy")
	pr.Hint = "usually a few minutes"
	last := "Waiting"
	defer func() { pr.Done(last) }()
	unavailable := 0
	for {
		sts, err := deployStatuses(ctx, e, ref, ids)
		var oe *output.Error
		switch {
		case errors.As(err, &oe) && oe.Code == "deploy_status_unavailable" && unavailable < 5:
			unavailable++ // Ubitus's history did not answer; ask again
		case err != nil:
			return nil, err
		default:
			unavailable = 0
			done := true
			labels := make([]string, 0, len(sts))
			for _, st := range sts {
				switch st.State {
				case "completed":
				case "failed":
					last = "Failed"
					msg := "Ubitus could not deploy the build"
					if st.Host != "" {
						msg += " on " + st.Host
					}
					if st.Error != "" {
						msg += ": " + st.Error
					}
					return nil, output.New(output.ExitError, "deploy_failed", msg+".",
						"Deploy again with `tpfn builds deploy --app "+ref+"`, or tell TapFun the deploy ID "+strconv.Itoa(st.ID)+".")
				default:
					done = false
				}
				l := deploySteps[st.Step]
				switch {
				case st.State == "completed":
					l = "Deployed"
				case l == "" && st.Step != "":
					l = "Deploying (" + st.Step + ")" // a step of Ubitus's that tpfn does not name
				case l == "":
					l = "Deploying"
				}
				if len(sts) > 1 && st.Host != "" {
					l = st.Host + ": " + l
				}
				labels = append(labels, l)
			}
			if done {
				last = "Deployed"
				return sts, nil
			}
			last = strings.Join(labels, ", ")
			pr.Set(last)
		}
		if time.Now().After(deadline) {
			return nil, output.New(output.ExitError, "timeout", "Ubitus has not finished the deploy.", "Check later with `tpfn builds wait "+joinIDs(ids)+" --app "+ref+"`.")
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(deployPoll):
		}
	}
}

func deployStatuses(ctx context.Context, e *Env, ref string, ids []int) ([]deployStatus, error) {
	out := make([]deployStatus, 0, len(ids))
	for _, id := range ids {
		var st deployStatus
		if err := e.Publisher(ctx, &api.Request{Method: "GET", Path: "/apps/" + url.PathEscape(ref) + "/builds/deploys/" + strconv.Itoa(id)}, &st); err != nil {
			return nil, err
		}
		out = append(out, st)
	}
	return out, nil
}
