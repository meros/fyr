package tools

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/meros/fyr/internal/mcp"
	"github.com/meros/fyr/internal/toolname"
)

// show (SPEC 0.5 V0.19, V0.47): the agent shows an image, a page, a folder
// or a screenshot of a URL in its thread.

// ShowRequest is a checked show call: exactly one of Path, HTML or URL, and
// the size the preview takes.
type ShowRequest struct {
	Path, HTML, URL, Title, Caption, Entry string
	// Sized: a size was given; Width and Height are it, or the phone's.
	Sized         bool
	Width, Height int
	Full          bool
}

// showHost is what show needs: the engine stores the file or takes the
// screenshot and adds the preview to the thread.
type showHost interface {
	Show(ctx context.Context, thread string, r ShowRequest) (string, error)
}

// ShowDesc is show's description.
const ShowDesc = "Show something to the user inside this Fyr thread, on desktop and phone. Give exactly one of: path (an image file; an HTML page, shown with the files next to it; or a folder, shown from its index.html or entry), html (a page or an HTML fragment; fragments get the Fyr theme with CSS variables --bg --fg --muted --line --accent and light and dark modes), or url (Fyr takes a screenshot of the page, for example a dev server on localhost, and shows it). Pages run real HTML in a sandbox: scripts, ES modules, WebGL, WASM, workers, and their own files by relative URL (models such as .glb, textures, .wasm). Libraries load only from cdnjs.cloudflare.com, cdn.jsdelivr.net, unpkg.com, esm.sh, ajax.googleapis.com and www.gstatic.com; no other network, no Fyr API. A folder is at most 500 files and 50 MB (dot names and node_modules are skipped). A 3D page, for example:\n<script type=importmap>{\"imports\":{\"three\":\"https://cdn.jsdelivr.net/npm/three@0.170.0/build/three.module.js\",\"three/addons/\":\"https://cdn.jsdelivr.net/npm/three@0.170.0/examples/jsm/\"}}</script>\n<style>body{margin:0}canvas{display:block;width:100vw;height:100vh;touch-action:none}</style>\n<script type=module>\nimport * as THREE from 'three'; import {OrbitControls} from 'three/addons/controls/OrbitControls.js';\nconst r=new THREE.WebGLRenderer({antialias:true}); r.setSize(innerWidth,innerHeight); document.body.append(r.domElement);\nconst s=new THREE.Scene(), c=new THREE.PerspectiveCamera(50,innerWidth/innerHeight,0.1,100); c.position.set(2,2,3);\ns.add(new THREE.Mesh(new THREE.TorusKnotGeometry(.6,.2,128,16), new THREE.MeshNormalMaterial()));\nconst o=new OrbitControls(c,r.domElement); r.setAnimationLoop(()=>{o.update(); r.render(s,c)});\n</script>\nA model in a folder: <script type=module src=\"https://ajax.googleapis.com/ajax/libs/model-viewer/4.0.0/model-viewer.min.js\"></script><model-viewer src=\"duck.glb\" camera-controls auto-rotate style=\"width:100%;height:100vh\"></model-viewer>. Optional: title, caption, size (phone, desktop or WxH; without it an HTML card is 16:10) and full (whole page). Returns at once with the stored file's path; read that file only if you need to look at it yourself. Use it after UI work and whenever a picture says more than text."

func showTool(h Host) mcp.Tool {
	type args struct {
		Path    string `json:"path" mcp:"raw" desc:"A local image, an HTML page (with the files next to it) or a folder (index.html or entry)."`
		Entry   string `json:"entry" mcp:"raw" desc:"For a folder: the page to open, a relative path (default index.html)."`
		HTML    string `json:"html" mcp:"raw" desc:"A self-contained HTML page or fragment."`
		URL     string `json:"url" mcp:"raw" desc:"An http(s) page to screenshot."`
		Title   string `json:"title" mcp:"raw" desc:"A short title."`
		Caption string `json:"caption" mcp:"raw" desc:"One line under it."`
		Size    string `json:"size" mcp:"raw" desc:"phone (390×844), desktop (1280×800) or WxH; for url and html."`
		Full    bool   `json:"full" desc:"Screenshot the whole page, not only the first screen."`
	}
	return mcp.Typed(toolname.Show, ShowDesc, func(ctx context.Context, th string, a args) (string, error) {
		n := 0
		for _, s := range []string{a.Path, a.HTML, a.URL} {
			if s != "" {
				n++
			}
		}
		if n != 1 {
			return "", errors.New("give exactly one of path, html or url")
		}
		w, hgt, err := parseSize(a.Size)
		if err != nil {
			return "", err
		}
		return h.Show(ctx, th, ShowRequest{Path: a.Path, HTML: a.HTML, URL: a.URL, Title: a.Title, Caption: a.Caption, Entry: a.Entry,
			Sized: strings.TrimSpace(a.Size) != "", Width: w, Height: hgt, Full: a.Full})
	})
}

// parseSize reads show's size: phone, desktop or WxH.
func parseSize(s string) (int, int, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "phone":
		return 390, 844, nil
	case "desktop":
		return 1280, 800, nil
	}
	parts := strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return r == 'x' || r == '×' })
	if len(parts) == 2 {
		w, e1 := strconv.Atoi(strings.TrimSpace(parts[0]))
		h, e2 := strconv.Atoi(strings.TrimSpace(parts[1]))
		if e1 == nil && e2 == nil && w >= 200 && h >= 200 && w <= 2560 && h <= 4000 {
			return w, h, nil
		}
	}
	return 0, 0, fmt.Errorf("size must be phone, desktop or WxH (200 to 2560 by 200 to 4000)")
}
