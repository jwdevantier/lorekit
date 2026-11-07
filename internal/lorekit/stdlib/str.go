package stdlib

import (
	"fmt"
	"strings"
	"unicode/utf8"

	rt "github.com/arnodel/golua/runtime"
)

func registerStr(r *rt.Runtime) {
	module := r.NewTable()
	r.SetEnvGoFunc(module, "contains", strBinaryPredicate(strings.Contains), 2, false)
	r.SetEnvGoFunc(module, "starts_with", strBinaryPredicate(strings.HasPrefix), 2, false)
	r.SetEnvGoFunc(module, "ends_with", strBinaryPredicate(strings.HasSuffix), 2, false)
	r.SetEnvGoFunc(module, "length", strLength, 1, false)
	r.SetEnvGoFunc(module, "split", strSplit, 2, false)
	r.SetEnvGoFunc(module, "join", strJoin, 2, false)
	r.SetEnvGoFunc(module, "lstrip", strUnaryString(func(s string) string {
		return strings.TrimLeft(s, " \t\n\r")
	}), 1, false)
	r.SetEnvGoFunc(module, "rstrip", strUnaryString(func(s string) string {
		return strings.TrimRight(s, " \t\n\r")
	}), 1, false)
	r.SetEnvGoFunc(module, "strip", strUnaryString(strings.TrimSpace), 1, false)
	r.SetEnvGoFunc(module, "lower", strUnaryString(strings.ToLower), 1, false)
	r.SetEnvGoFunc(module, "upper", strUnaryString(strings.ToUpper), 1, false)
	r.SetEnvGoFunc(module, "replace", strReplace, 4, false)
	r.SetEnvGoFunc(module, "slice", strSlice, 3, false)
	r.SetEnv(r.GlobalEnv(), "str", rt.TableValue(module))
}

func strStringArg(c *rt.GoCont, n int) (string, error) {
	value, ok := c.Arg(n).ToString()
	if !ok {
		return "", fmt.Errorf("#%d must be a string", n+1)
	}
	return value, nil
}

func strError(t *rt.Thread, c *rt.GoCont, err error) (rt.Cont, error) {
	return c.PushingNext(t.Runtime, rt.NilValue, rt.StringValue(err.Error())), nil
}

func strBinaryPredicate(predicate func(string, string) bool) rt.GoFunctionFunc {
	return func(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
		s, err := strStringArg(c, 0)
		if err != nil {
			return strError(t, c, err)
		}
		other, err := strStringArg(c, 1)
		if err != nil {
			return strError(t, c, err)
		}
		return c.PushingNext1(t.Runtime, rt.BoolValue(predicate(s, other))), nil
	}
}

func strUnaryString(transform func(string) string) rt.GoFunctionFunc {
	return func(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
		s, err := strStringArg(c, 0)
		if err != nil {
			return strError(t, c, err)
		}
		return c.PushingNext1(t.Runtime, rt.StringValue(transform(s))), nil
	}
}

func strLength(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
	s, err := strStringArg(c, 0)
	if err != nil {
		return strError(t, c, err)
	}
	return c.PushingNext1(t.Runtime, rt.IntValue(int64(utf8.RuneCountInString(s)))), nil
}

func strSplit(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
	s, err := strStringArg(c, 0)
	if err != nil {
		return strError(t, c, err)
	}
	separator, err := strStringArg(c, 1)
	if err != nil {
		return strError(t, c, err)
	}
	parts := strings.Split(s, separator)
	result := t.Runtime.NewTable()
	for i, part := range parts {
		t.Runtime.SetTable(result, rt.IntValue(int64(i+1)), rt.StringValue(part))
	}
	return c.PushingNext1(t.Runtime, rt.TableValue(result)), nil
}

func strJoin(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
	table, ok := c.Arg(0).TryTable()
	if !ok {
		return strError(t, c, fmt.Errorf("str.join: expected table as first argument"))
	}
	separator, err := strStringArg(c, 1)
	if err != nil {
		return strError(t, c, err)
	}

	length := table.Len()
	parts := make([]string, int(length))
	for i := int64(1); i <= length; i++ {
		part, ok := rt.RawGet(table, rt.IntValue(i)).ToString()
		if !ok {
			return strError(t, c, fmt.Errorf("str.join: expected string at index %d", i))
		}
		parts[i-1] = part
	}
	return c.PushingNext1(t.Runtime, rt.StringValue(strings.Join(parts, separator))), nil
}

func strReplace(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
	s, err := strStringArg(c, 0)
	if err != nil {
		return strError(t, c, err)
	}
	old, err := strStringArg(c, 1)
	if err != nil {
		return strError(t, c, err)
	}
	replacement, err := strStringArg(c, 2)
	if err != nil {
		return strError(t, c, err)
	}
	n := int64(-1)
	if !c.Arg(3).IsNil() {
		n, err = c.IntArg(3)
		if err != nil {
			return strError(t, c, err)
		}
	}
	result := strings.Replace(s, old, replacement, rt.ClampToInt(n))
	return c.PushingNext1(t.Runtime, rt.StringValue(result)), nil
}

func strSlice(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
	s, err := strStringArg(c, 0)
	if err != nil {
		return strError(t, c, err)
	}
	startArg, err := c.IntArg(1)
	if err != nil {
		return strError(t, c, err)
	}
	endArg := int64(0)
	if c.Arg(2).IsNil() {
		endArg = int64(len([]rune(s)) + 1)
	} else {
		endArg, err = c.IntArg(2)
		if err != nil {
			return strError(t, c, err)
		}
	}

	runes := []rune(s)
	length := len(runes)
	start := rt.ClampToInt(startArg)
	if start < 0 {
		start = length + start + 1
	}
	if start < 1 {
		start = 1
	}
	start--

	end := rt.ClampToInt(endArg)
	if end < 0 {
		end = length + end + 1
	}
	if end > length {
		end = length
	}
	if end < start {
		end = start
	}
	if start >= length || end <= start {
		return c.PushingNext1(t.Runtime, rt.StringValue("")), nil
	}
	return c.PushingNext1(t.Runtime, rt.StringValue(string(runes[start:end]))), nil
}
