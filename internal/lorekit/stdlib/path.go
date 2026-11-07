package stdlib

import (
	"fmt"
	"io"
	"os"
	"path/filepath"

	rt "github.com/arnodel/golua/runtime"
)

func registerPath(r *rt.Runtime) {
	module := r.NewTable()
	r.SetEnvGoFunc(module, "exists", pathExists, 1, false)
	r.SetEnvGoFunc(module, "isfile", pathIsFile, 1, false)
	r.SetEnvGoFunc(module, "isdir", pathIsDir, 1, false)
	r.SetEnvGoFunc(module, "join", pathJoin, 0, true)
	r.SetEnvGoFunc(module, "dirname", pathDirname, 1, false)
	r.SetEnvGoFunc(module, "basename", pathBasename, 1, false)
	r.SetEnvGoFunc(module, "list", pathList, 1, false)
	r.SetEnvGoFunc(module, "mkdir", pathMkdir, 1, false)
	r.SetEnvGoFunc(module, "copy", pathCopy, 2, false)
	r.SetEnv(r.GlobalEnv(), "path", rt.TableValue(module))
}

func pathStringArg(c *rt.GoCont, n int) (string, error) {
	value, ok := c.Arg(n).ToString()
	if !ok {
		return "", fmt.Errorf("#%d must be a string", n+1)
	}
	return value, nil
}

func pathError(t *rt.Thread, c *rt.GoCont, err error) (rt.Cont, error) {
	return c.PushingNext(t.Runtime, rt.NilValue, rt.StringValue(err.Error())), nil
}

func pathExists(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
	path, err := pathStringArg(c, 0)
	if err != nil {
		return pathError(t, c, err)
	}
	_, err = os.Stat(path)
	return c.PushingNext1(t.Runtime, rt.BoolValue(err == nil)), nil
}

func pathIsFile(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
	path, err := pathStringArg(c, 0)
	if err != nil {
		return pathError(t, c, err)
	}
	info, err := os.Stat(path)
	return c.PushingNext1(t.Runtime, rt.BoolValue(err == nil && !info.IsDir())), nil
}

func pathIsDir(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
	path, err := pathStringArg(c, 0)
	if err != nil {
		return pathError(t, c, err)
	}
	info, err := os.Stat(path)
	return c.PushingNext1(t.Runtime, rt.BoolValue(err == nil && info.IsDir())), nil
}

func pathJoin(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
	args := c.Etc()
	elements := make([]string, len(args))
	for i, arg := range args {
		element, ok := arg.ToString()
		if !ok {
			return pathError(t, c, fmt.Errorf("#%d must be a string", i+1))
		}
		elements[i] = element
	}
	return c.PushingNext1(t.Runtime, rt.StringValue(filepath.Join(elements...))), nil
}

func pathDirname(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
	path, err := pathStringArg(c, 0)
	if err != nil {
		return pathError(t, c, err)
	}
	return c.PushingNext1(t.Runtime, rt.StringValue(filepath.Dir(path))), nil
}

func pathBasename(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
	path, err := pathStringArg(c, 0)
	if err != nil {
		return pathError(t, c, err)
	}
	return c.PushingNext1(t.Runtime, rt.StringValue(filepath.Base(path))), nil
}

func pathList(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
	path, err := pathStringArg(c, 0)
	if err != nil {
		return pathError(t, c, err)
	}
	entries, err := os.ReadDir(path)
	if err != nil {
		return pathError(t, c, err)
	}
	result := t.Runtime.NewTable()
	for i, entry := range entries {
		t.Runtime.SetTable(result, rt.IntValue(int64(i+1)), rt.StringValue(entry.Name()))
	}
	return c.PushingNext1(t.Runtime, rt.TableValue(result)), nil
}

func pathMkdir(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
	path, err := pathStringArg(c, 0)
	if err != nil {
		return pathError(t, c, err)
	}
	if err := os.MkdirAll(path, 0o755); err != nil {
		return pathError(t, c, err)
	}
	return c.PushingNext1(t.Runtime, rt.BoolValue(true)), nil
}

func pathCopy(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
	sourcePath, err := pathStringArg(c, 0)
	if err != nil {
		return pathError(t, c, err)
	}
	destinationPath, err := pathStringArg(c, 1)
	if err != nil {
		return pathError(t, c, err)
	}

	source, err := os.Open(sourcePath)
	if err != nil {
		return pathError(t, c, err)
	}
	defer source.Close()

	sourceInfo, err := source.Stat()
	if err != nil {
		return pathError(t, c, err)
	}
	destination, err := os.OpenFile(destinationPath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, sourceInfo.Mode().Perm())
	if err != nil {
		return pathError(t, c, err)
	}
	if _, err := io.Copy(destination, source); err != nil {
		destination.Close()
		return pathError(t, c, err)
	}
	if err := destination.Close(); err != nil {
		return pathError(t, c, err)
	}
	if err := os.Chmod(destinationPath, sourceInfo.Mode()); err != nil {
		return pathError(t, c, err)
	}
	return c.PushingNext1(t.Runtime, rt.BoolValue(true)), nil
}
