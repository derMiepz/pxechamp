package server

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/wubbl0rz/pxechamp/guide"
)

// packageFiles writes the man pages (man1, man7) and the completions (bash, zsh, fish) into DIR.
func packageFiles(args []string) error {
	if len(args) != 1 {
		return usageError{"help", "package-files takes a folder"}
	}
	files := completions()
	pages, err := guidePages(guide.Pages)
	if err != nil {
		return err
	}
	for _, p := range pages {
		md, err := fs.ReadFile(guide.Pages, p)
		if err != nil {
			return err
		}
		name, text := manPage(strings.TrimSuffix(p, ".md"), string(md))
		files[name] = text
	}
	for name, text := range files {
		path := filepath.Join(args[0], name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			return err
		}
	}
	return nil
}

// manPage makes a man page of a page of the guide: pxechamp(1) of README, pxechamp-COMMAND(1), pxechamp-TOPIC(7).
func manPage(page, md string) (file, text string) {
	name, section := "pxechamp-"+page, "7"
	for _, c := range commands {
		if c.name == page {
			section = "1"
		}
	}
	if page == "README" {
		name, section = "pxechamp", "1"
	}
	title, body, _ := strings.Cut(md, "\n")
	summary := strings.TrimPrefix(title, "# ")
	for _, c := range commands {
		if c.name == page {
			summary = c.summary
		}
	}
	if page == "README" {
		summary = "network-boot x86_64 machines from a menu that keeps itself current"
	}
	// one level up: the title of the page is the one of the man page
	code := false
	lines := strings.Split(body, "\n")
	for i, l := range lines {
		if strings.HasPrefix(strings.TrimSpace(l), "```") {
			code = !code
		} else if !code && strings.HasPrefix(l, "##") {
			lines[i] = l[1:]
		}
	}
	_, r, _ := strings.Cut(roff(strings.Join(lines, "\n")), "\n")
	head := fmt.Sprintf(".TH %s %s \"\" \"pxechamp %s\" \"pxechamp guide\"\n.SH NAME\n%s \\- %s\n.SH DESCRIPTION\n", strings.ToUpper(name), section, version(), name, summary)
	return "man" + section + "/" + name + "." + section, head + r
}

var optionLine = regexp.MustCompile(`(?m)^  (?:-\w, )?(--[a-z-]+)(?: ([A-Z]+))? +(.*)$`)

// completions are made from the --help texts and the built-in entries.
func completions() map[string]string {
	var ids, names, bash, zsh, zshNames, fish []string
	entries, _ := loadEntries("")
	for _, e := range entries {
		if e.Resolve != "" {
			ids = append(ids, e.ID)
		}
	}
	quote := func(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
	for _, c := range commands {
		names = append(names, c.name)
		zshNames = append(zshNames, quote(c.name+":"+strings.ReplaceAll(c.summary, ":", `\:`)))
		fish = append(fish, fmt.Sprintf("complete -c pxechamp -n __fish_use_subcommand -a %s -d %s", c.name, quote(c.summary)))
		on := "-n '__fish_seen_subcommand_from " + c.name + "'"
		var words, args []string
		for _, m := range optionLine.FindAllStringSubmatch(c.usage, -1) {
			opt, value, about := m[1], m[2], strings.NewReplacer("[", "(", "]", ")", ":", "").Replace(m[3])
			words = append(words, opt)
			arg, f := opt+"["+about+"]", fmt.Sprintf("complete -c pxechamp %s -l %s -d %s", on, opt[2:], quote(about))
			switch value {
			case "":
			case "DIR":
				arg, f = arg+":folder:_files -/", f+" -r -a '(__fish_complete_directories)'"
			case "NAME":
				arg, f = arg+":interface:_net_interfaces", f+" -r -a '(ls /sys/class/net)'"
			default:
				arg, f = arg+":"+strings.ToLower(value)+":", f+" -r"
			}
			args, fish = append(args, quote(arg)), append(fish, f)
		}
		if strings.Contains(c.usage, "[ENTRY...]") {
			words = append(words, ids...)
			args = append(args, quote("*:entry:("+strings.Join(ids, " ")+")"))
			fish = append(fish, fmt.Sprintf("complete -c pxechamp %s -a %s", on, quote(strings.Join(ids, " "))))
		}
		bash = append(bash, fmt.Sprintf("\t%s) words=%s ;;", c.name, quote(strings.Join(words, " "))))
		zsh = append(zsh, fmt.Sprintf("\t%s) _arguments %s ;;", c.name, strings.Join(args, " ")))
	}
	return map[string]string{
		"completions/bash": `_pxechamp() {
	local cur=${COMP_WORDS[COMP_CWORD]} words
	case ${COMP_WORDS[COMP_CWORD - 1]} in
	--data | --entries) compopt -o filenames; mapfile -t COMPREPLY < <(compgen -d -- "$cur"); return ;;
	--interface) mapfile -t COMPREPLY < <(compgen -W "$(ls /sys/class/net)" -- "$cur"); return ;;
	--listen) return ;;
	esac
	case $COMP_CWORD:${COMP_WORDS[1]} in
	1:*) words='` + strings.Join(names, " ") + ` --help --version' ;;
	esac
	((COMP_CWORD > 1)) && case ${COMP_WORDS[1]} in
` + strings.Join(bash, "\n") + `
	esac
	mapfile -t COMPREPLY < <(compgen -W "$words" -- "$cur")
}
complete -F _pxechamp pxechamp
`,
		"completions/zsh": `#compdef pxechamp
if ((CURRENT == 2)); then
	local -a names=(` + strings.Join(zshNames, " ") + `)
	_describe command names
	return
fi
local command=$words[2]
shift words
((CURRENT--))
case $command in
` + strings.Join(zsh, "\n") + `
esac
`,
		"completions/fish": "complete -c pxechamp -f\n" + strings.Join(fish, "\n") + "\n",
	}
}
