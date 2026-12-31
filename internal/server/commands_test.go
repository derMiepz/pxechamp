package server

import (
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// Ctrl+K finds each setting: its list in Commands.svelte is compared with the page.
func TestCommands(t *testing.T) {
	read := func(name string) string {
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	page := read("web/src/routes/settings/+page.svelte")
	_, list, _ := strings.Cut(read("web/src/lib/Commands.svelte"), "const settings = {")
	list, _, _ = strings.Cut(list, "};")
	var titles, ids []string
	for _, m := range regexp.MustCompile(`(?:'([^']+)'|(\w+)): '([^']+)'`).FindAllStringSubmatch(list, -1) {
		titles, ids = append(titles, m[1]+m[2]), append(ids, m[3])
		if !regexp.MustCompile(`\bid="`+m[3]+`"`).MatchString(page) && !strings.Contains(page, "row('"+m[3]+"'") {
			t.Errorf("%s: the page Settings has no id %q", m[1]+m[2], m[3])
		}
	}
	// what Ctrl+K has elsewhere, what is no setting, and what stands right beside one that is found
	others := []string{"Mode", "Theme", "Signed in", "API tokens", "Logs of the machines", "New password", "New password again",
		"Version", "Data directory", "Listen address", "Interface", "ProxyDHCP and TFTP", "Licences"}
	rows := regexp.MustCompile(`@render row\(\s*'([^']*)',\s*'([^']+)'`).FindAllStringSubmatch(page, -1)
	if len(rows) != strings.Count(page, "@render row(") || len(rows) == 0 || len(ids) == 0 {
		t.Fatalf("read %d rows and %d settings", len(rows), len(ids))
	}
	for _, m := range rows {
		if !slices.Contains(ids, m[1]) && !slices.Contains(titles, m[2]) && !slices.Contains(others, m[2]) {
			t.Errorf("the setting %q is not in the list of Commands.svelte", m[2])
		}
	}
}
