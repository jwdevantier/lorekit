package lorekit

import (
	"fmt"
	"strings"

	rt "github.com/arnodel/golua/runtime"
)

// MenuBinding is the Go-visible portion of a Lua menu definition. Action is a
// built-in action name; an empty Action on a non-group means a Lua callback.
type MenuBinding struct {
	Sequence    []string
	Description string
	Group       bool
	Action      string
}

// MenuDefinition contains the current user tree. Replace indicates that
// setmenu() discarded the built-in tree before these bindings were defined.
type MenuDefinition struct {
	Replace  bool
	Bindings []MenuBinding
}

// MenuActionResult is returned by a Lua callback. Action requests a built-in
// TUI action returned by actions.<name>(); Status is optional status-bar text.
type MenuActionResult struct {
	Status string
	Action string
}

type luaMenuNode struct {
	key         string
	description string
	handler     rt.Value
	action      string
	defined     bool
	children    []*luaMenuNode
}

type luaMenu struct {
	root    *luaMenuNode
	replace bool
}

var builtinMenuActions = map[string]string{
	"reply-all": "reply_all", "reply-sender": "reply_sender", "forward": "forward",
	"fetch": "fetch", "sidebar": "sidebar", "help": "help", "quit": "quit",
	"search":     "search",
	"send-draft": "send_draft", "edit-draft": "edit_draft", "save-draft": "save_draft", "discard-draft": "discard_draft",
	"sort-last": "sort_last", "sort-root": "sort_root", "sort-reverse": "sort_reverse",
	"tags": "tags",
}

func (vm *LuaRuntime) installMenuBuiltins() {
	env := vm.r.GlobalEnv()
	env.Set(rt.StringValue("menu_root"), rt.StringValue("root"))
	env.Set(rt.StringValue("menu_drafts"), rt.StringValue("draft"))
	env.Set(rt.StringValue("menu_tags"), rt.StringValue("tags"))
	actions := rt.NewTable()
	vm.actionHandlers = make(map[rt.Callable]string)
	for action, name := range builtinMenuActions {
		action := action
		handler := rt.NewGoFunction(func(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
			return c.PushingNext(t.Runtime, rt.TableValue(resultTable(map[string]rt.Value{
				"neolore_action": rt.StringValue(action),
			}))), nil
		}, "actions."+name, 0, true)
		actions.Set(rt.StringValue(name), rt.FunctionValue(handler))
		vm.actionHandlers[handler] = action
	}
	env.Set(rt.StringValue("actions"), rt.TableValue(actions))
	vm.r.SetEnvGoFunc(env, "setmenu", vm.setMenuBuiltin, 2, false)
	vm.r.SetEnvGoFunc(env, "defkey", vm.defKeyBuiltin, 3, true)
	vm.r.SetEnvGoFunc(env, "defgroup", vm.defGroupBuiltin, 3, false)
}

func menuByName(name string) error {
	if name != "root" && name != "draft" && name != "tags" {
		return fmt.Errorf("unknown menu %q (use menu_root, menu_drafts, or menu_tags)", name)
	}
	return nil
}

func (vm *LuaRuntime) menu(name string) *luaMenu {
	if vm.menus == nil {
		vm.menus = make(map[string]*luaMenu)
	}
	if vm.menus[name] == nil {
		vm.menus[name] = &luaMenu{root: &luaMenuNode{}}
	}
	return vm.menus[name]
}

func (n *luaMenuNode) child(key string) *luaMenuNode {
	for _, child := range n.children {
		if child.key == key {
			return child
		}
	}
	return nil
}

func (n *luaMenuNode) isAction() bool {
	return n.handler.Type() == rt.FunctionType || n.action != ""
}

func (n *luaMenuNode) ensure(sequence []string) (*luaMenuNode, error) {
	current := n
	for i, key := range sequence {
		if current.isAction() {
			return nil, fmt.Errorf("prefix %q is already an action", FormatKeySequence(sequence[:i]))
		}
		child := current.child(key)
		if child == nil {
			child = &luaMenuNode{key: key}
			current.children = append(current.children, child)
		}
		current = child
	}
	return current, nil
}

func defineLuaGroup(menu *luaMenu, sequence []string, description string) error {
	node, err := menu.root.ensure(sequence)
	if err != nil {
		return err
	}
	if node.isAction() {
		return fmt.Errorf("%q is already an action", FormatKeySequence(sequence))
	}
	node.description, node.defined = description, true
	return nil
}

func defineLuaKey(menu *luaMenu, sequence []string, handler rt.Value, action, description string) error {
	node, err := menu.root.ensure(sequence)
	if err != nil {
		return err
	}
	if len(node.children) != 0 {
		return fmt.Errorf("%q is a prefix of another binding", FormatKeySequence(sequence))
	}
	if description == "" {
		description = "action"
	}
	node.handler, node.action, node.description, node.defined = handler, action, description, true
	return nil
}

func (vm *LuaRuntime) menuHandler(value rt.Value) (rt.Value, string, error) {
	if value.Type() != rt.FunctionType {
		return rt.NilValue, "", fmt.Errorf("handler must be a Lua function or actions.<name>")
	}
	callable, _ := value.TryCallable()
	if action := vm.actionHandlers[callable]; action != "" {
		return rt.NilValue, action, nil
	}
	return value, "", nil
}

func (vm *LuaRuntime) setMenuBuiltin(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
	name, err := c.StringArg(0)
	if err != nil {
		return nil, fmt.Errorf("setmenu: %w", err)
	}
	if err := menuByName(name); err != nil {
		return nil, fmt.Errorf("setmenu: %w", err)
	}
	if name == "tags" {
		return nil, fmt.Errorf("setmenu: menu_tags entries are generated from the tags table; use defkey to add entries")
	}
	spec, err := c.TableArg(1)
	if err != nil {
		return nil, fmt.Errorf("setmenu: %w", err)
	}
	menu := &luaMenu{root: &luaMenuNode{}, replace: true}
	for i := int64(1); i <= spec.Len(); i++ {
		entry, ok := spec.Get(rt.IntValue(i)).TryTable()
		if !ok {
			return nil, fmt.Errorf("setmenu: entry %d must be a table", i)
		}
		sequenceValue := entry.Get(rt.IntValue(1))
		sequenceString, ok := sequenceValue.TryString()
		if !ok {
			return nil, fmt.Errorf("setmenu: entry %d key sequence must be a string", i)
		}
		sequence, err := ParseKeySequence(sequenceString)
		if err != nil {
			return nil, fmt.Errorf("setmenu: entry %d: %w", i, err)
		}
		if group := entry.Get(rt.StringValue("group")); !group.IsNil() {
			description, ok := group.TryString()
			if !ok || strings.TrimSpace(description) == "" {
				return nil, fmt.Errorf("setmenu: entry %d group must be a non-empty string", i)
			}
			if !entry.Get(rt.IntValue(2)).IsNil() {
				return nil, fmt.Errorf("setmenu: entry %d group cannot also have a handler", i)
			}
			if err := defineLuaGroup(menu, sequence, description); err != nil {
				return nil, fmt.Errorf("setmenu: entry %d: %w", i, err)
			}
			continue
		}
		handler, action, err := vm.menuHandler(entry.Get(rt.IntValue(2)))
		if err != nil {
			return nil, fmt.Errorf("setmenu: entry %d: %w", i, err)
		}
		description := ""
		if value := entry.Get(rt.IntValue(3)); !value.IsNil() {
			var ok bool
			description, ok = value.TryString()
			if !ok {
				return nil, fmt.Errorf("setmenu: entry %d description must be a string", i)
			}
		}
		if err := defineLuaKey(menu, sequence, handler, action, description); err != nil {
			return nil, fmt.Errorf("setmenu: entry %d: %w", i, err)
		}
	}
	vm.menus[name] = menu
	return c.Next(), nil
}

func (vm *LuaRuntime) defKeyBuiltin(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
	name, err := c.StringArg(0)
	if err != nil {
		return nil, fmt.Errorf("defkey: %w", err)
	}
	if err := menuByName(name); err != nil {
		return nil, fmt.Errorf("defkey: %w", err)
	}
	sequenceText, err := c.StringArg(1)
	if err != nil {
		return nil, fmt.Errorf("defkey: %w", err)
	}
	sequence, err := ParseKeySequence(sequenceText)
	if err != nil {
		return nil, fmt.Errorf("defkey: %w", err)
	}
	args := c.Args()
	handler, action, err := vm.menuHandler(args[2])
	if err != nil {
		return nil, fmt.Errorf("defkey: %w", err)
	}
	description := ""
	if etc := c.Etc(); len(etc) > 0 && !etc[0].IsNil() {
		var ok bool
		description, ok = etc[0].TryString()
		if !ok {
			return nil, fmt.Errorf("defkey: description must be a string")
		}
	}
	if err := defineLuaKey(vm.menu(name), sequence, handler, action, description); err != nil {
		return nil, fmt.Errorf("defkey %q: %w", sequenceText, err)
	}
	return c.Next(), nil
}

func (vm *LuaRuntime) defGroupBuiltin(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
	name, err := c.StringArg(0)
	if err != nil {
		return nil, fmt.Errorf("defgroup: %w", err)
	}
	if err := menuByName(name); err != nil {
		return nil, fmt.Errorf("defgroup: %w", err)
	}
	sequenceText, err := c.StringArg(1)
	if err != nil {
		return nil, fmt.Errorf("defgroup: %w", err)
	}
	sequence, err := ParseKeySequence(sequenceText)
	if err != nil {
		return nil, fmt.Errorf("defgroup: %w", err)
	}
	description, err := c.StringArg(2)
	if err != nil || strings.TrimSpace(description) == "" {
		return nil, fmt.Errorf("defgroup: description must be a non-empty string")
	}
	if err := defineLuaGroup(vm.menu(name), sequence, description); err != nil {
		return nil, fmt.Errorf("defgroup %q: %w", sequenceText, err)
	}
	return c.Next(), nil
}

// MenuDefinitions returns flattened copies suitable for overlaying defaults.
func (vm *LuaRuntime) MenuDefinitions() map[string]MenuDefinition {
	result := make(map[string]MenuDefinition, len(vm.menus))
	for name, menu := range vm.menus {
		definition := MenuDefinition{Replace: menu.replace}
		flattenLuaMenu(menu.root, nil, &definition.Bindings)
		result[name] = definition
	}
	return result
}

func flattenLuaMenu(node *luaMenuNode, prefix []string, bindings *[]MenuBinding) {
	for _, child := range node.children {
		sequence := append(append([]string(nil), prefix...), child.key)
		if child.defined {
			*bindings = append(*bindings, MenuBinding{
				Sequence: sequence, Description: child.description,
				Group: !child.isAction(), Action: child.action,
			})
		}
		flattenLuaMenu(child, sequence, bindings)
	}
}

// RunMenuAction invokes a Lua callback at an exact menu sequence. The
// selection was captured by the TUI before starting the asynchronous action.
func (vm *LuaRuntime) RunMenuAction(menu string, sequence []string, selection MessageActionContext) (MenuActionResult, error) {
	release, err := vm.enterCall("menu action")
	if err != nil {
		return MenuActionResult{}, err
	}
	defer release()
	definition := vm.menus[menu]
	if definition == nil {
		return MenuActionResult{}, fmt.Errorf("menu %q has no Lua action %q", menu, FormatKeySequence(sequence))
	}
	node := definition.root
	for _, key := range sequence {
		node = node.child(key)
		if node == nil {
			return MenuActionResult{}, fmt.Errorf("menu %q has no Lua action %q", menu, FormatKeySequence(sequence))
		}
	}
	if node.handler.Type() != rt.FunctionType {
		return MenuActionResult{}, fmt.Errorf("menu %q action %q is not a Lua callback", menu, FormatKeySequence(sequence))
	}
	context := rt.NewTable()
	for name, value := range map[string]string{
		"profile": selection.Profile, "maildir": selection.Maildir,
		"kind": selection.Kind, "path": selection.Path, "filename": selection.Filename,
		"id": strings.Trim(strings.TrimSpace(selection.Mail.MessageID), "<>"), "raw": string(selection.Raw),
	} {
		context.Set(rt.StringValue(name), rt.StringValue(value))
	}
	context.Set(rt.StringValue("mail"), rt.TableValue(mailToLua(selection.Mail)))
	value, err := rt.Call1(vm.r.MainThread(), node.handler, rt.TableValue(context))
	if err != nil {
		return MenuActionResult{}, fmt.Errorf("menu %q action %q: %w", menu, FormatKeySequence(sequence), err)
	}
	return menuActionResult(value)
}

func menuActionResult(value rt.Value) (MenuActionResult, error) {
	if value.IsNil() {
		return MenuActionResult{}, nil
	}
	if text, ok := value.TryString(); ok {
		return MenuActionResult{Status: text}, nil
	}
	if success, ok := value.TryBool(); ok {
		if !success {
			return MenuActionResult{}, fmt.Errorf("action returned false")
		}
		return MenuActionResult{}, nil
	}
	table, ok := value.TryTable()
	if !ok {
		return MenuActionResult{}, fmt.Errorf("action must return nil, a string, a boolean, or a result table")
	}
	result := MenuActionResult{Status: stringField(table, "status")}
	if action := table.Get(rt.StringValue("neolore_action")); !action.IsNil() {
		name, ok := action.TryString()
		_, known := builtinMenuActions[name]
		if !ok || !known {
			return MenuActionResult{}, fmt.Errorf("unknown built-in action result")
		}
		result.Action = name
	}
	if success := table.Get(rt.StringValue("ok")); !success.IsNil() && !rt.Truth(success) {
		message := stringField(table, "error")
		if message == "" {
			message = strings.TrimSpace(stringField(table, "stderr"))
		}
		if message == "" {
			message = "action failed"
		}
		return MenuActionResult{}, fmt.Errorf("%s", lastStatusLine(message))
	}
	return result, nil
}

func lastStatusLine(message string) string {
	lines := strings.FieldsFunc(message, func(r rune) bool { return r == '\n' || r == '\r' })
	if len(lines) == 0 {
		return "action failed"
	}
	return strings.TrimSpace(lines[len(lines)-1])
}
