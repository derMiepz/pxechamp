# pxechamp skill

Print the skill that teaches AI agents to write [images of your own](custom.md#your-own-images).

## Usage

```text
Usage: pxechamp skill

Print the Agent Skill (SKILL.md) that teaches an AI agent to write images
of your own. It matches this pxechamp.

Options:
  -h, --help    show this help

Examples:
  pxechamp skill > ~/.claude/skills/pxechamp/SKILL.md
```

For Claude Code:

```sh
mkdir -p ~/.claude/skills/pxechamp && pxechamp skill > ~/.claude/skills/pxechamp/SKILL.md
```

Save it again after an upgrade.
