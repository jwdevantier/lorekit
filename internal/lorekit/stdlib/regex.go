package stdlib

import (
	"regexp"

	rt "github.com/arnodel/golua/runtime"
)

func registerRegex(r *rt.Runtime) {
	methods := r.NewTable()
	meta := r.NewTable()
	r.SetTable(meta, rt.StringValue("__name"), rt.StringValue("regex"))
	r.SetTable(meta, rt.StringValue("__index"), rt.TableValue(methods))
	r.SetTable(meta, rt.StringValue("__metatable"), rt.StringValue("regex"))

	r.SetEnvGoFunc(methods, "test", func(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
		re, ok := regexObjectArg(c.Arg(0))
		if !ok {
			return c.PushingNext1(t.Runtime, rt.NilValue), nil
		}
		input, ok := c.Arg(1).ToString()
		if !ok {
			return c.PushingNext1(t.Runtime, rt.BoolValue(false)), nil
		}
		return c.PushingNext1(t.Runtime, rt.BoolValue(re.MatchString(input))), nil
	}, 2, false)
	r.SetEnvGoFunc(methods, "match", func(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
		re, ok := regexObjectArg(c.Arg(0))
		if !ok {
			return c.PushingNext1(t.Runtime, rt.NilValue), nil
		}
		input, ok := c.Arg(1).ToString()
		if !ok {
			return c.PushingNext1(t.Runtime, rt.NilValue), nil
		}
		matches := re.FindStringSubmatch(input)
		if matches == nil {
			return c.PushingNext1(t.Runtime, rt.NilValue), nil
		}

		result := t.Runtime.NewTable()
		for i, match := range matches {
			t.Runtime.SetTable(result, rt.IntValue(int64(i)), rt.StringValue(match))
		}
		for i, name := range re.SubexpNames() {
			if name != "" && i < len(matches) && matches[i] != "" {
				t.Runtime.SetTable(result, rt.StringValue(name), rt.StringValue(matches[i]))
			}
		}
		return c.PushingNext1(t.Runtime, rt.TableValue(result)), nil
	}, 2, false)

	module := r.NewTable()
	r.SetEnvGoFunc(module, "compile", func(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
		pattern, ok := c.Arg(0).ToString()
		if !ok {
			return c.PushingNext(t.Runtime, rt.NilValue, rt.StringValue("regex.compile: expected string")), nil
		}
		re, err := regexp.Compile(pattern)
		if err != nil {
			return c.PushingNext(t.Runtime, rt.NilValue, rt.StringValue(err.Error())), nil
		}
		return c.PushingNext1(t.Runtime, t.Runtime.NewUserDataValue(re, meta)), nil
	}, 1, false)
	r.SetEnv(r.GlobalEnv(), "regex", rt.TableValue(module))
}

func regexObjectArg(value rt.Value) (*regexp.Regexp, bool) {
	if value.Type() != rt.UserDataType {
		return nil, false
	}
	re, ok := value.AsUserData().Value().(*regexp.Regexp)
	return re, ok && re != nil
}
