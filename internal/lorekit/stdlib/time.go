package stdlib

import (
	"fmt"
	"math"
	"time"

	rt "github.com/arnodel/golua/runtime"
)

func registerTime(r *rt.Runtime) {
	methods := r.NewTable()
	meta := r.NewTable()
	r.SetTable(meta, rt.StringValue("__name"), rt.StringValue("time"))
	r.SetTable(meta, rt.StringValue("__index"), rt.TableValue(methods))
	r.SetTable(meta, rt.StringValue("__metatable"), rt.StringValue("time"))

	r.SetEnvGoFunc(methods, "year", timeComponent(func(value time.Time) int64 {
		return int64(value.Year())
	}), 1, false)
	r.SetEnvGoFunc(methods, "month", timeComponent(func(value time.Time) int64 {
		return int64(value.Month())
	}), 1, false)
	r.SetEnvGoFunc(methods, "day", timeComponent(func(value time.Time) int64 {
		return int64(value.Day())
	}), 1, false)
	r.SetEnvGoFunc(methods, "hour", timeComponent(func(value time.Time) int64 {
		return int64(value.Hour())
	}), 1, false)
	r.SetEnvGoFunc(methods, "minute", timeComponent(func(value time.Time) int64 {
		return int64(value.Minute())
	}), 1, false)
	r.SetEnvGoFunc(methods, "second", timeComponent(func(value time.Time) int64 {
		return int64(value.Second())
	}), 1, false)
	r.SetEnvGoFunc(methods, "unix", timeComponent(func(value time.Time) int64 {
		return value.Unix()
	}), 1, false)

	r.SetEnvGoFunc(methods, "format", func(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
		value, err := timeObjectArg(c.Arg(0))
		if err != nil {
			return timeError(t, c, err)
		}
		layout, ok := c.Arg(1).ToString()
		if !ok {
			return timeError(t, c, fmt.Errorf("time.format: expected layout string"))
		}
		return c.PushingNext1(t.Runtime, rt.StringValue(value.Format(layout))), nil
	}, 2, false)
	r.SetEnvGoFunc(methods, "add", func(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
		value, err := timeObjectArg(c.Arg(0))
		if err != nil {
			return timeError(t, c, err)
		}
		duration, err := timeDurationArg(c.Arg(1))
		if err != nil {
			return timeError(t, c, err)
		}
		return c.PushingNext1(t.Runtime, newTimeValue(t.Runtime, value.Add(duration), meta)), nil
	}, 2, false)

	module := r.NewTable()
	r.SetEnvGoFunc(module, "now", func(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
		return c.PushingNext1(t.Runtime, newTimeValue(t.Runtime, time.Now().UTC(), meta)), nil
	}, 0, false)
	r.SetEnvGoFunc(module, "parse", func(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
		layout, ok := c.Arg(0).ToString()
		if !ok {
			return timeError(t, c, fmt.Errorf("time.parse: expected layout string"))
		}
		input, ok := c.Arg(1).ToString()
		if !ok {
			return timeError(t, c, fmt.Errorf("time.parse: expected value string"))
		}
		value, err := time.Parse(layout, input)
		if err != nil {
			return timeError(t, c, err)
		}
		return c.PushingNext1(t.Runtime, newTimeValue(t.Runtime, value, meta)), nil
	}, 2, false)
	r.SetEnvGoFunc(module, "parseDuration", func(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
		input, ok := c.Arg(0).ToString()
		if !ok || c.Arg(0).Type() != rt.StringType {
			return timeError(t, c, fmt.Errorf("time.parseDuration: expected string"))
		}
		duration, err := time.ParseDuration(input)
		if err != nil {
			return timeError(t, c, err)
		}
		if duration%time.Second == 0 {
			return c.PushingNext1(t.Runtime, rt.IntValue(int64(duration/time.Second))), nil
		}
		return c.PushingNext1(t.Runtime, rt.FloatValue(duration.Seconds())), nil
	}, 1, false)
	r.SetEnv(r.GlobalEnv(), "time", rt.TableValue(module))
}

func newTimeValue(r *rt.Runtime, value time.Time, meta *rt.Table) rt.Value {
	return r.NewUserDataValue(value, meta)
}

func timeObjectArg(value rt.Value) (time.Time, error) {
	if value.Type() != rt.UserDataType {
		return time.Time{}, fmt.Errorf("time: expected time object receiver")
	}
	result, ok := value.AsUserData().Value().(time.Time)
	if !ok {
		return time.Time{}, fmt.Errorf("time: expected time object receiver")
	}
	return result, nil
}

func timeComponent(component func(time.Time) int64) func(*rt.Thread, *rt.GoCont) (rt.Cont, error) {
	return func(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
		value, err := timeObjectArg(c.Arg(0))
		if err != nil {
			return timeError(t, c, err)
		}
		return c.PushingNext1(t.Runtime, rt.IntValue(component(value))), nil
	}
}

func timeDurationArg(value rt.Value) (time.Duration, error) {
	switch value.Type() {
	case rt.StringType:
		duration, err := time.ParseDuration(value.AsString())
		if err != nil {
			return 0, err
		}
		return duration, nil
	case rt.IntType:
		seconds := value.AsInt()
		if seconds > math.MaxInt64/int64(time.Second) || seconds < math.MinInt64/int64(time.Second) {
			return 0, fmt.Errorf("time.add: duration out of range")
		}
		return time.Duration(seconds) * time.Second, nil
	case rt.FloatType:
		seconds := value.AsFloat()
		nanoseconds := seconds * float64(time.Second)
		// A float64 at this magnitude cannot distinguish MaxInt64 from
		// MaxInt64+1, so reject values rounded to either duration limit.
		if math.IsNaN(nanoseconds) || math.IsInf(nanoseconds, 0) ||
			nanoseconds >= float64(math.MaxInt64) || nanoseconds <= float64(math.MinInt64) {
			return 0, fmt.Errorf("time.add: duration out of range")
		}
		return time.Duration(nanoseconds), nil
	default:
		return 0, fmt.Errorf("time.add: expected number or duration string")
	}
}

func timeError(t *rt.Thread, c *rt.GoCont, err error) (rt.Cont, error) {
	return c.PushingNext(t.Runtime, rt.NilValue, rt.StringValue(err.Error())), nil
}
