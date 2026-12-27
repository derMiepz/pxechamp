package main

import (
	"cmp"
	"encoding/base64"
	"fmt"
	"html/template"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

type shown struct {
	ID string
	record
	Failures string
	Pictures []picture
	Log      string
}

type picture struct {
	Name string
	URL  template.URL
}

var page = template.Must(template.New("").Parse(`<!doctype html>
<html lang="en"><meta charset="utf-8"><meta name="viewport" content="width=device-width">
<title>PXEChamp tests {{.Day}}: {{.Summary}}</title>
<style>
body { font: 16px/1.5 system-ui, sans-serif; max-width: 70rem; margin: 2rem auto; padding: 0 1rem; color: #222 }
.red { color: #b00020 } .green { color: #1a7f37 }
section { border-left: 4px solid #b00020; padding-left: 1rem; margin: 2rem 0 }
img { max-width: 100%; border: 1px solid #ccc } pre { overflow: auto; background: #f4f4f4; padding: .8rem; font-size: 13px }
table { border-collapse: collapse; width: 100% } td, th { text-align: left; vertical-align: top; padding: .3rem .8rem .3rem 0; border-top: 1px solid #ddd; overflow-wrap: anywhere }
</style>
<h1>{{.Summary}}</h1>
<p>{{.Day}}, {{.Took}}, commit {{.Commit}}{{with .Stopped}}, ended early: {{.}}{{end}}</p>
{{with .Crash}}<p class="red">{{.}} What was done until then is in this report.</p>
{{end}}{{range .Red}}<section><h2 class="red">{{.ID}}</h2>
<p>{{.Failures}}<br>Version {{.Version}}, twice red, {{.When.Format "2006-01-02 15:04"}}. Everything of it: reports/{{.Folder}}</p>
{{range .Pictures}}<figure><img src="{{.URL}}" alt="{{.Name}}"><figcaption>{{.Name}}</figcaption></figure>{{end}}
<details><summary>End of the log</summary><pre>{{.Log}}</pre></details></section>
{{end}}{{if .Sources}}<h2 class="red">Sources that do not answer</h2><table>{{range .Sources}}<tr><td>{{index . 0}}<td>{{index . 1}}{{end}}</table>{{end}}
{{if .Older}}<h2 class="red">Still red from before</h2><table>{{range .Older}}<tr><td>{{.ID}}<td>{{.Version}}<td>{{.When.Format "2006-01-02"}}<td>{{.Failures}}{{end}}</table>{{end}}
{{if .Left}}<h2>Did not run</h2><table>{{range .Left}}<tr><td>{{index . 0}}<td>{{index . 1}}{{end}}</table>{{end}}
{{if .Green}}<h2 class="green">Green</h2><table><tr><th>Case<th>Version<th>Time<th>What was seen{{range .Green}}
<tr><td>{{.ID}}<td>{{.Version}}<td>{{.Seconds}} s<td>{{if .First}}<b>Red at the first try.</b> {{end}}{{range .Steps}}{{index . 0}}: {{index . 1}}<br>{{end}}{{end}}</table>{{end}}
`))

// report writes reports/NIGHT/report.html, one file with the pictures in it, and links it as reports/latest.html.
func (n *night) report() error {
	name := n.started.Format("2006-01-02-1504")
	var red, green, older []shown
	for id, r := range n.state.Cases {
		s := shown{ID: id, record: r, Failures: failures(r.Steps)}
		switch ran := slices.Contains(n.ran, id); {
		case r.Result == "red" && ran:
			s.Pictures, s.Log = evidence(n.path("reports/" + r.Folder))
			red = append(red, s)
		case r.Result == "red":
			older = append(older, s)
		case ran:
			green = append(green, s)
		}
	}
	for _, l := range [][]shown{red, green, older} {
		slices.SortFunc(l, func(a, b shown) int { return cmp.Compare(a.ID, b.ID) })
	}
	summary := fmt.Sprintf("%d red, %d green", len(red)+len(n.sources), len(green))
	if len(red)+len(green)+len(n.sources)+len(n.left) == 0 {
		summary = "nothing new, nothing ran"
	}
	os.MkdirAll(n.path("reports/"+name), 0o755)
	f, err := os.Create(n.path("reports/" + name + "/report.html"))
	if err != nil {
		return err
	}
	defer f.Close()
	if err := page.Execute(f, map[string]any{"Day": n.started.Format("2006-01-02 15:04"), "Took": time.Since(n.started).Round(time.Minute), "Commit": n.commit,
		"Stopped": n.stopped, "Crash": n.crash, "Summary": summary, "Red": red, "Green": green, "Older": older, "Left": n.left, "Sources": n.sources}); err != nil {
		return err
	}
	link := n.path("reports/latest.html")
	os.Remove(link)
	os.Remove(n.path("running.json"))
	fmt.Printf("%s, %d did not run\n%s\n", summary, len(n.left), f.Name())
	return os.Symlink(name+"/report.html", link)
}

// evidence returns the last pictures of a case and the end of its log.
func evidence(folder string) (pics []picture, log string) {
	b, _ := os.ReadFile(filepath.Join(folder, "log"))
	files, _ := filepath.Glob(filepath.Join(folder, "out/*.png"))
	slices.SortFunc(files, func(a, b string) int { return changed(b).Compare(changed(a)) })
	for _, f := range files[:min(4, len(files))] {
		if p, err := os.ReadFile(f); err == nil {
			pics = append(pics, picture{strings.TrimSuffix(filepath.Base(f), ".png"), template.URL("data:image/png;base64," + base64.StdEncoding.EncodeToString(p))})
		}
	}
	return pics, tail(string(b), 60)
}
