package main

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/termcommands"
	"github.com/CommandemAI/commandem/internal/terminals"
	"github.com/CommandemAI/commandem/internal/termshare"
	"github.com/spf13/cobra"
)

func cmdTerminalCommands(cmd *cobra.Command, args []string) int {
	add, _ := cmd.Flags().GetString("add")
	remove, _ := cmd.Flags().GetString("rm")
	projectWrite, _ := cmd.Flags().GetBool("to-project")
	apply, _ := cmd.Flags().GetBool("apply")
	asJSON, _ := cmd.Flags().GetBool("json")
	used, _ := cmd.Flags().GetString("mark-used")
	last, _ := cmd.Flags().GetBool("last-command")
	ownerRefusal := termshare.ShareRefusal(os.Getenv, os.Getppid())
	if ownerRefusal != "" && (add != "" || remove != "" || last || used != "") {
		return terminalFail(1, "terminal commands is an owner action: %s", ownerRefusal)
	}
	if used != "" && (add != "" || remove != "" || last) || add != "" && remove != "" || projectWrite && add == "" || apply && !projectWrite {
		return terminalFail(2, "use --add NAME or --rm NAME; --apply requires --add and --to-project")
	}
	pattern, command, code := terminalPatternAndText(cmd, args, add != "")
	if code != 0 {
		return code
	}
	if add == "" && command != "" {
		return terminalFail(2, "text is only accepted with --add")
	}
	p, code := resolveProject(pattern)
	if p == nil {
		return code
	}
	if last {
		tab, _ := cmd.Flags().GetString("tab")
		if add != "" || remove != "" || !terminalTabRe.MatchString(tab) {
			return terminalFail(2, "--last-command requires --tab and does not write")
		}
		if !terminalHistoryAllowed(p.Name, p.WorkingDir) {
			return terminalFail(1, "the project's privacy policy does not allow saving terminal commands")
		}
		manager := terminals.Default()
		session, err := manager.Find(p.Name, p.WorkingDir, tab)
		if err != nil || session.State != "running" || manager.Meta(tab).Origin != "owner" {
			return terminalFail(1, "no such running owner terminal")
		}
		marks, err := manager.ReadMarks(tab)
		if err != nil {
			return terminalFail(1, "terminal command marks are unavailable")
		}
		blocks := terminals.BuildBlocks(marks)
		for i := len(blocks) - 1; i >= 0; i-- {
			b := blocks[i]
			if b.Exit == nil {
				continue
			}
			if err := termcommands.Validate("Last command", b.Command); err != nil {
				return terminalFail(1, "%v", err)
			}
			if asJSON {
				return emitJSON(map[string]string{"terminal_command": b.Command})
			}
			fmt.Println(b.Command)
			return 0
		}
		return terminalFail(1, "no completed command is available in this tab")
	}
	if projectWrite {
		if err := termcommands.ValidateForProject(add, command); err != nil {
			return terminalFail(1, "%v", err)
		}
		if code = guardWriteTarget(p.WorkingDir, p.Name, false); code != 0 {
			return code
		}
		lines, err := registry.AppendTerminalScript(p.WorkingDir, registry.Script{Name: add, Command: command}, apply)
		if err != nil {
			return terminalFail(1, "terminal commands: %v", err)
		}
		if asJSON {
			return emitJSON(map[string]any{"terminal_commands": map[string]any{"toml": lines, "applied": apply}})
		}
		fmt.Print(lines)
		return 0
	}
	// Repository commands are already visible in the project. Personal
	// commands are only loaded when the caller passes the owner check.
	var personal []termcommands.Item
	if ownerRefusal == "" {
		root := support.Dir()
		if root == "" {
			return terminalFail(1, "support directory unavailable")
		}
		path := filepath.Join(root, "terminal-commands.json")
		if used != "" {
			if err := termcommands.NoteUsed(path, p.Name, used, time.Now()); err != nil {
				return terminalFail(1, "terminal commands: %v", err)
			}
			return 0
		}
		if add != "" || remove != "" {
			name := add
			if remove != "" {
				name = remove
			}
			if err := termcommands.Change(path, p.Name, name, command, remove != "", time.Now()); err != nil {
				return terminalFail(1, "terminal commands: %v", err)
			}
		}
		var err error
		personal, err = termcommands.List(path, p.Name)
		if err != nil {
			return terminalFail(1, "terminal commands: %v", err)
		}
	}
	config, err := registry.LoadManifest(p.WorkingDir)
	if err != nil && registry.HasManifest(p.WorkingDir) {
		return terminalFail(1, "terminal commands: %v", err)
	}
	type row struct {
		Name    string `json:"name"`
		Command string `json:"command"`
		Source  string `json:"source"`
	}
	rows := make([]row, 0, len(personal)+len(config.Scripts)+3)
	for _, v := range personal {
		rows = append(rows, row{v.Name, v.Command, "saved"})
	}
	for _, v := range config.Scripts {
		rows = append(rows, row{v.Name, v.Command, "repo"})
	}
	for _, v := range []row{{"Check", config.CheckCommand, "repo"}, {"Run", config.RunCommand, "repo"}, {"Deploy", config.DeployCommand, "repo"}} {
		if v.Command != "" {
			rows = append(rows, v)
		}
	}
	if asJSON {
		return emitJSON(map[string]any{"terminal_commands": rows})
	}
	for _, v := range rows {
		fmt.Printf("%s\t%s\t%s\n", v.Source, v.Name, v.Command)
	}
	return 0
}
