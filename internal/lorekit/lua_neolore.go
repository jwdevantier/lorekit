package lorekit

import (
	"fmt"
	"os"
	"strings"

	rt "github.com/arnodel/golua/runtime"
)

// ThemeConfig extracts Neolore's semantic UI style groups. Each group is a
// table of color, text-attribute, and border properties; the TUI validates
// the property names and applies defaults/inheritance.
func (vm *LuaRuntime) ThemeConfig() (map[string]map[string]any, error) {
	config := make(map[string]map[string]any)
	if vm.config == nil {
		return config, nil
	}
	theme, ok := vm.config.Get(rt.StringValue("theme")).TryTable()
	if !ok {
		return config, nil
	}
	groupKey := rt.NilValue
	for {
		nextGroup, groupValue, ok := theme.Next(groupKey)
		if !ok || nextGroup.IsNil() {
			break
		}
		name, ok := nextGroup.TryString()
		if !ok {
			return nil, fmt.Errorf("theme group name is not a string")
		}
		group, ok := groupValue.TryTable()
		if !ok {
			return nil, fmt.Errorf("theme.%s must be a table", name)
		}
		properties := make(map[string]any)
		propertyKey := rt.NilValue
		for {
			nextProperty, value, ok := group.Next(propertyKey)
			if !ok || nextProperty.IsNil() {
				break
			}
			property, ok := nextProperty.TryString()
			if !ok {
				return nil, fmt.Errorf("theme.%s property name is not a string", name)
			}
			if text, ok := value.TryString(); ok {
				properties[property] = text
			} else if flag, ok := value.TryBool(); ok {
				properties[property] = flag
			} else {
				return nil, fmt.Errorf("theme.%s.%s must be a string or boolean", name, property)
			}
			propertyKey = nextProperty
		}
		config[name] = properties
		groupKey = nextGroup
	}
	return config, nil
}

// MessageActionContext is a snapshot of the selection passed to a custom
// which-key callback. Raw preserves the original RFC message for stdin piping.
type MessageActionContext struct {
	Profile  string
	Maildir  string
	Kind     string
	Path     string
	Filename string
	Mail     Mail
	Raw      []byte
}

// WhichKeyLeader returns Neolore's configurable menu accelerator (default space).
func (vm *LuaRuntime) WhichKeyLeader() string {
	if vm.config == nil {
		return ""
	}
	leader, _ := vm.config.Get(rt.StringValue("leader")).TryString()
	return strings.TrimSpace(leader)
}

// MessageViewHeaders returns the ordered header allowlist from message_view.
// A nil slice means the TUI should use its defaults.
func (vm *LuaRuntime) MessageViewHeaders() ([]string, error) {
	if vm.config == nil {
		return nil, nil
	}
	view, ok := vm.config.Get(rt.StringValue("message_view")).TryTable()
	if !ok {
		return nil, nil
	}
	headers, ok := view.Get(rt.StringValue("headers")).TryTable()
	if !ok {
		return nil, nil
	}
	if headers.Len() == 0 {
		return nil, fmt.Errorf("message_view.headers must not be empty")
	}
	result := make([]string, 0, headers.Len())
	for i := int64(1); i <= headers.Len(); i++ {
		header, ok := headers.Get(rt.IntValue(i)).TryString()
		if !ok || strings.TrimSpace(header) == "" {
			return nil, fmt.Errorf("message_view.headers entry %d is not a non-empty string", i)
		}
		result = append(result, header)
	}
	return result, nil
}

// EditorCommand resolves Neolore's optional editor setting without exposing the
// Lua table itself. Arrays preserve argument boundaries; a string follows the
// customary "command args" form. VISUAL/EDITOR are fallbacks, then vi.

func (vm *LuaRuntime) EditorCommand() ([]string, error) {
	if vm.config != nil {
		value := vm.config.Get(rt.StringValue("editor"))
		if command, ok := value.TryString(); ok && strings.TrimSpace(command) != "" {
			return strings.Fields(command), nil
		}
		if table, ok := value.TryTable(); ok {
			command := make([]string, 0, table.Len())
			for i := int64(1); i <= table.Len(); i++ {
				arg, ok := table.Get(rt.IntValue(i)).TryString()
				if !ok {
					return nil, fmt.Errorf("editor argument %d is not a string", i)
				}
				command = append(command, arg)
			}
			if len(command) > 0 {
				return command, nil
			}
		}
	}
	for _, name := range []string{"VISUAL", "EDITOR"} {
		if command := strings.Fields(os.Getenv(name)); len(command) > 0 {
			return command, nil
		}
	}
	return []string{"vi"}, nil
}
