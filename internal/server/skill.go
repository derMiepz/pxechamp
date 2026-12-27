package server

import (
	"flag"
	"fmt"
	"os"
	"strings"
)

const skillUsage = `Usage: pxechamp skill

Print the Agent Skill (SKILL.md) that teaches an AI agent to write images
of your own. It matches this pxechamp.

Options:
  -h, --help    show this help

Examples:
  pxechamp skill > ~/.claude/skills/pxechamp/SKILL.md
`

// skill has the files of the example in it, so that they are the ones of this version.
func skill() string {
	text := string(embedded("skill/SKILL.md"))
	for _, name := range []string{"tinycore/entry.yaml", "tinycore/resolve.js"} {
		text = strings.ReplaceAll(text, "{{"+name+"}}", string(embedded("plugins/"+name)))
	}
	return text
}

func skillCmd(args []string) error {
	rest, err := parseFlags(os.Stdout, "skill", skillUsage, args, func(*flag.FlagSet) {})
	if err != nil {
		return err
	}
	if len(rest) > 0 {
		return usageError{"skill", "skill takes no arguments, not " + rest[0]}
	}
	fmt.Print(skill())
	return nil
}
