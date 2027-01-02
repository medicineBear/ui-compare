package edge

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A class change does not detach the old element, change its geometry or
// invalidate the reviewed document. A stale reference still looks identical.
func TestLocalRegionIdentity(t *testing.T) {
	for _, scenario := range []string{
		"dom/duplicate", "dom/moved", "dom/missing", "dom/removed", "dom/stable",
		"shadow/duplicate", "shadow/moved", "shadow/frame", "shadow/midTile", "shadow/single", "shadow/stable",
	} {
		t.Run(scenario, func(t *testing.T) {
			tree, mode, _ := strings.Cut(scenario, "/")
			m, access := localPair(t, func(w http.ResponseWriter, req *http.Request, other string) {
				if req.URL.Path == "/child" {
					fmt.Fprint(w, `<!doctype html><style>body{margin:0}iframe{border:0}</style>
						<iframe class="inner" srcdoc="<style>body{margin:0}section{height:64px;width:120px;overflow:auto}</style><section><div style='height:90px'>two</div></section>"></iframe>`)
					return
				}
				const style = `<style>section{width:120px;height:64px;overflow:auto}article{height:90px}iframe{display:block;border:0;width:260px;height:110px}</style>`
				fmt.Fprint(w, `<!doctype html><title>`+req.URL.Path[1:]+`</title>`+style+`
					<section id="first"><article>one</article></section><div id="host"></div>
					<script>
					const mode="`+mode+`", host=document.querySelector('#host');
					const root="`+tree+`"==='shadow'?host.attachShadow({mode:'open'}):host;
					const frame=mode==='frame';
					root.innerHTML='`+style+`'+(frame?'<iframe class="target" src="`+other+`/child"></iframe>':'<section class="target"><article>two</article></section>');
					const target=root.querySelector('.target');
					const next=document.createElement(frame?'iframe':'section');
					next.id='next';
					if(frame) next.src="`+other+`/child"; else next.innerHTML='<article>three</article>';
					document.body.appendChild(next);
					if(location.pathname==='/before' && mode==='missing') target.className='';
					else if(location.pathname==='/before' && mode!=='stable'){
						const trigger=(mode==='midTile'||mode==='single')?target:document.querySelector('#first');
						trigger.addEventListener('scroll',()=>{
							if(!trigger.scrollTop)return;
							if(mode==='removed'){target.remove();return}
							if(mode!=='duplicate') target.className='';
							next.className='target';
						},{once:true});
					}
					</script>`)
			})
			const first = `{"key":"A","selector":"#first"}`
			const target = `{"selector":".target"}`
			fields := `"regions":[` + first + `,{"key":"B","selector":".target"}]`
			key := "B"
			switch scenario {
			case "shadow/frame":
				origin := strings.Replace(m.active.bound[0].tab.Origin, "127.0.0.1", "localhost", 1)
				fields = fmt.Sprintf(`"allow":[%q],"regions":[%s,{"key":"B","frames":[".target",".inner"],"selector":"section"}]`, origin, first)
			case "shadow/moved":
				key = "Manual-R001"
				fields = `"regions":[` + first + `],"bindings":{"R001":"R002"},"pending":[
					{"side":"before","id":"R001","category":"ambiguous","target":` + target + `},
					{"side":"after","id":"R002","category":"ambiguous","target":` + target + `}]`
			case "shadow/single":
				key = "Single-before-R001"
				fields = `"regions":[` + first + `],"pending":[{"side":"before","id":"R001","category":"removed","target":` + target + `}]`
			}
			cfg := localConfig(t, m, fields)
			result, err := m.Capture(t.Context(), CaptureOptions{Access: access, Config: cfg, Output: t.TempDir()}, nil)
			if mode == "removed" {
				if err == nil || !strings.Contains(err.Error(), "恢复") || result == nil || result.Status != "failed" || result.Verdict != "unknown" {
					t.Fatal("removing a saved scrolling node must report restoration failure", err)
				}
				t.Log(mode, result.Status, result.Verdict)
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			var verified bool
			err = m.withLive(t.Context(), access, time.Minute, func(r *liveRun) error {
				return r.pages[0].doc.eval(`(()=>{
					const mode="`+mode+`", host=document.querySelector('#host'), root=host.shadowRoot||host;
					return !!host.shadowRoot===("`+tree+`"==='shadow') &&
						(document.querySelector('#next').className==='target')===(mode!=='stable'&&mode!=='missing') &&
						!!root.querySelector('.target')===(mode==='duplicate'||mode==='stable') &&
						document.querySelector('#first').scrollTop===0 && root.querySelector('section,iframe').scrollTop===0 &&
						!document.adoptedStyleSheets.length && !host.shadowRoot?.adoptedStyleSheets.length;
				})()`, &verified)
			})
			if err != nil || !verified {
				t.Fatal("mutation or restoration check failed", err)
			}
			got := result.ScrollCoverage["before"]
			t.Log(mode, result.Status, result.Verdict, got)
			if mode == "stable" {
				if result.Status != "complete" || result.Verdict != "no_change" || got.Full != 2 || got.Planned != 2 {
					t.Fatal("stable target lost")
				}
				return
			}
			if result.Status != "partial" || result.Verdict != "unknown" || got.Full != 1 || got.Planned != 2 || len(result.Errors) == 0 {
				t.Fatal("stale region counted as evidence")
			}
			var validTiles int
			for _, row := range result.Regions {
				if row.Key == key && (row.Sides["before"] != nil || row.Changed != nil) {
					t.Fatal("invalidated region entered comparison")
				}
				if row.Key == "A" {
					validTiles = row.Sides["before"].Tiles
				}
			}
			files, err := os.ReadDir(filepath.Join(result.Dir, "before"))
			if err != nil {
				t.Fatal(err)
			}
			for _, file := range files {
				if strings.HasPrefix(file.Name(), "part-") {
					validTiles--
				}
			}
			if validTiles != 0 {
				t.Fatal("partial tiles were retained or valid tiles were lost")
			}
		})
	}
}
