package stdlib

import (
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"

	rt "github.com/arnodel/golua/runtime"
)

func registerJSON(r *rt.Runtime) {
	module := r.NewTable()
	r.SetEnvGoFunc(module, "encode", jsonEncode, 1, false)
	r.SetEnvGoFunc(module, "decode", jsonDecode, 1, false)
	r.SetEnv(r.GlobalEnv(), "json", rt.TableValue(module))
}

func jsonError(t *rt.Thread, c *rt.GoCont, err error) (rt.Cont, error) {
	return c.PushingNext(t.Runtime, rt.NilValue, rt.StringValue(err.Error())), nil
}

func jsonEncode(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
	value, err := jsonValueToGo(c.Arg(0), make(map[*rt.Table]bool))
	if err != nil {
		return jsonError(t, c, err)
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return jsonError(t, c, err)
	}
	return c.PushingNext1(t.Runtime, rt.StringValue(string(encoded))), nil
}

func jsonValueToGo(value rt.Value, active map[*rt.Table]bool) (any, error) {
	switch value.Type() {
	case rt.NilType:
		return nil, nil
	case rt.BoolType:
		return value.AsBool(), nil
	case rt.IntType:
		return value.AsInt(), nil
	case rt.FloatType:
		return value.AsFloat(), nil
	case rt.StringType:
		return value.AsString(), nil
	case rt.TableType:
		return jsonTableToGo(value.AsTable(), active)
	default:
		return nil, fmt.Errorf("json.encode: unsupported type %s", value.TypeName())
	}
}

func jsonTableToGo(table *rt.Table, active map[*rt.Table]bool) (any, error) {
	if active[table] {
		return nil, fmt.Errorf("json.encode: cycle detected")
	}
	active[table] = true
	defer delete(active, table)

	entries := 0
	hasStrings := false
	hasIntegers := false
	maxIndex := int64(0)
	key := rt.NilValue
	for {
		next, _, ok := table.Next(key)
		if !ok {
			return nil, fmt.Errorf("json.encode: table changed during encoding")
		}
		if next.IsNil() {
			break
		}
		key = next
		entries++
		switch next.Type() {
		case rt.StringType:
			hasStrings = true
		case rt.IntType:
			hasIntegers = true
			index := next.AsInt()
			if index > maxIndex {
				maxIndex = index
			}
		default:
			return nil, fmt.Errorf("json.encode: unsupported %s table key", next.TypeName())
		}
	}

	if hasStrings && hasIntegers {
		return nil, fmt.Errorf("json.encode: mixed array and object keys")
	}
	if hasIntegers {
		// Positive contiguous keys 1..n are the only possible integer-keyed
		// table with n entries and maximum key n.
		if maxIndex != int64(entries) {
			return nil, fmt.Errorf("json.encode: sparse array")
		}
		result := make([]any, entries)
		for i := 1; i <= entries; i++ {
			value, err := jsonValueToGo(table.Get(rt.IntValue(int64(i))), active)
			if err != nil {
				return nil, err
			}
			result[i-1] = value
		}
		return result, nil
	}

	result := make(map[string]any, entries)
	key = rt.NilValue
	for {
		next, value, ok := table.Next(key)
		if !ok {
			return nil, fmt.Errorf("json.encode: table changed during encoding")
		}
		if next.IsNil() {
			break
		}
		key = next
		converted, err := jsonValueToGo(value, active)
		if err != nil {
			return nil, err
		}
		result[next.AsString()] = converted
	}
	return result, nil
}

func jsonDecode(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
	input, ok := c.Arg(0).ToString()
	if !ok {
		return jsonError(t, c, fmt.Errorf("json.decode: expected string argument"))
	}

	decoder := json.NewDecoder(strings.NewReader(input))
	decoder.UseNumber()
	var decoded any
	if err := decoder.Decode(&decoded); err != nil {
		return jsonError(t, c, err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		if err == nil {
			err = fmt.Errorf("json.decode: multiple JSON values")
		}
		return jsonError(t, c, err)
	}

	value, err := jsonValueFromGo(t.Runtime, decoded)
	if err != nil {
		return jsonError(t, c, err)
	}
	return c.PushingNext1(t.Runtime, value), nil
}

func jsonValueFromGo(r *rt.Runtime, value any) (rt.Value, error) {
	switch value := value.(type) {
	case nil:
		return rt.NilValue, nil
	case bool:
		return rt.BoolValue(value), nil
	case string:
		return rt.StringValue(value), nil
	case json.Number:
		return jsonNumberValue(value)
	case []any:
		result := r.NewTable()
		for i, element := range value {
			converted, err := jsonValueFromGo(r, element)
			if err != nil {
				return rt.NilValue, err
			}
			r.SetTable(result, rt.IntValue(int64(i+1)), converted)
		}
		return rt.TableValue(result), nil
	case map[string]any:
		result := r.NewTable()
		for key, element := range value {
			converted, err := jsonValueFromGo(r, element)
			if err != nil {
				return rt.NilValue, err
			}
			r.SetTable(result, rt.StringValue(key), converted)
		}
		return rt.TableValue(result), nil
	default:
		return rt.NilValue, fmt.Errorf("json.decode: unsupported type %T", value)
	}
}

func jsonNumberValue(number json.Number) (rt.Value, error) {
	text := number.String()
	if !strings.ContainsAny(text, ".eE") {
		value, err := strconv.ParseInt(text, 10, 64)
		if err != nil {
			return rt.NilValue, fmt.Errorf("json.decode: invalid integer %q: %w", text, err)
		}
		return rt.IntValue(value), nil
	}
	value, err := strconv.ParseFloat(text, 64)
	if err != nil {
		return rt.NilValue, fmt.Errorf("json.decode: invalid number %q: %w", text, err)
	}
	return rt.FloatValue(value), nil
}
