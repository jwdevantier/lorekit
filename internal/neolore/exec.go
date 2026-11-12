package neolore

import (
	"bytes"
	"io"
	"os/exec"

	tea "charm.land/bubbletea/v2"

	"lorebird.dev/lorekit/internal/lorekit"
)

// interactiveExecCommand runs one Lua sh(interactive=true) request while
// Bubble Tea releases the terminal. Stdout is captured without being echoed so
// credential helpers can return secrets; stdin and stderr use the terminal.
type interactiveExecCommand struct {
	command *exec.Cmd
	stdout  bytes.Buffer
	stderr  bytes.Buffer
	ran     bool
	runErr  error
}

func (c *interactiveExecCommand) SetStdin(stdin io.Reader) {
	if c.command.Stdin == nil {
		c.command.Stdin = stdin
	}
}

func (c *interactiveExecCommand) SetStdout(io.Writer) {
	c.command.Stdout = &c.stdout
}

func (c *interactiveExecCommand) SetStderr(stderr io.Writer) {
	c.command.Stderr = io.MultiWriter(&c.stderr, stderr)
}

func (c *interactiveExecCommand) Run() error {
	c.ran = true
	if c.command.Stdout == nil {
		c.command.Stdout = &c.stdout
	}
	if c.command.Stderr == nil {
		c.command.Stderr = &c.stderr
	}
	c.runErr = c.command.Run()
	return c.runErr
}

func (c *interactiveExecCommand) result(terminalErr error) lorekit.ExecResult {
	err := c.runErr
	if !c.ran {
		err = terminalErr
	}
	result := lorekit.ExecResult{Stdout: c.stdout.String(), Stderr: c.stderr.String()}
	if err == nil {
		return result
	}
	result.ExitCode = -1
	if exit, ok := err.(*exec.ExitError); ok {
		result.ExitCode = exit.ExitCode()
	} else {
		result.Stderr += "sh: " + err.Error()
	}
	return result
}

// execInteractive scopes Bubble Tea's terminal handoff to this one subprocess.
// The reply releases the Lua worker to continue (for example, with SMTP) after
// Bubble Tea has restored neolore's screen.
func execInteractive(request lorekit.ExecRequest) tea.Cmd {
	command := &interactiveExecCommand{command: request.Command}
	return tea.Exec(command, func(terminalErr error) tea.Msg {
		request.Reply <- command.result(terminalErr)
		return interactiveExecFinishedMsg{err: terminalErr}
	})
}
