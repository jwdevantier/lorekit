package neolore

import (
	"fmt"
	"os"
	"path/filepath"

	"lorebird.dev/lorekit/internal/lorekit"
	"lorebird.dev/lorekit/internal/lorekit/luadefs"
)

const initTemplate = `-- Neolore configuration. Lua is evaluated with Lua 5.5 (golua).

-- This is the complete default menu setup. Uncomment either setmenu() call to
-- replace that menu, then use defkey()/defgroup() below to extend or override it.
-- setmenu(menu_root, {
--   { "r", group = "reply" },
--   { "ra", actions.reply_all, "reply all" },
--   { "rs", actions.reply_sender, "directly to sender" },
--   { "f", actions.forward, "forward" },
--   { "F", actions.fetch, "fetch + index" },
--   { "s", actions.search, "search" },
--   { "S", group = "sort" },
--   { "Sl", actions.sort_last, "by latest reply" },
--   { "Sf", actions.sort_root, "by first message" },
--   { "Sr", actions.sort_reverse, "reverse order" },
--   { "v", actions.sidebar, "views / sidebar" },
--   { "T", actions.tags, "tags" },
--   { "?", actions.help, "help" },
--   { "q", actions.quit, "quit" },
-- })
-- setmenu(menu_drafts, {
--   { "s", actions.send_draft, "send" },
--   { "e", actions.edit_draft, "edit" },
--   { "q", actions.save_draft, "save as draft" },
--   { "d", actions.discard_draft, "discard message" },
-- })

-- The tag picker is its own menu, menu_tags, opened by actions.tags (the "T"
-- entry above). Its entries are generated from the tags table below, in that
-- order, and render as glyph - name  on|off, where name is the optional label
-- or the glyph itself when there is none:
--   ! - important  on
--   T - todo  off
-- Pressing a glyph toggles that tag on the selected message; esc closes.
-- Replacing menu_root drops the default "T" binding, so re-add actions.tags
-- above. defkey() may add entries to menu_tags; setmenu() cannot replace it.
-- defkey(menu_tags, "p", function(ctx)
--   return sh({ "b4", "am", ctx.id }, { cwd = "/path/to/linux" })
-- end, "apply patch")

-- Add groups and keys without replacing the built-in menus. Callbacks receive
-- the selected message as ctx; ctx.id is its bare Message-ID and ctx.raw is
-- the exact RFC message. A description is optional for defkey().
-- defgroup(menu_root, "b", "b4")
-- defkey(menu_root, "bb", function(ctx)
--   return sh({ "b4", "am", ctx.id }, { cwd = "/path/to/linux" })
-- end, "apply patch")
-- defkey(menu_root, "o", function(ctx)
--   return sh({ "xdg-open", "https://lore.kernel.org/all/" .. ctx.id })
-- end, "open on lore.kernel.org")
-- defkey(menu_drafts, "c", function(ctx)
--   return sh({ "my-draft-checker" }, { stdin = ctx.raw })
-- end, "check draft")

---@type lorekit.Config
return {
  -- Global sender identity used in the From header. Profiles inherit these
  -- values and may override either field with name/email in their profile.
  -- If omitted entirely, replies fall back to "Anonymous <unknown@localhost>".
  sender = {
    name = "Your Name",
    email = "you@example.com",
  },

  -- Optional global SMTP defaults. Profiles may override any field.
  -- password is either a literal string or a function returning one.
  -- Functions run when sending, so the UI starts without waiting for secrets.
  -- smtp = {
  --   host = "smtp.example.com", port = 587,
  --   username = "you@example.com",
  --   password = function()
  --     local result = sh(
  --       { "gopass", "show", "-o", "mail/smtp-password" },
  --       { interactive = true }
  --     )
  --     if not result.ok then error("gopass: " .. result.stderr) end
  --     return result.stdout
  --   end,
  -- },

  -- External editor used for composing and editing drafts.
  -- editor = { "nvim", "+" }, -- "+" places the cursor at the end of the draft
  -- editor = { "code", "--wait" },
  -- leader = "space", -- which-key/message-action accelerator

  -- Optional semantic UI styles. Every property is an optional override;
  -- colors, bold/faint/italic/underline/reverse, and popup borders are supported.
  -- theme = {
  --   action_key = { fg = "#E0963D", bold = true },
  --   popup_action_key = { underline = true }, -- inherits action_key
  --   popup = { bg = "#16191D", border = "rounded", border_fg = "#D78700" },
  --   sidebar_selected = { bg = "#3A2A0C", bold = true }, -- active pane selection
  -- },

  -- Message tags, in menu order. Each entry is { glyph, color [, label] }. The
  -- glyph IS the tag's identity: a tagged message stores only glyphs, and the
  -- glyph is also the key that toggles the tag. Color and label are presentation
  -- and can change at any time without touching stored assignments. Glyphs must
  -- be unique and occupy one column. Glyphs render in a fixed four-column Tags
  -- column before the subject (at most four per message) and are toggled from the
  -- leader menu (space T); delete the entries you do not want.
  tags = {
    { "!", "#E06C60", "important" },
    { "T", "#7FA6D8", "todo" },
    { "?", "#A6C88F" },
  },

  -- Ordered headers shown by the floating message reader.
  -- message_view = {
  --   headers = { "From", "To", "Cc", "Subject", "Date", "Message-ID", "In-Reply-To" },
  -- },

  profiles = {
    -- ["kernel-mm"] = {
    --   maildir = "/tmp/mail",
    --
    --   -- Optional per-profile sender override; inherits sender.* otherwise.
    --   -- name = "Your Name",
    --   -- email = "you@example.com",
    --
    --   views = {
    --     { label = "last week", query = "date:1w.." },
    --     { label = "xarray", query = "dfn:lib/xarray.c" },
    --   },
    --
    --   -- Fetch through Lorekit's built-in public-inbox client.
    --   on_fetch = function(profile, maildir)
    --     local result = lorefetch(maildir,
    --       "l:linux-mm AND rt:12.month.ago..now")
    --     return result.ok
    --   end,
    --
    --   -- ---(OR) external fetcher (lei) ---
    --   on_fetch = function(profile, maildir)
    --     local result = sh({
    --       "lei", "q",
    --       "-I", "https://lore.kernel.org/all",
    --       "-t", "-a", -- full threads; augment the maildir
    --       "-o", maildir,
    --       "l:linux-mm AND rt:12.month.ago..now",
    --     })
    --     return result.ok
    --   end,
    --
    --   -- Optional per-profile SMTP override; inherits global smtp.* otherwise.
    --   -- Never commit secrets; use a thunk and a password manager instead.
    --   smtp = {
    --     username = "you@example.com",
    --     password = function()
    --       return sh(
  --         { "gopass", "show", "-o", "mail/smtp-password" },
  --         { interactive = true }
  --       ).stdout
    --     end,
    --   },
    -- },
  },

  -- on_send has a global fallback; profiles may override it.
  -- Return true only after delivery.
  --
  -- Built-in SMTP:
  -- on_send = function(profile, mail)
  --   local result = send_smtp(mail_to_rfc2822(mail))
  --   return result.ok
  -- end,
  --
  -- ---(OR) external MTA (msmtp) ---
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
	Runtime        *lorekit.LuaWorker
	Profiles       map[string]lorekit.ResolvedProfile
	ProfileOrder   []string
	Editor         []string
	Theme          Theme
	Tags           []TagDef
	MessageHeaders []string
	Leader         string
	Menus          map[string]*menuNode
	LuaDefsWarning error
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

// EnsureLuaDefinitions installs or updates the embedded LuaLS annotations for
// the Neolore config workspace. The returned error is a non-fatal warning when
// an existing user-managed .luarc config does not reference the generated
// definition directory.
func EnsureLuaDefinitions() (bool, error) {
	dir, err := ConfigDir()
	if err != nil {
		return false, err
	}
	result, err := luadefs.Ensure(dir)
	if err != nil {
		return false, fmt.Errorf("install LuaLS definitions: %w", err)
	}
	return result.Changed, result.LuaRCWarning
}

func ensureLuaDefinitions(dir string) error {
	result, err := luadefs.Ensure(dir)
	if err != nil {
		return fmt.Errorf("install LuaLS definitions: %w", err)
	}
	return result.LuaRCWarning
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
	luaDefsWarning := ensureLuaDefinitions(dir)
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
	tagConfig, err := vm.TagDefinitions()
	if err != nil {
		vm.Close()
		return nil, err
	}
	tags, err := BuildTagDefs(tagConfig)
	if err != nil {
		vm.Close()
		return nil, err
	}
	menus, err := buildMenus(vm.MenuDefinitions(), tags)
	if err != nil {
		vm.Close()
		return nil, err
	}
	headers, err := vm.MessageViewHeaders()
	if err != nil {
		vm.Close()
		return nil, err
	}
	if len(headers) == 0 {
		headers = append([]string(nil), DefaultMessageHeaders...)
	}
	profileOrder := vm.ProfileOrder()
	return &Config{Dir: dir, Path: path, Runtime: lorekit.NewLuaWorker(vm), Profiles: profiles, ProfileOrder: profileOrder, Editor: editor, Theme: theme, Tags: tags, MessageHeaders: headers, Leader: leader, Menus: menus, LuaDefsWarning: luaDefsWarning}, nil
}

func (c *Config) Close() {
	if c != nil && c.Runtime != nil {
		c.Runtime.Close()
	}
}
