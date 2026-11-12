// neolore is a Lua-configured, Neovim-inspired mail TUI.
package main

import (
	"bytes"
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"

	tea "charm.land/bubbletea/v2"

	"lorebird.dev/lorekit/internal/lorekit"
	"lorebird.dev/lorekit/internal/neolore"
)

func main() {
	args := os.Args[1:]
	if len(args) == 1 && (args[0] == "-h" || args[0] == "--help") {
		usage(os.Stdout)
		return
	}
	if len(args) > 0 && args[0] == "fetch" {
		runFetch(args[1:])
		return
	}
	if len(args) == 1 && args[0] == "init" {
		path, created, err := neolore.InitConfig()
		if err != nil {
			fatal(err)
		}
		if _, warning := neolore.EnsureLuaDefinitions(); warning != nil {
			fmt.Fprintln(os.Stderr, "neolore: warning:", warning)
		}
		if created {
			fmt.Println("created", path)
		} else {
			fmt.Println("kept existing", path)
		}
		return
	}
	if len(args) != 0 {
		usage(os.Stderr)
		os.Exit(2)
	}
	config := loadConfig()
	defer config.Close()
	program := tea.NewProgram(neolore.NewModel(config))
	if _, err := program.Run(); err != nil {
		fatal(err)
	}
}

func usage(w io.Writer) {
	fmt.Fprint(w, `neolore — Lua-configured mail TUI

usage:
  neolore         start the TUI (requires an existing config)
  neolore init    create <platform config>/neolore/init.lua
  neolore fetch --profile LABEL
                run the profile's on_fetch hook and index new mail

configuration:
  Uses os.UserConfigDir, normally ~/.config/neolore/init.lua on Linux.
  init never overwrites an existing file. Startup installs LuaLS type
  definitions in .lua-defs and creates .luarc.json when absent.

keys:
  space    leader/menu          space s  search
  space S  sort menu            space r  reply menu
  space f  forward              F        fetch + index
  R        reload view          ctrl+b   toggle sidebar
  tab      switch pane          j/k      move
  enter    open/read            gg/G     first/last
  h/l      collapse/expand       e        edit draft
  ?        help                 q        quit

message reader:
  esc/q    close                j/k      scroll
  ctrl+d/u half-page            pgdn/up  page
  gg/G     top/bottom

live search:
  space s  open search          esc/enter close and retain filter
  ctrl+u   clear filter         ctrl+h   syntax help

sort menu (space S):
  l        latest reply         f        first/root message
  r        reverse current order

reply menu:
  a        reply all            s        directly to sender

draft menu (Drafts with a draft selected):
  s        send                 e        edit
  q        save as draft        d        discard message

Set leader in init.lua to change the menu accelerator (default space).
Use defkey()/defgroup() to extend menus or setmenu() to replace their defaults.
See docs/neolore_config.md for menus and key notation.

theme:
  Optional semantic style groups in init.lua; subtle dark theme with orange accents by default.
`)
}

func runFetch(args []string) {
	flags := flag.NewFlagSet("neolore fetch", flag.ExitOnError)
	label := flags.String("profile", "", "profile to fetch (required)")
	_ = flags.Parse(args)
	if *label == "" || flags.NArg() != 0 {
		fmt.Fprintln(os.Stderr, "usage: neolore fetch --profile LABEL")
		os.Exit(2)
	}
	config := loadConfig()
	defer config.Close()
	profile, ok := config.Profiles[*label]
	if !ok {
		fatal(fmt.Errorf("unknown profile %q", *label))
	}
	lastPhase := ""
	type fetchResult struct {
		indexed int
		err     error
	}
	done := make(chan fetchResult, 1)
	go func() {
		indexed, err := config.Runtime.FetchAndIndex(context.Background(), *label, profile.Maildir, func(progress lorekit.Progress) {
			if progress.Note != lastPhase {
				lastPhase = progress.Note
				fmt.Fprintln(os.Stderr, "fetch:", lastPhase)
			}
		})
		done <- fetchResult{indexed: indexed, err: err}
	}()

	execs := config.Runtime.ExecRequests()
	for {
		select {
		case request, ok := <-execs:
			if !ok {
				execs = nil
				continue
			}
			runLocalInteractive(request)
		case result := <-done:
			if result.err != nil {
				fatal(result.err)
			}
			fmt.Printf("%s: indexed %d new messages\n", *label, result.indexed)
			return
		}
	}
}

// runLocalInteractive is the non-TUI frontend for Lua's interactive sh(). It
// uses the process terminal directly while retaining stdout for secrets.
func runLocalInteractive(request lorekit.ExecRequest) {
	command := request.Command
	var stdout, stderr bytes.Buffer
	command.Stdout = &stdout
	if command.Stdin == nil {
		command.Stdin = os.Stdin
	}
	command.Stderr = io.MultiWriter(&stderr, os.Stderr)
	err := command.Run()
	result := lorekit.ExecResult{Stdout: stdout.String(), Stderr: stderr.String()}
	if err != nil {
		result.ExitCode = -1
		if exit, ok := err.(*exec.ExitError); ok {
			result.ExitCode = exit.ExitCode()
		} else {
			result.Stderr += "sh: " + err.Error()
		}
	}
	request.Reply <- result
}

func loadConfig() *neolore.Config {
	config, err := neolore.LoadConfig()
	if err != nil {
		fatal(err)
	}
	if config.LuaDefsWarning != nil {
		fmt.Fprintln(os.Stderr, "neolore: warning:", config.LuaDefsWarning)
	}
	return config
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "neolore:", err)
	os.Exit(1)
}
