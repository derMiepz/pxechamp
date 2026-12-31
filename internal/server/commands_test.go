package server

import (
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// Ctrl+K finds each setting, and each card of a page by its title: the lists of Commands.svelte are compared with the pages.
func TestCommands(t *testing.T) {
	read := func(name string) string {
		b, err := os.ReadFile("web/src/" + name)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	commands := read("lib/Commands.svelte")
	list := func(name string) string {
		_, s, ok := strings.Cut(commands, "const "+name+" = {")
		s, _, end := strings.Cut(s, "};")
		if !ok || !end {
			t.Fatalf("no list %s", name)
		}
		return s
	}
	pairs := func(s string) map[string]string {
		found := map[string]string{}
		for _, m := range regexp.MustCompile(`(?:'([^']+)'|(\w+)): '([^']+)'`).FindAllStringSubmatch(s, -1) {
			found[m[1]+m[2]] = m[3]
		}
		return found
	}

	page, settings := read("routes/settings/+page.svelte"), pairs(list("settings"))
	for title, id := range settings {
		if !strings.Contains(page, `id="`+id+`"`) && !strings.Contains(page, "row('"+id+"'") {
			t.Errorf("%s: the page Settings has no id %q", title, id)
		}
	}
	// what Ctrl+K has elsewhere, what is no setting, and what stands right beside one that is found
	others := []string{"Mode", "Theme", "Signed in", "API tokens", "Logs of the machines", "Current password", "New password", "New password again",
		"Version", "Data directory", "Listen address", "ProxyDHCP and TFTP", "Licences"}
	rows := regexp.MustCompile(`@render row\(\s*'([^']*)',\s*'([^']+)'`).FindAllStringSubmatch(page, -1)
	if len(rows) != strings.Count(page, "@render row(") || len(rows) == 0 || len(settings) == 0 {
		t.Fatalf("read %d rows and %d settings", len(rows), len(settings))
	}
	for _, m := range rows {
		if settings[m[2]] == "" && !slices.Contains(others, m[2]) {
			t.Errorf("the setting %q is not in the list of Commands.svelte", m[2])
		}
	}

	pages := pairs(list("pages"))
	maps.Copy(pages, pairs(list("morePages")))
	cards := map[string][]string{}
	for _, m := range regexp.MustCompile(`(?:'([^']+)'|(\w+)): \[([^\]]+)\]`).FindAllStringSubmatch(list("cards"), -1) {
		for _, c := range regexp.MustCompile(`'([^']+)'`).FindAllStringSubmatch(m[3], -1) {
			cards[m[1]+m[2]] = append(cards[m[1]+m[2]], c[1])
		}
	}
	files, _ := filepath.Glob("web/src/routes/*/+page.svelte")
	more, _ := filepath.Glob("web/src/routes/images/*/+page.svelte")
	// the title of a card, or a heading in it, that is always the same
	title := regexp.MustCompile(`<(?:Card\.Title|h2)[^>]*>(?:<EntryIcon e=\{\{[^}]*\}\}[^>]*>)?\s*([^<{]+)</`)
	for _, file := range append(files, more...) {
		href := "/" + strings.TrimSuffix(strings.TrimPrefix(file, "web/src/routes/"), "/+page.svelte")
		if href == "/dev" || href == "/themes" || strings.Contains(href, "[") {
			continue
		}
		name := ""
		for p, h := range pages {
			if h == href {
				name = p
			}
		}
		if name == "" {
			t.Errorf("the page %s is not in the lists of Commands.svelte", href)
			continue
		}
		code := read(strings.TrimPrefix(file, "web/src/"))
		for _, m := range regexp.MustCompile(`from '#lib/(\w+\.svelte)'`).FindAllStringSubmatch(code, -1) {
			code += read("lib/" + m[1])
		}
		var there []string
		for _, m := range title.FindAllStringSubmatch(code, -1) {
			there = append(there, m[1])
			// the title of the page, a setting, what is only there for a while
			if m[1] != name && settings[m[1]] == "" && !slices.Contains([]string{"Installing now", "Built-in"}, m[1]) && !slices.Contains(cards[name], m[1]) {
				t.Errorf("the card %q of %s is not in the list of Commands.svelte", m[1], name)
			}
		}
		for _, c := range cards[name] {
			if !slices.Contains(there, c) {
				t.Errorf("%s has no card %q", name, c)
			}
		}
	}
}

// The rows of the menu: "N more" only when there are more than fit.
func TestCommandRows(t *testing.T) {
	out, err := exec.Command("node", "--input-type=module", "-e", `
		import { cut } from './web/src/lib/commands.js';
		const items = (n) => Array.from({ length: n }, (_, i) => i);
		const rows = (groups, room) => cut(groups.map(([n, most]) => ({ heading: n, items: items(n), most })), room).map((g) => g.items.length + '+' + g.left).join(' ');
		for (const [groups, room, want] of [
			[[[0, 5]], 30, ''], [[[1, 5]], 30, '1+0'], [[[4, 5]], 30, '4+0'], [[[5, 5]], 30, '5+0'], [[[6, 5]], 30, '5+1'], [[[500, 5], [40]], 30, '5+495 25+0'],
			[[[20], [20], [20]], 30, '20+0 10+0'], [[[20], [20], [20]], 60, '20+0 20+0 20+0'], [[[2], [9, 3]], 30, '2+0 3+6']
		]) if (rows(groups, room) !== want) console.log(JSON.stringify(groups), room, 'gives', rows(groups, room), 'not', want);
	`).CombinedOutput()
	if err != nil || len(out) > 0 {
		t.Errorf("%v\n%s", err, out)
	}
}
