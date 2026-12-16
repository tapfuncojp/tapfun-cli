package cli

// Store listing images and manuals, and the loading images of Ubitus apps.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/textproto"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/tapfuncojp/tapfun-cli/internal/api"
	"github.com/tapfuncojp/tapfun-cli/internal/output"
)

// The server's limit for one image.
const maxMediaBytes = 256 << 20

var (
	mediaSlots = []string{"icon", "rectangle", "loading-pc", "loading-sp"}
	mediaLists = []string{"images", "manuals"}
)

type mediaState struct {
	Media struct {
		Images  []string `json:"images"`
		Manuals []string `json:"manuals"`
	} `json:"media"`
}

func (m *mediaState) list(name string) []string {
	if name == "manuals" {
		return m.Media.Manuals
	}
	return m.Media.Images
}

func oneOf(what, v string, choices []string) error {
	for _, c := range choices {
		if v == c {
			return nil
		}
	}
	return output.Usage(fmt.Sprintf("%s %q: use one of %s", what, v, strings.Join(choices, ", ")), "")
}

// imageUpload is a multipart/form-data body with the file in the field "file".
// The body is a *bytes.Reader so that it can be sent again after a token refresh.
func imageUpload(method, path, file string) (*api.Request, error) {
	st, err := os.Stat(file)
	if err != nil {
		return nil, output.New(output.ExitUsage, "file", err.Error(), "")
	}
	if st.IsDir() {
		return nil, output.New(output.ExitUsage, "file", file+" is a directory", "")
	}
	if st.Size() > maxMediaBytes {
		return nil, output.New(output.ExitUsage, "file_too_large", fmt.Sprintf("%s is %d bytes; an image must be %d MB or smaller", file, st.Size(), maxMediaBytes>>20), "")
	}
	f, err := os.Open(file)
	if err != nil {
		return nil, output.New(output.ExitUsage, "file", err.Error(), "")
	}
	defer f.Close()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	h := textproto.MIMEHeader{}
	h.Set("Content-Disposition", `form-data; name="file"; filename="`+strings.NewReplacer(`"`, "", "\r", "", "\n", "").Replace(filepath.Base(file))+`"`)
	h.Set("Content-Type", imageType(file))
	w, err := mw.CreatePart(h)
	if err != nil {
		return nil, err
	}
	if _, err := io.Copy(w, f); err != nil {
		return nil, err
	}
	if err := mw.Close(); err != nil {
		return nil, err
	}
	return &api.Request{
		Method: method, Path: path,
		Body: bytes.NewReader(buf.Bytes()), ContentType: mw.FormDataContentType(),
		DryRunBody: map[string]string{"file": fmt.Sprintf("%s (%d bytes, %s)", file, st.Size(), imageType(file))},
		Timeout:    30 * time.Minute,
	}, nil
}

func mediaCmd(g *Globals) *cobra.Command {
	c := &cobra.Command{Use: "media", Short: "Store listing images and manuals (icon, banner, screenshots), and Ubitus loading images"}
	c.AddCommand(mediaGetCmd(g), mediaSetCmd(g), mediaAddCmd(g), mediaSetListCmd(g), mediaRemoveCmd(g))
	return c
}

func mediaGetCmd(g *Globals) *cobra.Command {
	return appRead(g, readSpec{
		use:      "get",
		short:    "Show the app's images: icon, rectangle, loading images, screenshots and manuals",
		long:     "The URLs of the app's store listing images (icon, rectangle = banner, images = screenshots, manuals) and of the loading images of Ubitus apps (loadingPC, loadingSP).",
		path:     "/media",
		keywords: "media images icon banner rectangle screenshots manuals loading image store listing",
	})
}

func mediaSetCmd(g *Globals) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "set <icon|rectangle|loading-pc|loading-sp> <file>",
		Short: "Replace the icon, the rectangle banner or a loading image",
		Long: `Replaces one image of the app with a file (PNG, JPEG, GIF, WebP or SVG; up to 256 MB).
icon and rectangle (the banner) are store listing images. loading-pc and loading-sp are shown while an Ubitus app starts;
they are stored as is (an animated GIF stays animated). Prints the app's images afterwards.`,
		Example: "  tpfn media set icon icon.png --app mygame",
		Args:    cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := oneOf("image", args[0], mediaSlots); err != nil {
				return err
			}
			e, err := loadEnv(g)
			if err != nil {
				return err
			}
			ref, err := e.AppRef("")
			if err != nil {
				return err
			}
			r, err := imageUpload("PUT", "/apps/"+url.PathEscape(ref)+"/media/"+args[0], args[1])
			if err != nil {
				return err
			}
			var out json.RawMessage
			if err := e.Publisher(cmd.Context(), r, &out); err != nil {
				return err
			}
			return e.P.JSON(out)
		},
	}
	return with(cmd, &Schema{API: "publisher", Method: "PUT", Path: "/api/publisher/v1/apps/{app}/media/{icon|rectangle|loading-pc|loading-sp}", Auth: publisherAuth(),
		Body: []Param{{Name: "file", Type: "file", Required: true, Flag: "<file>"}}, BodyType: "multipart",
		Notes: []string{"Returns {media}. Over 256 MB or no file: 400 invalid. A file the image store does not accept: 502 upload_failed."}},
		"set replace change upload icon banner rectangle loading image gif ubitus store listing")
}

func mediaAddCmd(g *Globals) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "add <images|manuals|detail-images> <file>...",
		Aliases: []string{"upload"},
		Short:   "Upload screenshots or manual pages (added at the end), or images for the description",
		Long: `Uploads files one by one (PNG, JPEG, GIF, WebP or SVG; up to 256 MB each).
images (screenshots) and manuals: each file is added at the end of the list; prints the app's images afterwards ({media}).
detail-images: images to put in the description (detail); prints their URLs ({urls}) and does not change the app.
Put a URL in the description with tpfn apps update --set detail=...`,
		Example: "  tpfn media add images shot1.png shot2.png --app mygame",
		Args:    cobra.MinimumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			kind := args[0]
			if err := oneOf("list", kind, append(append([]string{}, mediaLists...), "detail-images")); err != nil {
				return err
			}
			e, err := loadEnv(g)
			if err != nil {
				return err
			}
			ref, err := e.AppRef("")
			if err != nil {
				return err
			}
			files := args[1:]
			reqs := make([]*api.Request, 0, len(files))
			for _, f := range files {
				r, err := imageUpload("POST", "/apps/"+url.PathEscape(ref)+"/media/"+kind, f)
				if err != nil {
					return err
				}
				reqs = append(reqs, r)
			}
			var last json.RawMessage
			urls := []string{}
			for i, r := range reqs {
				var out json.RawMessage
				if err := e.Publisher(cmd.Context(), r, &out); err != nil {
					if i > 0 {
						e.P.Warn("uploaded %d of %d files before the error: %s", i, len(files), strings.Join(files[:i], ", "))
					}
					return err
				}
				e.P.Notice("uploaded %s (%d/%d)", files[i], i+1, len(files))
				if kind == "detail-images" {
					var u struct {
						URL string `json:"url"`
					}
					_ = json.Unmarshal(out, &u)
					urls = append(urls, u.URL)
				}
				last = out
			}
			if kind == "detail-images" {
				return e.P.JSON(map[string]any{"urls": urls})
			}
			return e.P.JSON(last)
		},
	}
	return with(cmd, &Schema{API: "publisher", Method: "POST", Path: "/api/publisher/v1/apps/{app}/media/{images|manuals|detail-images}", Auth: publisherAuth(),
		Body: []Param{{Name: "file", Type: "file", Required: true, Flag: "<file>"}}, BodyType: "multipart",
		Notes: []string{"One request per file. images/manuals return {media}; detail-images returns {url} (tpfn prints {urls}).",
			"Over 256 MB or no file: 400 invalid. A file the image store does not accept: 502 upload_failed."}},
		"add upload screenshots images manual pages gallery description detail image store listing")
}

func mediaSetListCmd(g *Globals) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "set-list <images|manuals> [url...]",
		Short: "Reorder the screenshots or manual pages (URLs left out are removed)",
		Long: `Sets the screenshots (images) or manual pages (manuals) to the given URLs, in that order. The URLs must already be
in the list (see tpfn media get); upload new ones with tpfn media add. URLs left out are removed: that asks for
confirmation in a terminal, --force otherwise.`,
		Example: "  tpfn media set-list images https://.../b https://.../a --app mygame",
		Args:    cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return putMediaList(cmd, g, args[0], func(current []string) ([]string, error) { return args[1:], nil })
		},
	}
	return with(cmd, mediaListSchema(), "reorder order sort screenshots manual pages move first")
}

func mediaRemoveCmd(g *Globals) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "remove <images|manuals> <url>...",
		Short: "Remove screenshots or manual pages from the list",
		Long:  "Removes the given URLs from the screenshots (images) or manual pages (manuals), keeping the order of the rest. Asks for confirmation in a terminal; --force otherwise.",
		Args:  cobra.MinimumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			drop := map[string]bool{}
			for _, u := range args[1:] {
				drop[u] = true
			}
			return putMediaList(cmd, g, args[0], func(current []string) ([]string, error) {
				if current == nil {
					return []string{"<current " + args[0] + " without " + strings.Join(args[1:], ", ") + ">"}, nil
				}
				have := map[string]bool{}
				for _, u := range current {
					have[u] = true
				}
				for _, u := range args[1:] {
					if !have[u] {
						return nil, output.New(output.ExitNotFound, "not_in_list", u+" is not in "+args[0]+".", "See the URLs with `tpfn media get`.")
					}
				}
				keep := []string{}
				for _, u := range current {
					if !drop[u] {
						keep = append(keep, u)
					}
				}
				return keep, nil
			})
		},
	}
	return with(cmd, mediaListSchema(), "remove delete screenshot manual page image")
}

func mediaListSchema() *Schema {
	return &Schema{API: "publisher", Method: "PUT", Path: "/api/publisher/v1/apps/{app}/media/{images|manuals}", Auth: publisherAuth(),
		Body: []Param{{Name: "urls", Type: "array of string", Required: true, Desc: "the new list, in order; only URLs already in the list"}}, BodyType: "json",
		Notes: []string{"tpfn reads the current list first (GET /media) to confirm removals. Returns {media}. A URL not in the list, or a duplicate: 400 invalid."}}
}

// putMediaList reads the current list (except with --dry-run, where newList
// gets nil), asks before removing anything, and sends the new list.
func putMediaList(cmd *cobra.Command, g *Globals, list string, newList func(current []string) ([]string, error)) error {
	if err := oneOf("list", list, mediaLists); err != nil {
		return err
	}
	e, err := loadEnv(g)
	if err != nil {
		return err
	}
	ref, err := e.AppRef("")
	if err != nil {
		return err
	}
	base := "/apps/" + url.PathEscape(ref) + "/media"
	var current []string
	if !g.DryRun {
		var st mediaState
		if err := e.Publisher(cmd.Context(), &api.Request{Method: "GET", Path: base}, &st); err != nil {
			return err
		}
		current = st.list(list)
		if current == nil {
			current = []string{}
		}
	}
	urls, err := newList(current)
	if err != nil {
		return err
	}
	if current != nil {
		keep := map[string]bool{}
		for _, u := range urls {
			keep[u] = true
		}
		removed := []string{}
		for _, u := range current {
			if !keep[u] {
				removed = append(removed, u)
			}
		}
		if len(removed) > 0 {
			if err := e.Confirm(fmt.Sprintf("Remove %d of %s from %s: %s.", len(removed), list, ref, strings.Join(removed, ", "))); err != nil {
				return err
			}
		}
	}
	var out json.RawMessage
	if err := e.Publisher(cmd.Context(), &api.Request{Method: "PUT", Path: base + "/" + list, JSON: map[string]any{"urls": urls}}, &out); err != nil {
		return err
	}
	return e.P.JSON(out)
}
