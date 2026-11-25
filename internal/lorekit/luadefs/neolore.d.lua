---@meta

---@alias lorekit.MenuName "root"|"draft"|"tags"

---@class lorekit.Sender
---@field name? string
---@field email? string

---@class lorekit.SMTP
---@field host? string
---@field port? integer
---@field username? string
---@field password? string|fun():string
---@field starttls? boolean

---@class lorekit.View
---@field label string
---@field query string

---@class lorekit.Profile
---@field maildir string
---@field name? string
---@field email? string
---@field views? lorekit.View[]
---@field smtp? lorekit.SMTP
---@field on_fetch? fun(profile: string, maildir: string): boolean|nil
---@field on_reply? fun(profile: string, parent: lorekit.Mail, mail: lorekit.Mail)
---@field on_send? fun(profile: string, mail: lorekit.Mail): boolean|nil

---@class lorekit.Style
---@field fg? string
---@field bg? string
---@field bold? boolean
---@field faint? boolean
---@field italic? boolean
---@field underline? boolean
---@field reverse? boolean
---@field border? "rounded"|"single"|"double"|"thick"
---@field border_fg? string

---@class lorekit.Theme
---@field app? lorekit.Style
---@field text? lorekit.Style
---@field text_subtle? lorekit.Style
---@field border? lorekit.Style
---@field sidebar? lorekit.Style
---@field sidebar_title? lorekit.Style
---@field sidebar_profile? lorekit.Style
---@field sidebar_view? lorekit.Style
---@field sidebar_selected? lorekit.Style
---@field thread_list? lorekit.Style
---@field thread_header? lorekit.Style
---@field thread_subject? lorekit.Style
---@field thread_from? lorekit.Style
---@field thread_date? lorekit.Style
---@field thread_selected? lorekit.Style
---@field status? lorekit.Style
---@field status_keys? lorekit.Style
---@field action_key? lorekit.Style
---@field popup? lorekit.Style
---@field popup_title? lorekit.Style
---@field popup_action_key? lorekit.Style
---@field popup_description? lorekit.Style
---@field help? lorekit.Style
---@field message_header_label? lorekit.Style
---@field message_header_value? lorekit.Style
---@field message_body? lorekit.Style
---@field message_quote? lorekit.Style
---@field message_diff_add? lorekit.Style
---@field message_diff_delete? lorekit.Style
---@field message_diff_meta? lorekit.Style
---@field message_scrollbar_track? lorekit.Style
---@field message_scrollbar_thumb? lorekit.Style
---@field search_panel? lorekit.Style
---@field search_input? lorekit.Style
---@field search_error? lorekit.Style
---@field search_icon? lorekit.Style
---@field whichkey_panel? lorekit.Style
---@field whichkey_arrow? lorekit.Style
---@field whichkey_footer? lorekit.Style
---@field loading? lorekit.Style
---@field error? lorekit.Style

---@class lorekit.Tag
---Single-character glyph. It identifies the tag, is stored on tagged messages,
---and is the key that toggles the tag from the picker.
---@field [1] string
---Color used when rendering the glyph before a subject.
---@field [2] string
---Optional name shown in the picker; the glyph itself is shown when omitted.
---@field [3]? string

---@class lorekit.MessageView
---@field headers? string[]

---@class lorekit.Config
---@field sender? lorekit.Sender
---@field smtp? lorekit.SMTP
---@field editor? string|string[]
---@field leader? string
---@field margin_column? integer
---@field ui_scale? number
---@field theme? lorekit.Theme
---Message tags in menu order. The glyph is the tag's identity and the key that
---toggles it; color and the optional label are presentation.
---@field tags? lorekit.Tag[]
---@field message_view? lorekit.MessageView
---@field profiles? table<string, lorekit.Profile>
---@field on_fetch? fun(profile: string, maildir: string): boolean|nil
---@field on_reply? fun(profile: string, parent: lorekit.Mail, mail: lorekit.Mail)
---@field on_send? fun(profile: string, mail: lorekit.Mail): boolean|nil

---@type lorekit.Config
config = {}

---@class lorekit.Context
---@field profile string
---@field maildir string
---@field kind "mail"|"draft"
---@field path string
---@field filename string
---@field id string
---@field mail lorekit.Mail
---@field raw string

---@class lorekit.Action
---@field neolore_action string

---@class lorekit.ActionStatus
---@field ok boolean
---@field status? string
---@field error? string

---@alias lorekit.ActionResult string|boolean|nil|lorekit.Action|lorekit.ActionStatus|lorekit.SHResult

---@alias lorekit.MenuHandler fun(ctx: lorekit.Context): lorekit.ActionResult

---@class lorekit.MenuEntry
---@field [1] string -- Key sequence
---@field [2]? lorekit.MenuHandler -- Handler for an action entry
---@field [3]? string -- Description
---@field group? string -- Label for a menu group; omit for an action.

---@class lorekit.Actions
---@field reply_all? fun(ctx?: lorekit.Context): lorekit.Action
---@field reply_sender? fun(ctx?: lorekit.Context): lorekit.Action
---@field forward? fun(ctx?: lorekit.Context): lorekit.Action
---@field fetch? fun(ctx?: lorekit.Context): lorekit.Action
---@field search? fun(ctx?: lorekit.Context): lorekit.Action
---@field sidebar? fun(ctx?: lorekit.Context): lorekit.Action
---@field help? fun(ctx?: lorekit.Context): lorekit.Action
---@field quit? fun(ctx?: lorekit.Context): lorekit.Action
---@field send_draft? fun(ctx?: lorekit.Context): lorekit.Action
---@field edit_draft? fun(ctx?: lorekit.Context): lorekit.Action
---@field save_draft? fun(ctx?: lorekit.Context): lorekit.Action
---@field discard_draft? fun(ctx?: lorekit.Context): lorekit.Action
---@field sort_last? fun(ctx?: lorekit.Context): lorekit.Action
---@field sort_root? fun(ctx?: lorekit.Context): lorekit.Action
---@field sort_reverse? fun(ctx?: lorekit.Context): lorekit.Action
---@field tags? fun(ctx?: lorekit.Context): lorekit.Action

---Root-menu identifier.
---@type lorekit.MenuName
menu_root = "root"

---Drafts-menu identifier.
---@type lorekit.MenuName
menu_drafts = "draft"

---Tag-picker menu identifier. Its entries are generated from the `tags` table;
---defkey() may add entries but setmenu() cannot replace it.
---@type lorekit.MenuName
menu_tags = "tags"

---Built-in menu actions.
---@type lorekit.Actions
actions = {}

---Replaces a complete menu tree.
---@param menu lorekit.MenuName
---@param entries lorekit.MenuEntry[]
function setmenu(menu, entries) end

---Adds or replaces an action at an exact key sequence.
---@param menu lorekit.MenuName
---@param sequence string
---@param handler lorekit.MenuHandler
---@param description? string
function defkey(menu, sequence, handler, description) end

---Creates or labels a menu group.
---@param menu lorekit.MenuName
---@param sequence string
---@param description string
function defgroup(menu, sequence, description) end
