// Package hv contains the built-in resources used by the native CLI.
package hv

import "embed"

//go:embed config/*.toml roles/*.toml personas/*.toml playbooks/*.toml rules/*.md .agents/.claude-plugin/plugin.json .agents/LICENSE-pstack .agents/skills/*/SKILL.md
var Assets embed.FS
