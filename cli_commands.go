package main

import (
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
)

// ---- DTOs ----

type cliTagRef struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Icon  string `json:"icon"`
	Color string `json:"color"`
}

type cliTask struct {
	Line int    `json:"line"`
	Done bool   `json:"done"`
	Text string `json:"text"`
}

type cliAttachment struct {
	ID        string         `json:"id"`
	Kind      AttachmentKind `json:"kind"`
	Name      string         `json:"name"`
	Mime      string         `json:"mime"`
	Size      int64          `json:"size"`
	Path      string         `json:"path,omitempty"`
	URL       string         `json:"url,omitempty"`
	Text      string         `json:"text,omitempty"`
	Width     int            `json:"width,omitempty"`
	Height    int            `json:"height,omitempty"`
	PostID    string         `json:"postId,omitempty"`
	CreatedAt string         `json:"createdAt,omitempty"`
}

type cliPost struct {
	ID          string          `json:"id"`
	URL         string          `json:"url"`
	Title       string          `json:"title,omitempty"`
	Body        string          `json:"body"`
	CreatedAt   string          `json:"createdAt"`
	CreatedAtMs int64           `json:"createdAtMs"`
	UpdatedAt   string          `json:"updatedAt,omitempty"`
	DeletedAt   string          `json:"deletedAt,omitempty"`
	Deleted     bool            `json:"deleted,omitempty"`
	Favorite    bool            `json:"favorite,omitempty"`
	Pinned      bool            `json:"pinned,omitempty"`
	Tags        []cliTagRef     `json:"tags"`
	Attachments []cliAttachment `json:"attachments"`
	Tasks       []cliTask       `json:"tasks,omitempty"`
	ReplyTo     string          `json:"replyTo,omitempty"`
	// Author is the agent that wrote the post, as a reply; "" for the user's.
	Author  string   `json:"author,omitempty"`
	Ref     *cliPost `json:"ref,omitempty"`
	Replies int      `json:"replies"`
	// LinksTo are the posts this one links to, tori://post/<id>.
	LinksTo []string `json:"linksTo,omitempty"`
}

type cliFeedPage struct {
	Posts      []cliPost `json:"posts"`
	HasMore    bool      `json:"hasMore"`
	NextCursor string    `json:"nextCursor,omitempty"`
}

type cliThread struct {
	Root       string    `json:"root"`
	Posts      []cliPost `json:"posts"`
	HasMore    bool      `json:"hasMore"`
	NextCursor string    `json:"nextCursor,omitempty"`
}

type cliTaskItem struct {
	PostID    string      `json:"postId"`
	PostURL   string      `json:"postUrl"`
	CreatedAt string      `json:"createdAt"`
	Tags      []cliTagRef `json:"tags"`
	Line      int         `json:"line"`
	Done      bool        `json:"done"`
	Text      string      `json:"text"`
}

type cliTaskList struct {
	Tasks   []cliTaskItem `json:"tasks"`
	HasMore bool          `json:"hasMore"`
}

type cliInfo struct {
	Version     string `json:"version"`
	Library     string `json:"library"`
	LibraryPath string `json:"libraryPath"`
	IsDefault   bool   `json:"isDefault"`
	Dev         bool   `json:"dev"`
	Counts      Counts `json:"counts"`
	Tags        []Tag  `json:"tags"`
	Attachments int    `json:"attachments"`
	SizeBytes   int64  `json:"sizeBytes"`
	Look        Look   `json:"look"`
}

type cliVersionInfo struct {
	Version       string `json:"version"`
	SchemaVersion int    `json:"schemaVersion"`
}

type cliExportResult struct {
	Path           string `json:"path"`
	AttachmentsDir string `json:"attachmentsDir"`
	Posts          int    `json:"posts"`
	Tags           int    `json:"tags"`
}

type cliExportStdout struct {
	App        string    `json:"app"`
	ExportedAt string    `json:"exportedAt"`
	Tags       []Tag     `json:"tags"`
	Posts      []cliPost `json:"posts"`
}

// ---- Registry ----

func cliRegistry() []*cliCmdDef {
	return []*cliCmdDef{
		{
			Path:     []string{"info"},
			Aliases:  []string{"status"},
			Summary:  "Show library status, counts, tags, and look settings",
			Examples: []string{"tori info", "tori info --text"},
			Run:      runInfoCmd,
		},
		{
			Path:    []string{"init"},
			Summary: "Create a new Tori library directory if it does not already exist",
			Args:    []cliArgDef{{Name: "dir", Required: false, Description: "Optional directory for the new library (defaults to --library or Tori's default folder)"}},
			NoStore: true,
			Mutates: true,
			Examples: []string{
				"tori init --library ~/Documents/ToriWork",
				"tori init ~/Documents/ToriWork",
			},
			Run: runInitCmd,
		},
		{
			Path:     []string{"search"},
			Summary:  "Search posts and attachment names",
			Args:     []cliArgDef{{Name: "query", Required: true, Variadic: true, Description: "Search text"}},
			Flags:    searchFlags(),
			Examples: []string{`tori search "architecture"`, `tori search "reading" --tag Ideas --limit 10`},
			Run:      runSearchCmd,
		},
		{
			Path:     []string{"days"},
			Aliases:  []string{"activity"},
			Summary:  "Count posts per day in local time",
			Flags:    daysFlags(),
			Examples: []string{"tori days", "tori days --tag Ideas --from 2026-01-01"},
			Run:      runDaysCmd,
		},
		{
			Path:    []string{"export"},
			Summary: "Export active posts, tags, and attachments as JSON",
			Flags: []cliFlagDef{
				{Name: "out", Short: "o", Type: "string", Description: "Output JSON file path (copies attachments beside it)"},
				{Name: "stdout", Type: "bool", Description: "Print full export JSON to stdout without copying files"},
			},
			Examples: []string{"tori export --out ~/Desktop/tori-backup.json", "tori export --stdout"},
			Run:      runExportCmd,
		},
		{
			Path:     []string{"open"},
			Summary:  "Open the Tori app or a specific post thread in the GUI",
			Args:     []cliArgDef{{Name: "id", Required: false, Description: "Optional post ID or tori://post/<id> link"}},
			NoStore:  true,
			Examples: []string{"tori open", "tori open p_01j...", "tori open tori://post/p_01j..."},
			Run:      runOpenCmd,
		},
		{
			Path:     []string{"version"},
			Summary:  "Print Tori version and database schema version",
			NoStore:  true,
			Examples: []string{"tori version"},
			Run: func(*cliCtx, *parsedArgs) (any, error) {
				return cliVersionInfo{Version: cliVersion(), SchemaVersion: schemaVersion}, nil
			},
		},
		{
			Path:     []string{"schema"},
			Summary:  "Describe all CLI commands, flags, exit codes, and output schema as JSON",
			Args:     []cliArgDef{{Name: "command", Required: false, Variadic: true, Description: "Optional command or group filter"}},
			NoStore:  true,
			Examples: []string{"tori schema", "tori schema post create"},
			Run: func(_ *cliCtx, p *parsedArgs) (any, error) {
				return buildSchema(cliRegistry(), p.pos)
			},
		},
		{
			Path:     []string{"help"},
			Summary:  "Show help for Tori or a specific command",
			Args:     []cliArgDef{{Name: "command", Required: false, Variadic: true, Description: "Optional command or group"}},
			NoStore:  true,
			Examples: []string{"tori help", "tori help post create"},
			Run:      func(*cliCtx, *parsedArgs) (any, error) { return nil, nil },
		},
		// ---- post ----
		{
			Path:     []string{"post", "list"},
			Aliases:  []string{"ls"},
			Summary:  "List posts newest-first with optional filters and cursor pagination",
			Flags:    postListFlags(),
			Examples: []string{"tori post list --limit 10", `tori post list --tag Ideas --on today`, "tori post list --view untagged", "tori post list --view tasks"},
			Run:      runPostListCmd,
		},
		{
			Path:     []string{"post", "get"},
			Summary:  "Fetch a single post by ID (including trashed posts)",
			Args:     []cliArgDef{{Name: "id", Required: true, Description: "Post ID or tori://post/<id>"}},
			Examples: []string{"tori post get p_01j...", "tori post get tori://post/p_01j..."},
			Run:      runPostGetCmd,
		},
		{
			Path:    []string{"post", "thread"},
			Summary: "Fetch the original post and all its replies in chronological order",
			Args:    []cliArgDef{{Name: "id", Required: true, Description: "Any post ID in the thread"}},
			Flags: []cliFlagDef{
				{Name: "limit", Short: "n", Type: "int", Default: 200, Description: "Maximum posts to return (1-200)"},
				{Name: "cursor", Type: "string", Description: "Pagination cursor from previous response (nextCursor)"},
			},
			Examples: []string{"tori post thread p_01j..."},
			Run:      runPostThreadCmd,
		},
		{
			Path:    []string{"post", "create"},
			Aliases: []string{"new", "add"},
			Summary: "Create a post, reply, or article",
			Args:    []cliArgDef{{Name: "body", Required: false, Variadic: true, Description: "Post body text (or '-' for stdin)"}},
			Flags: []cliFlagDef{
				{Name: "title", Type: "string", Description: "Title; makes the post an article (long-form, up to 100000 characters). Its text can place files from disk: a line ![caption](path/to/file), or a bare path inside :::gallery or :::collage, attaches the file and points to it"},
				{Name: "body", Type: "string", Description: "Post body text"},
				{Name: "body-file", Type: "string", Description: "Read post body from a file"},
				{Name: "stdin", Type: "bool", Description: "Read post body from stdin"},
				{Name: "tag", Short: "t", Type: "string[]", Description: "Tag name, #name, or ID (repeatable)"},
				{Name: "create-tags", Type: "bool", Description: "Automatically create missing tags"},
				{Name: "attach", Type: "string[]", Description: "Attach file path (repeatable)"},
				{Name: "attach-text", Type: "string[]", Description: "Attach text snippet (repeatable)"},
				{Name: "attach-text-file", Type: "string[]", Description: "Attach text from a file (repeatable)"},
				{Name: "attach-id", Type: "string[]", Description: "Attach an existing unattached attachment ID (repeatable)"},
				{Name: "reply-to", Type: "string", Description: "Reply to post ID or tori://post/<id>"},
			},
			Mutates: true,
			Examples: []string{
				`tori post create "Captured an idea" --tag Ideas`,
				`tori post create --body "- [ ] Buy milk" --tag Reading`,
				`tori post create "Check this chart" --attach ./chart.png`,
				`tori post create "Follow-up" --reply-to p_01j...`,
				`tori post create --title "Why I stopped using folders" --body-file essay.md --tag Ideas`,
				`tori post create --title "A walk" --body-file walk.md   # its ![caption](photos/one.jpg) lines attach those files`,
			},
			Run: runPostCreateCmd,
		},
		{
			Path:    []string{"post", "update"},
			Aliases: []string{"edit"},
			Summary: "Patch an existing post's body, tags, or attachments",
			Args:    []cliArgDef{{Name: "id", Required: true, Description: "Post ID or tori://post/<id>"}},
			Flags: []cliFlagDef{
				{Name: "title", Type: "string", Description: "Replace an article's title"},
				{Name: "body", Type: "string", Description: "Replace post body"},
				{Name: "body-file", Type: "string", Description: "Replace post body from a file"},
				{Name: "stdin", Type: "bool", Description: "Replace post body from stdin"},
				{Name: "clear-body", Type: "bool", Description: "Clear the post body"},
				{Name: "tag", Short: "t", Type: "string[]", Description: "Replace all tags on the post (repeatable)"},
				{Name: "clear-tags", Type: "bool", Description: "Remove all tags from the post"},
				{Name: "add-tag", Type: "string[]", Description: "Add tag without removing existing tags (repeatable)"},
				{Name: "remove-tag", Type: "string[]", Description: "Remove a tag from the post (repeatable)"},
				{Name: "create-tags", Type: "bool", Description: "Automatically create missing tags"},
				{Name: "add-attach", Type: "string[]", Description: "Add file attachment (repeatable)"},
				{Name: "add-attach-text", Type: "string[]", Description: "Add text attachment (repeatable)"},
				{Name: "add-attach-text-file", Type: "string[]", Description: "Add text attachment from file (repeatable)"},
				{Name: "add-attach-id", Type: "string[]", Description: "Add existing unattached attachment ID (repeatable)"},
				{Name: "remove-attach", Type: "string[]", Description: "Remove attachment ID from the post (repeatable)"},
				{Name: "clear-attachments", Type: "bool", Description: "Remove all existing attachments from the post"},
			},
			Mutates:  true,
			Examples: []string{`tori post update p_01j... --add-tag Decisions`, `tori post update p_01j... --body "Revised thought"`},
			Run:      runPostUpdateCmd,
		},
		{
			Path:    []string{"post", "task"},
			Summary: "Tick, untick, or toggle a checklist task line on a post",
			Args:    []cliArgDef{{Name: "id", Required: true, Description: "Post ID or tori://post/<id>"}},
			Flags: []cliFlagDef{
				{Name: "line", Type: "int", Required: true, Description: "0-based line index of the task in the post body"},
				{Name: "done", Type: "bool", Description: "Mark the task done"},
				{Name: "undone", Type: "bool", Description: "Mark the task open"},
				{Name: "toggle", Type: "bool", Description: "Toggle the task state"},
			},
			Mutates:  true,
			Examples: []string{"tori post task p_01j... --line 1 --done", "tori post task p_01j... --line 1 --toggle"},
			Run:      runPostTaskCmd,
		},
		{
			Path:     []string{"post", "favorite"},
			Summary:  "Add a post to Favorites",
			Args:     []cliArgDef{{Name: "id", Required: true, Description: "Post ID or tori://post/<id>"}},
			Mutates:  true,
			Examples: []string{"tori post favorite p_01j..."},
			Run: func(ctx *cliCtx, p *parsedArgs) (any, error) {
				return runSetFavoriteCmd(ctx, p, true)
			},
		},
		{
			Path:     []string{"post", "unfavorite"},
			Summary:  "Remove a post from Favorites",
			Args:     []cliArgDef{{Name: "id", Required: true, Description: "Post ID or tori://post/<id>"}},
			Mutates:  true,
			Examples: []string{"tori post unfavorite tori://post/p_01j..."},
			Run: func(ctx *cliCtx, p *parsedArgs) (any, error) {
				return runSetFavoriteCmd(ctx, p, false)
			},
		},
		{
			Path:     []string{"post", "pin"},
			Summary:  "Pin a post or article to the top of the timeline",
			Args:     []cliArgDef{{Name: "id", Required: true, Description: "Post ID or tori://post/<id>"}},
			Mutates:  true,
			Examples: []string{"tori post pin p_01j..."},
			Run: func(ctx *cliCtx, p *parsedArgs) (any, error) {
				return runSetPinnedCmd(ctx, p, true)
			},
		},
		{
			Path:     []string{"post", "unpin"},
			Summary:  "Unpin a post or article",
			Args:     []cliArgDef{{Name: "id", Required: true, Description: "Post ID or tori://post/<id>"}},
			Mutates:  true,
			Examples: []string{"tori post unpin tori://post/p_01j..."},
			Run: func(ctx *cliCtx, p *parsedArgs) (any, error) {
				return runSetPinnedCmd(ctx, p, false)
			},
		},
		{
			Path:     []string{"post", "delete"},
			Aliases:  []string{"rm"},
			Summary:  "Move a post to the trash",
			Args:     []cliArgDef{{Name: "id", Required: true, Description: "Post ID or tori://post/<id>"}},
			Mutates:  true,
			Examples: []string{"tori post delete p_01j..."},
			Run:      runPostDeleteCmd,
		},
		{
			Path:     []string{"post", "restore"},
			Summary:  "Restore a deleted post from the trash",
			Args:     []cliArgDef{{Name: "id", Required: true, Description: "Post ID or tori://post/<id>"}},
			Mutates:  true,
			Examples: []string{"tori post restore p_01j..."},
			Run:      runPostRestoreCmd,
		},
		{
			Path:    []string{"post", "purge"},
			Summary: "Permanently delete a trashed post and its attachments",
			Args:    []cliArgDef{{Name: "id", Required: true, Description: "Trashed post ID or tori://post/<id>"}},
			Flags: []cliFlagDef{
				{Name: "yes", Short: "y", Type: "bool", Description: "Confirm permanent deletion"},
			},
			Mutates:     true,
			Destructive: true,
			Examples:    []string{"tori post purge p_01j... --yes"},
			Run:         runPostPurgeCmd,
		},
		// ---- task ----
		{
			Path:    []string{"task", "list"},
			Aliases: []string{"ls"},
			Summary: "List checklist tasks extracted from posts",
			Flags: []cliFlagDef{
				{Name: "status", Type: "string", Default: "open", Enum: []string{"open", "done", "all"}, Description: "Filter tasks by completion state"},
				{Name: "tag", Short: "t", Type: "string", Description: "Filter by tag name, #name, or ID"},
				{Name: "search", Short: "q", Type: "string", Description: "Filter by post body or attachment name"},
				{Name: "from", Type: "string", Description: "Start time bound (inclusive)"},
				{Name: "to", Type: "string", Description: "End time bound (exclusive)"},
				{Name: "on", Type: "string", Description: "Single day (YYYY-MM-DD, today, yesterday) or month (YYYY-MM)"},
				{Name: "limit", Short: "n", Type: "int", Default: 50, Description: "Maximum tasks to return (1-500)"},
			},
			Examples: []string{"tori task list", "tori task list --status all --tag Ideas"},
			Run:      runTaskListCmd,
		},
		{
			Path:    []string{"task", "set"},
			Summary: "Tick, untick, or toggle a checklist task line on a post",
			Args:    []cliArgDef{{Name: "post-id", Required: true, Description: "Post ID or tori://post/<id>"}},
			Flags: []cliFlagDef{
				{Name: "line", Type: "int", Required: true, Description: "0-based line index of the task"},
				{Name: "done", Type: "bool", Description: "Mark the task done"},
				{Name: "undone", Type: "bool", Description: "Mark the task open"},
				{Name: "toggle", Type: "bool", Description: "Toggle the task state"},
			},
			Mutates:  true,
			Examples: []string{"tori task set p_01j... --line 1 --done"},
			Run:      runPostTaskCmd,
		},
		// ---- tag ----
		{
			Path:     []string{"tag", "list"},
			Aliases:  []string{"ls"},
			Summary:  "List all tags in user order with post counts",
			Examples: []string{"tori tag list"},
			Run: func(ctx *cliCtx, _ *parsedArgs) (any, error) {
				return (&Tags{ctx.store}).List()
			},
		},
		{
			Path:    []string{"tag", "create"},
			Aliases: []string{"new", "add"},
			Summary: "Create a new tag",
			Args:    []cliArgDef{{Name: "name", Required: true, Description: "Tag path like Reading/Books (up to 5 levels, 40 characters each)"}},
			Flags: []cliFlagDef{
				{Name: "icon", Type: "string", Description: "Emoji icon (default 🏷️)"},
				{Name: "color", Type: "string", Description: "Hex color as #rrggbb (default #55555c)"},
				{Name: "if-not-exists", Type: "bool", Description: "Return existing tag instead of failing on duplicate"},
			},
			Mutates:  true,
			Examples: []string{`tori tag create "Projects" --icon "🚀" --color "#3f9b5c"`},
			Run:      runTagCreateCmd,
		},
		{
			Path:    []string{"tag", "update"},
			Aliases: []string{"edit"},
			Summary: "Rename a tag or change its icon or color",
			Args:    []cliArgDef{{Name: "tag", Required: true, Description: "Tag name, #name, or ID"}},
			Flags: []cliFlagDef{
				{Name: "name", Type: "string", Description: "New tag name"},
				{Name: "icon", Type: "string", Description: "New emoji icon"},
				{Name: "color", Type: "string", Description: "New hex color (#rrggbb)"},
			},
			Mutates:  true,
			Examples: []string{`tori tag update Ideas --icon "✨"`},
			Run:      runTagUpdateCmd,
		},
		{
			Path:    []string{"tag", "delete"},
			Aliases: []string{"rm"},
			Summary: "Delete a tag and any tags nested under it (keeps posts)",
			Args:    []cliArgDef{{Name: "tag", Required: true, Description: "Tag name, #name, or ID"}},
			Flags: []cliFlagDef{
				{Name: "yes", Short: "y", Type: "bool", Description: "Confirm deletion"},
			},
			Mutates:     true,
			Destructive: true,
			Examples:    []string{`tori tag delete "Old Tag" --yes`},
			Run:         runTagDeleteCmd,
		},
		{
			Path:     []string{"tag", "reorder"},
			Summary:  "Move specified tags to the front in the given order",
			Args:     []cliArgDef{{Name: "tag", Required: true, Variadic: true, Description: "Tag names or IDs in desired front order"}},
			Mutates:  true,
			Examples: []string{"tori tag reorder Decisions Ideas Reading"},
			Run:      runTagReorderCmd,
		},
		// ---- trash ----
		{
			Path:     []string{"trash", "list"},
			Aliases:  []string{"ls"},
			Summary:  "List posts currently in the trash",
			Flags:    trashListFlags(),
			Examples: []string{"tori trash list", "tori trash list --limit 20"},
			Run:      runTrashListCmd,
		},
		{
			Path:     []string{"trash", "restore"},
			Summary:  "Restore a post from the trash",
			Args:     []cliArgDef{{Name: "id", Required: true, Description: "Post ID or tori://post/<id>"}},
			Mutates:  true,
			Examples: []string{"tori trash restore p_01j..."},
			Run:      runPostRestoreCmd,
		},
		{
			Path:    []string{"trash", "purge"},
			Summary: "Permanently delete a trashed post and its attachments",
			Args:    []cliArgDef{{Name: "id", Required: true, Description: "Trashed post ID or tori://post/<id>"}},
			Flags: []cliFlagDef{
				{Name: "yes", Short: "y", Type: "bool", Description: "Confirm permanent deletion"},
			},
			Mutates:     true,
			Destructive: true,
			Examples:    []string{"tori trash purge p_01j... --yes"},
			Run:         runPostPurgeCmd,
		},
		{
			Path:    []string{"trash", "empty"},
			Summary: "Permanently delete every post in the trash",
			Flags: []cliFlagDef{
				{Name: "yes", Short: "y", Type: "bool", Description: "Confirm emptying the trash"},
			},
			Mutates:     true,
			Destructive: true,
			Examples:    []string{"tori trash empty --yes"},
			Run:         runTrashEmptyCmd,
		},
		// ---- attachment ----
		{
			Path:     []string{"attachment", "get"},
			Summary:  "Inspect an attachment's metadata, disk path, or text content",
			Args:     []cliArgDef{{Name: "id", Required: true, Description: "Attachment ID"}},
			Examples: []string{"tori attachment get a_0123456789abcdef"},
			Run:      runAttachmentGetCmd,
		},
		{
			Path:    []string{"attachment", "add"},
			Summary: "Store a file as an unattached attachment in the library",
			Args:    []cliArgDef{{Name: "file", Required: true, Description: "Path to local file"}},
			Flags: []cliFlagDef{
				{Name: "name", Type: "string", Description: "Override attachment display name"},
				{Name: "mime", Type: "string", Description: "Override MIME type"},
			},
			Mutates:  true,
			Examples: []string{"tori attachment add ./diagram.png"},
			Run:      runAttachmentAddCmd,
		},
		{
			Path:    []string{"attachment", "add-text"},
			Summary: "Store a text snippet as an unattached text attachment",
			Args:    []cliArgDef{{Name: "text", Required: false, Variadic: true, Description: "Text content (or '-' for stdin)"}},
			Flags: []cliFlagDef{
				{Name: "text", Type: "string", Description: "Text content (overrides global --text for this command; use --format text for text output)"},
				{Name: "file", Type: "string", Description: "Read text content from a file"},
				{Name: "stdin", Type: "bool", Description: "Read text content from stdin"},
			},
			Mutates:  true,
			Examples: []string{`tori attachment add-text --file ./snippet.txt`, `tori attachment add-text --text "long note"`},
			Run:      runAttachmentAddTextCmd,
		},
		{
			Path:     []string{"attachment", "discard"},
			Summary:  "Delete an unattached attachment from the library",
			Args:     []cliArgDef{{Name: "id", Required: true, Description: "Unattached attachment ID"}},
			Mutates:  true,
			Examples: []string{"tori attachment discard a_0123456789abcdef"},
			Run:      runAttachmentDiscardCmd,
		},
	}
}

func postListFlags() []cliFlagDef {
	return []cliFlagDef{
		{Name: "view", Type: "string", Default: "all", Enum: []string{"all", "posts", "articles", "favorites", "tasks", "untagged", "trash"}, Description: "Feed view to list"},
		{Name: "tag", Short: "t", Type: "string", Description: "Filter by tag name, #name, or ID"},
		{Name: "search", Short: "q", Type: "string", Description: "Search in post body and attachment names"},
		{Name: "from", Type: "string", Description: "Start time bound (inclusive)"},
		{Name: "to", Type: "string", Description: "End time bound (exclusive)"},
		{Name: "on", Type: "string", Description: "Single day (YYYY-MM-DD, today, yesterday) or month (YYYY-MM)"},
		{Name: "limit", Short: "n", Type: "int", Default: 20, Description: "Maximum posts to return (1-200)"},
		{Name: "cursor", Type: "string", Description: "Pagination cursor from previous response (nextCursor)"},
	}
}

func searchFlags() []cliFlagDef {
	return []cliFlagDef{
		{Name: "view", Type: "string", Default: "all", Enum: []string{"all", "posts", "articles", "favorites", "tasks", "untagged", "trash"}, Description: "Feed view to search"},
		{Name: "tag", Short: "t", Type: "string", Description: "Filter by tag name, #name, or ID"},
		{Name: "from", Type: "string", Description: "Start time bound (inclusive)"},
		{Name: "to", Type: "string", Description: "End time bound (exclusive)"},
		{Name: "on", Type: "string", Description: "Single day (YYYY-MM-DD, today, yesterday) or month (YYYY-MM)"},
		{Name: "limit", Short: "n", Type: "int", Default: 20, Description: "Maximum posts to return (1-200)"},
		{Name: "cursor", Type: "string", Description: "Pagination cursor from previous response (nextCursor)"},
	}
}

func trashListFlags() []cliFlagDef {
	return []cliFlagDef{
		{Name: "search", Short: "q", Type: "string", Description: "Search in deleted post body and attachment names"},
		{Name: "from", Type: "string", Description: "Start time bound (inclusive)"},
		{Name: "to", Type: "string", Description: "End time bound (exclusive)"},
		{Name: "on", Type: "string", Description: "Single day (YYYY-MM-DD, today, yesterday) or month (YYYY-MM)"},
		{Name: "limit", Short: "n", Type: "int", Default: 20, Description: "Maximum posts to return (1-200)"},
		{Name: "cursor", Type: "string", Description: "Pagination cursor from previous response (nextCursor)"},
	}
}

func daysFlags() []cliFlagDef {
	return []cliFlagDef{
		{Name: "view", Type: "string", Default: "all", Enum: []string{"all", "posts", "articles", "favorites", "tasks", "untagged", "trash"}, Description: "Feed view to count"},
		{Name: "tag", Short: "t", Type: "string", Description: "Filter by tag name, #name, or ID"},
		{Name: "from", Type: "string", Description: "Start time bound (inclusive)"},
		{Name: "to", Type: "string", Description: "End time bound (exclusive)"},
	}
}

// ---- Parsing Helpers ----

var (
	cliTaskRe  = regexp.MustCompile(`^\s*(?:[-*•]|\d+[.)])\s+\[([ xX])\](?:\s+(.*))?$`)
	relDurRe   = regexp.MustCompile(`^(\d+)([hdw])$`)
	dateOnlyRe = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
	monthRe    = regexp.MustCompile(`^\d{4}-\d{2}$`)
)

func parseTasks(body string) []cliTask {
	lines := strings.Split(body, "\n")
	var out []cliTask
	inCode := false
	for i, line := range lines {
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			inCode = !inCode
			continue
		}
		if inCode {
			continue
		}
		m := cliTaskRe.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		out = append(out, cliTask{
			Line: i,
			Done: m[1] != " ",
			Text: m[2],
		})
	}
	return out
}

func parsePostID(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if id, ok := postLinkID(s); ok {
		return id, nil
	}
	if validPostID(s) {
		return s, nil
	}
	return "", usageErr("invalid post id %q (expected post id like p_... or tori://post/<id>)", raw)
}

func parseCursor(raw string) (int64, string, bool, error) {
	s := strings.TrimSpace(raw)
	a, rest, ok := strings.Cut(s, ":")
	if !ok || a == "" || rest == "" {
		return 0, "", false, usageErr("invalid cursor %q (expected <ms>:<id>)", raw)
	}
	b, flag, hasFlag := strings.Cut(rest, ":")
	pinned := false
	if hasFlag {
		if flag != "1" || b == "" {
			return 0, "", false, usageErr("invalid cursor %q (expected <ms>:<id>)", raw)
		}
		pinned = true
	}
	ms, err1 := strconv.ParseInt(a, 10, 64)
	if err1 != nil || ms <= 0 || !validPostID(b) {
		return 0, "", false, usageErr("invalid cursor %q (expected <ms>:<id>)", raw)
	}
	return ms, b, pinned, nil
}

func formatCursor(ms int64, id string, pinned bool) string {
	cursor := strconv.FormatInt(ms, 10) + ":" + id
	if pinned {
		cursor += ":1"
	}
	return cursor
}

func parseTimeBound(raw string, endOfDay bool, now time.Time) (int64, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, usageErr("empty time value")
	}
	loc := now.Location()
	todayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)

	switch strings.ToLower(s) {
	case "today":
		if endOfDay {
			return todayStart.AddDate(0, 0, 1).UnixMilli(), nil
		}
		return todayStart.UnixMilli(), nil
	case "yesterday":
		if endOfDay {
			return todayStart.UnixMilli(), nil
		}
		return todayStart.AddDate(0, 0, -1).UnixMilli(), nil
	}

	if m := relDurRe.FindStringSubmatch(strings.ToLower(s)); m != nil {
		n, err := strconv.Atoi(m[1])
		if err != nil || n <= 0 {
			return 0, usageErr("invalid relative duration %q", raw)
		}
		switch m[2] {
		case "h":
			return now.Add(-time.Duration(n) * time.Hour).UnixMilli(), nil
		case "d":
			return now.AddDate(0, 0, -n).UnixMilli(), nil
		case "w":
			return now.AddDate(0, 0, -7*n).UnixMilli(), nil
		}
	}

	if dateOnlyRe.MatchString(s) {
		t, err := time.ParseInLocation("2006-01-02", s, loc)
		if err != nil {
			return 0, usageErr("invalid date %q: %v", raw, err)
		}
		if endOfDay {
			t = t.AddDate(0, 0, 1)
		}
		return t.UnixMilli(), nil
	}

	if monthRe.MatchString(s) {
		t, err := time.ParseInLocation("2006-01", s, loc)
		if err != nil {
			return 0, usageErr("invalid month %q: %v", raw, err)
		}
		if endOfDay {
			t = t.AddDate(0, 1, 0)
		}
		return t.UnixMilli(), nil
	}

	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t.UnixMilli(), nil
	}
	for _, layout := range []string{"2006-01-02T15:04:05", "2006-01-02T15:04", "2006-01-02 15:04:05", "2006-01-02 15:04"} {
		if t, err := time.ParseInLocation(layout, s, loc); err == nil {
			return t.UnixMilli(), nil
		}
	}

	if ms, err := strconv.ParseInt(s, 10, 64); err == nil && ms >= 100_000_000_000 {
		return ms, nil
	}

	return 0, usageErr("invalid time %q (use YYYY-MM-DD, YYYY-MM, RFC3339, today, yesterday, 7d, 24h, or Unix ms)", raw)
}

func parseTimeWindow(p *parsedArgs, now time.Time) (fromMs, toMs int64, err error) {
	if p.has("on") {
		if p.has("from") || p.has("to") {
			return 0, 0, usageErr("--on cannot be combined with --from or --to")
		}
		on := p.str("on")
		fromMs, err = parseTimeBound(on, false, now)
		if err != nil {
			return 0, 0, err
		}
		toMs, err = parseTimeBound(on, true, now)
		if err != nil {
			return 0, 0, err
		}
		return fromMs, toMs, nil
	}
	if p.has("from") {
		fromMs, err = parseTimeBound(p.str("from"), false, now)
		if err != nil {
			return 0, 0, err
		}
	}
	if p.has("to") {
		toMs, err = parseTimeBound(p.str("to"), true, now)
		if err != nil {
			return 0, 0, err
		}
	}
	return fromMs, toMs, nil
}

func resolveTag(store *Store, tags *[]Tag, selector string, createMissing bool) (Tag, []string, error) {
	sel := strings.TrimSpace(selector)
	if sel == "" {
		return Tag{}, nil, usageErr("empty tag selector")
	}
	for _, t := range *tags {
		if t.ID == sel {
			return t, nil, nil
		}
	}
	norm := canonTagName(sel)
	for _, t := range *tags {
		if equalTagName(t.Name, norm) {
			return t, nil, nil
		}
	}
	if stripped, ok := strings.CutPrefix(norm, "#"); ok {
		stripped = canonTagName(stripped)
		if stripped != "" {
			for _, t := range *tags {
				if equalTagName(t.Name, stripped) {
					return t, nil, nil
				}
			}
			norm = stripped
		}
	}
	if !createMissing {
		return Tag{}, nil, notFoundErr("tag %q not found (run 'tori tag list' or pass --create-tags)", selector)
	}
	created, createdIDs, err := (&Tags{store}).create(TagInput{Name: norm})
	if err != nil {
		return Tag{}, nil, usageErr("%v", err)
	}
	// Creating a nested tag may have made its parents too.
	if all, err := (&Tags{store}).List(); err == nil {
		*tags = all
	} else {
		*tags = append(*tags, created)
	}
	return created, createdIDs, nil
}

func rollbackTags(store *Store, ids []string) {
	if len(ids) == 0 {
		return
	}
	defer store.read()()
	for _, id := range ids {
		_, _ = store.db.Exec(`DELETE FROM tags WHERE id = ?`, id)
	}
}

func readTextSource(stdin io.Reader, pos []string, textFlag string, hasTextFlag bool, fileFlag string, hasFileFlag bool, stdinFlag bool, label string) (string, bool, error) {
	posSet := len(pos) > 0
	posStdin := len(pos) == 1 && pos[0] == "-"
	if posStdin {
		posSet = false
		if stdinFlag {
			return "", false, usageErr("cannot pass both '-' and --stdin")
		}
		stdinFlag = true
	}

	sources := 0
	if posSet {
		sources++
	}
	if hasTextFlag {
		sources++
	}
	if hasFileFlag {
		sources++
	}
	if stdinFlag {
		sources++
	}
	if sources == 0 {
		return "", false, nil
	}
	if sources > 1 {
		return "", false, usageErr("specify at most one %s source (positional, --%s, --%s, or --stdin)", label, label, label+"-file")
	}

	switch {
	case posSet:
		return strings.Join(pos, " "), true, nil
	case hasTextFlag:
		return textFlag, true, nil
	case hasFileFlag:
		data, err := readCappedFile(fileFlag)
		if err != nil {
			return "", false, err
		}
		return string(data), true, nil
	default:
		data, err := readCappedReader(stdin, maxUpload+1)
		if err != nil {
			return "", false, err
		}
		if len(data) > maxUpload {
			return "", false, usageErr("input exceeds %d MB limit", maxUpload>>20)
		}
		return string(data), true, nil
	}
}

func readCappedFile(rawPath string) ([]byte, error) {
	p, err := expandTilde(rawPath)
	if err != nil {
		return nil, err
	}
	fi, err := os.Stat(p)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, notFoundErr("file not found: %s", rawPath)
		}
		return nil, err
	}
	if fi.IsDir() {
		return nil, usageErr("%s is a directory, expected a file", rawPath)
	}
	if fi.Size() > maxUpload {
		return nil, usageErr("file %s exceeds %d MB limit", rawPath, maxUpload>>20)
	}
	return os.ReadFile(p)
}

func readCappedReader(r io.Reader, limit int64) ([]byte, error) {
	if r == nil {
		return nil, nil
	}
	return io.ReadAll(io.LimitReader(r, limit))
}

// ---- Data Helpers ----

type postMeta struct {
	updatedAt int64
	deletedAt sql.NullInt64
}

func fetchPostByID(store *Store, id string) (Post, bool, bool, error) {
	defer store.read()()
	posts, err := scanPosts(store.db.Query(`SELECT `+postCols+` FROM posts p WHERE p.id = ? AND p.purged_at IS NULL`, id))
	if err != nil {
		return Post{}, false, false, err
	}
	if len(posts) == 0 {
		return Post{}, false, false, nil
	}
	var deletedAt sql.NullInt64
	if err := store.db.QueryRow(`SELECT deleted_at FROM posts WHERE id = ? AND purged_at IS NULL`, id).Scan(&deletedAt); err != nil {
		return Post{}, false, false, err
	}
	if err := store.fill(posts); err != nil {
		return Post{}, false, false, err
	}
	return posts[0], true, deletedAt.Valid, nil
}

func enrichPosts(store *Store, posts []Post) ([]cliPost, error) {
	defer store.read()()
	tags, err := store.tags()
	if err != nil {
		return nil, err
	}
	tagMap := make(map[string]cliTagRef, len(tags))
	for _, t := range tags {
		tagMap[t.ID] = cliTagRef{ID: t.ID, Name: t.Name, Icon: t.Icon, Color: t.Color}
	}

	var idArgs []any
	seen := map[string]bool{}
	addID := func(id string) {
		if id != "" && id != deletedRef && !seen[id] {
			seen[id] = true
			idArgs = append(idArgs, id)
		}
	}
	for _, p := range posts {
		addID(p.ID)
		if p.Ref != nil {
			addID(p.Ref.ID)
		}
	}

	metas := map[string]postMeta{}
	for i := 0; i < len(idArgs); i += 500 {
		chunk := idArgs[i:min(i+500, len(idArgs))]
		rows, err := store.db.Query(`SELECT id, updated_at, deleted_at FROM posts WHERE id IN (`+placeholders(len(chunk))+`)`, chunk...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id string
			var m postMeta
			if err := rows.Scan(&id, &m.updatedAt, &m.deletedAt); err != nil {
				rows.Close()
				return nil, err
			}
			metas[id] = m
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return nil, err
		}
		rows.Close()
	}

	filesDir := store.files
	out := make([]cliPost, len(posts))
	for i, p := range posts {
		out[i] = toCLIPost(p, metas, tagMap, filesDir)
	}
	return out, nil
}

func toCLIPost(p Post, metas map[string]postMeta, tagMap map[string]cliTagRef, filesDir string) cliPost {
	cp := cliPost{
		ID:          p.ID,
		URL:         "tori://post/" + p.ID,
		Title:       p.Title,
		Body:        p.Body,
		CreatedAt:   time.UnixMilli(p.CreatedAt).Local().Format(time.RFC3339),
		CreatedAtMs: p.CreatedAt,
		Favorite:    p.Favorite,
		Pinned:      p.Pinned,
		Tags:        make([]cliTagRef, 0, len(p.Tags)),
		Attachments: make([]cliAttachment, 0, len(p.Attachments)),
		Tasks:       parseTasks(p.Body),
		ReplyTo:     p.ReplyTo,
		Author:      p.Author,
		Replies:     p.Replies,
		LinksTo:     postLinks(p.Body),
	}
	if m, ok := metas[p.ID]; ok {
		if m.updatedAt > 0 {
			cp.UpdatedAt = time.UnixMilli(m.updatedAt).Local().Format(time.RFC3339)
		}
		if m.deletedAt.Valid {
			cp.Deleted = true
			cp.DeletedAt = time.UnixMilli(m.deletedAt.Int64).Local().Format(time.RFC3339)
		}
	}
	for _, tid := range p.Tags {
		if ref, ok := tagMap[tid]; ok {
			cp.Tags = append(cp.Tags, ref)
		} else {
			cp.Tags = append(cp.Tags, cliTagRef{ID: tid})
		}
	}
	for _, a := range p.Attachments {
		cp.Attachments = append(cp.Attachments, toCLIAttachment(a, filesDir, "", 0))
	}
	if p.Ref != nil {
		ref := toCLIPost(*p.Ref, metas, tagMap, filesDir)
		cp.Ref = &ref
	}
	return cp
}

func toCLIAttachment(a Attachment, filesDir string, postID string, createdAtMs int64) cliAttachment {
	ca := cliAttachment{
		ID:     a.ID,
		Kind:   a.Kind,
		Name:   a.Name,
		Mime:   a.Mime,
		Size:   a.Size,
		URL:    a.URL,
		Text:   a.Text,
		Width:  a.Width,
		Height: a.Height,
		PostID: postID,
	}
	if a.URL != "" {
		ca.Path = filepath.Join(filesDir, filepath.Base(a.URL))
	}
	if createdAtMs > 0 {
		ca.CreatedAt = time.UnixMilli(createdAtMs).Local().Format(time.RFC3339)
	}
	return ca
}

func validateExistingAttachmentID(store *Store, id string) error {
	defer store.read()()
	var postID sql.NullString
	err := store.db.QueryRow(`SELECT post_id FROM attachments WHERE id = ? AND deleted_at IS NULL`, id).Scan(&postID)
	if errors.Is(err, sql.ErrNoRows) {
		return notFoundErr("attachment %q not found", id)
	}
	if err != nil {
		return err
	}
	if postID.Valid {
		return conflictErr("attachment %q is already attached to post %s", id, postID.String)
	}
	return nil
}

type preparedFileAttach struct {
	name string
	data []byte
}

type preparedAttachments struct {
	files []preparedFileAttach
	texts []string
}

func prepareAttachments(filePaths, texts, textFilePaths []string) (preparedAttachments, error) {
	var prep preparedAttachments
	for _, raw := range filePaths {
		data, err := readCappedFile(raw)
		if err != nil {
			return prep, err
		}
		prep.files = append(prep.files, preparedFileAttach{name: filepath.Base(raw), data: data})
	}
	prep.texts = append(prep.texts, texts...)
	for _, raw := range textFilePaths {
		data, err := readCappedFile(raw)
		if err != nil {
			return prep, err
		}
		prep.texts = append(prep.texts, string(data))
	}
	return prep, nil
}

type uploadedBatch struct {
	files *Files
	ids   []string
}

func (u *uploadedBatch) commit(prep preparedAttachments) ([]string, error) {
	out := make([]string, 0, len(prep.files)+len(prep.texts))
	for _, it := range prep.files {
		a, err := u.files.Add(it.name, "", it.data)
		if err != nil {
			return nil, err
		}
		u.ids = append(u.ids, a.ID)
		out = append(out, a.ID)
	}
	for _, txt := range prep.texts {
		a, err := u.files.AddText(txt)
		if err != nil {
			return nil, err
		}
		u.ids = append(u.ids, a.ID)
		out = append(out, a.ID)
	}
	return out, nil
}

func (u *uploadedBatch) rollback() {
	for _, id := range u.ids {
		_ = u.files.Discard(id)
	}
}

func checkActiveTargetPost(store *Store, id string) error {
	_, exists, deleted, err := fetchPostByID(store, id)
	if err != nil {
		return err
	}
	if !exists {
		return notFoundErr("target post %s not found", id)
	}
	if deleted {
		return notFoundErr("target post %s was deleted", id)
	}
	return nil
}

// ---- Command Handlers ----

func runInitCmd(ctx *cliCtx, p *parsedArgs) (any, error) {
	if len(p.pos) > 1 {
		return nil, usageErr("expected at most 1 argument: [dir]")
	}
	if len(p.pos) == 1 && ctx.opts.Library != "" {
		return nil, usageErr("specify either a positional directory or --library, not both")
	}

	var dir string
	if len(p.pos) == 1 {
		dir = p.pos[0]
	} else if ctx.opts.Library != "" {
		dir = ctx.opts.Library
	} else {
		cfgDir, err := os.UserConfigDir()
		if err != nil {
			return nil, err
		}
		appName := "Tori"
		if ctx.opts.Dev {
			appName = "Tori Dev"
		}
		appDir := filepath.Join(cfgDir, appName)
		c := loadConfig(filepath.Join(appDir, "settings.json"))
		if lib := c.get().Library; lib != "" {
			dir = lib
		} else {
			dir = appDir
		}
	}

	dir, err := expandTilde(dir)
	if err != nil {
		return nil, err
	}
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	} else {
		dir = filepath.Clean(dir)
	}

	existed := isLibrary(dir)
	s, err := OpenStore(dir)
	if err != nil {
		return nil, err
	}
	defer s.Close()
	return map[string]any{"library": dir, "created": !existed}, nil
}

func runInfoCmd(ctx *cliCtx, _ *parsedArgs) (any, error) {
	cfg := ctx.cfg
	if cfg == nil {
		cfg = loadConfig("")
	}
	st := &Settings{s: ctx.store, cfg: cfg, appDir: ctx.appDir}
	settingsInfo, err := st.Get()
	if err != nil {
		return nil, err
	}
	counts, err := (&Posts{ctx.store}).Counts()
	if err != nil {
		return nil, err
	}
	tags, err := (&Tags{ctx.store}).List()
	if err != nil {
		return nil, err
	}
	return cliInfo{
		Version:     cliVersion(),
		Library:     settingsInfo.Library,
		LibraryPath: ctx.store.Dir(),
		IsDefault:   ctx.isDefault,
		Dev:         ctx.opts.Dev,
		Counts:      counts,
		Tags:        tags,
		Attachments: settingsInfo.Attachments,
		SizeBytes:   settingsInfo.Size,
		Look:        settingsInfo.Look,
	}, nil
}

func runPostListCmd(ctx *cliCtx, p *parsedArgs) (any, error) {
	return queryPostList(ctx, p, "")
}

func runTrashListCmd(ctx *cliCtx, p *parsedArgs) (any, error) {
	return queryPostList(ctx, p, "trash")
}

func runSearchCmd(ctx *cliCtx, p *parsedArgs) (any, error) {
	if len(p.pos) == 0 {
		return nil, usageErr("missing search query")
	}
	p.strings["search"] = strings.Join(p.pos, " ")
	p.seen["search"] = true
	return queryPostList(ctx, p, "")
}

func queryPostList(ctx *cliCtx, p *parsedArgs, forcedView string) (any, error) {
	view := forcedView
	if view == "" {
		view = "all"
		if p.has("view") {
			view = p.str("view")
		}
	}
	if p.has("tag") {
		if view != "all" {
			return nil, usageErr("--tag cannot be combined with --view %s", view)
		}
		allTags, err := (&Tags{ctx.store}).List()
		if err != nil {
			return nil, err
		}
		tag, _, err := resolveTag(ctx.store, &allTags, p.str("tag"), false)
		if err != nil {
			return nil, err
		}
		view = tag.ID
	}

	limit := 20
	if p.has("limit") {
		limit = p.int("limit")
		if limit < 1 || limit > 200 {
			return nil, usageErr("--limit must be between 1 and 200")
		}
	}

	fromMs, toMs, err := parseTimeWindow(p, time.Now())
	if err != nil {
		return nil, err
	}

	var beforeTime int64
	var beforeID string
	var beforePinned bool
	if p.has("cursor") {
		beforeTime, beforeID, beforePinned, err = parseCursor(p.str("cursor"))
		if err != nil {
			return nil, err
		}
	}

	page, err := (&Posts{ctx.store}).List(Query{
		View:         view,
		Search:       p.str("search"),
		From:         fromMs,
		To:           toMs,
		BeforeTime:   beforeTime,
		BeforeID:     beforeID,
		BeforePinned: beforePinned,
		Limit:        limit,
	})
	if err != nil {
		return nil, err
	}
	posts, err := enrichPosts(ctx.store, page.Posts)
	if err != nil {
		return nil, err
	}
	var nextCursor string
	if page.HasMore && len(posts) > 0 {
		last := posts[len(posts)-1]
		nextCursor = formatCursor(last.CreatedAtMs, last.ID, last.Pinned)
	}
	return cliFeedPage{
		Posts:      posts,
		HasMore:    page.HasMore,
		NextCursor: nextCursor,
	}, nil
}

func runPostGetCmd(ctx *cliCtx, p *parsedArgs) (any, error) {
	if len(p.pos) != 1 {
		return nil, usageErr("expected exactly 1 argument: <id>")
	}
	id, err := parsePostID(p.pos[0])
	if err != nil {
		return nil, err
	}
	post, exists, _, err := fetchPostByID(ctx.store, id)
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, notFoundErr("post %s not found", id)
	}
	enriched, err := enrichPosts(ctx.store, []Post{post})
	if err != nil {
		return nil, err
	}
	return enriched[0], nil
}

func runPostThreadCmd(ctx *cliCtx, p *parsedArgs) (any, error) {
	if len(p.pos) != 1 {
		return nil, usageErr("expected exactly 1 argument: <id>")
	}
	id, err := parsePostID(p.pos[0])
	if err != nil {
		return nil, err
	}
	_, exists, _, err := fetchPostByID(ctx.store, id)
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, notFoundErr("post %s not found", id)
	}

	limit := 200
	if p.has("limit") {
		limit = p.int("limit")
		if limit < 1 || limit > 200 {
			return nil, usageErr("--limit must be between 1 and 200")
		}
	}

	var beforeTime int64
	var beforeID string
	if p.has("cursor") {
		beforeTime, beforeID, _, err = parseCursor(p.str("cursor"))
		if err != nil {
			return nil, err
		}
	}

	page, err := (&Posts{ctx.store}).List(Query{
		View:       "thread:" + id,
		BeforeTime: beforeTime,
		BeforeID:   beforeID,
		Limit:      limit,
	})
	if err != nil {
		return nil, err
	}
	slices.Reverse(page.Posts)
	posts, err := enrichPosts(ctx.store, page.Posts)
	if err != nil {
		return nil, err
	}
	var nextCursor string
	if page.HasMore && len(posts) > 0 {
		oldest := posts[0]
		nextCursor = formatCursor(oldest.CreatedAtMs, oldest.ID, false)
	}
	return cliThread{
		Root:       page.Root,
		Posts:      posts,
		HasMore:    page.HasMore,
		NextCursor: nextCursor,
	}, nil
}

func runPostCreateCmd(ctx *cliCtx, p *parsedArgs) (any, error) {
	body, _, err := readTextSource(
		ctx.stdin, p.pos,
		p.str("body"), p.has("body"),
		p.str("body-file"), p.has("body-file"),
		p.bool("stdin"),
		"body",
	)
	if err != nil {
		return nil, err
	}

	var replyTo string
	if p.has("reply-to") {
		replyTo, err = parsePostID(p.str("reply-to"))
		if err != nil {
			return nil, err
		}
	}

	attachFiles := p.list("attach")
	attachTexts := p.list("attach-text")
	attachTextFiles := p.list("attach-text-file")
	attachIDs := p.list("attach-id")

	title := cleanTitle(p.str("title"))
	if p.has("title") && title == "" {
		return nil, usageErr("an article needs a title")
	}
	if err := checkPost(title, strings.TrimSpace(body), len(attachFiles)+len(attachTexts)+len(attachTextFiles)+len(attachIDs)); err != nil {
		return nil, usageErr("%s", err.Error())
	}
	if title != "" && replyTo != "" {
		return nil, usageErr("an article can't be a reply")
	}

	if replyTo != "" {
		if err := checkActiveTargetPost(ctx.store, replyTo); err != nil {
			return nil, err
		}
	}

	for _, aid := range attachIDs {
		if err := validateExistingAttachmentID(ctx.store, aid); err != nil {
			return nil, err
		}
	}

	prep, err := prepareAttachments(attachFiles, attachTexts, attachTextFiles)
	if err != nil {
		return nil, err
	}
	// An article's text may place pictures and videos from disk.
	var media *localMedia
	if title != "" {
		if media, err = collectLocalMedia(body, mediaBase(p.str("body-file"))); err != nil {
			return nil, err
		}
	}

	allTags, err := (&Tags{ctx.store}).List()
	if err != nil {
		return nil, err
	}
	createTags := p.bool("create-tags")
	tagIDs := make([]string, 0, len(p.list("tag")))
	var createdTagIDs []string
	seenTag := map[string]bool{}
	for _, sel := range p.list("tag") {
		t, newIDs, err := resolveTag(ctx.store, &allTags, sel, createTags)
		if err != nil {
			rollbackTags(ctx.store, createdTagIDs)
			return nil, err
		}
		createdTagIDs = append(createdTagIDs, newIDs...)
		if !seenTag[t.ID] {
			seenTag[t.ID] = true
			tagIDs = append(tagIDs, t.ID)
		}
	}

	batch := &uploadedBatch{files: &Files{ctx.store}}
	uploadedIDs, err := batch.commit(prep)
	if err != nil {
		batch.rollback()
		rollbackTags(ctx.store, createdTagIDs)
		return nil, err
	}
	var mediaIDs []string
	if media != nil {
		if body, mediaIDs, err = media.upload(body, batch); err != nil {
			batch.rollback()
			rollbackTags(ctx.store, createdTagIDs)
			return nil, err
		}
	}

	var allAttIDs []string
	seenAtt := map[string]bool{}
	for _, group := range [][]string{mediaIDs, attachIDs, uploadedIDs} {
		for _, aid := range group {
			if !seenAtt[aid] {
				seenAtt[aid] = true
				allAttIDs = append(allAttIDs, aid)
			}
		}
	}

	created, err := (&Posts{ctx.store}).Create(NewPost{
		Title:       title,
		Body:        body,
		Tags:        tagIDs,
		Attachments: allAttIDs,
		ReplyTo:     replyTo,
	})
	if err != nil {
		batch.rollback()
		rollbackTags(ctx.store, createdTagIDs)
		return nil, err
	}
	enriched, err := enrichPosts(ctx.store, []Post{created})
	if err != nil {
		return nil, err
	}
	return enriched[0], nil
}

func runPostUpdateCmd(ctx *cliCtx, p *parsedArgs) (any, error) {
	if len(p.pos) != 1 {
		return nil, usageErr("expected exactly 1 argument: <id>")
	}
	id, err := parsePostID(p.pos[0])
	if err != nil {
		return nil, err
	}

	mutatingFlags := []string{
		"title", "body", "body-file", "stdin", "clear-body",
		"tag", "clear-tags", "add-tag", "remove-tag",
		"add-attach", "add-attach-text", "add-attach-text-file", "add-attach-id",
		"remove-attach", "clear-attachments",
	}
	hasMutation := false
	for _, f := range mutatingFlags {
		if p.has(f) {
			hasMutation = true
			break
		}
	}
	if !hasMutation {
		return nil, usageErr("no changes specified (provide --body, --tag, --add-tag, --add-attach, etc.)")
	}

	if p.bool("clear-body") && (p.has("body") || p.has("body-file") || p.bool("stdin")) {
		return nil, usageErr("--clear-body cannot be combined with --body, --body-file, or --stdin")
	}
	if p.has("tag") && (p.has("add-tag") || p.has("remove-tag") || p.bool("clear-tags")) {
		return nil, usageErr("--tag cannot be combined with --add-tag, --remove-tag, or --clear-tags")
	}
	if p.bool("clear-tags") && (p.has("add-tag") || p.has("remove-tag")) {
		return nil, usageErr("--clear-tags cannot be combined with --add-tag or --remove-tag")
	}
	if p.bool("clear-attachments") && p.has("remove-attach") {
		return nil, usageErr("--clear-attachments cannot be combined with --remove-attach")
	}

	existing, exists, deleted, err := fetchPostByID(ctx.store, id)
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, notFoundErr("post %s not found", id)
	}
	if deleted {
		return nil, usageErr("post %s is in the trash; restore it before updating", id)
	}

	nextTitle := existing.Title
	if p.has("title") {
		if existing.Title == "" {
			return nil, usageErr("post %s is not an article; only articles have titles", id)
		}
		if nextTitle = cleanTitle(p.str("title")); nextTitle == "" {
			return nil, usageErr("an article needs a title")
		}
	}

	nextBody := existing.Body
	bodySet := false
	if p.bool("clear-body") {
		nextBody = ""
	} else if bodyVal, ok, err := readTextSource(
		ctx.stdin, nil,
		p.str("body"), p.has("body"),
		p.str("body-file"), p.has("body-file"),
		p.bool("stdin"),
		"body",
	); err != nil {
		return nil, err
	} else if ok {
		nextBody = bodyVal
		bodySet = true
	}
	// A new text for an article may place pictures and videos from disk.
	var media *localMedia
	if bodySet && nextTitle != "" {
		if media, err = collectLocalMedia(nextBody, mediaBase(p.str("body-file"))); err != nil {
			return nil, err
		}
	}

	var keptAttIDs []string
	if !p.bool("clear-attachments") {
		existingAttSet := map[string]bool{}
		for _, a := range existing.Attachments {
			existingAttSet[a.ID] = true
		}
		removeAttSet := map[string]bool{}
		for _, aid := range p.list("remove-attach") {
			if !existingAttSet[aid] {
				return nil, notFoundErr("attachment %q is not on post %s", aid, id)
			}
			removeAttSet[aid] = true
		}
		for _, a := range existing.Attachments {
			if !removeAttSet[a.ID] {
				keptAttIDs = append(keptAttIDs, a.ID)
			}
		}
	}

	addExistingIDs := p.list("add-attach-id")
	for _, aid := range addExistingIDs {
		if err := validateExistingAttachmentID(ctx.store, aid); err != nil {
			return nil, err
		}
	}

	prep, err := prepareAttachments(p.list("add-attach"), p.list("add-attach-text"), p.list("add-attach-text-file"))
	if err != nil {
		return nil, err
	}

	allTags, err := (&Tags{ctx.store}).List()
	if err != nil {
		return nil, err
	}
	createTags := p.bool("create-tags")

	var nextTags []string
	var createdTagIDs []string
	switch {
	case p.bool("clear-tags"):
		nextTags = []string{}
	case p.has("tag"):
		seen := map[string]bool{}
		for _, sel := range p.list("tag") {
			t, newIDs, err := resolveTag(ctx.store, &allTags, sel, createTags)
			if err != nil {
				rollbackTags(ctx.store, createdTagIDs)
				return nil, err
			}
			createdTagIDs = append(createdTagIDs, newIDs...)
			if !seen[t.ID] {
				seen[t.ID] = true
				nextTags = append(nextTags, t.ID)
			}
		}
	default:
		removeSet := map[string]bool{}
		for _, sel := range p.list("remove-tag") {
			t, _, err := resolveTag(ctx.store, &allTags, sel, false)
			if err != nil {
				return nil, err
			}
			removeSet[t.ID] = true
		}
		seen := map[string]bool{}
		for _, tid := range existing.Tags {
			if !removeSet[tid] && !seen[tid] {
				seen[tid] = true
				nextTags = append(nextTags, tid)
			}
		}
		for _, sel := range p.list("add-tag") {
			t, newIDs, err := resolveTag(ctx.store, &allTags, sel, createTags)
			if err != nil {
				rollbackTags(ctx.store, createdTagIDs)
				return nil, err
			}
			createdTagIDs = append(createdTagIDs, newIDs...)
			if !seen[t.ID] {
				seen[t.ID] = true
				nextTags = append(nextTags, t.ID)
			}
		}
	}

	batch := &uploadedBatch{files: &Files{ctx.store}}
	uploadedIDs, err := batch.commit(prep)
	if err != nil {
		batch.rollback()
		rollbackTags(ctx.store, createdTagIDs)
		return nil, err
	}
	var mediaIDs []string
	if media != nil {
		if nextBody, mediaIDs, err = media.upload(nextBody, batch); err != nil {
			batch.rollback()
			rollbackTags(ctx.store, createdTagIDs)
			return nil, err
		}
	}

	var nextAttIDs []string
	seenAtt := map[string]bool{}
	for _, group := range [][]string{keptAttIDs, addExistingIDs, mediaIDs, uploadedIDs} {
		for _, aid := range group {
			if !seenAtt[aid] {
				seenAtt[aid] = true
				nextAttIDs = append(nextAttIDs, aid)
			}
		}
	}

	updated, err := (&Posts{ctx.store}).Update(id, NewPost{
		Title:       nextTitle,
		Body:        nextBody,
		Tags:        nextTags,
		Attachments: nextAttIDs,
	})
	if err != nil {
		batch.rollback()
		rollbackTags(ctx.store, createdTagIDs)
		if strings.Contains(err.Error(), "needs some text") || strings.Contains(err.Error(), "characters at most") || strings.Contains(err.Error(), "needs a title") {
			return nil, usageErr("%v", err)
		}
		return nil, err
	}
	enriched, err := enrichPosts(ctx.store, []Post{updated})
	if err != nil {
		return nil, err
	}
	return enriched[0], nil
}

func runPostTaskCmd(ctx *cliCtx, p *parsedArgs) (any, error) {
	if len(p.pos) != 1 {
		return nil, usageErr("expected exactly 1 argument: <post-id>")
	}
	id, err := parsePostID(p.pos[0])
	if err != nil {
		return nil, err
	}
	line := p.int("line")

	modes := 0
	if p.bool("done") {
		modes++
	}
	if p.bool("undone") {
		modes++
	}
	if p.bool("toggle") {
		modes++
	}
	if modes != 1 {
		return nil, usageErr("specify exactly one of --done, --undone, or --toggle")
	}

	existing, exists, deleted, err := fetchPostByID(ctx.store, id)
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, notFoundErr("post %s not found", id)
	}
	if deleted {
		return nil, usageErr("post %s is in the trash; restore it before updating tasks", id)
	}

	tasks := parseTasks(existing.Body)
	idx := slices.IndexFunc(tasks, func(t cliTask) bool { return t.Line == line })
	if idx < 0 {
		return nil, usageErr("line %d of post %s is not a checklist task", line, id)
	}

	var targetDone bool
	if p.bool("toggle") {
		targetDone = !tasks[idx].Done
	} else {
		targetDone = p.bool("done")
	}

	updated, err := (&Posts{ctx.store}).SetTask(id, line, targetDone)
	if err != nil {
		if strings.Contains(err.Error(), "this post changed") {
			return nil, usageErr("line %d of post %s is not a checklist task", line, id)
		}
		return nil, err
	}
	enriched, err := enrichPosts(ctx.store, []Post{updated})
	if err != nil {
		return nil, err
	}
	return enriched[0], nil
}

func runSetFavoriteCmd(ctx *cliCtx, p *parsedArgs, favorite bool) (any, error) {
	if len(p.pos) != 1 {
		return nil, usageErr("expected exactly 1 argument: <id>")
	}
	id, err := parsePostID(p.pos[0])
	if err != nil {
		return nil, err
	}
	if err := (&Posts{ctx.store}).SetFavorite(id, favorite); err != nil {
		if errors.Is(err, errNotFound) {
			return nil, notFoundErr("active post %s not found", id)
		}
		return nil, err
	}
	return map[string]any{"id": id, "favorite": favorite}, nil
}

func runSetPinnedCmd(ctx *cliCtx, p *parsedArgs, pinned bool) (any, error) {
	if len(p.pos) != 1 {
		return nil, usageErr("expected exactly 1 argument: <id>")
	}
	id, err := parsePostID(p.pos[0])
	if err != nil {
		return nil, err
	}
	if err := (&Posts{ctx.store}).SetPinned(id, pinned); err != nil {
		if errors.Is(err, errNotFound) {
			return nil, notFoundErr("active post %s not found", id)
		}
		if strings.Contains(err.Error(), "only posts and articles") {
			return nil, usageErr("%v", err)
		}
		return nil, err
	}
	return map[string]any{"id": id, "pinned": pinned}, nil
}

func runPostDeleteCmd(ctx *cliCtx, p *parsedArgs) (any, error) {
	if len(p.pos) != 1 {
		return nil, usageErr("expected exactly 1 argument: <id>")
	}
	id, err := parsePostID(p.pos[0])
	if err != nil {
		return nil, err
	}
	_, exists, deleted, err := fetchPostByID(ctx.store, id)
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, notFoundErr("post %s not found", id)
	}
	if deleted {
		return map[string]any{"id": id, "deleted": true, "alreadyDeleted": true}, nil
	}
	if err := (&Posts{ctx.store}).Delete(id); err != nil {
		return nil, err
	}
	return map[string]any{"id": id, "deleted": true, "trashed": true}, nil
}

func runPostRestoreCmd(ctx *cliCtx, p *parsedArgs) (any, error) {
	if len(p.pos) != 1 {
		return nil, usageErr("expected exactly 1 argument: <id>")
	}
	id, err := parsePostID(p.pos[0])
	if err != nil {
		return nil, err
	}
	_, exists, deleted, err := fetchPostByID(ctx.store, id)
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, notFoundErr("post %s not found", id)
	}
	if !deleted {
		return nil, usageErr("post %s is not in the trash", id)
	}
	if err := (&Posts{ctx.store}).Restore(id); err != nil {
		return nil, err
	}
	restored, _, _, err := fetchPostByID(ctx.store, id)
	if err != nil {
		return nil, err
	}
	enriched, err := enrichPosts(ctx.store, []Post{restored})
	if err != nil {
		return nil, err
	}
	return enriched[0], nil
}

func runPostPurgeCmd(ctx *cliCtx, p *parsedArgs) (any, error) {
	if len(p.pos) != 1 {
		return nil, usageErr("expected exactly 1 argument: <id>")
	}
	if !p.bool("yes") {
		return nil, confirmErr("permanently deleting a post requires --yes")
	}
	id, err := parsePostID(p.pos[0])
	if err != nil {
		return nil, err
	}
	_, exists, deleted, err := fetchPostByID(ctx.store, id)
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, notFoundErr("post %s not found", id)
	}
	if !deleted {
		return nil, usageErr("post %s must be in the trash before purging (run 'tori post delete %s' first)", id, id)
	}
	if err := (&Posts{ctx.store}).purge(id); err != nil {
		return nil, err
	}
	return map[string]any{"id": id, "purged": true}, nil
}

func runTrashEmptyCmd(ctx *cliCtx, p *parsedArgs) (any, error) {
	if !p.bool("yes") {
		return nil, confirmErr("emptying the trash permanently deletes all trashed posts; pass --yes to confirm")
	}
	posts := &Posts{ctx.store}
	counts, err := posts.Counts()
	if err != nil {
		return nil, err
	}
	if counts.Trash == 0 {
		return map[string]any{"purgedCount": 0}, nil
	}
	if err := posts.emptyTrash(); err != nil {
		return nil, err
	}
	return map[string]any{"purgedCount": counts.Trash}, nil
}

func runTaskListCmd(ctx *cliCtx, p *parsedArgs) (any, error) {
	status := "open"
	if p.has("status") {
		status = p.str("status")
	}
	limit := 50
	if p.has("limit") {
		limit = p.int("limit")
		if limit < 1 || limit > 500 {
			return nil, usageErr("--limit must be between 1 and 500")
		}
	}
	fromMs, toMs, err := parseTimeWindow(p, time.Now())
	if err != nil {
		return nil, err
	}

	allTags, err := (&Tags{ctx.store}).List()
	if err != nil {
		return nil, err
	}
	tagMap := make(map[string]cliTagRef, len(allTags))
	for _, t := range allTags {
		tagMap[t.ID] = cliTagRef{ID: t.ID, Name: t.Name, Icon: t.Icon, Color: t.Color}
	}

	where := []string{
		"p.deleted_at IS NULL",
		"p.purged_at IS NULL",
		"(p.body LIKE '%[ ]%' OR p.body LIKE '%[x]%' OR p.body LIKE '%[X]%')",
	}
	var args []any
	if p.has("tag") {
		tag, _, err := resolveTag(ctx.store, &allTags, p.str("tag"), false)
		if err != nil {
			return nil, err
		}
		// The tag's tasks, and those of the tags nested under it.
		where = append(where, "EXISTS (SELECT 1 FROM post_tags pt WHERE pt.post_id = p.id AND pt.deleted_at IS NULL AND pt.tag_id IN ("+tagSubtree+"))")
		args = append(args, tag.ID, tag.ID)
	}
	if s := strings.TrimSpace(p.str("search")); s != "" {
		esc := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
		where = append(where, `(p.body LIKE ? ESCAPE '\' OR EXISTS (SELECT 1 FROM attachments a WHERE a.post_id = p.id AND a.deleted_at IS NULL AND a.name LIKE ? ESCAPE '\'))`)
		args = append(args, "%"+esc+"%", "%"+esc+"%")
	}
	if fromMs > 0 {
		where = append(where, "p.created_at >= ?")
		args = append(args, fromMs)
	}
	if toMs > 0 {
		where = append(where, "p.created_at < ?")
		args = append(args, toMs)
	}

	type rawPost struct {
		id        string
		body      string
		createdAt int64
	}

	var matched []rawPost
	func() {
		defer ctx.store.read()()
		var rows *sql.Rows
		rows, err = ctx.store.db.Query(
			`SELECT p.id, p.body, p.created_at FROM posts p WHERE `+strings.Join(where, " AND ")+` ORDER BY p.created_at DESC, p.id DESC`,
			args...,
		)
		if err != nil {
			return
		}
		defer rows.Close()
		for rows.Next() {
			var r rawPost
			if err = rows.Scan(&r.id, &r.body, &r.createdAt); err != nil {
				return
			}
			matched = append(matched, r)
		}
		err = rows.Err()
	}()
	if err != nil {
		return nil, err
	}

	// Load tags for posts that actually hold matching tasks.
	postTags := map[string][]cliTagRef{}
	if len(matched) > 0 {
		if err := func() error {
			defer ctx.store.read()()
			for i := 0; i < len(matched); i += 500 {
				chunk := matched[i:min(i+500, len(matched))]
				ids := make([]any, len(chunk))
				for j, r := range chunk {
					ids[j] = r.id
				}
				rows, err := ctx.store.db.Query(
					`SELECT pt.post_id, pt.tag_id FROM post_tags pt JOIN tags t ON t.id = pt.tag_id
					 WHERE pt.deleted_at IS NULL AND t.deleted_at IS NULL AND pt.post_id IN (`+placeholders(len(ids))+`) ORDER BY t.position, t.created_at, t.id`,
					ids...,
				)
				if err != nil {
					return err
				}
				for rows.Next() {
					var pid, tid string
					if err := rows.Scan(&pid, &tid); err != nil {
						rows.Close()
						return err
					}
					if ref, ok := tagMap[tid]; ok {
						postTags[pid] = append(postTags[pid], ref)
					}
				}
				if err := rows.Err(); err != nil {
					rows.Close()
					return err
				}
				rows.Close()
			}
			return nil
		}(); err != nil {
			return nil, err
		}
	}

	items := []cliTaskItem{}
	hasMore := false
	for _, r := range matched {
		tasks := parseTasks(r.body)
		for _, t := range tasks {
			switch status {
			case "open":
				if t.Done {
					continue
				}
			case "done":
				if !t.Done {
					continue
				}
			}
			if len(items) >= limit {
				hasMore = true
				break
			}
			tags := postTags[r.id]
			if tags == nil {
				tags = []cliTagRef{}
			}
			items = append(items, cliTaskItem{
				PostID:    r.id,
				PostURL:   "tori://post/" + r.id,
				CreatedAt: time.UnixMilli(r.createdAt).Local().Format(time.RFC3339),
				Tags:      tags,
				Line:      t.Line,
				Done:      t.Done,
				Text:      t.Text,
			})
		}
		if hasMore {
			break
		}
	}

	return cliTaskList{Tasks: items, HasMore: hasMore}, nil
}

// ---- Tag Commands ----

func runTagCreateCmd(ctx *cliCtx, p *parsedArgs) (any, error) {
	if len(p.pos) != 1 {
		return nil, usageErr("expected exactly 1 argument: <name>")
	}
	name := p.pos[0]
	if p.has("color") && !colorRe.MatchString(p.str("color")) {
		return nil, usageErr("invalid color %q (expected #rrggbb)", p.str("color"))
	}

	cleanName := canonTagName(name)
	tagsSvc := &Tags{ctx.store}
	existingList, err := tagsSvc.List()
	if err != nil {
		return nil, err
	}
	for _, t := range existingList {
		if equalTagName(t.Name, cleanName) {
			if p.bool("if-not-exists") {
				return t, nil
			}
			return nil, conflictErr("there is already a tag named %q", t.Name)
		}
	}

	created, err := tagsSvc.Create(TagInput{
		Name:  name,
		Icon:  p.str("icon"),
		Color: p.str("color"),
	})
	if err != nil {
		if strings.Contains(err.Error(), "already a tag") {
			return nil, conflictErr("%v", err)
		}
		return nil, usageErr("%v", err)
	}
	return created, nil
}

func runTagUpdateCmd(ctx *cliCtx, p *parsedArgs) (any, error) {
	if len(p.pos) != 1 {
		return nil, usageErr("expected exactly 1 argument: <tag>")
	}
	if !p.has("name") && !p.has("icon") && !p.has("color") {
		return nil, usageErr("specify at least one of --name, --icon, or --color")
	}
	if p.has("color") && !colorRe.MatchString(p.str("color")) {
		return nil, usageErr("invalid color %q (expected #rrggbb)", p.str("color"))
	}

	tagsSvc := &Tags{ctx.store}
	allTags, err := tagsSvc.List()
	if err != nil {
		return nil, err
	}
	target, _, err := resolveTag(ctx.store, &allTags, p.pos[0], false)
	if err != nil {
		return nil, err
	}

	in := TagInput{
		Name:  target.Name,
		Icon:  target.Icon,
		Color: target.Color,
	}
	if p.has("name") {
		in.Name = p.str("name")
	}
	if p.has("icon") {
		in.Icon = p.str("icon")
	}
	if p.has("color") {
		in.Color = p.str("color")
	}

	if err := tagsSvc.Update(target.ID, in); err != nil {
		if strings.Contains(err.Error(), "already a tag") {
			return nil, conflictErr("%v", err)
		}
		if errors.Is(err, errNotFound) {
			return nil, notFoundErr("tag %q not found", p.pos[0])
		}
		return nil, usageErr("%v", err)
	}

	updatedList, err := tagsSvc.List()
	if err != nil {
		return nil, err
	}
	for _, t := range updatedList {
		if t.ID == target.ID {
			return t, nil
		}
	}
	return nil, notFoundErr("tag %q not found", target.ID)
}

func runTagDeleteCmd(ctx *cliCtx, p *parsedArgs) (any, error) {
	if len(p.pos) != 1 {
		return nil, usageErr("expected exactly 1 argument: <tag>")
	}
	tagsSvc := &Tags{ctx.store}
	allTags, err := tagsSvc.List()
	if err != nil {
		return nil, err
	}
	target, _, err := resolveTag(ctx.store, &allTags, p.pos[0], false)
	if err != nil {
		return nil, err
	}
	nested := 0
	for _, t := range allTags {
		if isNestedTagName(t.Name, target.Name) {
			nested++
		}
	}
	if !p.bool("yes") {
		if nested > 0 {
			return nil, confirmErr("deleting tag %q and %d nested tag(s) requires --yes", target.Name, nested)
		}
		return nil, confirmErr("deleting tag %q requires --yes", target.Name)
	}
	if err := tagsSvc.Delete(target.ID); err != nil {
		return nil, err
	}
	res := map[string]any{"id": target.ID, "name": target.Name, "deleted": true}
	if nested > 0 {
		res["nestedDeleted"] = nested
	}
	return res, nil
}

func runTagReorderCmd(ctx *cliCtx, p *parsedArgs) (any, error) {
	if len(p.pos) == 0 {
		return nil, usageErr("expected at least 1 tag argument")
	}
	tagsSvc := &Tags{ctx.store}
	allTags, err := tagsSvc.List()
	if err != nil {
		return nil, err
	}

	ordered := make([]string, 0, len(allTags))
	seen := map[string]bool{}
	for _, sel := range p.pos {
		t, _, err := resolveTag(ctx.store, &allTags, sel, false)
		if err != nil {
			return nil, err
		}
		if seen[t.ID] {
			return nil, usageErr("duplicate tag %q in reorder list", t.Name)
		}
		seen[t.ID] = true
		ordered = append(ordered, t.ID)
	}
	for _, t := range allTags {
		if !seen[t.ID] {
			ordered = append(ordered, t.ID)
		}
	}
	if err := tagsSvc.Reorder(ordered); err != nil {
		return nil, err
	}
	return tagsSvc.List()
}

// ---- Attachment Commands ----

func runAttachmentGetCmd(ctx *cliCtx, p *parsedArgs) (any, error) {
	if len(p.pos) != 1 {
		return nil, usageErr("expected exactly 1 argument: <id>")
	}
	id := p.pos[0]
	var (
		a         Attachment
		file      string
		postID    sql.NullString
		createdAt int64
		filesDir  string
		err       error
	)
	func() {
		defer ctx.store.read()()
		filesDir = ctx.store.files
		err = ctx.store.db.QueryRow(
			`SELECT id, kind, name, mime, size, file, text, width, height, post_id, created_at FROM attachments WHERE id = ? AND deleted_at IS NULL`,
			id,
		).Scan(&a.ID, &a.Kind, &a.Name, &a.Mime, &a.Size, &file, &a.Text, &a.Width, &a.Height, &postID, &createdAt)
	}()
	if errors.Is(err, sql.ErrNoRows) {
		return nil, notFoundErr("attachment %q not found", id)
	}
	if err != nil {
		return nil, err
	}
	a.URL = attachmentURL(file)
	return toCLIAttachment(a, filesDir, postID.String, createdAt), nil
}

func runAttachmentAddCmd(ctx *cliCtx, p *parsedArgs) (any, error) {
	if len(p.pos) != 1 {
		return nil, usageErr("expected exactly 1 argument: <file>")
	}
	data, err := readCappedFile(p.pos[0])
	if err != nil {
		return nil, err
	}
	name := filepath.Base(p.pos[0])
	if p.has("name") {
		name = p.str("name")
	}
	a, err := (&Files{ctx.store}).Add(name, p.str("mime"), data)
	if err != nil {
		return nil, err
	}
	return toCLIAttachment(a, ctx.store.files, "", 0), nil
}

func runAttachmentAddTextCmd(ctx *cliCtx, p *parsedArgs) (any, error) {
	text, ok, err := readTextSource(
		ctx.stdin, p.pos,
		p.str("text"), p.has("text"),
		p.str("file"), p.has("file"),
		p.bool("stdin"),
		"text",
	)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, usageErr("provide text as an argument, --text, --file, or --stdin")
	}
	a, err := (&Files{ctx.store}).AddText(text)
	if err != nil {
		return nil, err
	}
	return toCLIAttachment(a, ctx.store.files, "", 0), nil
}

func runAttachmentDiscardCmd(ctx *cliCtx, p *parsedArgs) (any, error) {
	if len(p.pos) != 1 {
		return nil, usageErr("expected exactly 1 argument: <id>")
	}
	id := p.pos[0]
	if err := validateExistingAttachmentID(ctx.store, id); err != nil {
		return nil, err
	}
	if err := (&Files{ctx.store}).Discard(id); err != nil {
		return nil, err
	}
	return map[string]any{"id": id, "discarded": true}, nil
}

// ---- Days, Export, Open ----

func runDaysCmd(ctx *cliCtx, p *parsedArgs) (any, error) {
	view := "all"
	if p.has("view") {
		view = p.str("view")
	}
	if p.has("tag") {
		if view != "all" {
			return nil, usageErr("--tag cannot be combined with --view %s", view)
		}
		allTags, err := (&Tags{ctx.store}).List()
		if err != nil {
			return nil, err
		}
		tag, _, err := resolveTag(ctx.store, &allTags, p.str("tag"), false)
		if err != nil {
			return nil, err
		}
		view = tag.ID
	}

	var fromMs, toMs int64
	var err error
	now := time.Now()
	if p.has("from") {
		fromMs, err = parseTimeBound(p.str("from"), false, now)
		if err != nil {
			return nil, err
		}
	}
	if p.has("to") {
		toMs, err = parseTimeBound(p.str("to"), true, now)
		if err != nil {
			return nil, err
		}
	}

	days, err := (&Posts{ctx.store}).Days(view)
	if err != nil {
		return nil, err
	}
	if fromMs == 0 && toMs == 0 {
		return days, nil
	}

	loc := now.Location()
	filtered := make([]DayCount, 0, len(days))
	for _, d := range days {
		t, err := time.ParseInLocation(time.DateOnly, d.Day, loc)
		if err != nil {
			continue
		}
		dayStart := t.UnixMilli()
		dayEnd := t.AddDate(0, 0, 1).UnixMilli()
		if fromMs > 0 && dayEnd <= fromMs {
			continue
		}
		if toMs > 0 && dayStart >= toMs {
			continue
		}
		filtered = append(filtered, d)
	}
	return filtered, nil
}

func runExportCmd(ctx *cliCtx, p *parsedArgs) (any, error) {
	hasOut := p.has("out")
	useStdout := p.bool("stdout")
	if hasOut == useStdout {
		return nil, usageErr("specify exactly one of --out <path> or --stdout")
	}
	if hasOut {
		outPath, err := expandTilde(p.str("out"))
		if err != nil {
			return nil, err
		}
		outPath = filepath.Clean(outPath)
		if err := ctx.store.writeExport(outPath); err != nil {
			return nil, err
		}
		tags, err := (&Tags{ctx.store}).List()
		if err != nil {
			return nil, err
		}
		counts, err := (&Posts{ctx.store}).Counts()
		if err != nil {
			return nil, err
		}
		dirName := strings.TrimSuffix(filepath.Base(outPath), filepath.Ext(outPath)) + "-attachments"
		return cliExportResult{
			Path:           outPath,
			AttachmentsDir: filepath.Join(filepath.Dir(outPath), dirName),
			Posts:          counts.All,
			Tags:           len(tags),
		}, nil
	}

	tags, posts, err := func() ([]Tag, []Post, error) {
		defer ctx.store.read()()
		tags, err := ctx.store.tags()
		if err != nil {
			return nil, nil, err
		}
		posts, err := scanPosts(ctx.store.db.Query(`SELECT ` + postCols + ` FROM posts p WHERE p.deleted_at IS NULL AND p.purged_at IS NULL ORDER BY p.created_at, p.id`))
		if err != nil {
			return nil, nil, err
		}
		for i := 0; i < len(posts); i += 500 {
			if err := ctx.store.fill(posts[i:min(i+500, len(posts))]); err != nil {
				return nil, nil, err
			}
		}
		return tags, posts, nil
	}()
	if err != nil {
		return nil, err
	}
	enriched, err := enrichPosts(ctx.store, posts)
	if err != nil {
		return nil, err
	}
	return cliExportStdout{
		App:        "Tori",
		ExportedAt: time.Now().Local().Format(time.RFC3339),
		Tags:       tags,
		Posts:      enriched,
	}, nil
}

func runOpenCmd(ctx *cliCtx, p *parsedArgs) (any, error) {
	if len(p.pos) > 1 {
		return nil, usageErr("expected at most 1 argument: [id]")
	}
	var target string
	if len(p.pos) == 1 {
		id, err := parsePostID(p.pos[0])
		if err != nil {
			return nil, err
		}
		target = "tori://post/" + id
	}

	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		if target != "" {
			cmd = exec.Command("open", target)
		} else {
			appName := "Tori"
			if ctx.opts.Dev {
				appName = "Tori Dev"
			}
			target = appName
			cmd = exec.Command("open", "-a", appName)
		}
	case "linux":
		if target == "" {
			target = "tori://"
		}
		cmd = exec.Command("xdg-open", target)
	case "windows":
		if target == "" {
			target = "tori://"
		}
		cmd = exec.Command("cmd", "/c", "start", "", target)
	default:
		return nil, fmt.Errorf("opening Tori is not supported on %s", runtime.GOOS)
	}
	if out, err := cmd.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("open %s: %w (%s)", target, err, strings.TrimSpace(string(out)))
	}
	return map[string]any{"opened": true, "target": target}, nil
}
