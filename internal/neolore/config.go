package neolore

import (
	"fmt"
	"os"
	"path/filepath"

	"lorebird.dev/lorekit/internal/lorekit"
)

const initTemplate = `-- Neolore configuration. Lua is evaluated with Lua 5.5 (golua).
return {
  -- External editor used for composing and editing drafts.
  -- editor = { "nvim" },
  -- editor = { "code", "--wait" },
  -- leader = "space", -- which-key/message-action accelerator

  -- Optional semantic UI styles. Every property is an optional override;
  -- colors, bold/faint/italic/underline/reverse, and popup borders are supported.
  -- theme = {
  --   action_key = { fg = "#E0963D", bold = true },
  --   popup_action_key = { underline = true }, -- inherits action_key
  --   popup = { bg = "#16191D", border = "rounded", border_fg = "#D78700" },
  --   sidebar_selected = { bg = "#2A2F35", bold = true },
  -- },

  -- Ordered headers shown by the floating message reader.
  -- message_view = {
  --   headers = { "From", "To", "Cc", "Subject", "Date", "Message-ID", "In-Reply-To" },
  -- },

  profiles = {
    -- ["kernel-mm"] = {
    --   maildir = "/tmp/mail",
    --   views = {
    --     { label = "last week", query = "date:1w.." },
    --     { label = "xarray", query = "dfn:lib/xarray.c" },
    --   },
    --
    --   -- Fetch through Lorekit, or call an external program with sh().
    --   on_fetch = function(profile, maildir)
    --     local result = lorefetch(maildir,
    --       "l:linux-mm AND rt:12.month.ago..now")
    --     return result.ok
    --   end,
    --
    --   -- Optional SMTP settings used by send_smtp(). Never commit secrets.
    --   smtp = {
    --     host = "smtp.example.com", port = 587,
    --     username = "you@example.com",
    --     password = "eval:pass show mail/smtp-password",
    --   },
    -- },
  },

  -- on_send has a global fallback; profiles may override it.
  -- Return true only after delivery.
  -- on_send = function(profile, mail)
  --   local result = send_smtp(mail_to_rfc2822(mail))
  --   return result.ok
  -- end,

  -- External MTA alternative:
  -- on_send = function(profile, mail)
  --   local result = sh({ "msmtp", "-t" },
  --     { stdin = mail_to_rfc2822(mail) })
  --   return result.ok
  -- end,
}
`

var DefaultMessageHeaders = []string{"From", "To", "Cc", "Subject", "Date", "Message-ID", "In-Reply-To"}

type Config struct {
	Dir            string
	Path           string
	Runtime        *lorekit.LuaRuntime
	Profiles       map[string]lorekit.ResolvedProfile
	Editor         []string
	Theme          Theme
	MessageHeaders []string
	Leader         string
}

func ConfigDir() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("find platform config directory: %w", err)
	}
	return filepath.Join(base, "neolore"), nil
}

func InitConfig() (string, bool, error) {
	dir, err := ConfigDir()
	if err != nil {
		return "", false, err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", false, fmt.Errorf("create Neolore config directory: %w", err)
	}
	path := filepath.Join(dir, "init.lua")
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if os.IsExist(err) {
		return path, false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("create %s: %w", path, err)
	}
	if _, err := file.WriteString(initTemplate); err != nil {
		file.Close()
		return "", false, err
	}
	if err := file.Close(); err != nil {
		return "", false, err
	}
	return path, true, nil
}

func LoadConfig() (*Config, error) {
	dir, err := ConfigDir()
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return nil, fmt.Errorf("Neolore config directory %s does not exist; run `neolore init` first", dir)
	}
	path := filepath.Join(dir, "init.lua")
	if _, err := os.Stat(path); err != nil {
		return nil, fmt.Errorf("Neolore config %s is unavailable; run `neolore init` or create it: %w", path, err)
	}
	vm := lorekit.NewLuaRuntime(os.Stdout)
	if err := vm.LoadFile(path); err != nil {
		vm.Close()
		return nil, fmt.Errorf("load %s: %w", path, err)
	}
	profiles, err := vm.ResolveAllProfiles()
	if err != nil {
		vm.Close()
		return nil, fmt.Errorf("resolve Neolore profiles: %w", err)
	}
	editor, err := vm.EditorCommand()
	if err != nil {
		vm.Close()
		return nil, err
	}
	themeConfig, err := vm.ThemeConfig()
	if err != nil {
		vm.Close()
		return nil, err
	}
	theme, err := ThemeFromConfig(themeConfig)
	if err != nil {
		vm.Close()
		return nil, err
	}
	leader := vm.WhichKeyLeader()
	if leader == "" {
		leader = "space"
	}
	headers, err := vm.MessageViewHeaders()
	if err != nil {
		vm.Close()
		return nil, err
	}
	if len(headers) == 0 {
		headers = append([]string(nil), DefaultMessageHeaders...)
	}
	return &Config{Dir: dir, Path: path, Runtime: vm, Profiles: profiles, Editor: editor, Theme: theme, MessageHeaders: headers, Leader: leader}, nil
}

func (c *Config) Close() {
	if c != nil && c.Runtime != nil {
		c.Runtime.Close()
	}
}
