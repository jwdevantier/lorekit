package lorekit

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sort"
	"strings"
	"sync/atomic"

	"github.com/arnodel/golua/ast"
	"github.com/arnodel/golua/lib"
	rt "github.com/arnodel/golua/runtime"

	"lorebird.dev/lorekit/internal/lorekit/stdlib"
)

type ViewConfig struct {
	Label string
	Query string
}

type ResolvedProfile struct {
	Label, Name, Email, Maildir string
	Views                       []ViewConfig
	SMTP                        *SMTPConfig
}

// Progress is a notice from a fetch or index operation: Done of Total
// (Total == nil means indeterminate), with an optional short phase note.
type Progress struct {
	Done  uint64
	Total *uint64
	Note  string
}

// ProgressSink receives progress notices produced by Lua's status() and
// lorefetch() builtins, and by the FetchAndIndex workflow.
type ProgressSink func(Progress)

// Event is a general Lua-originated notification. Method names are free-form;
// the runtime uses "status" for status-bar text and "progress" for progress.
type Event struct {
	Method string
	Data   any
}

// EventSink receives events emitted by Lua's event()/status() builtins.
type EventSink func(Event)

// Terminal contains the streams temporarily handed to Lua builtins by an
// interactive front end. Stdout is deliberately absent: interactive sh()
// commands keep capturing stdout so credential helpers can return secrets
// without printing them.
type Terminal struct {
	Stdin  io.Reader
	Stderr io.Writer
}

// LuaRuntime owns one goLua state. goLua is not goroutine-safe and the design
// gives the VM exactly one owner: every top-level Go->Lua entry point
// (Load, CallOnFetch, CallOnReply, DeliverOnSend, RunMenuAction) takes the
// inCall guard, so a second goroutine fails loudly instead of corrupting the
// Lua stack. Calls that Lua itself makes back into Go (builtins, SMTP password
// thunks) run on the goroutine that already owns the VM and must not be
// guarded.
//
// The guard is a tripwire, not a lock: it never waits, so a misused call
// returns an error instead of blocking the caller. Callers that legitimately
// want to run something else meanwhile must not be calling into the VM at all.
//
// Consequence for the TUI: only tea.Cmd goroutines may call into LuaRuntime,
// and at most one of them at a time (internal/neolore serialises them with the
// Model.loading gate). Bubble Tea's Update goroutine must never call into it.
type LuaRuntime struct {
	r              *rt.Runtime
	inCall         atomic.Bool
	cleanup        func()
	config         *rt.Table
	smtp           SMTPConfig
	stdout         io.Writer
	terminal       *Terminal
	progress       ProgressSink
	events         EventSink
	tempFiles      []string
	menus          map[string]*luaMenu
	actionHandlers map[rt.Callable]string
	profileOrder   []string
	// smtpProfile is the profile table whose SMTP settings are in smtp. It is
	// kept so a password thunk can be resolved lazily, only when a message is
	// actually delivered over SMTP (see DeliverOnSend and send_smtp).
	smtpProfile *rt.Table
	// newFetcher is an optional test seam; nil means NewFetcher().
	newFetcher func() *Fetcher
}

func NewLuaRuntime(stdout io.Writer) *LuaRuntime {
	if stdout == nil {
		stdout = io.Discard
	}
	vm := &LuaRuntime{r: rt.New(stdout), stdout: stdout}
	vm.cleanup = lib.LoadAll(vm.r)
	stdlib.Register(vm.r)
	vm.installBuiltins()
	vm.installMenuBuiltins()
	return vm
}

// RunWithTerminal makes terminal streams available to sh(...,
// {interactive=true}) for the duration of run. Front ends must release their
// own raw input handling and alternate screen before calling this method.
func (vm *LuaRuntime) RunWithTerminal(terminal Terminal, run func() error) error {
	previous := vm.terminal
	vm.terminal = &terminal
	defer func() { vm.terminal = previous }()
	return run()
}

func (vm *LuaRuntime) Close() {
	if vm.cleanup != nil {
		vm.cleanup()
	}
	for _, path := range vm.tempFiles {
		_ = os.Remove(path)
	}
	vm.tempFiles = nil
	vm.r.Close(nil)
}

// enterCall marks the VM busy for the duration of one top-level Lua call and
// returns the matching release. It fails instead of waiting: concurrent entry
// is a programming error, not something to serialise behind a lock.
func (vm *LuaRuntime) enterCall(name string) (func(), error) {
	if !vm.inCall.CompareAndSwap(false, true) {
		return nil, fmt.Errorf("lua: %s: another goroutine is already running Lua; the runtime has a single owner", name)
	}
	return func() { vm.inCall.Store(false) }, nil
}

// SetProgressSink installs (or clears, with nil) the receiver for progress
// notices from status()/lorefetch() and the FetchAndIndex workflow.
func (vm *LuaRuntime) SetProgressSink(sink ProgressSink) {
	vm.progress = sink
}

// SetEventSink installs (or clears, with nil) the receiver for general events
// emitted by Lua's event() and status("text") builtins.
func (vm *LuaRuntime) SetEventSink(sink EventSink) {
	vm.events = sink
}

func (vm *LuaRuntime) emitProgress(p Progress) {
	if vm.progress != nil {
		vm.progress(p)
	}
}

func (vm *LuaRuntime) emitEvent(event Event) {
	if vm.events != nil {
		vm.events(event)
	}
}

// LoadFile executes a config file and stores its returned/global config table.
func (vm *LuaRuntime) LoadFile(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return vm.Load(string(data))
}
func (vm *LuaRuntime) Load(source string) error {
	release, err := vm.enterCall("Load")
	if err != nil {
		return err
	}
	defer release()
	vm.menus = make(map[string]*luaMenu)
	chunk, err := vm.r.CompileAndLoadLuaChunk("config.lua", []byte(source), rt.TableValue(vm.r.GlobalEnv()))
	if err != nil {
		return err
	}
	order := luaProfileOrder(vm.r, source)
	value, err := rt.Call1(vm.r.MainThread(), rt.FunctionValue(chunk))
	if err != nil {
		return err
	}
	if table, ok := value.TryTable(); ok {
		vm.config = table
	} else {
		config, ok := vm.r.GlobalEnv().Get(rt.StringValue("config")).TryTable()
		if !ok {
			return fmt.Errorf("Lua config must return a table or set global 'config'")
		}
		vm.config = config
	}
	vm.profileOrder = order
	return nil
}
func (vm *LuaRuntime) profile(label string) (*rt.Table, error) {
	if vm.config == nil {
		return nil, fmt.Errorf("no Lua config loaded")
	}
	profiles, ok := vm.config.Get(rt.StringValue("profiles")).TryTable()
	if !ok {
		return nil, fmt.Errorf("config.profiles is not a table")
	}
	profile, ok := profiles.Get(rt.StringValue(label)).TryTable()
	if !ok {
		return nil, fmt.Errorf("unknown profile %q", label)
	}
	return profile, nil
}

// resolveHook implements the hook fallback chain: profile-level hook, then
// top-level global hook, then the caller's built-in default when the returned
// value is nil.
func (vm *LuaRuntime) resolveHook(name, label string) rt.Value {
	if vm.config == nil {
		return rt.NilValue
	}
	if label != "" {
		if profiles, ok := vm.config.Get(rt.StringValue("profiles")).TryTable(); ok {
			if profile, ok := profiles.Get(rt.StringValue(label)).TryTable(); ok {
				if hook := profile.Get(rt.StringValue(name)); !hook.IsNil() {
					return hook
				}
			}
		}
	}
	return vm.config.Get(rt.StringValue(name))
}

func (vm *LuaRuntime) CallOnFetch(label, maildir string) (bool, error) {
	release, err := vm.enterCall("on_fetch")
	if err != nil {
		return false, err
	}
	defer release()
	if _, err := vm.profile(label); err != nil {
		return false, err
	}
	hook := vm.resolveHook("on_fetch", label)
	if hook.IsNil() {
		return true, nil
	}
	value, err := rt.Call1(vm.r.MainThread(), hook, rt.StringValue(label), rt.StringValue(maildir))
	return rt.Truth(value), err
}
func (vm *LuaRuntime) CallOnReply(label string, parent, reply Mail) (Mail, error) {
	release, err := vm.enterCall("on_reply")
	if err != nil {
		return reply, err
	}
	defer release()
	hook := vm.resolveHook("on_reply", label)
	if hook.IsNil() {
		return reply, nil
	}
	replyTable := mailToLua(reply)
	_, err = rt.Call1(vm.r.MainThread(), hook, rt.StringValue(label), rt.TableValue(mailToLua(parent)), rt.TableValue(replyTable))
	if err != nil {
		return reply, err
	}
	return mailFromLua(replyTable), nil
}
func (vm *LuaRuntime) CallOnSend(label string, message Mail) (Mail, error) {
	modified, _, err := vm.DeliverOnSend(label, message)
	return modified, err
}

func (vm *LuaRuntime) DeliverOnSend(label string, message Mail) (Mail, bool, error) {
	release, err := vm.enterCall("on_send")
	if err != nil {
		return message, false, err
	}
	defer release()
	profile, err := vm.profile(label)
	if err != nil {
		return message, false, err
	}
	// Resolve the SMTP settings without running password thunks. A hook may
	// deliver through send_smtp() or something else entirely (an external MTA,
	// a file drop), and a password thunk commonly shells out to a secret store
	// that needs the terminal — the one thing the TUI cannot give it while a
	// send is in flight. Thunks run only where credentials are really needed.
	vm.smtpProfile = profile
	vm.smtp, err = vm.resolveSMTP(profile, false)
	if err != nil {
		return message, false, err
	}
	if vm.config == nil {
		return message, false, fmt.Errorf("no Lua config loaded")
	}
	hook := vm.resolveHook("on_send", label)
	table := mailToLua(message)
	if hook.IsNil() {
		if vm.smtp.Host == "" {
			return message, false, fmt.Errorf("no on_send hook and no smtp config")
		}
		// Built-in delivery is the only path that always needs the password.
		vm.smtp, err = vm.resolveSMTP(profile, true)
		if err != nil {
			return message, false, err
		}
		err := SendSMTP(vm.smtp, bareEmail(message.From), recipientList(message), []byte(message.ToRFC2822()))
		return message, err == nil, err
	}
	value, err := rt.Call1(vm.r.MainThread(), hook, rt.StringValue(label), rt.TableValue(table))
	if err != nil {
		return message, false, err
	}
	return mailFromLua(table), rt.Truth(value), nil
}
func (vm *LuaRuntime) MarginColumn() int {
	if vm.config == nil {
		return 100
	}
	value := vm.config.Get(rt.StringValue("margin_column"))
	n, ok := luaNumber(value)
	if !ok || n < 0 {
		return 100
	}
	return int(n)
}

func (vm *LuaRuntime) Theme() string {
	if vm.config == nil {
		return "light"
	}
	value, _ := vm.config.Get(rt.StringValue("theme")).TryString()
	if value == "" {
		return "light"
	}
	return value
}

func (vm *LuaRuntime) UIScale() float64 {
	if vm.config == nil {
		return 1.0
	}
	value := vm.config.Get(rt.StringValue("ui_scale"))
	scale, ok := luaNumber(value)
	if !ok || scale <= 0 {
		return 1.0
	}
	return scale
}

func (vm *LuaRuntime) HasOnReply() bool { return vm.hasGlobalHook("on_reply") }
func (vm *LuaRuntime) HasOnSend() bool  { return vm.hasGlobalHook("on_send") }

// HasOnReplyFor and HasOnSendFor report the effective hook for a profile,
// including profile-level overrides and global fallbacks.
func (vm *LuaRuntime) HasOnReplyFor(label string) bool {
	return !vm.resolveHook("on_reply", label).IsNil()
}
func (vm *LuaRuntime) HasOnSendFor(label string) bool {
	return !vm.resolveHook("on_send", label).IsNil()
}
func (vm *LuaRuntime) HasOnFetch(label string) bool {
	return !vm.resolveHook("on_fetch", label).IsNil()
}
func (vm *LuaRuntime) hasGlobalHook(name string) bool {
	return vm.config != nil && !vm.config.Get(rt.StringValue(name)).IsNil()
}

func (vm *LuaRuntime) ResolveProfile(label string) (ResolvedProfile, error) {
	profile, err := vm.profile(label)
	if err != nil {
		return ResolvedProfile{}, err
	}
	// Neolore names the global identity table "sender"; this intentionally
	// replaces Lorebird's historical "user" key.
	global, _ := vm.config.Get(rt.StringValue("sender")).TryTable()
	name, email := stringField(profile, "name"), stringField(profile, "email")
	if name == "" && global != nil {
		name = stringField(global, "name")
	}
	if email == "" && global != nil {
		email = stringField(global, "email")
	}
	if name == "" {
		name = "Anonymous"
	}
	if email == "" {
		email = "unknown@localhost"
	}
	resolved := ResolvedProfile{Label: label, Name: name, Email: email, Maildir: stringField(profile, "maildir")}
	if views, ok := profile.Get(rt.StringValue("views")).TryTable(); ok {
		for i := int64(1); i <= views.Len(); i++ {
			if view, ok := views.Get(rt.IntValue(i)).TryTable(); ok {
				resolved.Views = append(resolved.Views, ViewConfig{Label: stringField(view, "label"), Query: stringField(view, "query")})
			}
		}
	}
	smtp, err := vm.resolveSMTP(profile, false)
	if err != nil {
		return ResolvedProfile{}, err
	}
	if smtp.Host != "" {
		resolved.SMTP = &smtp
	}
	return resolved, nil
}

// ProfileOrder returns the profile labels in configuration order. Profiles
// written as literal table fields keep their source order; any profiles added
// dynamically are appended in sorted order.
func (vm *LuaRuntime) ProfileOrder() []string {
	if vm.config == nil {
		return nil
	}
	profiles, ok := vm.config.Get(rt.StringValue("profiles")).TryTable()
	if !ok {
		return nil
	}
	present := make(map[string]bool)
	key := rt.NilValue
	for {
		next, _, ok := profiles.Next(key)
		if !ok || next.IsNil() {
			break
		}
		if label, ok := next.TryString(); ok {
			present[label] = true
		}
		key = next
	}
	order := make([]string, 0, len(present))
	seen := make(map[string]bool)
	for _, label := range vm.profileOrder {
		if present[label] && !seen[label] {
			order = append(order, label)
			seen[label] = true
		}
	}
	var rest []string
	for label := range present {
		if !seen[label] {
			rest = append(rest, label)
		}
	}
	sort.Strings(rest)
	return append(order, rest...)
}

func (vm *LuaRuntime) ResolveAllProfiles() (map[string]ResolvedProfile, error) {
	if vm.config == nil {
		return nil, fmt.Errorf("no Lua config loaded")
	}
	profiles, ok := vm.config.Get(rt.StringValue("profiles")).TryTable()
	if !ok {
		return nil, fmt.Errorf("config.profiles is not a table")
	}
	resolved := make(map[string]ResolvedProfile)
	key := rt.NilValue
	for {
		next, _, ok := profiles.Next(key)
		if !ok || next.IsNil() {
			break
		}
		label, _ := next.TryString()
		profile, err := vm.ResolveProfile(label)
		if err != nil {
			return nil, err
		}
		resolved[label] = profile
		key = next
	}
	return resolved, nil
}

// luaProfileOrder extracts the order of literal profile fields from the Lua
// source. Lua tables do not retain insertion order, so the AST is the only
// place where the order written in the config still exists.
func luaProfileOrder(r *rt.Runtime, source string) []string {
	block, _, err := r.ParseLuaChunk("config.lua", []byte(source))
	if err != nil {
		return nil
	}
	bindings := make(map[string]ast.ExpNode)
	bind := func(name string, value ast.ExpNode) {
		if table, ok := tableExpression(value, bindings); ok {
			bindings[name] = table
		} else {
			delete(bindings, name)
		}
	}
	for _, stat := range block.Stats {
		switch s := stat.(type) {
		case ast.AssignStat:
			for i, dest := range s.Dest {
				if i >= len(s.Src) {
					break
				}
				if name, ok := dest.(ast.Name); ok {
					bind(name.Val, s.Src[i])
				}
			}
		case ast.GlobalStat:
			for i, name := range s.NameAttribs {
				if i >= len(s.Values) {
					break
				}
				bind(name.Name.Val, s.Values[i])
			}
		case ast.LocalStat:
			for i, name := range s.NameAttribs {
				if i >= len(s.Values) {
					break
				}
				bind(name.Name.Val, s.Values[i])
			}
		}
	}
	var config ast.ExpNode
	if len(block.Return) > 0 {
		config = block.Return[0]
	}
	if config == nil {
		config = bindings["config"]
	}
	if config == nil {
		return nil
	}
	configTable, ok := tableExpression(config, bindings)
	if !ok {
		return nil
	}
	var order []string
	for _, field := range configTable.Fields {
		if luaFieldKey(field.Key) != "profiles" {
			continue
		}
		profiles, ok := tableExpression(field.Value, bindings)
		if !ok {
			continue
		}
		order = order[:0]
		seen := make(map[string]bool)
		for _, profile := range profiles.Fields {
			label := luaFieldKey(profile.Key)
			if label == "" || seen[label] {
				continue
			}
			seen[label] = true
			order = append(order, label)
		}
	}
	return order
}

func tableExpression(exp ast.ExpNode, bindings map[string]ast.ExpNode) (ast.TableConstructor, bool) {
	switch e := exp.(type) {
	case ast.TableConstructor:
		return e, true
	case ast.Name:
		table, ok := bindings[e.Val].(ast.TableConstructor)
		return table, ok
	}
	return ast.TableConstructor{}, false
}

func luaFieldKey(key ast.ExpNode) string {
	if s, ok := key.(ast.String); ok {
		return string(s.Val)
	}
	return ""
}

func recipientList(m Mail) []string {
	_, recipients, _ := Envelope(m)
	return recipients
}

func mailToLua(m Mail) *rt.Table {
	t := rt.NewTable()
	for key, value := range map[string]string{
		"from": m.From, "to": m.To, "cc": m.Cc, "bcc": m.Bcc, "subject": m.Subject,
		"date": m.Date, "message_id": m.MessageID, "in_reply_to": m.InReplyTo,
		"references": m.References, "body_text": m.BodyText,
	} {
		t.Set(rt.StringValue(key), rt.StringValue(value))
	}
	headers := rt.NewTable()
	for key, value := range m.Headers {
		headers.Set(rt.StringValue(key), rt.StringValue(value))
	}
	t.Set(rt.StringValue("headers"), rt.TableValue(headers))
	return t
}
func stringField(t *rt.Table, key string) string {
	value := t.Get(rt.StringValue(key))
	s, _ := value.TryString()
	return s
}
func mailFromLua(t *rt.Table) Mail {
	m := Mail{From: stringField(t, "from"), To: stringField(t, "to"), Cc: stringField(t, "cc"),
		Bcc: stringField(t, "bcc"), Subject: stringField(t, "subject"), Date: stringField(t, "date"),
		MessageID: stringField(t, "message_id"), InReplyTo: stringField(t, "in_reply_to"),
		References: stringField(t, "references"), BodyText: stringField(t, "body_text"), Headers: make(map[string]string)}
	if headers, ok := t.Get(rt.StringValue("headers")).TryTable(); ok {
		key := rt.NilValue
		for {
			next, value, ok := headers.Next(key)
			if !ok || next.IsNil() {
				break
			}
			name, _ := next.TryString()
			text, _ := value.TryString()
			m.Headers[name] = text
			key = next
		}
	}
	return m
}

// resolveSMTP merges global smtp defaults with the profile's smtp table.
// Password thunks are evaluated only when resolvePassword is true (the send
// path); the resolved string then replaces the function in its Lua table.
func (vm *LuaRuntime) resolveSMTP(profile *rt.Table, resolvePassword bool) (SMTPConfig, error) {
	var config SMTPConfig
	if vm.config != nil {
		if err := vm.applySMTPTable(&config, vm.config.Get(rt.StringValue("smtp")), resolvePassword); err != nil {
			return SMTPConfig{}, err
		}
	}
	if err := vm.applySMTPTable(&config, profile.Get(rt.StringValue("smtp")), resolvePassword); err != nil {
		return SMTPConfig{}, err
	}
	if config.Port == 0 {
		config.Port = 587
	}
	return config, nil
}

func (vm *LuaRuntime) applySMTPTable(config *SMTPConfig, value rt.Value, resolvePassword bool) error {
	table, ok := value.TryTable()
	if !ok {
		return nil
	}
	if value := table.Get(rt.StringValue("host")); !value.IsNil() {
		host, ok := value.TryString()
		if !ok {
			return fmt.Errorf("smtp host must be a string")
		}
		config.Host = host
	}
	if value := table.Get(rt.StringValue("username")); !value.IsNil() {
		username, ok := value.TryString()
		if !ok {
			return fmt.Errorf("smtp username must be a string")
		}
		config.Username = username
	}
	if port, ok := luaNumber(table.Get(rt.StringValue("port"))); ok && port != 0 {
		config.Port = int(port)
	}
	if starttls := table.Get(rt.StringValue("starttls")); !starttls.IsNil() {
		value := starttls.AsBool()
		config.StartTLS = &value
	}
	password := table.Get(rt.StringValue("password"))
	if password.IsNil() {
		return nil
	}
	if callable, ok := password.TryCallable(); ok {
		if !resolvePassword {
			return nil
		}
		result, err := rt.Call1(vm.r.MainThread(), rt.FunctionValue(callable))
		if err != nil {
			return fmt.Errorf("smtp password function: %w", err)
		}
		text, ok := result.TryString()
		if !ok {
			return fmt.Errorf("smtp password function must return a string")
		}
		text = strings.TrimRight(text, "\r\n")
		table.Set(rt.StringValue("password"), rt.StringValue(text))
		config.Password = text
		return nil
	}
	text, ok := password.TryString()
	if !ok {
		return fmt.Errorf("smtp password must be a string or a function returning a string")
	}
	config.Password = text
	return nil
}

// luaNumber accepts both Lua integers and floats.
func luaNumber(value rt.Value) (float64, bool) {
	if f, ok := value.TryFloat(); ok {
		return f, true
	}
	if i, ok := value.TryInt(); ok {
		return float64(i), true
	}
	return 0, false
}
func resultTable(fields map[string]rt.Value) *rt.Table {
	t := rt.NewTable()
	for key, value := range fields {
		t.Set(rt.StringValue(key), value)
	}
	return t
}

func (vm *LuaRuntime) installBuiltins() {
	env := vm.r.GlobalEnv()
	vm.r.SetEnvGoFunc(env, "sh", vm.shBuiltin, 1, true)
	vm.r.SetEnvGoFunc(env, "read_file", readFileBuiltin, 1, false)
	vm.r.SetEnvGoFunc(env, "write_tmpfile", vm.writeTempBuiltin, 1, false)
	vm.r.SetEnvGoFunc(env, "mail_to_rfc2822", mailRFCBuiltin, 1, false)
	vm.r.SetEnvGoFunc(env, "lorefetch", vm.lorefetchBuiltin, 2, false)
	vm.r.SetEnvGoFunc(env, "send_smtp", vm.sendSMTPBuiltin, 1, false)
	vm.r.SetEnvGoFunc(env, "status", vm.statusBuiltin, 1, true)
	vm.r.SetEnvGoFunc(env, "event", vm.eventBuiltin, 1, true)
}

// status(done [, total [, note]]) reports progress to the installed sink.
// status("text") emits a status event for the front-end status bar. Like
// Lorebird, it is a silent no-op when no sink is installed.
func (vm *LuaRuntime) statusBuiltin(_ *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
	args := append(c.Args(), c.Etc()...)
	if len(args) == 0 || args[0].IsNil() {
		return nil, fmt.Errorf("status: done or text is required")
	}
	if text, ok := args[0].TryString(); ok {
		vm.emitEvent(Event{Method: "status", Data: map[string]any{"text": text}})
		return c.Next(), nil
	}
	done, ok := args[0].TryInt()
	if !ok || done < 0 {
		return nil, fmt.Errorf("status: done must be a non-negative integer")
	}
	p := Progress{Done: uint64(done)}
	if len(args) > 1 && !args[1].IsNil() {
		total, ok := args[1].TryInt()
		if !ok || total < 0 {
			return nil, fmt.Errorf("status: total must be a non-negative integer or nil")
		}
		value := uint64(total)
		p.Total = &value
	}
	if len(args) > 2 && !args[2].IsNil() {
		note, ok := args[2].TryString()
		if !ok {
			return nil, fmt.Errorf("status: note must be a string or nil")
		}
		p.Note = note
	}
	vm.emitProgress(p)
	return c.Next(), nil
}

// event(name [, data]) emits a general event to the installed event sink.
// Data must be nil or a JSON-compatible Lua value (table/scalar).
func (vm *LuaRuntime) eventBuiltin(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
	name, err := c.StringArg(0)
	if err != nil {
		return nil, err
	}
	var data any
	if len(c.Etc()) > 0 && !c.Etc()[0].IsNil() {
		data, err = luaValueToAny(c.Etc()[0], map[*rt.Table]bool{})
		if err != nil {
			return nil, fmt.Errorf("event %q: %w", name, err)
		}
	}
	vm.emitEvent(Event{Method: name, Data: data})
	return c.Next(), nil
}

// luaValueToAny converts the subset of Lua values that can cross the event
// boundary into Go values. Functions, userdata, threads, and cyclic tables are
// rejected.
func luaValueToAny(value rt.Value, seen map[*rt.Table]bool) (any, error) {
	if value.IsNil() {
		return nil, nil
	}
	if s, ok := value.TryString(); ok {
		return s, nil
	}
	if b, ok := value.TryBool(); ok {
		return b, nil
	}
	if i, ok := value.TryInt(); ok {
		return i, nil
	}
	if f, ok := value.TryFloat(); ok {
		return f, nil
	}
	table, ok := value.TryTable()
	if !ok {
		return nil, fmt.Errorf("unsupported Lua value type %s", value.TypeName())
	}
	if seen[table] {
		return nil, fmt.Errorf("cyclic table")
	}
	seen[table] = true
	defer delete(seen, table)

	if n := table.Len(); n > 0 {
		array := make([]any, n)
		for i := int64(1); i <= n; i++ {
			converted, err := luaValueToAny(table.Get(rt.IntValue(i)), seen)
			if err != nil {
				return nil, err
			}
			array[i-1] = converted
		}
		return array, nil
	}

	result := make(map[string]any)
	key := rt.NilValue
	for {
		next, item, ok := table.Next(key)
		if !ok || next.IsNil() {
			break
		}
		name, ok := next.TryString()
		if !ok {
			return nil, fmt.Errorf("event data tables must be arrays or have string keys")
		}
		converted, err := luaValueToAny(item, seen)
		if err != nil {
			return nil, err
		}
		result[name] = converted
		key = next
	}
	return result, nil
}
func (vm *LuaRuntime) shBuiltin(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
	commands, err := c.TableArg(0)
	if err != nil {
		return nil, err
	}
	args := make([]string, 0, commands.Len())
	for i := int64(1); i <= commands.Len(); i++ {
		value, ok := commands.Get(rt.IntValue(i)).TryString()
		if !ok {
			return nil, fmt.Errorf("sh command element %d is not a string", i)
		}
		args = append(args, value)
	}
	if len(args) == 0 {
		return c.PushingNext(t.Runtime, rt.TableValue(resultTable(map[string]rt.Value{
			"ok": rt.BoolValue(false), "exit_code": rt.IntValue(-1),
			"stdout": rt.StringValue(""), "stderr": rt.StringValue("sh: empty command"),
		}))), nil
	}
	cmd := exec.Command(args[0], args[1:]...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	interactive := false
	hasStdin := false
	if len(c.Etc()) > 0 {
		if options, ok := c.Etc()[0].TryTable(); ok {
			if cwd, ok := options.Get(rt.StringValue("cwd")).TryString(); ok {
				cmd.Dir = cwd
			}
			if flag, ok := options.Get(rt.StringValue("interactive")).TryBool(); ok {
				interactive = flag
			}
			stdinValue := options.Get(rt.StringValue("stdin"))
			stdinFileValue := options.Get(rt.StringValue("stdin_file"))
			if stdin, ok := stdinValue.TryString(); ok {
				hasStdin = true
				cmd.Stdin = strings.NewReader(stdin)
			} else if stdinFile, ok := stdinFileValue.TryString(); ok {
				hasStdin = true
				file, err := os.Open(stdinFile)
				if err != nil {
					return c.PushingNext(t.Runtime, rt.TableValue(resultTable(map[string]rt.Value{
						"ok": rt.BoolValue(false), "exit_code": rt.IntValue(-1), "stdout": rt.StringValue(""),
						"stderr": rt.StringValue(fmt.Sprintf("sh: cannot open stdin_file '%s': %v", stdinFile, err)),
					}))), nil
				}
				defer file.Close()
				cmd.Stdin = file
			}
			if env, ok := options.Get(rt.StringValue("env")).TryTable(); ok {
				cmd.Env = os.Environ()
				key := rt.NilValue
				for {
					next, value, ok := env.Next(key)
					if !ok || next.IsNil() {
						break
					}
					name, _ := next.TryString()
					text, _ := value.TryString()
					cmd.Env = append(cmd.Env, name+"="+text)
					key = next
				}
			}
		}
	}
	if interactive {
		if vm.terminal == nil {
			return c.PushingNext(t.Runtime, rt.TableValue(resultTable(map[string]rt.Value{
				"ok": rt.BoolValue(false), "exit_code": rt.IntValue(-1), "stdout": rt.StringValue(""),
				"stderr": rt.StringValue("sh: interactive mode requires an active terminal handoff"),
			}))), nil
		}
		if !hasStdin && vm.terminal.Stdin != nil {
			cmd.Stdin = vm.terminal.Stdin
		}
		if vm.terminal.Stderr != nil {
			cmd.Stderr = io.MultiWriter(&stderr, vm.terminal.Stderr)
		}
	}
	err = cmd.Run()
	code := 0
	if err != nil {
		code = -1
		if exit, ok := err.(*exec.ExitError); ok {
			code = exit.ExitCode()
		} else {
			stderr.WriteString("sh: " + err.Error())
		}
	}
	result := resultTable(map[string]rt.Value{"ok": rt.BoolValue(code == 0), "exit_code": rt.IntValue(int64(code)),
		"stdout": rt.StringValue(stdout.String()), "stderr": rt.StringValue(stderr.String())})
	return c.PushingNext(t.Runtime, rt.TableValue(result)), nil
}
func readFileBuiltin(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
	path, err := c.StringArg(0)
	if err != nil {
		return nil, err
	}
	contents, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return c.PushingNext(t.Runtime, rt.StringValue(string(contents))), nil
}
func (vm *LuaRuntime) writeTempBuiltin(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
	contents, err := c.StringArg(0)
	if err != nil {
		return nil, err
	}
	file, err := os.CreateTemp("", "lorebird_*")
	if err != nil {
		return nil, err
	}
	path := file.Name()
	if _, err = file.WriteString(contents); err == nil {
		err = file.Close()
	} else {
		_ = file.Close()
	}
	if err != nil {
		_ = os.Remove(path)
		return nil, err
	}
	vm.tempFiles = append(vm.tempFiles, path)
	return c.PushingNext(t.Runtime, rt.StringValue(path)), nil
}
func mailRFCBuiltin(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
	table, err := c.TableArg(0)
	if err != nil {
		return nil, err
	}
	return c.PushingNext(t.Runtime, rt.StringValue(mailFromLua(table).ToRFC2822())), nil
}
func (vm *LuaRuntime) lorefetchBuiltin(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
	maildir, err := c.StringArg(0)
	if err != nil {
		return nil, err
	}
	query, err := c.StringArg(1)
	if err != nil {
		return nil, err
	}
	fetcher := NewFetcher()
	if vm.newFetcher != nil {
		fetcher = vm.newFetcher()
	}
	if vm.progress != nil {
		fetcher.Progress = func(amount uint64, total *uint64, phase string) {
			var totalCopy *uint64
			if total != nil {
				value := *total
				totalCopy = &value
			}
			vm.emitProgress(Progress{Done: amount, Total: totalCopy, Note: fetchPhaseNote(phase)})
		}
	}
	result, fetchErr := fetcher.FetchToMaildir(context.Background(), query, "", maildir)
	if fetchErr != nil {
		return c.PushingNext(t.Runtime, rt.TableValue(resultTable(map[string]rt.Value{
			"ok": rt.BoolValue(false), "error": rt.StringValue(fetchErr.Error()),
		}))), nil
	}
	fields := map[string]rt.Value{
		"ok": rt.BoolValue(true), "count": rt.IntValue(int64(result.TotalMessages)),
		"new": rt.IntValue(int64(result.NewMessages)),
	}
	if result.TimedOut {
		fields["timed_out"] = rt.BoolValue(true)
	}
	return c.PushingNext(t.Runtime, rt.TableValue(resultTable(fields))), nil
}

// fetchPhaseNote mirrors Lorebird's public progress labels.
func fetchPhaseNote(phase string) string {
	switch phase {
	case "bytes":
		return "downloading"
	case "messages":
		return "saving"
	case "challenge":
		return "solving anti-bot challenge"
	default:
		return phase
	}
}
func (vm *LuaRuntime) sendSMTPBuiltin(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
	if vm.smtp.Host == "" {
		return c.PushingNext(t.Runtime, rt.TableValue(resultTable(map[string]rt.Value{
			"ok": rt.BoolValue(false), "error": rt.StringValue("no smtp config"),
		}))), nil
	}
	raw, err := c.StringArg(0)
	if err != nil {
		return nil, err
	}
	// The hook asked for SMTP delivery, so this is the point where a password
	// thunk has to run. DeliverOnSend deliberately left it unresolved.
	if vm.smtpProfile != nil {
		resolved, err := vm.resolveSMTP(vm.smtpProfile, true)
		if err != nil {
			return c.PushingNext(t.Runtime, rt.TableValue(resultTable(map[string]rt.Value{
				"ok": rt.BoolValue(false), "error": rt.StringValue(err.Error()),
			}))), nil
		}
		vm.smtp = resolved
	}
	from, recipients, err := EnvelopeFromRaw([]byte(raw))
	if err == nil {
		switch {
		case len(recipients) == 0:
			err = fmt.Errorf("no recipients found in message")
		default:
			err = SendSMTP(vm.smtp, from, recipients, []byte(raw))
		}
	}
	result := resultTable(map[string]rt.Value{"ok": rt.BoolValue(err == nil)})
	if err != nil {
		result.Set(rt.StringValue("error"), rt.StringValue(err.Error()))
	}
	return c.PushingNext(t.Runtime, rt.TableValue(result)), nil
}
